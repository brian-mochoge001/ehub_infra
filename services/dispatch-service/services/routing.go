package services

import (
	"context"
	"math"
)

// routeLeg returns the distance and duration for a leg, using the router when
// one is configured and a straight-line estimate otherwise. A routing failure
// falls back to the estimate rather than failing the request; callers that need
// to know whether the route was real can inspect the returned polyline, which
// is empty on the fallback path.
func routeLeg(ctx context.Context, router Router, from, to Location, fallbackSpeedKmH float64) (distanceKm, durationMinutes float64, polyline string) {
	distanceKm = haversineMeters(from, to) / 1000
	if fallbackSpeedKmH <= 0 {
		fallbackSpeedKmH = 30
	}
	durationMinutes = distanceKm / fallbackSpeedKmH * 60
	if router == nil {
		return distanceKm, durationMinutes, ""
	}
	route, err := router.Route(ctx, from, to)
	if err != nil || route.DistanceMeters <= 0 || route.DurationSeconds <= 0 {
		return distanceKm, durationMinutes, ""
	}
	return route.DistanceMeters / 1000, route.DurationSeconds / 60, route.Geometry
}

// routeETAMinutes returns the road ETA rounded to one decimal place. The bool
// is false when no router is configured or the provider could not answer, so
// the caller can keep its straight-line estimate.
func routeETAMinutes(ctx context.Context, router Router, from, to Location) (float64, bool) {
	if router == nil {
		return 0, false
	}
	route, err := router.Route(ctx, from, to)
	if err != nil || route.DurationSeconds <= 0 {
		return 0, false
	}
	return math.Max(1, math.Round(route.DurationSeconds/6)/10), true
}
