package services

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisLocationIndexH3LookupAndMovement(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	index := NewRedisLocationIndex(client)
	ctx := context.Background()

	oldLocation := Location{Latitude: -1.2864, Longitude: 36.8172}
	newLocation := Location{Latitude: -1.28, Longitude: 36.825}
	if err := index.UpdateDriverLocation(ctx, "driver-1", oldLocation); err != nil {
		t.Fatalf("index old location: %v", err)
	}
	if got := server.TTL(driverLocationKey("driver-1")); got <= 0 || got > time.Duration(locationTTLSeconds)*time.Second {
		t.Fatalf("driver location TTL = %v, want a positive TTL <= 45s", got)
	}
	if err := index.UpdateDriverLocation(ctx, "driver-1", newLocation); err != nil {
		t.Fatalf("move driver location: %v", err)
	}

	oldCell, err := H3CellForLocation(oldLocation)
	if err != nil {
		t.Fatal(err)
	}
	members, err := client.SMembers(ctx, h3CellKey(oldCell)).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 0 {
		t.Fatalf("old cell still contains moved driver: %v", members)
	}

	candidates, err := index.Nearby(ctx, newLocation, maxSearchRadiusMeters)
	if err != nil {
		t.Fatalf("query H3 index: %v", err)
	}
	if len(candidates) != 1 || candidates[0].DriverID != "driver-1" {
		t.Fatalf("candidates = %#v, want driver-1", candidates)
	}
	if candidates[0].DistanceMeters > 1 {
		t.Fatalf("same-location distance = %.2f m, want near zero", candidates[0].DistanceMeters)
	}

	server.FastForward(time.Duration(locationTTLSeconds+1) * time.Second)
	candidates, err = index.Nearby(ctx, newLocation, maxSearchRadiusMeters)
	if err != nil {
		t.Fatalf("query expired H3 position: %v", err)
	}
	if len(candidates) != 0 {
		t.Fatalf("stale driver candidates = %#v, want none", candidates)
	}
}

func TestRedisLocationIndexExcludesPointsOutsideExactRadius(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	index := NewRedisLocationIndex(client)
	ctx := context.Background()
	pickup := Location{Latitude: -1.2864, Longitude: 36.8172}
	outside := Location{Latitude: -1.336, Longitude: 36.8172}
	if err := index.UpdateDriverLocation(ctx, "outside", outside); err != nil {
		t.Fatal(err)
	}
	candidates, err := index.Nearby(ctx, pickup, maxSearchRadiusMeters)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 0 {
		t.Fatalf("outside-radius candidates = %#v, want none", candidates)
	}
}

func TestRedisLocationIndexReadsLegacyGeoLocationsDuringMigration(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	location := Location{Latitude: -1.2864, Longitude: 36.8172}
	if err := client.GeoAdd(context.Background(), "drivers:active", &redis.GeoLocation{
		Name: "legacy-driver", Latitude: location.Latitude, Longitude: location.Longitude,
	}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.Set(context.Background(), "driver:loc:legacy-driver", "active", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	candidates, err := NewRedisLocationIndex(client).Nearby(context.Background(), location, maxSearchRadiusMeters)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].DriverID != "legacy-driver" {
		t.Fatalf("legacy candidates = %#v, want legacy-driver", candidates)
	}
}
