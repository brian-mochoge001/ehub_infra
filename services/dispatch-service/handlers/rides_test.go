package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

// rideStub records what the HTTP layer passes through and returns canned
// results, so the handlers can be tested without a database.
type rideStub struct {
	caller   string
	created  services.NewRide
	tripID   string
	reason   string
	limit    int
	trip     services.Trip
	trips    []services.Trip
	err      error
	createIn int
}

func (s *rideStub) CreateTrip(_ context.Context, userID string, ride services.NewRide) (services.Trip, error) {
	s.createIn++
	s.caller, s.created = userID, ride
	return s.trip, s.err
}

func (s *rideStub) ListRideRequests(_ context.Context, driverUserID string, limit int) ([]services.Trip, error) {
	s.caller, s.limit = driverUserID, limit
	return s.trips, s.err
}

func (s *rideStub) AcceptTrip(_ context.Context, driverUserID, tripID string) (services.Trip, error) {
	s.caller, s.tripID = driverUserID, tripID
	return s.trip, s.err
}

func (s *rideStub) DeclineTrip(_ context.Context, driverUserID, tripID, reason string) error {
	s.caller, s.tripID, s.reason = driverUserID, tripID, reason
	return s.err
}

func (s *rideStub) StartTrip(_ context.Context, driverUserID, tripID string) (services.Trip, error) {
	s.caller, s.tripID = driverUserID, tripID
	return s.trip, s.err
}

func (s *rideStub) CompleteTrip(_ context.Context, driverUserID, tripID string) (services.Trip, error) {
	s.caller, s.tripID = driverUserID, tripID
	return s.trip, s.err
}

func (s *rideStub) CancelTrip(_ context.Context, callerID, tripID, reason string) (services.Trip, error) {
	s.caller, s.tripID, s.reason = callerID, tripID, reason
	return s.trip, s.err
}

func (s *rideStub) GetTrip(_ context.Context, callerID, tripID string) (services.Trip, error) {
	s.caller, s.tripID = callerID, tripID
	return s.trip, s.err
}

func (s *rideStub) ListRideHistory(_ context.Context, userID string, limit int) ([]services.Trip, error) {
	s.caller, s.limit = userID, limit
	return s.trips, s.err
}

func rideRouter(stub RideLifecycle) *gin.Engine {
	rides := NewRidesHandler(stub)
	router := gin.New()
	router.POST("/trips", RequireSession(dispatchTestSecret), rides.Create)
	router.GET("/trips/:tripID", RequireSession(dispatchTestSecret), rides.Get)
	router.POST("/trips/:tripID/cancel", RequireSession(dispatchTestSecret), rides.Cancel)
	router.GET("/ride-history", RequireSession(dispatchTestSecret), rides.History)
	driver := router.Group("", RequireDriverSession(dispatchTestSecret))
	driver.GET("/ride-requests", rides.Requests)
	driver.POST("/trips/:tripID/accept", rides.Accept)
	driver.POST("/trips/:tripID/decline", rides.Decline)
	driver.POST("/trips/:tripID/start", rides.Start)
	driver.POST("/trips/:tripID/complete", rides.Complete)
	return router
}

func TestCreateRidePassesCallerAndCoordinates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &rideStub{trip: services.Trip{ID: "trip-1", Status: services.RideStatusRequested, TotalAmount: "450.00", Currency: "KES", CreatedAt: time.Now(), ExpiresAt: time.Now().Add(15 * time.Minute)}}
	router := rideRouter(stub)
	// No amount/currency: dispatch prices the leg server-side.
	request := httptest.NewRequest(http.MethodPost, "/trips",
		strings.NewReader(`{"pickup_lat":-1.29,"pickup_lng":36.82,"dropoff_lat":-1.31,"dropoff_lng":36.83,"vehicle_type":"xl"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "rider-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if stub.caller != "rider-1" {
		t.Fatalf("caller = %q, want rider-1", stub.caller)
	}
	if stub.created != (services.NewRide{
		Pickup:      services.Location{Latitude: -1.29, Longitude: 36.82},
		Dropoff:     services.Location{Latitude: -1.31, Longitude: 36.83},
		VehicleType: "xl",
	}) {
		t.Fatalf("ride = %#v", stub.created)
	}
	if !strings.Contains(response.Body.String(), `"trip-1"`) {
		t.Fatalf("body = %s", response.Body.String())
	}
}

func TestCreateRideRequiresSessionAndCoordinates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &rideStub{}
	router := rideRouter(stub)
	body := `{"pickup_lat":-1.29,"pickup_lng":36.82,"dropoff_lat":-1.31,"dropoff_lng":36.83,"amount":450}`

	anonymous := httptest.NewRequest(http.MethodPost, "/trips", strings.NewReader(body))
	anonymous.Header.Set("Content-Type", "application/json")
	anonymousResponse := httptest.NewRecorder()
	router.ServeHTTP(anonymousResponse, anonymous)
	if anonymousResponse.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d", anonymousResponse.Code)
	}

	incomplete := httptest.NewRequest(http.MethodPost, "/trips", strings.NewReader(`{"pickup_lat":-1.29,"amount":450}`))
	incomplete.Header.Set("Content-Type", "application/json")
	incomplete.Header.Set("Authorization", "Bearer "+signedSession(t, "rider-1", []string{"user"}))
	incompleteResponse := httptest.NewRecorder()
	router.ServeHTTP(incompleteResponse, incomplete)
	if incompleteResponse.Code != http.StatusBadRequest {
		t.Fatalf("incomplete status = %d", incompleteResponse.Code)
	}
	if stub.createIn != 0 {
		t.Fatalf("service called %d times, want 0", stub.createIn)
	}
}

func TestDeclineRidePassesTheReason(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &rideStub{}
	router := rideRouter(stub)
	request := httptest.NewRequest(http.MethodPost, "/trips/trip-1/decline",
		strings.NewReader(`{"reason":"too far"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "driver-1", []string{"driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if stub.caller != "driver-1" || stub.tripID != "trip-1" || stub.reason != "too far" {
		t.Fatalf("decline = caller=%q trip=%q reason=%q", stub.caller, stub.tripID, stub.reason)
	}
}

func TestRideErrorsMapToStatuses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"invalid", services.ErrInvalidRide, http.StatusBadRequest},
		{"gone", services.ErrRideNotFound, http.StatusNotFound},
		{"lost race", services.ErrRideState, http.StatusConflict},
		{"expired", services.ErrRideExpired, http.StatusConflict},
		{"driver busy", services.ErrDriverBusy, http.StatusConflict},
		{"rider busy", services.ErrRiderBusy, http.StatusConflict},
		{"no driver row", services.ErrDriverProfile, http.StatusPreconditionFailed},
		{"offline", services.ErrDriverOffline, http.StatusPreconditionFailed},
		{"unknown tier", services.ErrUnknownVehicleType, http.StatusBadRequest},
		{"delivery-only tier", services.ErrVehicleNotForRide, http.StatusBadRequest},
		{"vehicle cannot serve", services.ErrVehicleCannotServe, http.StatusPreconditionFailed},
		{"unknown", context.DeadlineExceeded, http.StatusServiceUnavailable},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			stub := &rideStub{err: test.err}
			router := rideRouter(stub)
			request := httptest.NewRequest(http.MethodPost, "/trips/trip-1/accept", nil)
			request.Header.Set("Authorization", "Bearer "+signedSession(t, "driver-1", []string{"driver"}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("status = %d, want %d (body=%s)", response.Code, test.want, response.Body.String())
			}
		})
	}
}

func TestDriverRideRoutesRequireDriverRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &rideStub{}
	router := rideRouter(stub)
	for _, path := range []string{"/ride-requests", "/trips/trip-1/accept", "/trips/trip-1/decline", "/trips/trip-1/start", "/trips/trip-1/complete"} {
		method := http.MethodPost
		if path == "/ride-requests" {
			method = http.MethodGet
		}
		request := httptest.NewRequest(method, path, nil)
		request.Header.Set("Authorization", "Bearer "+signedSession(t, "rider-1", []string{"user"}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("%s %s status = %d, want 403", method, path, response.Code)
		}
	}
	if stub.tripID != "" {
		t.Fatalf("service was called for a non-driver: %q", stub.tripID)
	}
}

func TestRideHistoryReturnsCompletedTrips(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &rideStub{trips: []services.Trip{{ID: "trip-9", Status: services.RideStatusCompleted, TotalAmount: "450.00", Currency: "Ksh", CreatedAt: time.Now()}}}
	router := rideRouter(stub)
	request := httptest.NewRequest(http.MethodGet, "/ride-history?limit=5", nil)
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "rider-1", []string{"user"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK || stub.caller != "rider-1" || stub.limit != 5 {
		t.Fatalf("status/caller/limit = %d/%q/%d body=%s", response.Code, stub.caller, stub.limit, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "trip-9") {
		t.Fatalf("body = %s", response.Body.String())
	}
}
