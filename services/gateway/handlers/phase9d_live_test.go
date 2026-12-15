package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"ehub/clients"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

// TestPhase9DLive is an opt-in smoke test against running merchant-service and
// estay-service gRPC endpoints. It exercises the gateway's real handlers,
// session forwarding, and protobuf JSON shapes without starting the gateway
// main package.
//
// EHUB_PHASE9D_LIVE=1 MERCHANT_GRPC_ADDR=127.0.0.1:9108 ESTAY_GRPC_ADDR=127.0.0.1:9107 go test ./handlers -run TestPhase9DLive -v
func TestPhase9DLive(t *testing.T) {
	if os.Getenv("EHUB_PHASE9D_LIVE") != "1" {
		t.Skip("set EHUB_PHASE9D_LIVE=1 with live merchant/estay services to run")
	}

	gin.SetMode(gin.TestMode)
	serviceClients, err := clients.New(clients.Config{
		Estay:    envOrLocal("ESTAY_GRPC_ADDR", "127.0.0.1:9107"),
		Merchant: envOrLocal("MERCHANT_GRPC_ADDR", "127.0.0.1:9108"),
		Timeout:  5 * time.Second,
	})
	if err != nil {
		t.Fatalf("clients.New: %v", err)
	}
	defer serviceClients.Close()

	validator, err := auth.NewValidator("ehub-dev-secret-change-me")
	if err != nil {
		t.Fatal(err)
	}

	router := gin.New()
	router.Use(func(c *gin.Context) {
		if token := auth.TokenFromGin(c, ""); token != "" {
			c.Request = c.Request.WithContext(clients.WithSessionToken(c.Request.Context(), token))
		}
		c.Next()
	})
	api := router.Group("/api/v1/gateway")
	New(serviceClients).Register(api, validator)
	server := httptest.NewServer(router)
	defer server.Close()

	client := &phase9dClient{base: server.URL}
	vendor := generateToken(t, validator, "vendor-live", []string{"vendor", "host"})
	other := generateToken(t, validator, "other-live", []string{"user"})
	admin := generateToken(t, validator, "admin-live", []string{"admin"})

	// Registration and owner-scoped reads.
	status, body := client.do(t, http.MethodPost, "/merchants", vendor, map[string]any{
		"name":         "Live Test Stay Vendor",
		"description":  "Phase 9d live smoke",
		"phone_number": "+254700000001",
		"email":        "live-vendor@example.test",
		"address":      "Nairobi",
	})
	requireStatus(t, status, http.StatusCreated, body)
	merchant := objectField(t, body, "merchant")
	merchantID := stringField(t, merchant, "id")
	if got := stringField(t, merchant, "owner_id"); got != "vendor-live" {
		t.Fatalf("owner_id = %q", got)
	}
	if got := stringField(t, merchant, "verification_status"); got != "pending" {
		t.Fatalf("new merchant status = %q, want pending", got)
	}

	status, body = client.do(t, http.MethodGet, "/merchants/me", vendor, nil)
	requireStatus(t, status, http.StatusOK, body)
	if len(arrayField(t, body, "merchants")) == 0 {
		t.Fatal("GET /merchants/me returned no merchants")
	}
	status, body = client.do(t, http.MethodGet, "/merchants/"+merchantID+"/manage", vendor, nil)
	requireStatus(t, status, http.StatusOK, body)
	if got := stringField(t, objectField(t, body, "merchant"), "phone_number"); got != "+254700000001" {
		t.Fatalf("owner manage phone_number = %q", got)
	}

	// The public storefront must not leak owner/contact fields.
	status, body = client.do(t, http.MethodGet, "/merchants/"+merchantID, "", nil)
	requireStatus(t, status, http.StatusOK, body)
	assertNoPublicPII(t, objectField(t, body, "merchant"))

	// Capability enrollment starts pending.
	status, body = client.do(t, http.MethodPost, "/merchants/"+merchantID+"/capabilities", vendor, map[string]any{
		"service_type": "estay",
	})
	requireStatus(t, status, http.StatusCreated, body)
	if got := stringField(t, objectField(t, body, "capability"), "status"); got != "pending" {
		t.Fatalf("new capability status = %q, want pending", got)
	}

	// Non-owner reads/mutations and non-admin approvals are rejected.
	status, body = client.do(t, http.MethodGet, "/merchants/"+merchantID+"/manage", other, nil)
	requireOneOfStatuses(t, status, body, http.StatusForbidden, http.StatusNotFound)
	status, body = client.do(t, http.MethodPost, "/merchants/"+merchantID+"/capabilities", other, map[string]any{
		"service_type": "estay",
	})
	requireOneOfStatuses(t, status, body, http.StatusForbidden, http.StatusNotFound)
	status, body = client.do(t, http.MethodPut, "/merchants/"+merchantID+"/status", vendor, map[string]any{
		"status": "approved",
	})
	requireStatus(t, status, http.StatusForbidden, body)
	status, body = client.do(t, http.MethodPut, "/merchants/"+merchantID+"/capabilities/estay/status", vendor, map[string]any{
		"status": "active",
	})
	requireStatus(t, status, http.StatusForbidden, body)

	// Host profile and pending-merchant linking. Linking is allowed before
	// approval so the host can prepare drafts, but publishing is not.
	status, body = client.do(t, http.MethodGet, "/estay/host/profile", vendor, nil)
	requireStatus(t, status, http.StatusOK, body)
	if got := stringField(t, objectField(t, body, "profile"), "merchant_id"); got != "" {
		t.Fatalf("new host merchant_id = %q, want empty", got)
	}
	status, body = client.do(t, http.MethodPut, "/estay/host/merchant", vendor, map[string]any{
		"merchant_id": merchantID,
	})
	requireStatus(t, status, http.StatusOK, body)
	if got := stringField(t, objectField(t, body, "profile"), "merchant_id"); got != merchantID {
		t.Fatalf("linked merchant_id = %q, want %q", got, merchantID)
	}

	firstListingID := createCompleteListing(t, client, vendor, "Nairobi Garden Studio")
	status, body = client.do(t, http.MethodPost, "/estay/host/listings/"+firstListingID+"/status", vendor, map[string]any{
		"status": "published",
	})
	requireStatus(t, status, http.StatusForbidden, body)
	status, body = client.do(t, http.MethodGet, "/estay/host/listings/"+firstListingID, vendor, nil)
	requireStatus(t, status, http.StatusOK, body)
	if got := stringField(t, objectField(t, body, "listing"), "status"); got != "draft" {
		t.Fatalf("listing after pending publish = %q, want draft", got)
	}

	// Admin approval of both the store and the eStay capability.
	status, body = client.do(t, http.MethodPut, "/merchants/"+merchantID+"/status", admin, map[string]any{
		"status": "approved",
		"reason": "KYC complete",
	})
	requireStatus(t, status, http.StatusOK, body)
	status, body = client.do(t, http.MethodPut, "/merchants/"+merchantID+"/capabilities/estay/status", admin, map[string]any{
		"status": "active",
		"reason": "eStay standards met",
	})
	requireStatus(t, status, http.StatusOK, body)
	capability := objectField(t, body, "capability")
	if got := stringField(t, capability, "reviewed_by"); got != "admin-live" {
		t.Fatalf("reviewed_by = %q", got)
	}
	if got := stringField(t, capability, "review_note"); got != "eStay standards met" {
		t.Fatalf("review_note = %q", got)
	}
	if stringField(t, capability, "reviewed_at") == "" {
		t.Fatal("reviewed_at is empty")
	}

	status, body = client.do(t, http.MethodGet, "/merchants/"+merchantID+"/capabilities", vendor, nil)
	requireStatus(t, status, http.StatusOK, body)
	caps := arrayField(t, body, "capabilities")
	if len(caps) != 1 || stringField(t, caps[0].(map[string]any), "status") != "active" {
		t.Fatalf("capabilities = %#v", caps)
	}
	status, body = client.do(t, http.MethodGet, "/merchants/"+merchantID, "", nil)
	requireStatus(t, status, http.StatusOK, body)
	assertNoPublicPII(t, objectField(t, body, "merchant"))

	// Approved + active publishes, and the listing becomes publicly visible.
	status, body = client.do(t, http.MethodPost, "/estay/host/listings/"+firstListingID+"/status", vendor, map[string]any{
		"status": "published",
	})
	requireStatus(t, status, http.StatusOK, body)
	if got := stringField(t, objectField(t, body, "listing"), "status"); got != "published" {
		t.Fatalf("listing status = %q, want published", got)
	}
	status, body = client.do(t, http.MethodGet, "/estay/listings?city=Nairobi", "", nil)
	requireStatus(t, status, http.StatusOK, body)
	if len(arrayField(t, body, "listings")) == 0 {
		t.Fatal("published listing is not publicly discoverable")
	}

	// A published listing blocks unlinking.
	status, body = client.do(t, http.MethodPut, "/estay/host/merchant", vendor, map[string]any{
		"merchant_id": "",
	})
	requireStatus(t, status, http.StatusConflict, body)

	// The publish gate rechecks live verification: suspend the store, publish a
	// second complete draft, and confirm it stays a draft.
	status, body = client.do(t, http.MethodPut, "/merchants/"+merchantID+"/status", admin, map[string]any{
		"status": "pending",
		"reason": "live recheck",
	})
	requireStatus(t, status, http.StatusOK, body)
	secondListingID := createCompleteListing(t, client, vendor, "Nairobi Riverside Loft")
	status, body = client.do(t, http.MethodPost, "/estay/host/listings/"+secondListingID+"/status", vendor, map[string]any{
		"status": "published",
	})
	requireStatus(t, status, http.StatusForbidden, body)
	status, body = client.do(t, http.MethodGet, "/estay/host/listings/"+secondListingID, vendor, nil)
	requireStatus(t, status, http.StatusOK, body)
	if got := stringField(t, objectField(t, body, "listing"), "status"); got != "draft" {
		t.Fatalf("listing after suspended publish = %q, want draft", got)
	}

	// Restore approval; the second listing can now publish.
	status, body = client.do(t, http.MethodPut, "/merchants/"+merchantID+"/status", admin, map[string]any{
		"status": "approved",
		"reason": "restore for cleanup",
	})
	requireStatus(t, status, http.StatusOK, body)
	status, body = client.do(t, http.MethodPost, "/estay/host/listings/"+secondListingID+"/status", vendor, map[string]any{
		"status": "published",
	})
	requireStatus(t, status, http.StatusOK, body)

	// Pause both listings, then unlinking succeeds.
	for _, id := range []string{firstListingID, secondListingID} {
		status, body = client.do(t, http.MethodPost, "/estay/host/listings/"+id+"/status", vendor, map[string]any{
			"status": "paused",
		})
		requireStatus(t, status, http.StatusOK, body)
	}
	status, body = client.do(t, http.MethodPut, "/estay/host/merchant", vendor, map[string]any{
		"merchant_id": "",
	})
	requireStatus(t, status, http.StatusOK, body)
	if got := stringField(t, objectField(t, body, "profile"), "merchant_id"); got != "" {
		t.Fatalf("merchant_id after unlink = %q, want empty", got)
	}

	t.Logf("Phase 9d live smoke passed for merchant %s", merchantID)
}

type phase9dClient struct {
	base string
}

func (c *phase9dClient) do(t *testing.T, method, path, token string, payload any) (int, map[string]any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+"/api/v1/gateway"+path, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	decoded := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, path, raw, err)
		}
	}
	return resp.StatusCode, decoded
}

func createCompleteListing(t *testing.T, client *phase9dClient, token, title string) string {
	t.Helper()
	status, body := client.do(t, http.MethodPost, "/estay/host/listings", token, map[string]any{
		"input": map[string]any{
			"title":         title,
			"summary":       "Live smoke test stay",
			"description":   "A complete draft used to exercise the approval gate.",
			"property_type": "studio",
			"address_line1": "12 Riverside Drive",
			"city":          "Nairobi",
			"region":        "Nairobi County",
			"country":       "Kenya",
			"latitude":      -1.2921,
			"longitude":     36.8219,
			"max_guests":    2,
			"bedrooms":      1,
			"beds":          1,
			"bathrooms":     1.0,
			"nightly_price": 4500.0,
			"cleaning_fee":  500.0,
			"min_nights":    1,
			"max_nights":    30,
			"instant_book":  true,
		},
	})
	requireStatus(t, status, http.StatusCreated, body)
	listing := objectField(t, body, "listing")
	listingID := stringField(t, listing, "id")
	if got := stringField(t, listing, "status"); got != "draft" {
		t.Fatalf("new listing status = %q, want draft", got)
	}
	status, body = client.do(t, http.MethodPost, "/estay/host/listings/"+listingID+"/photos", token, map[string]any{
		"url":      "https://example.test/nairobi-stay.jpg",
		"caption":  "Live smoke cover",
		"is_cover": true,
	})
	requireStatus(t, status, http.StatusCreated, body)
	return listingID
}

func generateToken(t *testing.T, validator *auth.Validator, userID string, roles []string) string {
	t.Helper()
	token, err := validator.Generate(userID, roles)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	return token
}

func requireStatus(t *testing.T, got int, want int, body map[string]any) {
	t.Helper()
	if got != want {
		t.Fatalf("status = %d, want %d (body: %#v)", got, want, body)
	}
}

func requireOneOfStatuses(t *testing.T, got int, body map[string]any, wants ...int) {
	t.Helper()
	for _, want := range wants {
		if got == want {
			return
		}
	}
	t.Fatalf("status = %d, want one of %v (body: %#v)", got, wants, body)
}

func objectField(t *testing.T, body map[string]any, key string) map[string]any {
	t.Helper()
	value, ok := body[key].(map[string]any)
	if !ok {
		t.Fatalf("%s = %#v, want object", key, body[key])
	}
	return value
}

func arrayField(t *testing.T, body map[string]any, key string) []any {
	t.Helper()
	value, ok := body[key].([]any)
	if !ok {
		t.Fatalf("%s = %#v, want array", key, body[key])
	}
	return value
}

func stringField(t *testing.T, body map[string]any, key string) string {
	t.Helper()
	value, _ := body[key].(string)
	return value
}

func assertNoPublicPII(t *testing.T, merchant map[string]any) {
	t.Helper()
	for _, field := range []string{"owner_id", "phone_number", "email"} {
		if value, present := merchant[field]; present && value != "" {
			t.Fatalf("public merchant leaked %s = %v", field, value)
		}
	}
}

func envOrLocal(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
