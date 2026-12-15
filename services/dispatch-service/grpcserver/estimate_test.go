package grpcserver

import (
	"context"
	"errors"
	"testing"

	"ehub/dispatch/services"
	dispatchpb "ehub/proto/dispatch"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type estimateSurgeStub struct {
	multiplier float64
	err        error
}

func (s estimateSurgeStub) Multiplier(context.Context, services.Location) (float64, error) {
	return s.multiplier, s.err
}

func (estimateSurgeStub) RecordDemand(context.Context, string, services.Location) error {
	return nil
}

func (estimateSurgeStub) ReleaseDemand(context.Context, string) error {
	return nil
}

func TestEstimateFareIncludesPickupSurge(t *testing.T) {
	server := New(Config{Surge: estimateSurgeStub{multiplier: 1.5}})
	resp, err := server.EstimateFare(context.Background(), &dispatchpb.EstimateFareRequest{
		DistanceKm:      10,
		DurationMinutes: 20,
		VehicleTierKey:  "economy",
		PickupLat:       -1.2864,
		PickupLng:       36.8172,
	})
	if err != nil {
		t.Fatal(err)
	}
	breakdown := resp.GetEstimate().GetBreakdown()
	if breakdown.GetSurgeMultiplier() != 1.5 {
		t.Fatalf("surge multiplier = %v, want 1.5", breakdown.GetSurgeMultiplier())
	}
	if breakdown.GetSurgeSurcharge() <= 0 {
		t.Fatalf("surge surcharge = %v, want positive", breakdown.GetSurgeSurcharge())
	}
}

func TestEstimateFareRejectsInvalidPickup(t *testing.T) {
	server := New(Config{Surge: estimateSurgeStub{err: services.ErrInvalidLocation}})
	_, err := server.EstimateFare(context.Background(), &dispatchpb.EstimateFareRequest{
		DistanceKm:      10,
		DurationMinutes: 20,
		VehicleTierKey:  "economy",
		PickupLat:       200,
		PickupLng:       36.8172,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("status = %v, want InvalidArgument", status.Code(err))
	}
}

func TestEstimateFareFailsOpenWhenSurgeIsUnavailable(t *testing.T) {
	server := New(Config{Surge: estimateSurgeStub{err: errors.New("redis unavailable")}})
	resp, err := server.EstimateFare(context.Background(), &dispatchpb.EstimateFareRequest{
		DistanceKm:      10,
		DurationMinutes: 20,
		VehicleTierKey:  "economy",
		PickupLat:       -1.2864,
		PickupLng:       36.8172,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.GetEstimate().GetBreakdown().GetSurgeMultiplier(); got != 1 {
		t.Fatalf("surge multiplier = %v, want 1 on provider failure", got)
	}
}
