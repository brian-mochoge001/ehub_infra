package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

type pricingSurgeStub struct {
	multiplier float64
	err        error
}

func (s pricingSurgeStub) Multiplier(context.Context, services.Location) (float64, error) {
	return s.multiplier, s.err
}

func (pricingSurgeStub) RecordDemand(context.Context, string, services.Location) error {
	return nil
}

func (pricingSurgeStub) ReleaseDemand(context.Context, string) error {
	return nil
}

func postDeliveryFare(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/estimate-delivery-fare", NewPricingHandler().EstimateDeliveryFare)
	request := httptest.NewRequest(http.MethodPost, "/estimate-delivery-fare", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestRideFareEstimateIncludesPickupSurge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/estimate-fare", NewPricingHandler(pricingSurgeStub{multiplier: 1.5}).EstimateFare)
	request := httptest.NewRequest(http.MethodPost, "/estimate-fare",
		strings.NewReader(`{"distance_km":10,"duration_minutes":20,"vehicle_tier_key":"economy","pickup_lat":-1.2864,"pickup_lng":36.8172}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}

	var body struct {
		Breakdown struct {
			SurgeMultiplier float64 `json:"surge_multiplier"`
			SurgeSurcharge  float64 `json:"surge_surcharge"`
		} `json:"breakdown"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Breakdown.SurgeMultiplier != 1.5 {
		t.Fatalf("surge multiplier = %v, want 1.5", body.Breakdown.SurgeMultiplier)
	}
	if body.Breakdown.SurgeSurcharge <= 0 {
		t.Fatalf("surge surcharge = %v, want positive", body.Breakdown.SurgeSurcharge)
	}
}

func TestRideFareEstimateRejectsInvalidPickup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/estimate-fare", NewPricingHandler(pricingSurgeStub{multiplier: 1, err: services.ErrInvalidLocation}).EstimateFare)
	request := httptest.NewRequest(http.MethodPost, "/estimate-fare",
		strings.NewReader(`{"distance_km":10,"duration_minutes":20,"pickup_lat":200,"pickup_lng":36.8172}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 body=%s", response.Code, response.Body.String())
	}
}

func TestDeliveryFareEstimatesEveryTierCheapestFirst(t *testing.T) {
	response := postDeliveryFare(t, `{"distance_km":5,"duration_minutes":12.5,"peak_multiplier":1}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}

	var body struct {
		Estimates []struct {
			TierKey   string  `json:"tier_key"`
			TierName  string  `json:"tier_name"`
			MinFare   float64 `json:"min_fare"`
			Breakdown struct {
				TotalFare float64 `json:"total_fare"`
			} `json:"breakdown"`
		} `json:"estimates"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Estimates) != 4 {
		t.Fatalf("estimates = %d, want every delivery tier", len(body.Estimates))
	}

	wantOrder := []string{"ev_bike", "motorbike", "pickup", "lorry"}
	previous := 0.0
	for i, estimate := range body.Estimates {
		if estimate.TierKey != wantOrder[i] {
			t.Fatalf("estimate %d = %q, want %q", i, estimate.TierKey, wantOrder[i])
		}
		if estimate.Breakdown.TotalFare < estimate.MinFare {
			t.Errorf("%s fare %.2f is below its minimum %.2f", estimate.TierKey, estimate.Breakdown.TotalFare, estimate.MinFare)
		}
		if i > 0 && estimate.Breakdown.TotalFare <= previous {
			t.Errorf("%s fare %.2f is not above the smaller tier's %.2f", estimate.TierKey, estimate.Breakdown.TotalFare, previous)
		}
		previous = estimate.Breakdown.TotalFare
	}
}

func TestDeliveryFareEstimatesOneTier(t *testing.T) {
	response := postDeliveryFare(t, `{"distance_km":5,"duration_minutes":12.5,"vehicle_type":"lorry","peak_multiplier":1}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Estimates []struct {
			TierKey string `json:"tier_key"`
		} `json:"estimates"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Estimates) != 1 || body.Estimates[0].TierKey != "lorry" {
		t.Fatalf("estimates = %+v, want only the lorry", body.Estimates)
	}
}

func TestDeliveryFareRejectsARideTier(t *testing.T) {
	response := postDeliveryFare(t, `{"distance_km":5,"duration_minutes":12.5,"vehicle_type":"economy"}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a car tier", response.Code)
	}
}
