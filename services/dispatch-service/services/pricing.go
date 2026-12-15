package services

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type RoadType string

const (
	RoadHighway RoadType = "HIGHWAY"
	RoadUrban   RoadType = "URBAN"
	RoadUnpaved RoadType = "UNPAVED"
)

type WeatherCondition string

const (
	WeatherClear     WeatherCondition = "CLEAR"
	WeatherLightRain WeatherCondition = "LIGHT_RAIN"
	WeatherHeavyRain WeatherCondition = "HEAVY_RAIN"
	WeatherStorm     WeatherCondition = "STORM"
)

type TrafficCondition string

const (
	TrafficFreeFlow TrafficCondition = "FREE_FLOW"
	TrafficModerate TrafficCondition = "MODERATE"
	TrafficHeavy    TrafficCondition = "HEAVY"
	TrafficGridlock TrafficCondition = "GRIDLOCK"
)

type VehicleTier struct {
	Name                 string  // e.g., "Economy", "Comfort", "XL"
	Seats                int     // Number of seats (4, 6, 7)
	BaseFare             float64 // Fixed starting fee
	PerKmRate            float64 // Rate per kilometer
	PerMinuteRate        float64 // Rate per minute
	FuelEfficiencyKmPerL float64 // e.g., 12.0 km/L
	TierMultiplier       float64 // e.g., 1.0, 1.3, 1.6
}

// DefaultVehicleTiers are the tariff for the Kenyan market, in KES. The
// relative structure is unchanged from the original table but the figures were
// converted at 20 KES per unit, which reproduces the monolith's 50 KES base
// fare (see services/eHubGo/handlers/pricing_handler.go: base 50, 20 KES/km,
// currency "Ksh"). Change these in one place to retune pricing.
var DefaultVehicleTiers = map[string]VehicleTier{
	"ECONOMY": {
		Name:                 "Economy",
		Seats:                4,
		BaseFare:             50.00,
		PerKmRate:            24.00,
		PerMinuteRate:        5.00,
		FuelEfficiencyKmPerL: 14.0,
		TierMultiplier:       1.0,
	},
	"COMFORT": {
		Name:                 "Comfort",
		Seats:                4,
		BaseFare:             80.00,
		PerKmRate:            32.00,
		PerMinuteRate:        7.00,
		FuelEfficiencyKmPerL: 10.0,
		TierMultiplier:       1.3,
	},
	"XL": {
		Name:                 "XL",
		Seats:                7,
		BaseFare:             120.00,
		PerKmRate:            44.00,
		PerMinuteRate:        10.00,
		FuelEfficiencyKmPerL: 8.0,
		TierMultiplier:       1.6,
	},
}

// DefaultRideTiers is the ride tariff keyed by the vehicle catalogue's tier
// keys, so the tier a rider books and the rate they are charged use one
// vocabulary. The car tiers keep the original ECONOMY/COMFORT/XL cards; bikes
// and luxury cars get their own cards because pricing them as an economy car
// would either overcharge a bike or undercharge a luxury car.
var DefaultRideTiers = map[string]VehicleTier{
	"ev_bike": {
		Name:                 "EV Bike",
		Seats:                1,
		BaseFare:             35.00,
		PerKmRate:            12.00,
		PerMinuteRate:        2.50,
		FuelEfficiencyKmPerL: 40.0,
		TierMultiplier:       1.0,
	},
	"motorbike": {
		Name:                 "Motorbike",
		Seats:                1,
		BaseFare:             45.00,
		PerKmRate:            16.00,
		PerMinuteRate:        3.00,
		FuelEfficiencyKmPerL: 30.0,
		TierMultiplier:       1.0,
	},
	"economy": DefaultVehicleTiers["ECONOMY"],
	"normal":  DefaultVehicleTiers["COMFORT"],
	"xl":      DefaultVehicleTiers["XL"],
	"luxury": {
		Name:                 "Luxury",
		Seats:                4,
		BaseFare:             150.00,
		PerKmRate:            55.00,
		PerMinuteRate:        12.00,
		FuelEfficiencyKmPerL: 7.0,
		TierMultiplier:       1.8,
	},
}

// RideTierOrder is the ride catalogue cheapest-first, so an estimate is stable
// rather than ordered by a map's iteration.
var RideTierOrder = []string{"ev_bike", "motorbike", "economy", "normal", "xl", "luxury"}

// RideTierFor resolves a ride rate card. It accepts the vehicle catalogue's
// keys (ev_bike, motorbike, economy, normal, xl, luxury) and the original
// uppercase ECONOMY/COMFORT/XL names, so existing callers keep working.
func RideTierFor(key string) (VehicleTier, bool) {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if tier, ok := DefaultRideTiers[normalized]; ok {
		return tier, true
	}
	tier, ok := DefaultVehicleTiers[strings.ToUpper(strings.TrimSpace(key))]
	return tier, ok
}

// RideFareRequest is one ride tier priced for a pickup -> dropoff leg.
type RideFareRequest struct {
	TierKey           string
	DistanceKm        float64
	DurationMinutes   float64
	RoadTypes         map[RoadType]float64
	Weather           WeatherCondition
	Traffic           TrafficCondition
	CurrentFuelPrice  float64
	BaselineFuelPrice float64
	MinFare           float64
	// PeakMultiplier overrides the time-of-day peak; zero derives it from At.
	PeakMultiplier float64
	// SurgeMultiplier is the live H3-zone demand multiplier. Zero means no
	// surge (1.0), so callers that cannot resolve a zone are unaffected.
	SurgeMultiplier float64
	// At is when the ride is priced, for the time-of-day peak. Zero means now.
	At time.Time
}

// EstimateRideFare prices one ride tier. CreateTrip uses it so the rider is
// charged the server's quote, not an amount the client chose. The pre-booking
// estimate endpoint shares it, which keeps quote and charge identical.
func EstimateRideFare(req RideFareRequest) (VehicleTier, FareBreakdown, error) {
	tier, ok := RideTierFor(req.TierKey)
	if !ok {
		return VehicleTier{}, FareBreakdown{}, fmt.Errorf("%w: %s", ErrUnknownVehicleType, req.TierKey)
	}
	currentFuel, baselineFuel := ResolveFuelPrices(req.CurrentFuelPrice, req.BaselineFuelPrice)
	peak := req.PeakMultiplier
	if peak <= 0 {
		at := req.At
		if at.IsZero() {
			at = time.Now()
		}
		peak = PeakMultiplierFor(at)
	}
	breakdown := CalculateFare(FareCalculationRequest{
		DistanceKm:        req.DistanceKm,
		DurationMinutes:   req.DurationMinutes,
		RoadTypes:         req.RoadTypes,
		Weather:           req.Weather,
		Traffic:           req.Traffic,
		CurrentFuelPrice:  currentFuel,
		BaselineFuelPrice: baselineFuel,
		Vehicle:           tier,
		MinFare:           req.MinFare,
		PeakMultiplier:    peak,
		SurgeMultiplier:   req.SurgeMultiplier,
	})
	return tier, breakdown, nil
}

// ResolveFuelPrices fills in missing fuel-price inputs. Both values must be in
// the same currency and unit. When no baseline is supplied the current price is
// used as the baseline, so no surcharge is applied; the previous default of
// 1.50 was a USD/gallon figure and produced absurd surcharges against KES/litre
// pump prices.
func ResolveFuelPrices(current, baseline float64) (float64, float64) {
	if current <= 0 {
		current = baseline
	}
	if baseline <= 0 {
		baseline = current
	}
	return current, baseline
}

type FareCalculationRequest struct {
	DistanceKm        float64
	DurationMinutes   float64
	RoadTypes         map[RoadType]float64 // Proportion of distance per road type (sums to 1.0)
	Weather           WeatherCondition
	Traffic           TrafficCondition
	CurrentFuelPrice  float64 // Current price per liter
	BaselineFuelPrice float64 // Baseline reference fuel price
	Vehicle           VehicleTier
	MinFare           float64
	// PeakMultiplier surcharges the fare at times of peak demand. Zero means no
	// peak (1.0), so existing callers are unaffected.
	PeakMultiplier float64
	// SurgeMultiplier surcharges the fare for live H3-zone demand. Zero means
	// no surge (1.0).
	SurgeMultiplier float64
}

type FareBreakdown struct {
	BaseFare         float64 `json:"base_fare"`
	DistanceCost     float64 `json:"distance_cost"`
	TimeCost         float64 `json:"time_cost"`
	RoadAdjustment   float64 `json:"road_adjustment"`
	TrafficSurcharge float64 `json:"traffic_surcharge"`
	WeatherSurcharge float64 `json:"weather_surcharge"`
	FuelSurcharge    float64 `json:"fuel_surcharge"`
	PeakSurcharge    float64 `json:"peak_surcharge"`
	SurgeMultiplier  float64 `json:"surge_multiplier"`
	SurgeSurcharge   float64 `json:"surge_surcharge"`
	Subtotal         float64 `json:"subtotal"`
	TotalFare        float64 `json:"total_fare"`
	Currency         string  `json:"currency"`
}

func CalculateFare(req FareCalculationRequest) FareBreakdown {
	baseFare := req.Vehicle.BaseFare * req.Vehicle.TierMultiplier

	roadFactor := 1.0
	if len(req.RoadTypes) > 0 {
		weightedSum := 0.0
		for rType, proportion := range req.RoadTypes {
			switch rType {
			case RoadHighway:
				weightedSum += 1.0 * proportion
			case RoadUrban:
				weightedSum += 1.15 * proportion
			case RoadUnpaved:
				weightedSum += 1.40 * proportion
			default:
				weightedSum += 1.0 * proportion
			}
		}
		roadFactor = weightedSum
	}

	distanceCost := req.DistanceKm * req.Vehicle.PerKmRate * roadFactor

	trafficMultiplier := 1.0
	switch req.Traffic {
	case TrafficModerate:
		trafficMultiplier = 1.15
	case TrafficHeavy:
		trafficMultiplier = 1.35
	case TrafficGridlock:
		trafficMultiplier = 1.60
	}

	timeCost := req.DurationMinutes * req.Vehicle.PerMinuteRate * trafficMultiplier

	fuelSurcharge := 0.0
	if req.BaselineFuelPrice > 0 && req.CurrentFuelPrice > req.BaselineFuelPrice && req.Vehicle.FuelEfficiencyKmPerL > 0 {
		priceDiffRatio := (req.CurrentFuelPrice - req.BaselineFuelPrice) / req.BaselineFuelPrice
		litersUsed := req.DistanceKm / req.Vehicle.FuelEfficiencyKmPerL
		fuelSurcharge = litersUsed * req.CurrentFuelPrice * priceDiffRatio * 0.5
	}

	subtotal := baseFare + distanceCost + timeCost + fuelSurcharge

	weatherMultiplier := 1.0
	switch req.Weather {
	case WeatherLightRain:
		weatherMultiplier = 1.15
	case WeatherHeavyRain:
		weatherMultiplier = 1.30
	case WeatherStorm:
		weatherMultiplier = 1.55
	}

	totalFare := subtotal * weatherMultiplier

	// Peak demand surcharges the weather-adjusted subtotal, the same way weather
	// does. Zero means no peak.
	peakMultiplier := req.PeakMultiplier
	if peakMultiplier <= 0 {
		peakMultiplier = 1.0
	}
	prePeakFare := totalFare
	totalFare = prePeakFare * peakMultiplier

	// The live zone surge is applied after the time-of-day peak. It is bounded
	// by the surge index; CalculateFare only guards against a discount or an
	// accidental zero.
	surgeMultiplier := req.SurgeMultiplier
	if surgeMultiplier < 1 {
		surgeMultiplier = 1
	}
	preSurgeFare := totalFare
	totalFare = preSurgeFare * surgeMultiplier

	if req.MinFare > 0 && totalFare < req.MinFare {
		totalFare = req.MinFare
	}

	totalFare = math.Round(totalFare*100) / 100

	return FareBreakdown{
		BaseFare:         math.Round(baseFare*100) / 100,
		DistanceCost:     math.Round(distanceCost*100) / 100,
		TimeCost:         math.Round(timeCost*100) / 100,
		RoadAdjustment:   math.Round((distanceCost*(roadFactor-1))*100) / 100,
		TrafficSurcharge: math.Round((timeCost*(trafficMultiplier-1))*100) / 100,
		WeatherSurcharge: math.Round((subtotal*(weatherMultiplier-1))*100) / 100,
		FuelSurcharge:    math.Round(fuelSurcharge*100) / 100,
		PeakSurcharge:    math.Round((prePeakFare*(peakMultiplier-1))*100) / 100,
		SurgeMultiplier:  math.Round(surgeMultiplier*100) / 100,
		SurgeSurcharge:   math.Round((preSurgeFare*(surgeMultiplier-1))*100) / 100,
		Subtotal:         math.Round(subtotal*100) / 100,
		TotalFare:        totalFare,
		Currency:         "KES",
	}
}

// PeakMultiplierFor returns a demand multiplier for a local time of day. It is a
// deterministic stand-in for a demand provider: commuter peaks and late nights
// cost more, and the values are the retune point once a provider is wired in.
func PeakMultiplierFor(at time.Time) float64 {
	switch hour := at.Hour(); {
	case hour >= 7 && hour < 9:
		return 1.20 // morning commute
	case hour >= 17 && hour < 20:
		return 1.25 // evening commute
	case hour >= 22 || hour < 5:
		return 1.10 // late night
	default:
		return 1.0
	}
}

// DeliveryTier is the tariff for one courier tier. It reuses the ride algorithm
// (base + distance + time + road/traffic/weather/fuel/peak surcharges) but has
// its own rate card per vehicle type: a lorry burns far more fuel per kilometre
// and costs far more to run than a motorbike, so it must not be priced like one.
// The spread between tiers lives in the per-km and per-minute rates rather than
// in TierMultiplier, which stays 1.0.
type DeliveryTier struct {
	Name                 string  // e.g., "Motorbike", "Lorry"
	BaseFare             float64 // Fixed starting fee
	PerKmRate            float64 // Rate per kilometer
	PerMinuteRate        float64 // Rate per minute
	FuelEfficiencyKmPerL float64 // e.g., 30.0 km/L
	MinFare              float64 // Floor for this tier, below which a job is not worth running
}

// Vehicle renders the delivery card as the ride algorithm's VehicleTier so both
// share one fare calculation.
func (d DeliveryTier) Vehicle() VehicleTier {
	return VehicleTier{
		Name:                 d.Name,
		BaseFare:             d.BaseFare,
		PerKmRate:            d.PerKmRate,
		PerMinuteRate:        d.PerMinuteRate,
		FuelEfficiencyKmPerL: d.FuelEfficiencyKmPerL,
		TierMultiplier:       1.0,
	}
}

// DefaultDeliveryTiers are the courier tariff for the Kenyan market, in KES,
// keyed by the same tier keys the vehicle catalogue uses (see
// migrations/003_vehicle_tiers.sql). Cheapest first, which is also the order
// CheapestForCargo picks in. Change these in one place to retune pricing.
var DefaultDeliveryTiers = map[string]DeliveryTier{
	"ev_bike": {
		Name:                 "EV Bike",
		BaseFare:             45.00,
		PerKmRate:            15.00,
		PerMinuteRate:        2.00,
		FuelEfficiencyKmPerL: 40.0,
		MinFare:              70.00,
	},
	"motorbike": {
		Name:                 "Motorbike",
		BaseFare:             55.00,
		PerKmRate:            18.00,
		PerMinuteRate:        2.50,
		FuelEfficiencyKmPerL: 30.0,
		MinFare:              85.00,
	},
	"pickup": {
		Name:                 "Pickup",
		BaseFare:             160.00,
		PerKmRate:            40.00,
		PerMinuteRate:        7.00,
		FuelEfficiencyKmPerL: 9.0,
		MinFare:              300.00,
	},
	"lorry": {
		Name:                 "Lorry",
		BaseFare:             320.00,
		PerKmRate:            65.00,
		PerMinuteRate:        11.00,
		FuelEfficiencyKmPerL: 5.0,
		MinFare:              600.00,
	},
}

// DeliveryTierFor resolves a delivery rate card from a tier key. Unknown keys
// are reported so a booking never silently falls back to "price anything".
func DeliveryTierFor(key string) (DeliveryTier, bool) {
	tier, ok := DefaultDeliveryTiers[strings.ToLower(strings.TrimSpace(key))]
	return tier, ok
}

// DeliveryTierOrder is the delivery catalogue cheapest-first, so an estimate
// returns tiers in a stable order rather than a map's.
var DeliveryTierOrder = []string{"ev_bike", "motorbike", "pickup", "lorry"}

// EstimateDeliveryFare prices one courier tier for a delivery leg. It is the
// single implementation behind both the pre-checkout estimate endpoint and the
// fare stored on a published delivery, so the quote and the charge cannot drift.
func EstimateDeliveryFare(req DeliveryFareRequest) (DeliveryTier, FareBreakdown, error) {
	tier, ok := DeliveryTierFor(req.TierKey)
	if !ok {
		return DeliveryTier{}, FareBreakdown{}, fmt.Errorf("%w: %s", ErrUnknownVehicleType, req.TierKey)
	}
	currentFuel, baselineFuel := ResolveFuelPrices(req.CurrentFuelPrice, req.BaselineFuelPrice)
	peak := req.PeakMultiplier
	if peak <= 0 {
		at := req.At
		if at.IsZero() {
			at = time.Now()
		}
		peak = PeakMultiplierFor(at)
	}
	breakdown := CalculateFare(FareCalculationRequest{
		DistanceKm:        req.DistanceKm,
		DurationMinutes:   req.DurationMinutes,
		RoadTypes:         req.RoadTypes,
		Weather:           req.Weather,
		Traffic:           req.Traffic,
		CurrentFuelPrice:  currentFuel,
		BaselineFuelPrice: baselineFuel,
		Vehicle:           tier.Vehicle(),
		MinFare:           tier.MinFare,
		PeakMultiplier:    peak,
		SurgeMultiplier:   req.SurgeMultiplier,
	})
	return tier, breakdown, nil
}

// DeliveryFareRequest is one courier tier priced for a delivery leg.
type DeliveryFareRequest struct {
	TierKey           string
	DistanceKm        float64
	DurationMinutes   float64
	RoadTypes         map[RoadType]float64
	Weather           WeatherCondition
	Traffic           TrafficCondition
	CurrentFuelPrice  float64
	BaselineFuelPrice float64
	// PeakMultiplier overrides the time-of-day peak; zero derives it from At.
	PeakMultiplier float64
	// SurgeMultiplier is the live H3-zone demand multiplier. Zero means no
	// surge (1.0); deliveries do not currently set it.
	SurgeMultiplier float64
	// At is when the delivery is priced, for the time-of-day peak. Zero means now.
	At time.Time
}
