package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisSurgeIndexMultiplierUsesDemandAndSupply(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	ctx := context.Background()
	pickup := Location{Latitude: -1.2864, Longitude: 36.8172}

	locations := NewRedisLocationIndex(client)
	for i := 0; i < 2; i++ {
		if err := locations.UpdateDriverLocation(ctx, fmt.Sprintf("driver-%d", i), pickup); err != nil {
			t.Fatalf("index driver %d: %v", i, err)
		}
	}
	surge := NewRedisSurgeIndex(client)
	for i := 0; i < 5; i++ {
		if err := surge.RecordDemand(ctx, fmt.Sprintf("trip-%d", i), pickup); err != nil {
			t.Fatalf("record demand %d: %v", i, err)
		}
	}

	got, err := surge.Multiplier(ctx, pickup)
	if err != nil {
		t.Fatal(err)
	}
	// 1 + 0.2 * (5 demand / 2 supply) = 1.5.
	if math.Abs(got-1.5) > 0.001 {
		t.Fatalf("multiplier = %v, want 1.5", got)
	}
}

func TestRedisSurgeIndexCapsTheMultiplier(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	ctx := context.Background()
	pickup := Location{Latitude: -1.2864, Longitude: 36.8172}

	if err := NewRedisLocationIndex(client).UpdateDriverLocation(ctx, "driver-1", pickup); err != nil {
		t.Fatal(err)
	}
	surge := NewRedisSurgeIndex(client)
	for i := 0; i < 100; i++ {
		if err := surge.RecordDemand(ctx, fmt.Sprintf("trip-%d", i), pickup); err != nil {
			t.Fatal(err)
		}
	}

	got, err := surge.Multiplier(ctx, pickup)
	if err != nil {
		t.Fatal(err)
	}
	if got != surgeMaxMultiplier {
		t.Fatalf("multiplier = %v, want cap %v", got, surgeMaxMultiplier)
	}
}

func TestRedisSurgeIndexDoesNotSurgeWithoutSupply(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	ctx := context.Background()
	pickup := Location{Latitude: -1.2864, Longitude: 36.8172}

	surge := NewRedisSurgeIndex(client)
	for i := 0; i < 10; i++ {
		if err := surge.RecordDemand(ctx, fmt.Sprintf("trip-%d", i), pickup); err != nil {
			t.Fatal(err)
		}
	}
	got, err := surge.Multiplier(ctx, pickup)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("multiplier with no supply = %v, want 1", got)
	}
}

func TestRedisSurgeIndexReleaseIsIdempotent(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	ctx := context.Background()
	pickup := Location{Latitude: -1.2864, Longitude: 36.8172}

	if err := NewRedisLocationIndex(client).UpdateDriverLocation(ctx, "driver-1", pickup); err != nil {
		t.Fatal(err)
	}
	surge := NewRedisSurgeIndex(client)
	if err := surge.RecordDemand(ctx, "trip-1", pickup); err != nil {
		t.Fatal(err)
	}
	got, err := surge.Multiplier(ctx, pickup)
	if err != nil {
		t.Fatal(err)
	}
	if got <= 1 {
		t.Fatalf("multiplier with one waiting trip = %v, want above 1", got)
	}

	if err := surge.ReleaseDemand(ctx, "trip-1"); err != nil {
		t.Fatal(err)
	}
	if err := surge.ReleaseDemand(ctx, "trip-1"); err != nil {
		t.Fatalf("second release: %v", err)
	}
	got, err = surge.Multiplier(ctx, pickup)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("multiplier after release = %v, want 1", got)
	}
}

func TestRedisSurgeIndexDemandExpires(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	ctx := context.Background()
	pickup := Location{Latitude: -1.2864, Longitude: 36.8172}

	surge := NewRedisSurgeIndex(client)
	if err := surge.RecordDemand(ctx, "trip-1", pickup); err != nil {
		t.Fatal(err)
	}
	server.FastForward(surgeDemandTTL + time.Second)

	// Replenish the driver after the location TTL has also elapsed, so only the
	// demand expiry is under test.
	if err := NewRedisLocationIndex(client).UpdateDriverLocation(ctx, "driver-1", pickup); err != nil {
		t.Fatal(err)
	}
	got, err := surge.Multiplier(ctx, pickup)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("multiplier after demand expiry = %v, want 1", got)
	}
}

type stubSurgeIndex struct {
	multiplier float64
	err        error
	recorded   []string
	released   []string
}

func (s *stubSurgeIndex) Multiplier(context.Context, Location) (float64, error) {
	return s.multiplier, s.err
}

func (s *stubSurgeIndex) RecordDemand(_ context.Context, tripID string, _ Location) error {
	s.recorded = append(s.recorded, tripID)
	return s.err
}

func (s *stubSurgeIndex) ReleaseDemand(_ context.Context, tripID string) error {
	s.released = append(s.released, tripID)
	return s.err
}

func TestRideServiceSurgeMultiplierFailsOpen(t *testing.T) {
	service := &RideService{surge: &stubSurgeIndex{err: errors.New("redis unavailable")}}
	if got := service.surgeMultiplier(context.Background(), Location{}); got != 1 {
		t.Fatalf("surge multiplier on provider error = %v, want 1", got)
	}
}

func TestRideServiceSurgeMultiplierIsBounded(t *testing.T) {
	service := &RideService{surge: &stubSurgeIndex{multiplier: 5}}
	if got := service.surgeMultiplier(context.Background(), Location{}); got != surgeMaxMultiplier {
		t.Fatalf("surge multiplier = %v, want cap %v", got, surgeMaxMultiplier)
	}
}

func TestRideServiceSurgeDemandLifecycle(t *testing.T) {
	index := &stubSurgeIndex{multiplier: 1}
	service := &RideService{surge: index}
	pickup := Location{Latitude: -1.2864, Longitude: 36.8172}

	service.recordRideDemand(context.Background(), "trip-1", pickup)
	service.releaseRideDemand(context.Background(), "trip-1")
	if len(index.recorded) != 1 || index.recorded[0] != "trip-1" {
		t.Fatalf("recorded demand = %v, want trip-1", index.recorded)
	}
	if len(index.released) != 1 || index.released[0] != "trip-1" {
		t.Fatalf("released demand = %v, want trip-1", index.released)
	}
}
