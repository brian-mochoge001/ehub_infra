package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"ehub/dispatch/db"
	"github.com/gin-gonic/gin"
)

type nearbyBusinessStub struct {
	lat, lng, radius float64
	serviceType      string
	limit            int
}

func (s *nearbyBusinessStub) NearbyBusinesses(_ context.Context, lat, lng, radius float64, serviceType string, limit int) ([]db.NearbyBusiness, error) {
	s.lat, s.lng, s.radius, s.serviceType, s.limit = lat, lng, radius, serviceType, limit
	return []db.NearbyBusiness{}, nil
}

func TestNearbyBusinessesBoundsSearchAndForwardsCoordinates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	searcher := &nearbyBusinessStub{}
	router := gin.New()
	router.GET("/nearby", NewBusinessesHandler(searcher).Nearby)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/nearby?lat=-1.2&lng=36.8&service_type=GROCERY&radius_meters=90000&limit=500", nil))
	if response.Code != http.StatusOK || searcher.lat != -1.2 || searcher.lng != 36.8 || searcher.radius != 50000 || searcher.limit != 100 || searcher.serviceType != "grocery" {
		t.Fatalf("response/search = %d/%#v", response.Code, searcher)
	}
}

func TestNearbyBusinessesRejectsUnsupportedService(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/nearby", NewBusinessesHandler(&nearbyBusinessStub{}).Nearby)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/nearby?lat=-1.2&lng=36.8&service_type=restaurant", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", response.Code)
	}
}
