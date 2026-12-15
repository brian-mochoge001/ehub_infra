package services

import (
	"errors"
	"math"
	"testing"

	h3 "github.com/uber/h3-go/v4"
)

func TestH3SearchCellsCoverOneAndThreeKilometerRadii(t *testing.T) {
	origin := Location{Latitude: -1.2864, Longitude: 36.8172}
	for _, radius := range []float64{minSearchRadiusMeters, maxSearchRadiusMeters} {
		cells, err := h3SearchCells(origin, radius)
		if err != nil {
			t.Fatalf("search cells at %.0f m: %v", radius, err)
		}
		covered := make(map[h3.Cell]bool, len(cells))
		for _, cell := range cells {
			covered[cell] = true
		}
		for bearing := 0; bearing < 360; bearing++ {
			point := destinationPoint(origin, radius-1, float64(bearing))
			cell, err := H3CellForLocation(point)
			if err != nil {
				t.Fatalf("destination point at %.0f m bearing %d: %v", radius, bearing, err)
			}
			if !covered[cell] {
				t.Fatalf("search disk for %.0f m misses bearing %d point %+v", radius, bearing, point)
			}
		}
	}
}

func TestH3SearchCellsCoverRadiusAcrossLatitudes(t *testing.T) {
	for _, latitude := range []float64{-80, -60, -30, 0, 30, 60, 80} {
		origin := Location{Latitude: latitude, Longitude: 179.9}
		cells, err := h3SearchCells(origin, maxSearchRadiusMeters)
		if err != nil {
			t.Fatalf("search cells at latitude %.1f: %v", latitude, err)
		}
		covered := make(map[h3.Cell]bool, len(cells))
		for _, cell := range cells {
			covered[cell] = true
		}
		for bearing := 0; bearing < 360; bearing++ {
			point := destinationPoint(origin, maxSearchRadiusMeters-1, float64(bearing))
			cell, err := H3CellForLocation(point)
			if err != nil {
				t.Fatalf("destination point at latitude %.1f bearing %d: %v", latitude, bearing, err)
			}
			if !covered[cell] {
				t.Errorf("radius disk misses latitude %.1f bearing %d point %+v", latitude, bearing, point)
				break
			}
		}
	}
}

func destinationPoint(origin Location, distanceMeters, bearingDegrees float64) Location {
	angularDistance := distanceMeters / earthRadiusMeters
	bearing := bearingDegrees * math.Pi / 180
	latitude := origin.Latitude * math.Pi / 180
	longitude := origin.Longitude * math.Pi / 180
	resultLatitude := math.Asin(math.Sin(latitude)*math.Cos(angularDistance) +
		math.Cos(latitude)*math.Sin(angularDistance)*math.Cos(bearing))
	resultLongitude := longitude + math.Atan2(
		math.Sin(bearing)*math.Sin(angularDistance)*math.Cos(latitude),
		math.Cos(angularDistance)-math.Sin(latitude)*math.Sin(resultLatitude),
	)
	return Location{Latitude: resultLatitude * 180 / math.Pi, Longitude: math.Remainder(resultLongitude*180/math.Pi, 360)}
}

func TestH3CellForLocationRejectsInvalidCoordinates(t *testing.T) {
	for _, location := range []Location{
		{Latitude: 90.1, Longitude: 0},
		{Latitude: 0, Longitude: 180.1},
		{Latitude: math.NaN(), Longitude: 0},
	} {
		if _, err := H3CellForLocation(location); !errors.Is(err, ErrInvalidLocation) {
			t.Errorf("H3CellForLocation(%+v) error = %v, want ErrInvalidLocation", location, err)
		}
	}
}

func TestHaversineDistance(t *testing.T) {
	got := haversineMeters(Location{Latitude: 0, Longitude: 0}, Location{Latitude: 0.01, Longitude: 0})
	if math.Abs(got-1112) > 2 {
		t.Fatalf("distance = %.2f m, want approximately 1112 m", got)
	}
}
