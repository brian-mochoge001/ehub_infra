package services

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type fakeLocations struct {
	candidates []Candidate
	radius     float64
}

func (f *fakeLocations) Nearby(_ context.Context, _ Location, radius float64) ([]Candidate, error) {
	f.radius = radius
	return f.candidates, nil
}

type fakeEligibility struct {
	eligible    map[string]bool
	service     string
	vehicleType string
}

func (f *fakeEligibility) EligibleDriverIDs(_ context.Context, _ []string, service, vehicleType string) (map[string]bool, error) {
	f.service, f.vehicleType = service, vehicleType
	return f.eligible, nil
}

// fakeVehicles accepts every key that is in known and reports the rest as
// unknown, so the finder can be exercised without a database.
type fakeVehicles struct {
	known     map[string]VehicleType
	requested []string
}

func (f *fakeVehicles) ByKey(_ context.Context, key string) (VehicleType, error) {
	f.requested = append(f.requested, key)
	if vehicle, ok := f.known[key]; ok {
		return vehicle, nil
	}
	return VehicleType{}, fmt.Errorf("%w: %s", ErrUnknownVehicleType, key)
}

func newTestFinder(locations LocationIndex, eligibility DriverEligibility) *Finder {
	return NewFinder(locations, eligibility, &fakeVehicles{known: map[string]VehicleType{"motorbike": {Key: "motorbike"}}})
}

func TestFindDriverChoosesNearestEligible(t *testing.T) {
	locations := &fakeLocations{candidates: []Candidate{{DriverID: "far", DistanceMeters: 900}, {DriverID: "near", DistanceMeters: 150}}}
	eligibility := &fakeEligibility{eligible: map[string]bool{"far": true, "near": true}}
	match, err := newTestFinder(locations, eligibility).FindDriver(context.Background(), Location{Latitude: -1.28, Longitude: 36.82}, "ride", "motorbike")
	if err != nil {
		t.Fatal(err)
	}
	if match.DriverID != "near" || match.ETAMinutes != 1 {
		t.Fatalf("match = %#v, want nearest driver with minimum 1 minute ETA", match)
	}
	if locations.radius != minSearchRadiusMeters || eligibility.service != "ride" || eligibility.vehicleType != "motorbike" {
		t.Fatalf("radius/service/tier = %v/%q/%q", locations.radius, eligibility.service, eligibility.vehicleType)
	}
}

func TestFindDriverRejectsUnknownVehicleTypeBeforeLookup(t *testing.T) {
	locations := &fakeLocations{}
	finder := newTestFinder(locations, &fakeEligibility{})
	_, err := finder.FindDriver(context.Background(), Location{Latitude: -1.28, Longitude: 36.82}, "ride", "submarine")
	if !errors.Is(err, ErrUnknownVehicleType) {
		t.Fatalf("error = %v, want unknown vehicle type", err)
	}
	if locations.radius != 0 {
		t.Fatal("an unknown tier should not query the location index")
	}
}

func TestFindDriverReturnsNoMatchWhenNoDriverEligible(t *testing.T) {
	finder := newTestFinder(
		&fakeLocations{candidates: []Candidate{{DriverID: "offline", DistanceMeters: 100}}},
		&fakeEligibility{eligible: map[string]bool{}},
	)
	match, err := finder.FindDriver(context.Background(), Location{Latitude: 0, Longitude: 0}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if match.DriverID != "" {
		t.Fatalf("driver id = %q, want no match", match.DriverID)
	}
}

func TestFindDriverRejectsInvalidCoordinatesBeforeLookup(t *testing.T) {
	locations := &fakeLocations{}
	finder := newTestFinder(locations, &fakeEligibility{})
	_, err := finder.FindDriver(context.Background(), Location{Latitude: 91, Longitude: 0}, "", "")
	if !errors.Is(err, ErrInvalidLocation) {
		t.Fatal("expected invalid latitude error")
	}
	if locations.radius != 0 {
		t.Fatal("invalid request should not query location index")
	}
}

func TestFindDriverPropagatesDependencyFailure(t *testing.T) {
	locations := failingLocations{}
	finder := newTestFinder(locations, &fakeEligibility{})
	_, err := finder.FindDriver(context.Background(), Location{}, "", "")
	if !errors.Is(err, errLocationIndex) {
		t.Fatalf("error = %v, want location index failure", err)
	}
}

func TestFindDriverUsesRoadETAWhenRouterIsConfigured(t *testing.T) {
	locations := &fakeLocations{candidates: []Candidate{{
		DriverID: "near", DistanceMeters: 600, Latitude: -1.28, Longitude: 36.82,
	}}}
	eligibility := &fakeEligibility{eligible: map[string]bool{"near": true}}
	finder := newTestFinder(locations, eligibility).WithRouter(staticRouter{
		route: RouteResult{DistanceMeters: 900, DurationSeconds: 420},
	})
	match, err := finder.FindDriver(context.Background(), Location{Latitude: -1.28, Longitude: 36.82}, "ride", "")
	if err != nil {
		t.Fatal(err)
	}
	if match.ETAMinutes != 7 {
		t.Fatalf("eta = %.1f, want 7 road minutes", match.ETAMinutes)
	}
}

func TestFindDriverKeepsStraightLineETAWhenRoutingFails(t *testing.T) {
	locations := &fakeLocations{candidates: []Candidate{{
		DriverID: "near", DistanceMeters: 600, Latitude: -1.28, Longitude: 36.82,
	}}}
	eligibility := &fakeEligibility{eligible: map[string]bool{"near": true}}
	finder := newTestFinder(locations, eligibility).WithRouter(failingRouter{})
	match, err := finder.FindDriver(context.Background(), Location{Latitude: -1.28, Longitude: 36.82}, "ride", "")
	if err != nil {
		t.Fatal(err)
	}
	if match.ETAMinutes != 1 {
		t.Fatalf("eta = %.1f, want straight-line fallback of 1 minute", match.ETAMinutes)
	}
}

type radiusLocations struct {
	calls    []float64
	byRadius map[float64][]Candidate
}

func (f *radiusLocations) Nearby(_ context.Context, _ Location, radius float64) ([]Candidate, error) {
	f.calls = append(f.calls, radius)
	return f.byRadius[radius], nil
}

func TestFindDriverExpandsSearchUntilEligible(t *testing.T) {
	locations := &radiusLocations{byRadius: map[float64][]Candidate{
		minSearchRadiusMeters:                          []Candidate{{DriverID: "near", DistanceMeters: 800}},
		minSearchRadiusMeters + searchRadiusStepMeters: []Candidate{{DriverID: "far", DistanceMeters: 1800}},
	}}
	eligibility := &fakeEligibility{eligible: map[string]bool{"far": true}}
	match, err := newTestFinder(locations, eligibility).FindDriver(
		context.Background(), Location{Latitude: -1.28, Longitude: 36.82}, "ride", "motorbike")
	if err != nil {
		t.Fatal(err)
	}
	if match.DriverID != "far" {
		t.Fatalf("driver = %q, want the eligible 2 km candidate", match.DriverID)
	}
	if len(locations.calls) != 2 ||
		locations.calls[0] != minSearchRadiusMeters ||
		locations.calls[1] != minSearchRadiusMeters+searchRadiusStepMeters {
		t.Fatalf("search radii = %v, want 1 km then 2 km", locations.calls)
	}
}

func TestNearbyDriversStopsAtTheFirstRingWithEnoughMatches(t *testing.T) {
	locations := &radiusLocations{byRadius: map[float64][]Candidate{
		minSearchRadiusMeters:                          []Candidate{{DriverID: "near", DistanceMeters: 500}},
		minSearchRadiusMeters + searchRadiusStepMeters: []Candidate{{DriverID: "far", DistanceMeters: 1500}},
	}}
	eligibility := &fakeEligibility{eligible: map[string]bool{"near": true, "far": true}}
	matches, err := newTestFinder(locations, eligibility).NearbyDrivers(
		context.Background(), Location{Latitude: -1.28, Longitude: 36.82}, "ride", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].DriverID != "near" {
		t.Fatalf("matches = %#v, want the 1 km driver", matches)
	}
	if len(locations.calls) != 1 || locations.calls[0] != minSearchRadiusMeters {
		t.Fatalf("search radii = %v, want only 1 km", locations.calls)
	}
}

func TestNearbyDriversExpandsToThreeKilometersForALargerLimit(t *testing.T) {
	locations := &radiusLocations{byRadius: map[float64][]Candidate{
		minSearchRadiusMeters: []Candidate{{DriverID: "near", DistanceMeters: 500}},
		maxSearchRadiusMeters: []Candidate{{DriverID: "far", DistanceMeters: 2800}},
	}}
	eligibility := &fakeEligibility{eligible: map[string]bool{"near": true, "far": true}}
	matches, err := newTestFinder(locations, eligibility).NearbyDrivers(
		context.Background(), Location{Latitude: -1.28, Longitude: 36.82}, "ride", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 2 || matches[0].DriverID != "near" || matches[1].DriverID != "far" {
		t.Fatalf("matches = %#v, want near and far in distance order", matches)
	}
	if len(locations.calls) != 3 {
		t.Fatalf("search radii = %v, want 1, 2 and 3 km", locations.calls)
	}
}

var errLocationIndex = errors.New("location index unavailable")

type failingLocations struct{}

func (failingLocations) Nearby(context.Context, Location, float64) ([]Candidate, error) {
	return nil, errLocationIndex
}
