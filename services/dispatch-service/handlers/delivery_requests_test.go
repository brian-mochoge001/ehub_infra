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

type deliveryPublisherStub struct {
	userID  string
	request services.PublishRequest
	result  services.PublishResult
	err     error
}

func (s *deliveryPublisherStub) Publish(_ context.Context, customerID string, request services.PublishRequest) (services.PublishResult, error) {
	s.userID, s.request = customerID, request
	return s.result, s.err
}

func TestDeliveryRequestRequiresAnyAuthenticatedUserAndForwardsOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	publisher := &deliveryPublisherStub{result: services.PublishResult{
		ParentOrderID:  "parent-1",
		Status:         "requested",
		NearbyCouriers: 2,
		VehicleType:    "pickup",
		VehicleClass:   "PICKUP",
		Deliveries:     []services.Delivery{{ID: "delivery-1", Status: "requested", MerchantName: "Mama's Kitchen"}},
	}}
	router := gin.New()
	router.POST("/delivery-requests", RequireSession(dispatchTestSecret), NewDeliveryRequestsHandler(publisher).Request)
	request := httptest.NewRequest(http.MethodPost, "/delivery-requests", strings.NewReader(`{"parent_order_id":"parent-1","cargo_weight_kg":500,"vehicle_type":"pickup"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "customer-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || publisher.userID != "customer-1" || publisher.request.ParentOrderID != "parent-1" {
		t.Fatalf("status/user/order = %d/%q/%q body=%s", response.Code, publisher.userID, publisher.request.ParentOrderID, response.Body.String())
	}
	if publisher.request.WeightKg != 500 || publisher.request.VehicleTypeKey != "pickup" {
		t.Fatalf("forwarded request = %#v, want the rider's load and tier", publisher.request)
	}
	body := response.Body.String()
	if !strings.Contains(body, `"vehicle_type":"pickup"`) {
		t.Fatalf("body = %s, want the chosen tier echoed back", body)
	}
	if !strings.Contains(body, `"id":"delivery-1"`) {
		t.Fatalf("body = %s, want the created delivery listed", body)
	}
}

func TestDeliveryRequestRejectsMissingOrderID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/delivery-requests", RequireSession(dispatchTestSecret), NewDeliveryRequestsHandler(&deliveryPublisherStub{}).Request)
	request := httptest.NewRequest(http.MethodPost, "/delivery-requests", strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "customer-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestDeliveryRequestMapsCourierErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"a load no vehicle can carry", services.ErrNoVehicleForCargo, http.StatusBadRequest},
		{"a tier that does not take deliveries", services.ErrVehicleNotForDelivery, http.StatusBadRequest},
		{"an unknown tier", services.ErrUnknownVehicleType, http.StatusBadRequest},
		{"no couriers of that class", services.ErrNoEligibleCouriers, http.StatusConflict},
		{"an order that is not dispatchable", services.ErrOrderNotDispatchable, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.POST("/delivery-requests", RequireSession(dispatchTestSecret), NewDeliveryRequestsHandler(&deliveryPublisherStub{err: tc.err}).Request)
			request := httptest.NewRequest(http.MethodPost, "/delivery-requests", strings.NewReader(`{"parent_order_id":"parent-1"}`))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Authorization", "Bearer "+signedSession(t, "customer-1", []string{"user"}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", response.Code, tc.want, response.Body.String())
			}
		})
	}
}
