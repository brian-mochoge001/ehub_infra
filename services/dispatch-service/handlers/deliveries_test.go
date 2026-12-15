package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

// deliveryLifecycleStub records what the handler forwards and returns a canned
// result, so the transport can be tested without a database.
type deliveryLifecycleStub struct {
	driverID, deliveryID, orderID string
	result                        services.Delivery
	list                          []services.Delivery
	statuses                      []string
	err                           error
	reason                        string
	recipientIDPhotoURL           string
	recipientName                 string
}

func (s *deliveryLifecycleStub) ListRequests(_ context.Context, driverUserID string, _ int) ([]services.Delivery, error) {
	s.driverID = driverUserID
	return s.list, s.err
}

func (s *deliveryLifecycleStub) Accept(_ context.Context, driverUserID, deliveryID string) (services.Delivery, error) {
	s.driverID, s.deliveryID = driverUserID, deliveryID
	return s.result, s.err
}

func (s *deliveryLifecycleStub) Decline(_ context.Context, driverUserID, deliveryID, reason string) error {
	s.driverID, s.deliveryID, s.reason = driverUserID, deliveryID, reason
	return s.err
}

func (s *deliveryLifecycleStub) PickUp(_ context.Context, driverUserID, deliveryID, photoURL, notes string) (services.Delivery, error) {
	s.driverID, s.deliveryID = driverUserID, deliveryID
	s.reason = photoURL + "|" + notes
	return s.result, s.err
}

func (s *deliveryLifecycleStub) Deliver(_ context.Context, driverUserID, deliveryID string, completion services.DeliveryCompletion) (services.Delivery, error) {
	s.driverID, s.deliveryID = driverUserID, deliveryID
	s.reason = completion.PhotoURL + "|" + completion.Notes
	s.recipientIDPhotoURL = completion.RecipientIDPhotoURL
	s.recipientName = completion.RecipientName
	return s.result, s.err
}

func (s *deliveryLifecycleStub) Release(_ context.Context, callerID, deliveryID string) (services.Delivery, error) {
	s.driverID, s.deliveryID = callerID, deliveryID
	return s.result, s.err
}

func (s *deliveryLifecycleStub) RejectPickupProof(_ context.Context, callerID, deliveryID, reason string) (services.Delivery, error) {
	s.driverID, s.deliveryID, s.reason = callerID, deliveryID, reason
	return s.result, s.err
}

func (s *deliveryLifecycleStub) Confirm(_ context.Context, customerID, deliveryID string) (services.Delivery, error) {
	s.driverID, s.deliveryID = customerID, deliveryID
	return s.result, s.err
}

func (s *deliveryLifecycleStub) MarkReady(_ context.Context, callerID, deliveryID string) (services.Delivery, error) {
	s.driverID, s.deliveryID = callerID, deliveryID
	return s.result, s.err
}

func (s *deliveryLifecycleStub) Cancel(_ context.Context, callerID, deliveryID string) (services.Delivery, error) {
	s.driverID, s.deliveryID = callerID, deliveryID
	return s.result, s.err
}

func (s *deliveryLifecycleStub) Get(_ context.Context, callerID, deliveryID string) (services.Delivery, error) {
	s.driverID, s.deliveryID = callerID, deliveryID
	return s.result, s.err
}

func (s *deliveryLifecycleStub) ListHistory(_ context.Context, driverUserID string, _ int) ([]services.Delivery, error) {
	s.driverID = driverUserID
	return s.list, s.err
}

func (s *deliveryLifecycleStub) ListOrderDeliveries(_ context.Context, customerID, parentOrderID string) ([]services.Delivery, error) {
	s.driverID, s.orderID = customerID, parentOrderID
	return s.list, s.err
}

func (s *deliveryLifecycleStub) ListMerchantDeliveries(_ context.Context, callerID string, statuses []string, businessID string, _ int) ([]services.Delivery, error) {
	s.driverID = callerID
	s.statuses = statuses
	s.orderID = businessID
	return s.list, s.err
}

func TestDeliveryRequestsRequireTheDriverRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/delivery-requests", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(&deliveryLifecycleStub{}).Requests)

	// A rider may not read the courier feed.
	request := httptest.NewRequest(http.MethodGet, "/delivery-requests", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "customer-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("rider status = %d, want 403", response.Code)
	}

	// A courier sees the feed.
	request = httptest.NewRequest(http.MethodGet, "/delivery-requests", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response = httptest.NewRecorder()
	stub := &deliveryLifecycleStub{list: []services.Delivery{{ID: "delivery-1", Status: "requested", MerchantName: "Mama's Kitchen"}}}
	router = gin.New()
	router.GET("/delivery-requests", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(stub).Requests)
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("courier status = %d body=%s", response.Code, response.Body.String())
	}
	if stub.driverID != "courier-1" {
		t.Fatalf("feed driver = %q, want the session user", stub.driverID)
	}
	if !strings.Contains(response.Body.String(), `"merchant_name":"Mama's Kitchen"`) {
		t.Fatalf("body = %s, want the merchant on the offer", response.Body.String())
	}
}

func TestAcceptDeliveryForwardsDriverAndDelivery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{result: services.Delivery{ID: "delivery-1", Status: "assigned", DriverID: "courier-1"}}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/accept", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(stub).Accept)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/accept", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.driverID != "courier-1" || stub.deliveryID != "delivery-1" {
		t.Fatalf("status/driver/delivery = %d/%q/%q body=%s", response.Code, stub.driverID, stub.deliveryID, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"status":"assigned"`) {
		t.Fatalf("body = %s, want the accepted delivery", response.Body.String())
	}
}

func TestDeliveryStateErrorsMapToConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/deliveries/:deliveryID/complete", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(&deliveryLifecycleStub{err: services.ErrDeliveryState}).Complete)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/complete", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", response.Code)
	}
}

func TestVendorNotReadyMapsToConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/deliveries/:deliveryID/pickup", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(&deliveryLifecycleStub{err: services.ErrVendorNotReady}).PickUp)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/pickup", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 for an unready vendor", response.Code)
	}
	if !strings.Contains(response.Body.String(), "ready for pickup") {
		t.Fatalf("body = %s, want the readiness message", response.Body.String())
	}
}

func TestReadyForwardsTheSessionUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{result: services.Delivery{ID: "delivery-1", Status: "assigned"}}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/ready", RequireSession(dispatchTestSecret), NewDeliveriesHandler(stub).Ready)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/ready", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "merchant-owner-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.driverID != "merchant-owner-1" || stub.deliveryID != "delivery-1" {
		t.Fatalf("status/caller/delivery = %d/%q/%q body=%s", response.Code, stub.driverID, stub.deliveryID, response.Body.String())
	}
}

func TestDeclineRecordsTheReasonForTheSessionCourier(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/decline", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(stub).Decline)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/decline",
		strings.NewReader(`{"reason":"too far"}`))
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 body=%s", response.Code, response.Body.String())
	}
	if stub.driverID != "courier-1" || stub.deliveryID != "delivery-1" || stub.reason != "too far" {
		t.Fatalf("decline = %q/%q/%q, want courier-1/delivery-1/too far", stub.driverID, stub.deliveryID, stub.reason)
	}
}

func TestAcceptingAnExpiredRequestMapsToConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/deliveries/:deliveryID/accept", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(&deliveryLifecycleStub{err: services.ErrDeliveryExpired}).Accept)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/accept", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409 for an expired offer", response.Code)
	}
	if !strings.Contains(response.Body.String(), "expired") {
		t.Fatalf("body = %s, want the expiry message", response.Body.String())
	}
}

func TestPickUpForwardsTheRequiredPhoto(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{result: services.Delivery{ID: "delivery-1", Status: "picked_up"}}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/pickup", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(stub).PickUp)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/pickup",
		strings.NewReader(`{"photo_url":"https://cdn.example/pickup.jpg","notes":"two bags"}`))
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if stub.driverID != "courier-1" || stub.deliveryID != "delivery-1" ||
		stub.reason != "https://cdn.example/pickup.jpg|two bags" {
		t.Fatalf("pickup = %q/%q/%q", stub.driverID, stub.deliveryID, stub.reason)
	}
}

func TestCompleteForwardsRecipientIDEvidence(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{result: services.Delivery{ID: "delivery-1", Status: "delivered"}}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/complete", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(stub).Complete)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/complete",
		strings.NewReader(`{"photo_url":"https://cdn.example/dropoff.jpg","notes":"handed over","recipient_id_photo_url":"https://cdn.example/recipient-id.jpg","recipient_name":"Jane A. Doe"}`))
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if stub.driverID != "courier-1" || stub.deliveryID != "delivery-1" ||
		stub.reason != "https://cdn.example/dropoff.jpg|handed over" ||
		stub.recipientIDPhotoURL != "https://cdn.example/recipient-id.jpg" ||
		stub.recipientName != "Jane A. Doe" {
		t.Fatalf("complete = %q/%q/%q/%q/%q", stub.driverID, stub.deliveryID, stub.reason,
			stub.recipientIDPhotoURL, stub.recipientName)
	}
}

func TestMissingPhotoMapsToBadRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/deliveries/:deliveryID/pickup", RequireDriverSession(dispatchTestSecret), NewDeliveriesHandler(&deliveryLifecycleStub{err: services.ErrProofRequired}).PickUp)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/pickup", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "courier-1", []string{"user", "driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "photo") {
		t.Fatalf("body = %s, want the proof-required message", response.Body.String())
	}
}

func TestReleaseForwardsTheCashierSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{result: services.Delivery{ID: "delivery-1", Status: "out_for_delivery"}}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/release", RequireSession(dispatchTestSecret), NewDeliveriesHandler(stub).Release)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/release", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "cashier-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.driverID != "cashier-1" || stub.deliveryID != "delivery-1" {
		t.Fatalf("status/caller/delivery = %d/%q/%q body=%s", response.Code, stub.driverID, stub.deliveryID, response.Body.String())
	}
}

func TestRejectPickupForwardsTheReason(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{result: services.Delivery{ID: "delivery-1", Status: "picked_up"}}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/reject-pickup", RequireSession(dispatchTestSecret), NewDeliveriesHandler(stub).RejectPickup)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/reject-pickup",
		strings.NewReader(`{"reason":"wrong order"}`))
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "cashier-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.driverID != "cashier-1" || stub.reason != "wrong order" {
		t.Fatalf("status/caller/reason = %d/%q/%q body=%s", response.Code, stub.driverID, stub.reason, response.Body.String())
	}
}

func TestConfirmForwardsTheCustomerSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{result: services.Delivery{ID: "delivery-1", Status: "completed"}}
	router := gin.New()
	router.POST("/deliveries/:deliveryID/confirm", RequireSession(dispatchTestSecret), NewDeliveriesHandler(stub).Confirm)
	request := httptest.NewRequest(http.MethodPost, "/deliveries/delivery-1/confirm", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "customer-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.driverID != "customer-1" || stub.deliveryID != "delivery-1" {
		t.Fatalf("status/caller/delivery = %d/%q/%q body=%s", response.Code, stub.driverID, stub.deliveryID, response.Body.String())
	}
}

func TestMerchantDeliveriesParsesTheStatusFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &deliveryLifecycleStub{list: []services.Delivery{{ID: "delivery-1", Status: "picked_up"}}}
	router := gin.New()
	router.GET("/merchant/deliveries", RequireSession(dispatchTestSecret), NewDeliveriesHandler(stub).MerchantDeliveries)
	request := httptest.NewRequest(http.MethodGet, "/merchant/deliveries?statuses=picked_up,out_for_delivery", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "cashier-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || stub.driverID != "cashier-1" {
		t.Fatalf("status/caller = %d/%q body=%s", response.Code, stub.driverID, response.Body.String())
	}
	if len(stub.statuses) != 2 || stub.statuses[0] != "picked_up" || stub.statuses[1] != "out_for_delivery" {
		t.Fatalf("statuses = %v, want the two requested states", stub.statuses)
	}
}
