package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"ehub/wallet/db"
	"ehub/wallet/services"

	"github.com/gin-gonic/gin"
)

type WalletHandler struct {
	walletService *services.WalletService
	darajaClient  *services.DarajaClient
}

func NewWalletHandler(walletService *services.WalletService, darajaClient *services.DarajaClient) *WalletHandler {
	return &WalletHandler{walletService: walletService, darajaClient: darajaClient}
}

// Sentinel error kinds attached to CoreError so each transport can map the same
// failure to its own status/code.
var (
	ErrBadRequest      = errors.New("bad request")
	ErrProviderFailure = errors.New("payment provider failure")
	ErrReconciliation  = errors.New("reconciliation required")
)

// CoreError attaches a classification (Kind) to an underlying error while
// preserving the original message. errors.Is checks both the kind and the
// wrapped error, so callers can still detect e.g. db.ErrInsufficientFunds.
type CoreError struct {
	Kind error
	Err  error
}

func (e *CoreError) Error() string { return e.Err.Error() }
func (e *CoreError) Unwrap() error { return e.Err }
func (e *CoreError) Is(target error) bool {
	return target == e.Kind || errors.Is(e.Err, target)
}

func coreError(kind, err error) error {
	return &CoreError{Kind: kind, Err: err}
}

// coreHTTPStatus maps a core error to the HTTP status used by the original
// handlers.
func coreHTTPStatus(err error) int {
	switch {
	case errors.Is(err, ErrBadRequest):
		return http.StatusBadRequest
	case errors.Is(err, db.ErrInsufficientFunds):
		return http.StatusConflict
	case errors.Is(err, ErrProviderFailure):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

// InitTopUpCore contains the transport-agnostic top-up orchestration shared by
// the HTTP handler and the gRPC server. The bool reports whether a new
// transaction was created (false = idempotent replay).
func (h *WalletHandler) InitTopUpCore(ctx context.Context, userID, phoneNumber string, amount float64, idempotencyKey string) (*db.Transaction, bool, error) {
	phone, err := db.NormalizePhone(phoneNumber)
	if err != nil {
		return nil, false, coreError(ErrBadRequest, err)
	}
	if _, err := h.walletService.CreateWallet(ctx, userID, db.WalletTypeCustomer, "KES"); err != nil {
		return nil, false, err
	}
	tx, created, err := h.walletService.CreatePending(ctx, userID, db.TransactionOperationTopup, phone, idempotencyKey, amount)
	if err != nil {
		return nil, false, coreError(ErrBadRequest, err)
	}
	if !created {
		return tx, false, nil
	}
	amountMinor, _ := db.ToMinor(amount)
	response, err := h.darajaClient.InitiateSTKPush(ctx, phone, amountMinor, idempotencyKey)
	if err != nil {
		_ = h.walletService.FailInitiation(ctx, tx.ID, err.Error())
		return nil, false, coreError(ErrProviderFailure, err)
	}
	if err := h.walletService.SetProviderIDs(ctx, tx.ID, response.CheckoutRequestID, response.MerchantRequestID); err != nil {
		return nil, false, coreError(ErrReconciliation, err)
	}
	tx.Provider = "daraja"
	tx.ReferenceID = response.CheckoutRequestID
	tx.ProviderConversationID = response.MerchantRequestID
	return tx, true, nil
}

// RequestPayoutCore contains the transport-agnostic payout orchestration shared
// by the HTTP handler and the gRPC server.
func (h *WalletHandler) RequestPayoutCore(ctx context.Context, userID, phoneNumber string, amount float64, idempotencyKey string) (*db.Transaction, bool, error) {
	phone, err := db.NormalizePhone(phoneNumber)
	if err != nil {
		return nil, false, coreError(ErrBadRequest, err)
	}
	tx, created, err := h.walletService.CreatePending(ctx, userID, db.TransactionOperationPayout, phone, idempotencyKey, amount)
	if err != nil {
		if errors.Is(err, db.ErrInsufficientFunds) {
			return nil, false, err
		}
		return nil, false, coreError(ErrBadRequest, err)
	}
	if !created {
		return tx, false, nil
	}
	amountMinor, _ := db.ToMinor(amount)
	response, err := h.darajaClient.InitiateB2CPayout(ctx, phone, amountMinor, idempotencyKey)
	if err != nil {
		_ = h.walletService.FailInitiation(ctx, tx.ID, err.Error())
		return nil, false, coreError(ErrProviderFailure, err)
	}
	if err := h.walletService.SetProviderIDs(ctx, tx.ID, "", response.ConversationID); err != nil {
		return nil, false, coreError(ErrReconciliation, err)
	}
	tx.Provider = "daraja"
	tx.ProviderConversationID = response.ConversationID
	return tx, true, nil
}

type topUpRequest struct {
	PhoneNumber    string  `json:"phone_number" binding:"required"`
	Amount         float64 `json:"amount" binding:"required"`
	IdempotencyKey string  `json:"idempotency_key" binding:"required"`
}

type payoutRequest struct {
	PhoneNumber    string  `json:"phone_number" binding:"required"`
	Amount         float64 `json:"amount" binding:"required"`
	IdempotencyKey string  `json:"idempotency_key" binding:"required"`
}

type stkMetadataItem struct {
	Name  string `json:"Name"`
	Value any    `json:"Value"`
}

type b2cParameter struct {
	Key   string `json:"Key"`
	Value any    `json:"Value"`
}

type stkCallback struct {
	Body struct {
		Callback struct {
			MerchantRequestID string `json:"MerchantRequestID"`
			CheckoutRequestID string `json:"CheckoutRequestID"`
			ResultCode        int    `json:"ResultCode"`
			ResultDesc        string `json:"ResultDesc"`
			Metadata          struct {
				Items []stkMetadataItem `json:"Item"`
			} `json:"CallbackMetadata"`
		} `json:"stkCallback"`
	} `json:"Body"`
}

type b2cCallback struct {
	Result struct {
		ConversationID           string `json:"ConversationID"`
		OriginatorConversationID string `json:"OriginatorConversationID"`
		ResultCode               int    `json:"ResultCode"`
		ResultDesc               string `json:"ResultDesc"`
		TransactionID            string `json:"TransactionID"`
		Parameters               struct {
			Items []b2cParameter `json:"ResultParameter"`
		} `json:"ResultParameters"`
	} `json:"Result"`
}

type b2cTimeout struct {
	Result struct {
		ConversationID           string `json:"ConversationID"`
		OriginatorConversationID string `json:"OriginatorConversationID"`
		ResultDesc               string `json:"ResultDesc"`
	} `json:"Result"`
}

func (h *WalletHandler) CreateWallet(c *gin.Context) {
	account, err := h.walletService.CreateWallet(c.Request.Context(), userID(c), db.WalletTypeCustomer, "KES")
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	c.JSON(http.StatusOK, account)
}

func (h *WalletHandler) GetBalance(c *gin.Context) {
	account, err := h.walletService.GetAccount(c.Request.Context(), userID(c))
	if err != nil {
		writeError(c, http.StatusNotFound, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"user_id": account.UserID, "currency": account.Currency,
		"available_balance": account.AvailableBalance, "reserved_balance": account.ReservedBalance,
	})
}

func (h *WalletHandler) InitTopUp(c *gin.Context) {
	var req topUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("phone_number, amount and idempotency_key are required"))
		return
	}
	tx, _, err := h.InitTopUpCore(c.Request.Context(), userID(c), req.PhoneNumber, req.Amount, req.IdempotencyKey)
	if err != nil {
		writeError(c, coreHTTPStatus(err), err)
		return
	}
	c.JSON(http.StatusAccepted, tx)
}

func (h *WalletHandler) HandleTopUpCallback(c *gin.Context) {
	var payload stkCallback
	if err := c.ShouldBindJSON(&payload); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid STK callback"))
		return
	}
	callback := payload.Body.Callback
	if callback.CheckoutRequestID == "" {
		writeError(c, http.StatusBadRequest, errors.New("checkout request id is required"))
		return
	}
	amountValue, receiptValue := metadataValue(callback.Metadata.Items, "Amount"), metadataValue(callback.Metadata.Items, "MpesaReceiptNumber")
	amountMinor := int64(0)
	if amountValue != nil {
		amount, ok := numberValue(amountValue)
		if !ok {
			writeError(c, http.StatusBadRequest, errors.New("invalid callback amount"))
			return
		}
		amountMinor, _ = db.ToMinor(amount)
	}
	success := callback.ResultCode == 0
	receipt := toString(receiptValue)
	if success && (amountMinor <= 0 || receipt == "") {
		writeError(c, http.StatusBadRequest, errors.New("successful callback is missing amount or receipt"))
		return
	}
	eventID := callback.CheckoutRequestID + ":" + strconv.Itoa(callback.ResultCode)
	if err := h.walletService.ApplySTKResult(c.Request.Context(), callback.CheckoutRequestID, eventID, amountMinor, success, receipt, payload); err != nil {
		writeError(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ResultCode": 0, "ResultDesc": "Accepted"})
}

func (h *WalletHandler) RequestPayout(c *gin.Context) {
	var req payoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("phone_number, amount and idempotency_key are required"))
		return
	}
	tx, _, err := h.RequestPayoutCore(c.Request.Context(), userID(c), req.PhoneNumber, req.Amount, req.IdempotencyKey)
	if err != nil {
		writeError(c, coreHTTPStatus(err), err)
		return
	}
	c.JSON(http.StatusAccepted, tx)
}

func (h *WalletHandler) HandleB2CResult(c *gin.Context) {
	var payload b2cCallback
	if err := c.ShouldBindJSON(&payload); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid B2C callback"))
		return
	}
	result := payload.Result
	if result.ConversationID == "" {
		writeError(c, http.StatusBadRequest, errors.New("conversation id is required"))
		return
	}
	receipt := result.TransactionID
	if receipt == "" {
		receipt = parameterValue(result.Parameters.Items, "TransactionID")
	}
	if result.ResultCode == 0 && receipt == "" {
		writeError(c, http.StatusBadRequest, errors.New("successful B2C callback is missing the M-Pesa receipt"))
		return
	}
	eventID := result.ConversationID + ":" + strconv.Itoa(result.ResultCode)
	if err := h.walletService.ApplyB2CResult(c.Request.Context(), result.ConversationID, eventID, result.ResultCode == 0, receipt, payload); err != nil {
		writeError(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ResultCode": 0, "ResultDesc": "Accepted"})
}

func (h *WalletHandler) HandleB2CTimeout(c *gin.Context) {
	var payload b2cTimeout
	if err := c.ShouldBindJSON(&payload); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid B2C timeout callback"))
		return
	}
	if payload.Result.ConversationID == "" {
		writeError(c, http.StatusBadRequest, errors.New("conversation id is required"))
		return
	}
	if err := h.walletService.RecordB2CTimeout(c.Request.Context(), payload.Result.ConversationID, payload); err != nil {
		writeError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ResultCode": 0, "ResultDesc": "Accepted for reconciliation"})
}

func (h *WalletHandler) ListTransactions(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	items, err := h.walletService.Transactions(c.Request.Context(), userID(c), limit, offset)
	if err != nil {
		writeError(c, http.StatusNotFound, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"transactions": items})
}

func userID(c *gin.Context) string {
	value, _ := c.Get("user_id")
	id, _ := value.(string)
	return id
}

func writeError(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"error": err.Error()})
}

func metadataValue(items []stkMetadataItem, name string) any {
	for _, item := range items {
		if strings.EqualFold(item.Name, name) {
			return item.Value
		}
	}
	return nil
}

func parameterValue(items []b2cParameter, name string) string {
	for _, item := range items {
		if strings.EqualFold(item.Key, name) {
			return toString(item.Value)
		}
	}
	return ""
}

func numberValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case json.Number:
		parsed, err := number.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(number, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func toString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}
