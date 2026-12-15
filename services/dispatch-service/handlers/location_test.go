package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ehub/dispatch/services"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v4"
)

const dispatchTestSecret = "dispatch-test-secret-that-is-long-enough"

type locationUpdaterStub struct {
	userID   string
	location services.Location
	calls    int
}

func (s *locationUpdaterStub) UpdateDriverLocation(_ context.Context, userID string, location services.Location) error {
	s.userID, s.location = userID, location
	s.calls++
	return nil
}

func TestDriverLocationRouteIndexesAuthenticatedDriver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	updater := &locationUpdaterStub{}
	router := gin.New()
	router.PUT("/location", RequireDriverSession(dispatchTestSecret), NewLocationHandler(updater).Update)
	request := httptest.NewRequest(http.MethodPut, "/location", strings.NewReader(`{"lat":0,"lng":0}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "driver-123", []string{"driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if updater.calls != 1 || updater.userID != "driver-123" || updater.location != (services.Location{}) {
		t.Fatalf("updater call = %#v", updater)
	}
}

func TestDriverLocationRouteRejectsMissingCoordinates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	updater := &locationUpdaterStub{}
	router := gin.New()
	router.PUT("/location", RequireDriverSession(dispatchTestSecret), NewLocationHandler(updater).Update)
	request := httptest.NewRequest(http.MethodPut, "/location", strings.NewReader(`{"lat":1}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "driver-123", []string{"driver"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || updater.calls != 0 {
		t.Fatalf("status/calls = %d/%d, want 400/0", response.Code, updater.calls)
	}
}

func TestDriverLocationRouteRejectsNonDriver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	updater := &locationUpdaterStub{}
	router := gin.New()
	router.PUT("/location", RequireDriverSession(dispatchTestSecret), NewLocationHandler(updater).Update)
	request := httptest.NewRequest(http.MethodPut, "/location", strings.NewReader(`{"lat":1,"lng":2}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+signedSession(t, "user-123", []string{"customer"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden || updater.calls != 0 {
		t.Fatalf("status/calls = %d/%d, want 403/0", response.Code, updater.calls)
	}
}

func signedSession(t *testing.T, userID string, roles []string) string {
	t.Helper()
	claims := auth.Claims{UserID: userID, Roles: roles, RegisteredClaims: jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
	}}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	value, err := token.SignedString([]byte(dispatchTestSecret))
	if err != nil {
		t.Fatal(err)
	}
	return value
}
