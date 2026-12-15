package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// fakeCourierVehicles stands in for the catalogue so the load-to-vehicle rule
// can be tested without a database. cargo is ordered cheapest-first, the same
// order CheapestForCargo relies on in SQL.
type fakeCourierVehicles struct {
	byKey    map[string]VehicleType
	cargo    []VehicleType
	askedFor []float64
}

func (f *fakeCourierVehicles) ByKey(_ context.Context, key string) (VehicleType, error) {
	if vehicle, ok := f.byKey[key]; ok {
		return vehicle, nil
	}
	return VehicleType{}, fmt.Errorf("%w: %s", ErrUnknownVehicleType, key)
}

func (f *fakeCourierVehicles) CheapestForCargo(_ context.Context, service string, cargoKg float64) (VehicleType, error) {
	f.askedFor = append(f.askedFor, cargoKg)
	for _, vehicle := range f.cargo {
		if vehicle.Serves(service) && vehicle.CargoCapacityKg >= cargoKg {
			return vehicle, nil
		}
	}
	return VehicleType{}, fmt.Errorf("%w: %v kg", ErrNoVehicleForCargo, cargoKg)
}

func newTestCatalogue() *fakeCourierVehicles {
	bike := VehicleType{ID: "vt-motorbike", Key: "motorbike", Name: "Motorbike", Class: VehicleClassBike, CargoCapacityKg: 20, Services: []string{ServiceRide, ServiceDelivery}}
	pickup := VehicleType{ID: "vt-pickup", Key: "pickup", Name: "Pickup", Class: VehicleClassPickup, CargoCapacityKg: 1000, Services: []string{ServiceDelivery}}
	lorry := VehicleType{ID: "vt-lorry", Key: "lorry", Name: "Lorry", Class: VehicleClassLorry, CargoCapacityKg: 5000, Services: []string{ServiceDelivery}}
	car := VehicleType{ID: "vt-economy", Key: "economy", Name: "Economy", Class: VehicleClassCar, CargoCapacityKg: 0, Services: []string{ServiceRide}}
	return &fakeCourierVehicles{
		byKey: map[string]VehicleType{"motorbike": bike, "pickup": pickup, "lorry": lorry, "economy": car},
		cargo: []VehicleType{bike, pickup, lorry},
	}
}

func TestResolveCourierPicksByLoad(t *testing.T) {
	cases := []struct {
		name   string
		weight float64
		want   string
	}{
		{"a light parcel goes on a bike", 5, "motorbike"},
		{"the bike limit is inclusive", 20, "motorbike"},
		{"over the bike limit steps up to a pickup", 21, "pickup"},
		{"a pallet goes on a pickup", 800, "pickup"},
		{"beyond a pickup steps up to a lorry", 1200, "lorry"},
		{"no weight means the cheapest tier", 0, "motorbike"},
		{"a negative weight is treated as no weight", -4, "motorbike"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vehicles := newTestCatalogue()
			vehicle, err := resolveCourier(context.Background(), vehicles, PublishRequest{WeightKg: tc.weight})
			if err != nil {
				t.Fatal(err)
			}
			if vehicle.Key != tc.want {
				t.Fatalf("vehicle = %q, want %q", vehicle.Key, tc.want)
			}
		})
	}
}

func TestResolveCourierRejectsLoadNoVehicleCanCarry(t *testing.T) {
	vehicles := newTestCatalogue()
	_, err := resolveCourier(context.Background(), vehicles, PublishRequest{WeightKg: 6000})
	if !errors.Is(err, ErrNoVehicleForCargo) {
		t.Fatalf("error = %v, want no vehicle for cargo", err)
	}
}

func TestResolveCourierHonoursAnExplicitTier(t *testing.T) {
	vehicles := newTestCatalogue()
	vehicle, err := resolveCourier(context.Background(), vehicles, PublishRequest{VehicleTypeKey: "lorry", WeightKg: 5})
	if err != nil {
		t.Fatal(err)
	}
	if vehicle.Key != "lorry" {
		t.Fatalf("vehicle = %q, want the named tier to win over the weight", vehicle.Key)
	}
	if len(vehicles.askedFor) != 0 {
		t.Fatalf("an explicit tier should not consult the load, asked for %v", vehicles.askedFor)
	}
}

func TestResolveCourierRejectsATierThatDoesNotTakeDeliveries(t *testing.T) {
	vehicles := newTestCatalogue()
	_, err := resolveCourier(context.Background(), vehicles, PublishRequest{VehicleTypeKey: "economy"})
	if !errors.Is(err, ErrVehicleNotForDelivery) {
		t.Fatalf("error = %v, want a car to be refused for deliveries", err)
	}
}

func TestResolveCourierRejectsAnUnknownTier(t *testing.T) {
	vehicles := newTestCatalogue()
	_, err := resolveCourier(context.Background(), vehicles, PublishRequest{VehicleTypeKey: "submarine", WeightKg: 6000})
	if !errors.Is(err, ErrUnknownVehicleType) {
		t.Fatalf("error = %v, want unknown vehicle type", err)
	}
}

func TestDeliveryFarePricesThePickupToDropoffLeg(t *testing.T) {
	pickup := Location{Latitude: 0, Longitude: 0}
	// 0.045 degrees of latitude is roughly 5 km.
	dropoff := Location{Latitude: 0.045, Longitude: 0}
	at := time.Date(2026, 10, 19, 13, 0, 0, 0, time.UTC) // off-peak

	breakdown, distanceKm, durationMinutes, err := deliveryFare(context.Background(), nil, "ev_bike", pickup, &dropoff, at)
	if err != nil {
		t.Fatal(err)
	}
	if distanceKm < 4.9 || distanceKm > 5.1 {
		t.Fatalf("distance = %.3f km, want about 5", distanceKm)
	}
	if durationMinutes <= 0 {
		t.Fatalf("duration = %.2f minutes, want a positive travel time", durationMinutes)
	}
	// base 45 + 5 km * 15 + 12.5 min * 2 = 145, above the 70 minimum.
	if breakdown.TotalFare <= DefaultDeliveryTiers["ev_bike"].MinFare {
		t.Fatalf("fare = %.2f, want a distance-driven fare above the minimum", breakdown.TotalFare)
	}
}

func TestDeliveryFareUsesRoadRouteWhenConfigured(t *testing.T) {
	pickup := Location{Latitude: 0, Longitude: 0}
	dropoff := Location{Latitude: 0.045, Longitude: 0}
	at := time.Date(2026, 10, 19, 13, 0, 0, 0, time.UTC) // off-peak
	router := staticRouter{route: RouteResult{DistanceMeters: 8000, DurationSeconds: 1200}}

	road, distanceKm, durationMinutes, err := deliveryFare(context.Background(), router, "ev_bike", pickup, &dropoff, at)
	if err != nil {
		t.Fatal(err)
	}
	if distanceKm != 8 || durationMinutes != 20 {
		t.Fatalf("road leg = %.2f km / %.2f min, want 8 km / 20 min", distanceKm, durationMinutes)
	}

	straight, _, _, err := deliveryFare(context.Background(), nil, "ev_bike", pickup, &dropoff, at)
	if err != nil {
		t.Fatal(err)
	}
	if road.TotalFare <= straight.TotalFare {
		t.Fatalf("road fare = %.2f, straight-line fare = %.2f; want the longer road leg to cost more",
			road.TotalFare, straight.TotalFare)
	}
}

func TestDeliveryFareWithoutADropoffChargesTheMinimum(t *testing.T) {
	pickup := Location{Latitude: -1.2921, Longitude: 36.8219}
	at := time.Date(2026, 10, 19, 13, 0, 0, 0, time.UTC)

	breakdown, distanceKm, durationMinutes, err := deliveryFare(context.Background(), nil, "pickup", pickup, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if distanceKm != 0 || durationMinutes != 0 {
		t.Fatalf("distance/duration = %.3f/%.2f, want zero for a missing dropoff", distanceKm, durationMinutes)
	}
	if want := DefaultDeliveryTiers["pickup"].MinFare; breakdown.TotalFare != want {
		t.Fatalf("fare = %.2f, want the pickup minimum %.2f", breakdown.TotalFare, want)
	}
}

func TestValidateLiquorHandoffRequiresVerifiedRecipientAndIDEvidence(t *testing.T) {
	const idPhoto = "https://cdn.example/recipient-id.jpg"
	delivered := deliveryTransition{
		toStatus:            DeliveryStatusDelivered,
		recipientIDPhotoURL: idPhoto,
		recipientName:       "Jane A. Doe",
	}

	cases := []struct {
		name     string
		service  string
		verified string
		req      deliveryTransition
		wantErr  error
		wantText string
	}{
		{
			name:     "a non-liquor delivery does not need ID evidence",
			service:  "food",
			verified: "",
			req:      deliveryTransition{toStatus: DeliveryStatusDelivered},
		},
		{
			name:     "a verified recipient name and matching ID complete the liquor handoff",
			service:  "liquor",
			verified: "Jane A. Doe",
			req:      delivered,
		},
		{
			name:     "a non-delivered liquor step is unaffected",
			service:  "liquor",
			verified: "Jane A. Doe",
			req:      deliveryTransition{toStatus: DeliveryStatusOutForDelivery},
		},
		{
			name:     "liquor without a verified recipient is refused",
			service:  "liquor",
			verified: "",
			req:      delivered,
			wantErr:  ErrInvalidDelivery,
			wantText: "no verified recipient",
		},
		{
			name:     "liquor without the national-ID photo is refused",
			service:  "liquor",
			verified: "Jane A. Doe",
			req: deliveryTransition{
				toStatus:      DeliveryStatusDelivered,
				recipientName: "Jane A. Doe",
			},
			wantErr:  ErrProofRequired,
			wantText: "national-ID photo",
		},
		{
			name:     "liquor with a non-http ID photo is refused",
			service:  "liquor",
			verified: "Jane A. Doe",
			req: deliveryTransition{
				toStatus:            DeliveryStatusDelivered,
				recipientIDPhotoURL: "file:///tmp/id.jpg",
				recipientName:       "Jane A. Doe",
			},
			wantErr: ErrInvalidDelivery,
		},
		{
			name:     "a different name from the ID is refused",
			service:  "liquor",
			verified: "Jane A. Doe",
			req: deliveryTransition{
				toStatus:            DeliveryStatusDelivered,
				recipientIDPhotoURL: idPhoto,
				recipientName:       "John A. Doe",
			},
			wantErr:  ErrInvalidDelivery,
			wantText: "does not match",
		},
		{
			name:     "a partial name is refused",
			service:  "liquor",
			verified: "Jane A. Doe",
			req: deliveryTransition{
				toStatus:            DeliveryStatusDelivered,
				recipientIDPhotoURL: idPhoto,
				recipientName:       "Jane Doe",
			},
			wantErr:  ErrInvalidDelivery,
			wantText: "does not match",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateLiquorHandoff(tc.service, tc.verified, tc.req)
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("error = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantText != "" && !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("error = %q, want it to mention %q", err, tc.wantText)
			}
		})
	}
}

func TestValidateProofURLAcceptsOnlyHTTPReferences(t *testing.T) {
	valid := []string{
		"https://storage.example.com/dispatch/pickup.jpg",
		"http://127.0.0.1:9000/proofs/dropoff.png",
	}
	for _, value := range valid {
		if err := validateProofURL(value); err != nil {
			t.Errorf("validateProofURL(%q) = %v, want nil", value, err)
		}
	}

	invalid := []string{
		"",
		"javascript:alert(1)",
		"data:image/jpeg;base64,AAAA",
		"file:///tmp/photo.jpg",
		"https://",
		"not a url",
		// 2048 is the cap; one more character is refused.
		"https://example.com/" + strings.Repeat("a", 2048),
	}
	for _, value := range invalid {
		if err := validateProofURL(value); err == nil {
			t.Errorf("validateProofURL(%q) = nil, want a bad request", value)
		} else if !errors.Is(err, ErrInvalidDelivery) {
			t.Errorf("validateProofURL(%q) = %v, want ErrInvalidDelivery", value, err)
		}
	}
}
