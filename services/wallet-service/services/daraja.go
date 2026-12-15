package services

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ehub/wallet/config"
)

type DarajaClient struct {
	cfg        *config.Config
	httpClient *http.Client
	mu         sync.Mutex
	token      string
	tokenUntil time.Time
}

type DarajaSTKPushResponse struct {
	MerchantRequestID   string `json:"MerchantRequestID"`
	CheckoutRequestID   string `json:"CheckoutRequestID"`
	ResponseCode        string `json:"ResponseCode"`
	ResponseDescription string `json:"ResponseDescription"`
	CustomerMessage     string `json:"CustomerMessage"`
}

type DarajaB2CResponse struct {
	ConversationID           string `json:"ConversationID"`
	OriginatorConversationID string `json:"OriginatorConversationID"`
	ResponseCode             string `json:"ResponseCode"`
	ResponseDescription      string `json:"ResponseDescription"`
}

type darajaB2CRequest struct {
	InitiatorName      string `json:"InitiatorName"`
	SecurityCredential string `json:"SecurityCredential"`
	CommandID          string `json:"CommandID"`
	Amount             int64  `json:"Amount"`
	PartyA             string `json:"PartyA"`
	PartyB             string `json:"PartyB"`
	Remarks            string `json:"Remarks"`
	QueueTimeOutURL    string `json:"QueueTimeOutURL"`
	ResultURL          string `json:"ResultURL"`
}

func NewDarajaClient(cfg *config.Config) *DarajaClient {
	return &DarajaClient{cfg: cfg, httpClient: &http.Client{Timeout: 20 * time.Second}}
}

func (d *DarajaClient) accessToken(ctx context.Context) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.token != "" && time.Now().Add(30*time.Second).Before(d.tokenUntil) {
		return d.token, nil
	}
	if d.cfg.Daraja.ConsumerKey == "" || d.cfg.Daraja.ConsumerSecret == "" {
		return "", errors.New("Daraja API credentials are not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.cfg.Daraja.BaseURL+"/oauth/v1/generate?grant_type=client_credentials", nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(d.cfg.Daraja.ConsumerKey, d.cfg.Daraja.ConsumerSecret)
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Daraja OAuth returned status %d", resp.StatusCode)
	}
	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   string `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return "", err
	}
	seconds, err := strconv.Atoi(result.ExpiresIn)
	if err != nil || result.AccessToken == "" {
		return "", errors.New("Daraja OAuth response was incomplete")
	}
	d.token, d.tokenUntil = result.AccessToken, time.Now().Add(time.Duration(seconds)*time.Second)
	return d.token, nil
}

func (d *DarajaClient) InitiateSTKPush(ctx context.Context, phone string, amountMinor int64, reference string) (*DarajaSTKPushResponse, error) {
	if d.cfg.Daraja.ShortCode == "" || d.cfg.Daraja.Passkey == "" || d.cfg.Daraja.CallbackURL == "" {
		return nil, errors.New("Daraja STK configuration is incomplete")
	}
	if amountMinor <= 0 || amountMinor%100 != 0 {
		return nil, errors.New("M-Pesa STK amount must be a positive whole number of KES")
	}
	callbackURL, err := d.callbackURL(d.cfg.Daraja.CallbackURL)
	if err != nil {
		return nil, err
	}
	timestamp := time.Now().Format("20060102150405")
	password := base64.StdEncoding.EncodeToString([]byte(d.cfg.Daraja.ShortCode + d.cfg.Daraja.Passkey + timestamp))
	payload := map[string]any{
		"BusinessShortCode": d.cfg.Daraja.ShortCode,
		"Password":          password,
		"Timestamp":         timestamp,
		"TransactionType":   "CustomerPayBillOnline",
		"Amount":            amountMinor / 100,
		"PartyA":            phone,
		"PartyB":            d.cfg.Daraja.ShortCode,
		"PhoneNumber":       phone,
		"CallBackURL":       callbackURL,
		"AccountReference":  safeReference(reference),
		"TransactionDesc":   "eHub wallet top up",
	}
	var result DarajaSTKPushResponse
	if err := d.post(ctx, "/mpesa/stkpush/v1/processrequest", payload, &result); err != nil {
		return nil, err
	}
	if result.CheckoutRequestID == "" || result.ResponseCode != "0" {
		return nil, fmt.Errorf("Daraja did not accept STK request: %s", result.ResponseDescription)
	}
	return &result, nil
}

func (d *DarajaClient) InitiateB2CPayout(ctx context.Context, phone string, amountMinor int64, reference string) (*DarajaB2CResponse, error) {
	if d.cfg.Daraja.ShortCode == "" || d.cfg.Daraja.InitiatorName == "" || d.cfg.Daraja.SecurityKey == "" || d.cfg.Daraja.ResultURL == "" || d.cfg.Daraja.TimeoutURL == "" {
		return nil, errors.New("Daraja B2C configuration is incomplete")
	}
	if amountMinor <= 0 || amountMinor%100 != 0 {
		return nil, errors.New("M-Pesa B2C amount must be a positive whole number of KES")
	}
	resultURL, err := d.callbackURL(d.cfg.Daraja.ResultURL)
	if err != nil {
		return nil, err
	}
	timeoutURL, err := d.callbackURL(d.cfg.Daraja.TimeoutURL)
	if err != nil {
		return nil, err
	}
	payload := darajaB2CRequest{
		InitiatorName:      d.cfg.Daraja.InitiatorName,
		SecurityCredential: d.cfg.Daraja.SecurityKey,
		CommandID:          "BusinessPayment",
		Amount:             amountMinor / 100,
		PartyA:             d.cfg.Daraja.ShortCode,
		PartyB:             phone,
		Remarks:            safeReference(reference),
		QueueTimeOutURL:    timeoutURL,
		ResultURL:          resultURL,
	}
	var result DarajaB2CResponse
	if err := d.post(ctx, "/mpesa/b2c/v3/paymentrequest", payload, &result); err != nil {
		return nil, err
	}
	if result.ConversationID == "" || result.ResponseCode != "0" {
		return nil, fmt.Errorf("Daraja did not accept B2C request: %s", result.ResponseDescription)
	}
	return &result, nil
}

func (d *DarajaClient) callbackURL(raw string) (string, error) {
	if len(d.cfg.Daraja.CallbackToken) < 32 {
		return "", errors.New("DARAJA_CALLBACK_TOKEN must be at least 32 characters")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", errors.New("Daraja callback URLs must be absolute HTTPS URLs")
	}
	query := parsed.Query()
	query.Set("token", d.cfg.Daraja.CallbackToken)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func (d *DarajaClient) post(ctx context.Context, path string, payload any, result any) error {
	token, err := d.accessToken(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.cfg.Daraja.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Daraja request returned status %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result)
}

func safeReference(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	var result strings.Builder
	for _, char := range value {
		if (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') {
			result.WriteRune(char)
			if result.Len() == 12 {
				break
			}
		}
	}
	if result.Len() == 0 {
		return "EHUBWALLET"
	}
	return result.String()
}
