package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ehub/wallet/config"
)

func TestInitiateSTKPushUsesOAuthAndCallbackToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/v1/generate":
			username, password, ok := r.BasicAuth()
			if !ok || username != "consumer-key" || password != "consumer-secret" {
				t.Errorf("unexpected OAuth credentials: %q %q", username, password)
			}
			_, _ = w.Write([]byte(`{"access_token":"test-token","expires_in":"3600"}`))
		case "/mpesa/stkpush/v1/processrequest":
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Errorf("authorization header = %q", r.Header.Get("Authorization"))
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode STK request: %v", err)
			}
			if payload["Amount"] != float64(20) || payload["PhoneNumber"] != "254712345678" {
				t.Errorf("unexpected STK payload: %#v", payload)
			}
			if !strings.Contains(payload["CallBackURL"].(string), "token=01234567890123456789012345678901") {
				t.Errorf("callback token missing from URL: %v", payload["CallBackURL"])
			}
			password, ok := payload["Password"].(string)
			if !ok || password == "" {
				t.Error("STK password missing")
			} else if decoded, err := base64.StdEncoding.DecodeString(password); err != nil || !strings.HasPrefix(string(decoded), "174379passkey") {
				t.Errorf("STK password does not encode shortcode and passkey: %q", decoded)
			}
			_, _ = w.Write([]byte(`{"MerchantRequestID":"merchant-1","CheckoutRequestID":"checkout-1","ResponseCode":"0","ResponseDescription":"Success"}`))
		default:
			t.Errorf("unexpected Daraja path %q", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cfg := &config.Config{Daraja: config.DarajaConfig{
		ConsumerKey: "consumer-key", ConsumerSecret: "consumer-secret", ShortCode: "174379",
		Passkey: "passkey", BaseURL: server.URL, CallbackURL: "https://wallet.example.test/api/callback",
		CallbackToken: "01234567890123456789012345678901",
	}}
	client := NewDarajaClient(cfg)
	client.httpClient = server.Client()
	response, err := client.InitiateSTKPush(context.Background(), "254712345678", 2000, "wallet-ref-1")
	if err != nil {
		t.Fatalf("InitiateSTKPush() error = %v", err)
	}
	if response.CheckoutRequestID != "checkout-1" {
		t.Fatalf("CheckoutRequestID = %q, want checkout-1", response.CheckoutRequestID)
	}
}

func TestCallbackURLRequiresStrongTokenAndHTTPS(t *testing.T) {
	client := NewDarajaClient(&config.Config{Daraja: config.DarajaConfig{CallbackToken: "short"}})
	if _, err := client.callbackURL("https://wallet.example.test/callback"); err == nil {
		t.Fatal("callbackURL should reject a short token")
	}
	client.cfg.Daraja.CallbackToken = "01234567890123456789012345678901"
	if _, err := client.callbackURL("http://wallet.example.test/callback"); err == nil {
		t.Fatal("callbackURL should reject HTTP")
	}
}
