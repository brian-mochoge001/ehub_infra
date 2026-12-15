package services

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestCalculateFare_StandardEconomy(t *testing.T) {
	req := FareCalculationRequest{
		DistanceKm:      10.0,
		DurationMinutes: 20.0,
		RoadTypes: map[RoadType]float64{
			RoadHighway: 0.5,
			RoadUrban:   0.5,
		},
		Weather:           WeatherClear,
		Traffic:           TrafficFreeFlow,
		CurrentFuelPrice:  180, // KES per litre
		BaselineFuelPrice: 180,
		Vehicle:           DefaultVehicleTiers["ECONOMY"],
		MinFare:           50.0,
	}

	breakdown := CalculateFare(req)

	if breakdown.Currency != "KES" {
		t.Errorf("Expected KES currency, got %s", breakdown.Currency)
	}
	// base 50 + distance (10 km * 24 KES/km * 1.075 road factor = 258) + time (20 min * 5) = 408
	const wantTotal = 408.0
	if math.Abs(breakdown.TotalFare-wantTotal) > 0.01 {
		t.Errorf("Expected fare %.2f, got %.2f", wantTotal, breakdown.TotalFare)
	}
	if breakdown.FuelSurcharge != 0 {
		t.Errorf("Expected no fuel surcharge at the baseline price, got %f", breakdown.FuelSurcharge)
	}
}

func TestCalculateFare_SurgesAndVehicleTiers(t *testing.T) {
	reqStormXL := FareCalculationRequest{
		DistanceKm:      15.0,
		DurationMinutes: 30.0,
		RoadTypes: map[RoadType]float64{
			RoadUnpaved: 1.0,
		},
		Weather:           WeatherStorm,
		Traffic:           TrafficHeavy,
		CurrentFuelPrice:  200,
		BaselineFuelPrice: 150,
		Vehicle:           DefaultVehicleTiers["XL"],
		MinFare:           50.0,
	}

	breakdown := CalculateFare(reqStormXL)

	if breakdown.TotalFare <= 20.0 {
		t.Errorf("Expected high surge fare for storm/heavy traffic/XL, got %f", breakdown.TotalFare)
	}
	if breakdown.WeatherSurcharge <= 0 {
		t.Errorf("Expected positive weather surcharge, got %f", breakdown.WeatherSurcharge)
	}
	if breakdown.FuelSurcharge <= 0 {
		t.Errorf("Expected positive fuel surcharge, got %f", breakdown.FuelSurcharge)
	}
}

func TestCalculateFareAppliesLiveSurge(t *testing.T) {
	breakdown := CalculateFare(FareCalculationRequest{
		DistanceKm:      10,
		DurationMinutes: 20,
		Weather:         WeatherClear,
		Traffic:         TrafficFreeFlow,
		Vehicle:         DefaultVehicleTiers["ECONOMY"],
		MinFare:         50,
		PeakMultiplier:  1.0,
		SurgeMultiplier: 1.5,
	})

	// Base 50 + distance 240 + time 100 = 390; surge 1.5 = 585.
	if breakdown.TotalFare != 585 {
		t.Fatalf("surged fare = %.2f, want 585", breakdown.TotalFare)
	}
	if breakdown.SurgeMultiplier != 1.5 {
		t.Fatalf("surge multiplier = %.2f, want 1.5", breakdown.SurgeMultiplier)
	}
	if breakdown.SurgeSurcharge != 195 {
		t.Fatalf("surge surcharge = %.2f, want 195", breakdown.SurgeSurcharge)
	}
}

func TestCalculateFareTreatsMissingSurgeAsOne(t *testing.T) {
	breakdown := CalculateFare(FareCalculationRequest{
		DistanceKm:      10,
		DurationMinutes: 20,
		Weather:         WeatherClear,
		Traffic:         TrafficFreeFlow,
		Vehicle:         DefaultVehicleTiers["ECONOMY"],
		MinFare:         50,
		PeakMultiplier:  1.0,
	})
	if breakdown.TotalFare != 390 {
		t.Fatalf("fare = %.2f, want 390", breakdown.TotalFare)
	}
	if breakdown.SurgeMultiplier != 1 || breakdown.SurgeSurcharge != 0 {
		t.Fatalf("surge = %+v, want multiplier 1 and no surcharge", breakdown)
	}
}

func TestEstimateRideFarePassesSurge(t *testing.T) {
	_, base, err := EstimateRideFare(RideFareRequest{
		TierKey: "economy", DistanceKm: 10, DurationMinutes: 20, PeakMultiplier: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, surged, err := EstimateRideFare(RideFareRequest{
		TierKey: "economy", DistanceKm: 10, DurationMinutes: 20, PeakMultiplier: 1,
		SurgeMultiplier: 1.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if surged.TotalFare <= base.TotalFare {
		t.Fatalf("surged fare %.2f is not above base %.2f", surged.TotalFare, base.TotalFare)
	}
	if surged.SurgeSurcharge <= 0 {
		t.Fatalf("surge surcharge = %.2f, want positive", surged.SurgeSurcharge)
	}
}

func TestEstimateDeliveryFarePassesSurge(t *testing.T) {
	_, base, err := EstimateDeliveryFare(DeliveryFareRequest{
		TierKey: "motorbike", DistanceKm: 10, DurationMinutes: 20, PeakMultiplier: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, surged, err := EstimateDeliveryFare(DeliveryFareRequest{
		TierKey: "motorbike", DistanceKm: 10, DurationMinutes: 20, PeakMultiplier: 1,
		SurgeMultiplier: 1.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if surged.TotalFare <= base.TotalFare {
		t.Fatalf("surged delivery fare %.2f is not above base %.2f", surged.TotalFare, base.TotalFare)
	}
}

func TestCalculateFare_MinFareGuardrail(t *testing.T) {
	req := FareCalculationRequest{
		DistanceKm:        0.5,
		DurationMinutes:   1.0,
		Weather:           WeatherClear,
		Traffic:           TrafficFreeFlow,
		CurrentFuelPrice:  180,
		BaselineFuelPrice: 180,
		Vehicle:           DefaultVehicleTiers["ECONOMY"],
		MinFare:           100.0, // High minimum fare: the 67 KES trip must be lifted to 100
	}

	breakdown := CalculateFare(req)

	if breakdown.TotalFare != 100.0 {
		t.Errorf("Expected fare to equal min fare 100.0, got %f", breakdown.TotalFare)
	}
}

func TestResolveFuelPrices(t *testing.T) {
	current, baseline := ResolveFuelPrices(180, 0)
	if current != 180 || baseline != 180 {
		t.Errorf("Expected baseline to default to the current price, got current=%v baseline=%v", current, baseline)
	}

	current, baseline = ResolveFuelPrices(0, 150)
	if current != 150 || baseline != 150 {
		t.Errorf("Expected current to fall back to the baseline, got current=%v baseline=%v", current, baseline)
	}

	current, baseline = ResolveFuelPrices(0, 0)
	if current != 0 || baseline != 0 {
		t.Errorf("Expected both prices to stay unset, got current=%v baseline=%v", current, baseline)
	}
}

func TestEstimateDeliveryFareTiersScaleWithVehicle(t *testing.T) {
	// 5 km / 12.5 minutes. Bigger, thirstier vehicles must price above smaller
	// ones: the spread is the whole point of per-tier delivery cards.
	var previous float64
	for i, key := range DeliveryTierOrder {
		tier, breakdown, err := EstimateDeliveryFare(DeliveryFareRequest{
			TierKey:         key,
			DistanceKm:      5,
			DurationMinutes: 12.5,
			PeakMultiplier:  1.0,
		})
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if breakdown.TotalFare < tier.MinFare {
			t.Errorf("%s fare %.2f is below its minimum %.2f", key, breakdown.TotalFare, tier.MinFare)
		}
		if i > 0 && breakdown.TotalFare <= previous {
			t.Errorf("%s fare %.2f is not above the previous tier's %.2f", key, breakdown.TotalFare, previous)
		}
		previous = breakdown.TotalFare
	}
}

func TestEstimateDeliveryFareAppliesTheMinimum(t *testing.T) {
	tier, breakdown, err := EstimateDeliveryFare(DeliveryFareRequest{
		TierKey:         "ev_bike",
		DistanceKm:      0.2,
		DurationMinutes: 0.5,
		PeakMultiplier:  1.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if breakdown.TotalFare != tier.MinFare {
		t.Errorf("fare = %.2f, want the tier minimum %.2f", breakdown.TotalFare, tier.MinFare)
	}
}

func TestEstimateDeliveryFareAppliesPeak(t *testing.T) {
	_, base, err := EstimateDeliveryFare(DeliveryFareRequest{
		TierKey: "motorbike", DistanceKm: 5, DurationMinutes: 12.5, PeakMultiplier: 1.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, breakdown, err := EstimateDeliveryFare(DeliveryFareRequest{
		TierKey: "motorbike", DistanceKm: 5, DurationMinutes: 12.5, PeakMultiplier: 1.25,
	})
	if err != nil {
		t.Fatal(err)
	}
	if breakdown.TotalFare <= base.TotalFare {
		t.Errorf("peak fare %.2f is not above the off-peak %.2f", breakdown.TotalFare, base.TotalFare)
	}
	if breakdown.PeakSurcharge <= 0 {
		t.Errorf("peak surcharge = %.2f, want a positive surcharge", breakdown.PeakSurcharge)
	}
}

func TestPeakMultiplierFor(t *testing.T) {
	cases := []struct {
		hour int
		want float64
	}{
		{8, 1.20},
		{13, 1.0},
		{18, 1.25},
		{23, 1.10},
		{3, 1.10},
	}
	for _, tc := range cases {
		at := time.Date(2026, 10, 19, tc.hour, 0, 0, 0, time.UTC)
		if got := PeakMultiplierFor(at); got != tc.want {
			t.Errorf("PeakMultiplierFor(%02d:00) = %v, want %v", tc.hour, got, tc.want)
		}
	}
}

func TestEstimateDeliveryFareRejectsUnknownTier(t *testing.T) {
	_, _, err := EstimateDeliveryFare(DeliveryFareRequest{TierKey: "submarine", DistanceKm: 1, DurationMinutes: 2})
	if !errors.Is(err, ErrUnknownVehicleType) {
		t.Fatalf("error = %v, want unknown vehicle type", err)
	}
}

func TestRideTierForAcceptsCatalogueAndLegacyKeys(t *testing.T) {
	cases := map[string]string{
		"ev_bike":   "EV Bike",
		"motorbike": "Motorbike",
		"economy":   "Economy",
		"normal":    "Comfort",
		"xl":        "XL",
		"luxury":    "Luxury",
		// The original uppercase names stay bookable for older clients.
		"ECONOMY": "Economy",
		"COMFORT": "Comfort",
		"XL":      "XL",
	}
	for key, want := range cases {
		tier, ok := RideTierFor(key)
		if !ok {
			t.Errorf("RideTierFor(%q) is not bookable", key)
			continue
		}
		if tier.Name != want {
			t.Errorf("RideTierFor(%q).Name = %q, want %q", key, tier.Name, want)
		}
	}
	if _, ok := RideTierFor("submarine"); ok {
		t.Error("RideTierFor accepted an unknown tier")
	}
}

func TestEstimateRideFareTiersScaleWithVehicle(t *testing.T) {
	// 5 km / 10.7 minutes. The catalogue order must stay cheapest-first: a bike
	// priced above an economy car would invert the choice the rider makes.
	var previous float64
	for i, key := range RideTierOrder {
		_, breakdown, err := EstimateRideFare(RideFareRequest{
			TierKey:         key,
			DistanceKm:      5,
			DurationMinutes: 10.7,
			PeakMultiplier:  1.0,
		})
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if i > 0 && breakdown.TotalFare <= previous {
			t.Errorf("%s fare %.2f is not above the previous tier's %.2f", key, breakdown.TotalFare, previous)
		}
		previous = breakdown.TotalFare
	}
}

func TestEstimateRideFareDerivesPeakFromTheClock(t *testing.T) {
	offPeakAt := time.Date(2026, 10, 19, 13, 0, 0, 0, time.UTC)
	peakAt := time.Date(2026, 10, 19, 18, 0, 0, 0, time.UTC)
	_, offPeak, err := EstimateRideFare(RideFareRequest{
		TierKey: "economy", DistanceKm: 5, DurationMinutes: 10.7, At: offPeakAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, peak, err := EstimateRideFare(RideFareRequest{
		TierKey: "economy", DistanceKm: 5, DurationMinutes: 10.7, At: peakAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if peak.TotalFare <= offPeak.TotalFare {
		t.Errorf("peak fare %.2f is not above the off-peak %.2f", peak.TotalFare, offPeak.TotalFare)
	}
}

func TestEstimateRideFareRejectsUnknownTier(t *testing.T) {
	_, _, err := EstimateRideFare(RideFareRequest{TierKey: "submarine", DistanceKm: 1, DurationMinutes: 2})
	if !errors.Is(err, ErrUnknownVehicleType) {
		t.Fatalf("error = %v, want unknown vehicle type", err)
	}
}
