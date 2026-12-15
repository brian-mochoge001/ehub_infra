package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"ehub/dispatch/services"

	"github.com/gin-gonic/gin"
)

type EstimateFareRequest struct {
	DistanceKm        float64                       `json:"distance_km" binding:"required"`
	DurationMinutes   float64                       `json:"duration_minutes" binding:"required"`
	RoadTypes         map[services.RoadType]float64 `json:"road_types"`
	Weather           services.WeatherCondition     `json:"weather"`
	Traffic           services.TrafficCondition     `json:"traffic"`
	CurrentFuelPrice  float64                       `json:"current_fuel_price"`
	BaselineFuelPrice float64                       `json:"baseline_fuel_price"`
	MinFare           float64                       `json:"min_fare"`
	VehicleTierKey    string                        `json:"vehicle_tier_key"` // Optional: specific tier, or empty for all
	// Optional pickup coordinates. When both are set, the live H3-zone surge
	// is included so an HTTP quote matches CreateTrip.
	PickupLat *float64 `json:"pickup_lat"`
	PickupLng *float64 `json:"pickup_lng"`
}

type PricingHandler struct {
	surge services.SurgeIndex
}

func NewPricingHandler(surge ...services.SurgeIndex) *PricingHandler {
	handler := &PricingHandler{}
	if len(surge) > 0 {
		handler.surge = surge[0]
	}
	return handler
}

// surgeMultiplier resolves the optional pickup's live zone multiplier. A
// malformed pickup is a bad request; a Redis outage fails open to 1.0.
func (h *PricingHandler) surgeMultiplier(c *gin.Context, request EstimateFareRequest) (float64, error) {
	if h.surge == nil || request.PickupLat == nil || request.PickupLng == nil {
		return 1, nil
	}
	lookupCtx, cancel := context.WithTimeout(c.Request.Context(), 250*time.Millisecond)
	defer cancel()
	multiplier, err := h.surge.Multiplier(lookupCtx, services.Location{
		Latitude: *request.PickupLat, Longitude: *request.PickupLng,
	})
	if err != nil {
		if errors.Is(err, services.ErrInvalidLocation) {
			return 1, err
		}
		return 1, nil
	}
	if multiplier < 1 {
		return 1, nil
	}
	if multiplier > services.MaxSurgeMultiplier {
		return services.MaxSurgeMultiplier, nil
	}
	return multiplier, nil
}

func (h *PricingHandler) EstimateFare(c *gin.Context) {
	var req EstimateFareRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid fare estimation request: " + err.Error()})
		return
	}

	if req.DistanceKm <= 0 || req.DurationMinutes <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "distance_km and duration_minutes must be greater than zero"})
		return
	}

	weather := req.Weather
	if weather == "" {
		weather = services.WeatherClear
	}
	traffic := req.Traffic
	if traffic == "" {
		traffic = services.TrafficFreeFlow
	}
	currentFuel, baselineFuel := services.ResolveFuelPrices(req.CurrentFuelPrice, req.BaselineFuelPrice)
	minFare := req.MinFare
	if minFare <= 0 {
		minFare = 50.0 // the Economy base fare, in KES
	}
	surge, err := h.surgeMultiplier(c, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// If specific tier requested
	if key := strings.TrimSpace(req.VehicleTierKey); key != "" {
		tier, breakdown, err := services.EstimateRideFare(services.RideFareRequest{
			TierKey:           key,
			DistanceKm:        req.DistanceKm,
			DurationMinutes:   req.DurationMinutes,
			RoadTypes:         req.RoadTypes,
			Weather:           weather,
			Traffic:           traffic,
			CurrentFuelPrice:  currentFuel,
			BaselineFuelPrice: baselineFuel,
			MinFare:           minFare,
			SurgeMultiplier:   surge,
		})
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid vehicle tier key"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"tier": tier.Name, "seats": tier.Seats, "breakdown": breakdown})
		return
	}

	// Otherwise, return every ride tier in catalogue order.
	results := make(map[string]interface{}, len(services.RideTierOrder))
	for _, key := range services.RideTierOrder {
		tier, breakdown, err := services.EstimateRideFare(services.RideFareRequest{
			TierKey:           key,
			DistanceKm:        req.DistanceKm,
			DurationMinutes:   req.DurationMinutes,
			RoadTypes:         req.RoadTypes,
			Weather:           weather,
			Traffic:           traffic,
			CurrentFuelPrice:  currentFuel,
			BaselineFuelPrice: baselineFuel,
			MinFare:           minFare,
			SurgeMultiplier:   surge,
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "fare estimate failed"})
			return
		}
		results[key] = gin.H{
			"tier":      tier.Name,
			"seats":     tier.Seats,
			"breakdown": breakdown,
		}
	}

	c.JSON(http.StatusOK, gin.H{"estimates": results})
}

// DeliveryFareEstimateRequest is a checkout's request for courier fees.
type DeliveryFareEstimateRequest struct {
	DistanceKm        float64                   `json:"distance_km" binding:"required"`
	DurationMinutes   float64                   `json:"duration_minutes" binding:"required"`
	VehicleType       string                    `json:"vehicle_type"`
	Weather           services.WeatherCondition `json:"weather"`
	Traffic           services.TrafficCondition `json:"traffic"`
	CurrentFuelPrice  float64                   `json:"current_fuel_price"`
	BaselineFuelPrice float64                   `json:"baseline_fuel_price"`
	PeakMultiplier    float64                   `json:"peak_multiplier"`
}

// EstimateDeliveryFare prices the courier tiers for a delivery leg. It shares
// services.EstimateDeliveryFare with the fare stored when a delivery is
// published, so the quote and the charge cannot drift.
func (h *PricingHandler) EstimateDeliveryFare(c *gin.Context) {
	var req DeliveryFareEstimateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid delivery fare request: " + err.Error()})
		return
	}
	if req.DistanceKm <= 0 || req.DurationMinutes <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "distance_km and duration_minutes must be greater than zero"})
		return
	}

	tierKeys := services.DeliveryTierOrder
	if key := strings.TrimSpace(req.VehicleType); key != "" {
		if _, ok := services.DeliveryTierFor(key); !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown delivery vehicle type"})
			return
		}
		tierKeys = []string{key}
	}

	estimates := make([]gin.H, 0, len(tierKeys))
	for _, key := range tierKeys {
		tier, breakdown, err := services.EstimateDeliveryFare(services.DeliveryFareRequest{
			TierKey:           key,
			DistanceKm:        req.DistanceKm,
			DurationMinutes:   req.DurationMinutes,
			Weather:           req.Weather,
			Traffic:           req.Traffic,
			CurrentFuelPrice:  req.CurrentFuelPrice,
			BaselineFuelPrice: req.BaselineFuelPrice,
			PeakMultiplier:    req.PeakMultiplier,
		})
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		estimates = append(estimates, gin.H{
			"tier_key":  key,
			"tier_name": tier.Name,
			"min_fare":  tier.MinFare,
			"breakdown": breakdown,
		})
	}

	c.JSON(http.StatusOK, gin.H{"currency": "KES", "estimates": estimates})
}
