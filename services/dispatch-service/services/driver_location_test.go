package services

import (
	"context"
	"errors"
	"testing"
)

type recordingLocationIndex struct {
	driverID string
	location Location
	err      error
	calls    int
}

func (s *recordingLocationIndex) UpdateDriverLocation(_ context.Context, driverID string, location Location) error {
	s.driverID, s.location = driverID, location
	s.calls++
	return s.err
}

type recordingLastLocation struct {
	userID    string
	latitude  float64
	longitude float64
	err       error
	calls     int
}

func (s *recordingLastLocation) UpdateLastLocation(_ context.Context, userID string, latitude, longitude float64) error {
	s.userID, s.latitude, s.longitude = userID, latitude, longitude
	s.calls++
	return s.err
}

func TestTrackedLocationUpdaterWritesBothStores(t *testing.T) {
	index := &recordingLocationIndex{}
	last := &recordingLastLocation{}
	updater := NewTrackedLocationUpdater(index, last)
	location := Location{Latitude: -1.29, Longitude: 36.82}

	if err := updater.UpdateDriverLocation(context.Background(), "driver-1", location); err != nil {
		t.Fatal(err)
	}
	if index.calls != 1 || index.driverID != "driver-1" || index.location != location {
		t.Fatalf("index = %#v", index)
	}
	if last.calls != 1 || last.userID != "driver-1" || last.latitude != -1.29 || last.longitude != 36.82 {
		t.Fatalf("last = %#v", last)
	}
}

// A driver who cannot be indexed is still missing from the durable feed, so the
// error is surfaced; but a failing durable write must not skip the live index,
// which is what makes the driver visible to nearby searches.
func TestTrackedLocationUpdaterFailures(t *testing.T) {
	indexErr := errors.New("redis unavailable")
	index := &recordingLocationIndex{err: indexErr}
	last := &recordingLastLocation{}
	if err := NewTrackedLocationUpdater(index, last).UpdateDriverLocation(context.Background(), "driver-1", Location{}); !errors.Is(err, indexErr) {
		t.Fatalf("err = %v, want %v", err, indexErr)
	}
	if last.calls != 0 {
		t.Fatalf("durable write ran after the index failed: %d calls", last.calls)
	}

	index = &recordingLocationIndex{}
	lastErr := errors.New("database unavailable")
	last = &recordingLastLocation{err: lastErr}
	err := NewTrackedLocationUpdater(index, last).UpdateDriverLocation(context.Background(), "driver-1", Location{})
	if !errors.Is(err, lastErr) {
		t.Fatalf("err = %v, want %v", err, lastErr)
	}
	if index.calls != 1 {
		t.Fatalf("live index calls = %d, want 1", index.calls)
	}
}
