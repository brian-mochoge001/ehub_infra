package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

// The driver search expands from 1 km to 3 km. A dense pickup area usually
// stops at the first ring; a sparse one pays for up to two more Redis/DB reads.
const (
	minSearchRadiusMeters  = 1000
	maxSearchRadiusMeters  = 3000
	searchRadiusStepMeters = 1000
)

var ErrInvalidLocation = errors.New("invalid location")

type Location struct {
	Latitude  float64
	Longitude float64
}

type Candidate struct {
	DriverID       string
	DistanceMeters float64
	Latitude       float64
	Longitude      float64
}

type LocationIndex interface {
	Nearby(context.Context, Location, float64) ([]Candidate, error)
}

type LocationUpdater interface {
	UpdateDriverLocation(context.Context, string, Location) error
}

type DriverEligibility interface {
	EligibleDriverIDs(ctx context.Context, driverIDs []string, serviceType, vehicleTypeKey string) (map[string]bool, error)
}

type DriverMatch struct {
	DriverID       string  `json:"driver_id"`
	ETAMinutes     float64 `json:"eta_minutes"`
	DistanceMeters float64 `json:"distance_meters"`
	Latitude       float64 `json:"latitude"`
	Longitude      float64 `json:"longitude"`
}

type Finder struct {
	locations   LocationIndex
	eligibility DriverEligibility
	vehicles    VehicleLookup
	router      Router
}

func NewFinder(locations LocationIndex, eligibility DriverEligibility, vehicles VehicleLookup) *Finder {
	return &Finder{locations: locations, eligibility: eligibility, vehicles: vehicles}
}

// WithRouter enables road ETA calculations for matched drivers. A nil router
// keeps the straight-line ETA, which is also the fallback when the provider
// cannot answer.
func (f *Finder) WithRouter(router Router) *Finder {
	f.router = router
	return f
}

// FindDriver returns the nearest eligible driver for a request.
func (f *Finder) FindDriver(ctx context.Context, location Location, serviceType, vehicleTypeKey string) (DriverMatch, error) {
	matches, err := f.NearbyDrivers(ctx, location, serviceType, vehicleTypeKey, 1)
	if err != nil || len(matches) == 0 {
		return DriverMatch{}, err
	}
	return matches[0], nil
}

// NearbyDrivers returns the eligible drivers nearest to a pickup point.
//
// serviceType is the work being booked (ride or delivery) and vehicleTypeKey is
// the tier the rider asked for, both optional. An unrecognised tier is a request
// error: matching it against nothing would offer a rider a vehicle they did not
// ask for.
func (f *Finder) NearbyDrivers(ctx context.Context, location Location, serviceType, vehicleTypeKey string, limit int) ([]DriverMatch, error) {
	if math.IsNaN(location.Latitude) || math.IsInf(location.Latitude, 0) || location.Latitude < -90 || location.Latitude > 90 {
		return nil, fmt.Errorf("%w: lat must be between -90 and 90", ErrInvalidLocation)
	}
	if math.IsNaN(location.Longitude) || math.IsInf(location.Longitude, 0) || location.Longitude < -180 || location.Longitude > 180 {
		return nil, fmt.Errorf("%w: lng must be between -180 and 180", ErrInvalidLocation)
	}
	serviceType = strings.TrimSpace(serviceType)
	vehicleTypeKey = strings.TrimSpace(vehicleTypeKey)
	if vehicleTypeKey != "" {
		if _, err := f.vehicles.ByKey(ctx, vehicleTypeKey); err != nil {
			return nil, err
		}
	}
	// Keep candidates from each ring and re-check eligibility over the
	// accumulated set. A driver found at 1 km stays in the result when the
	// search expands to 2 km; a duplicate ID is never counted twice.
	byID := make(map[string]Candidate)
	matches := make([]DriverMatch, 0)
	for radius := minSearchRadiusMeters; radius <= maxSearchRadiusMeters; radius += searchRadiusStepMeters {
		candidates, err := f.locations.Nearby(ctx, location, float64(radius))
		if err != nil {
			return nil, err
		}
		for _, candidate := range candidates {
			if candidate.DriverID == "" {
				continue
			}
			if _, exists := byID[candidate.DriverID]; !exists {
				byID[candidate.DriverID] = candidate
			}
		}
		if len(byID) == 0 {
			continue
		}

		ids := make([]string, 0, len(byID))
		for id := range byID {
			ids = append(ids, id)
		}
		eligible, err := f.eligibility.EligibleDriverIDs(ctx, ids, serviceType, vehicleTypeKey)
		if err != nil {
			return nil, err
		}

		accumulated := make([]Candidate, 0, len(byID))
		for _, candidate := range byID {
			accumulated = append(accumulated, candidate)
		}
		sort.SliceStable(accumulated, func(i, j int) bool {
			return accumulated[i].DistanceMeters < accumulated[j].DistanceMeters
		})
		matches = matches[:0]
		for _, candidate := range accumulated {
			if eligible[candidate.DriverID] {
				matches = append(matches, DriverMatch{
					DriverID:       candidate.DriverID,
					ETAMinutes:     math.Max(1, math.Round(candidate.DistanceMeters/500)),
					DistanceMeters: candidate.DistanceMeters,
					Latitude:       candidate.Latitude,
					Longitude:      candidate.Longitude,
				})
				if limit > 0 && len(matches) >= limit {
					break
				}
			}
		}
		if limit > 0 && len(matches) >= limit {
			break
		}
	}
	if len(matches) == 0 {
		return []DriverMatch{}, nil
	}
	f.applyRouteETAs(ctx, location, matches)
	return matches, nil
}

// applyRouteETAs replaces the straight-line estimate with a road ETA for each
// returned candidate. The provider is optional and failures are ignored: a
// routing outage must not hide an otherwise eligible driver. Requests run in a
// small worker pool so a 20-driver result does not serialize 20 HTTP calls.
func (f *Finder) applyRouteETAs(ctx context.Context, pickup Location, matches []DriverMatch) {
	if f.router == nil || len(matches) == 0 {
		return
	}
	const workers = 4
	workerCount := workers
	if len(matches) < workerCount {
		workerCount = len(matches)
	}
	jobs := make(chan int)
	var wait sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			for index := range jobs {
				if ctx.Err() != nil {
					continue
				}
				// A zero coordinate is the legacy index's "unknown location"
				// sentinel; do not ask a router to drive from the Gulf of Guinea.
				if matches[index].Latitude == 0 && matches[index].Longitude == 0 {
					continue
				}
				eta, ok := routeETAMinutes(ctx, f.router, Location{
					Latitude:  matches[index].Latitude,
					Longitude: matches[index].Longitude,
				}, pickup)
				if ok {
					matches[index].ETAMinutes = eta
				}
			}
		}()
	}
	for index := range matches {
		jobs <- index
	}
	close(jobs)
	wait.Wait()
}
