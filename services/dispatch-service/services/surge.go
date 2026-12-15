package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// surgeDemandTTL is longer than the ride offer window. A normal accept,
	// cancel or reaper sweep removes the trip from its cell immediately; the TTL
	// is the safety net for a crashed process that never released it.
	surgeDemandTTL = 20 * time.Minute
	// MaxSurgeMultiplier bounds what a demand spike can do to a fare. Riders
	// should see a predictable ceiling even when the supply count is tiny.
	MaxSurgeMultiplier = 1.8
	// surgeMaxMultiplier keeps the internal name used by the pricing helpers.
	surgeMaxMultiplier = MaxSurgeMultiplier
	// surgeDemandWeight controls how quickly the multiplier grows with the
	// demand/supply ratio. One waiting rider per available driver adds 20%; the
	// cap is reached at a ratio of four.
	surgeDemandWeight = 0.2
	// surgeLookupTimeout keeps a Redis outage from delaying a booking. The
	// caller fails open to the base fare when this expires.
	surgeLookupTimeout = 250 * time.Millisecond
)

// SurgeIndex resolves a bounded H3-zone multiplier from live demand and supply.
// The ride service treats it as best-effort: an unavailable index prices at
// 1.0 rather than failing a booking.
type SurgeIndex interface {
	// Multiplier returns the current multiplier for the cell containing
	// location. A value below 1 is never returned by the Redis implementation.
	Multiplier(ctx context.Context, location Location) (float64, error)
	// RecordDemand adds an open ride request to its pickup cell.
	RecordDemand(ctx context.Context, tripID string, location Location) error
	// ReleaseDemand removes an accepted, cancelled or expired request. It is
	// idempotent so a reaper and a user cancellation can both call it.
	ReleaseDemand(ctx context.Context, tripID string) error
}

// RedisSurgeIndex keeps demand in a Redis set per resolution-9 cell and reads
// supply from the same H3 location sets the driver search uses. A driver whose
// location has expired is therefore not counted as supply, even if their
// Postgres row still says online; the finder applies the online filter when it
// actually matches a driver.
type RedisSurgeIndex struct {
	client *redis.Client
}

func NewRedisSurgeIndex(client *redis.Client) *RedisSurgeIndex {
	return &RedisSurgeIndex{client: client}
}

func (r *RedisSurgeIndex) Multiplier(ctx context.Context, location Location) (float64, error) {
	if r == nil || r.client == nil {
		return 1, errors.New("surge index is not configured")
	}
	cell, err := H3CellForLocation(location)
	if err != nil {
		return 1, fmt.Errorf("convert pickup coordinates to H3 cell: %w", err)
	}
	pipe := r.client.Pipeline()
	demandCommand := pipe.SCard(ctx, surgeDemandKey(cell.String()))
	supplyCommand := pipe.SCard(ctx, h3CellKey(cell))
	if _, err := pipe.Exec(ctx); err != nil && err != redis.Nil {
		return 1, fmt.Errorf("read H3 surge counters: %w", err)
	}

	demand := demandCommand.Val()
	supply := supplyCommand.Val()
	// With no live supply there is nobody to serve the rider, so a surge would
	// only advertise a price no one can accept. Keep the base fare.
	if supply <= 0 || demand <= 0 {
		return 1, nil
	}

	multiplier := 1 + surgeDemandWeight*(float64(demand)/float64(supply))
	if multiplier > surgeMaxMultiplier {
		multiplier = surgeMaxMultiplier
	}
	return math.Round(multiplier*100) / 100, nil
}

func (r *RedisSurgeIndex) RecordDemand(ctx context.Context, tripID string, location Location) error {
	if r == nil || r.client == nil {
		return errors.New("surge index is not configured")
	}
	tripID = strings.TrimSpace(tripID)
	if tripID == "" {
		return errors.New("trip id is required")
	}
	cell, err := H3CellForLocation(location)
	if err != nil {
		return fmt.Errorf("convert pickup coordinates to H3 cell: %w", err)
	}
	cellID := cell.String()

	pipe := r.client.Pipeline()
	pipe.SAdd(ctx, surgeDemandKey(cellID), tripID)
	pipe.Expire(ctx, surgeDemandKey(cellID), surgeDemandTTL)
	// The trip -> cell mapping lets release work without reloading the trip
	// from Postgres, including from the reaper's batched updates.
	pipe.Set(ctx, surgeTripKey(tripID), cellID, surgeDemandTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("record H3 surge demand: %w", err)
	}
	return nil
}

func (r *RedisSurgeIndex) ReleaseDemand(ctx context.Context, tripID string) error {
	if r == nil || r.client == nil {
		return errors.New("surge index is not configured")
	}
	tripID = strings.TrimSpace(tripID)
	if tripID == "" {
		return errors.New("trip id is required")
	}
	cellID, err := r.client.Get(ctx, surgeTripKey(tripID)).Result()
	if err == redis.Nil {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read H3 surge trip cell: %w", err)
	}

	pipe := r.client.Pipeline()
	pipe.SRem(ctx, surgeDemandKey(cellID), tripID)
	pipe.Del(ctx, surgeTripKey(tripID))
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("release H3 surge demand: %w", err)
	}
	return nil
}

func surgeDemandKey(cellID string) string {
	return "dispatch:surge:r9:demand:" + cellID
}

func surgeTripKey(tripID string) string {
	return "dispatch:surge:r9:trip:" + tripID
}

var _ SurgeIndex = (*RedisSurgeIndex)(nil)
