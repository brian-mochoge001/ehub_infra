package services

import (
	"fmt"
	"math"

	h3 "github.com/uber/h3-go/v4"
)

const (
	// H3Resolution is the telemetry and candidate-search resolution. Resolution
	// 9 cells have an average edge of about 200 m, which keeps a 1-3 km
	// gridDisk small enough to query in one Redis pipeline.
	H3Resolution       = 9
	locationTTLSeconds = 45
	earthRadiusMeters  = 6371008.8
	// h3CellKeyPrefix is versioned so a resolution change cannot read the
	// previous resolution's sets. Old keys expire with their location TTL.
	h3CellKeyPrefix = "dispatch:h3:r9:"
)

func H3CellForLocation(location Location) (h3.Cell, error) {
	if math.IsNaN(location.Latitude) || math.IsInf(location.Latitude, 0) || location.Latitude < -90 || location.Latitude > 90 {
		return 0, fmt.Errorf("%w: lat must be between -90 and 90", ErrInvalidLocation)
	}
	if math.IsNaN(location.Longitude) || math.IsInf(location.Longitude, 0) || location.Longitude < -180 || location.Longitude > 180 {
		return 0, fmt.Errorf("%w: lng must be between -180 and 180", ErrInvalidLocation)
	}
	return h3.LatLngToCell(h3.NewLatLng(location.Latitude, location.Longitude), H3Resolution)
}

// h3SearchCells returns the gridDisk covering radiusMeters. The ring count is
// derived from the resolution's average edge length; one extra ring absorbs
// hexagon distortion near the poles and at cell boundaries. The caller still
// applies an exact Haversine filter, so extra cells only cost Redis lookups.
func h3SearchCells(location Location, radiusMeters float64) ([]h3.Cell, error) {
	center, err := H3CellForLocation(location)
	if err != nil {
		return nil, err
	}
	if radiusMeters <= 0 {
		return []h3.Cell{center}, nil
	}
	edgeMeters, err := h3.HexagonEdgeLengthAvgM(H3Resolution)
	if err != nil {
		return nil, fmt.Errorf("read H3 edge length: %w", err)
	}
	if edgeMeters <= 0 {
		return nil, fmt.Errorf("read H3 edge length: got %v", edgeMeters)
	}
	ring := int(math.Ceil(radiusMeters/edgeMeters)) + 1
	if ring < 1 {
		ring = 1
	}
	cells, err := center.GridDisk(ring)
	if err != nil {
		return nil, err
	}
	valid := make([]h3.Cell, 0, len(cells))
	for _, cell := range cells {
		if cell.IsValid() {
			valid = append(valid, cell)
		}
	}
	return valid, nil
}

func h3CellKey(cell h3.Cell) string { return h3CellKeyForID(cell.String()) }

func h3CellKeyForID(cellID string) string { return h3CellKeyPrefix + cellID }

func driverLocationKey(driverID string) string { return "dispatch:driver:" + driverID }

func haversineMeters(from, to Location) float64 {
	lat1 := from.Latitude * math.Pi / 180
	lat2 := to.Latitude * math.Pi / 180
	deltaLat := (to.Latitude - from.Latitude) * math.Pi / 180
	deltaLng := (to.Longitude - from.Longitude) * math.Pi / 180
	a := math.Sin(deltaLat/2)*math.Sin(deltaLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(deltaLng/2)*math.Sin(deltaLng/2)
	a = math.Min(1, math.Max(0, a))
	return earthRadiusMeters * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(math.Max(0, 1-a)))
}
