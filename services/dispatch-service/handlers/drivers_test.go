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

type nearbyFinderStub struct {
	limit       int
	service     string
	vehicleType string
}

func (s *nearbyFinderStub) NearbyDrivers(_ context.Context, _ services.Location, service, vehicleType string, limit int) ([]services.DriverMatch, error) {
	s.limit, s.service, s.vehicleType = limit, service, vehicleType
	return []services.DriverMatch{{DriverID: "driver-1", ETAMinutes: 2, DistanceMeters: 800}}, nil
}

type driverStatusStub struct{ userID, status string }

func (s *driverStatusStub) SetDriverStatus(_ context.Context, userID, status string) error {
	s.userID, s.status = userID, status
	return nil
}

func TestNearbyDriversBoundsLimitAndReturnsDispatchMatches(t *testing.T) {
	gin.SetMode(gin.TestMode)
	finder := &nearbyFinderStub{}
	router := gin.New()
	router.GET("/nearby", NewDriversHandler(finder, &driverStatusStub{}).Nearby)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/nearby?lat=-1.2&lng=36.8&limit=500&service_type=ride&vehicle_type=economy", nil))
	if response.Code != http.StatusOK || finder.limit != 50 || !strings.Contains(response.Body.String(), "driver-1") {
		t.Fatalf("status/limit/body = %d/%d/%s", response.Code, finder.limit, response.Body.String())
	}
	if finder.service != "ride" || finder.vehicleType != "economy" {
		t.Fatalf("service/tier = %q/%q, want the query to reach the finder", finder.service, finder.vehicleType)
	}
}

func TestDriverAvailabilityRequiresDriverSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	status := &driverStatusStub{}
	router := gin.New()
	router.PUT("/status", RequireDriverSession(dispatchTestSecret), NewDriversHandler(&nearbyFinderStub{}, status).SetAvailability)
	request := httptest.NewRequest(http.MethodPut, "/status", strings.NewReader(`{"status":"online"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "driver-9", []string{"driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || status.userID != "driver-9" || status.status != "online" {
		t.Fatalf("status/user/value = %d/%q/%q body=%s", response.Code, status.userID, status.status, response.Body.String())
	}
}

func TestDriverAvailabilityRejectsOtherRolesAndInvalidStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	status := &driverStatusStub{}
	router := gin.New()
	router.PUT("/status", RequireDriverSession(dispatchTestSecret), NewDriversHandler(&nearbyFinderStub{}, status).SetAvailability)
	for _, test := range []struct {
		token, payload string
		want           int
	}{
		{signedSession(t, "user-1", []string{"user"}), `{"status":"online"}`, http.StatusForbidden},
		{signedSession(t, "driver-1", []string{"driver"}), `{"status":"busy"}`, http.StatusBadRequest},
	} {
		request := httptest.NewRequest(http.MethodPut, "/status", strings.NewReader(test.payload))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Authorization", "Bearer "+test.token)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.want {
			t.Errorf("status = %d, want %d", response.Code, test.want)
		}
	}
}
