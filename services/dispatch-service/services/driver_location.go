package services

import (
	"context"
	"fmt"
	"log"
	"time"
)

// LastLocationWriter persists the driver's durable last known position.
// *db.DriverRepository implements it.
type LastLocationWriter interface {
	UpdateLastLocation(ctx context.Context, userID string, latitude, longitude float64) error
}

// TrackedLocationUpdater keeps the two location stores in step. The Redis index
// is live presence with a short TTL and answers "which drivers are near this
// pickup"; the drivers row is the durable last known position that the ride
// request feed reads. Updating only Redis (the original behaviour) left the
// column empty, so a driver who never opened the monolith saw no requests.
type TrackedLocationUpdater struct {
	index  LocationUpdater
	last   LastLocationWriter
	events EventPublisher
}

func NewTrackedLocationUpdater(index LocationUpdater, last LastLocationWriter) *TrackedLocationUpdater {
	return &TrackedLocationUpdater{index: index, last: last}
}

// WithEvents publishes the position after both stores accept it, so a rider
// watching a trip sees only locations the service itself has persisted.
func (u *TrackedLocationUpdater) WithEvents(publisher EventPublisher) *TrackedLocationUpdater {
	u.events = publisher
	return u
}

// UpdateDriverLocation records the position in both stores. The live index is
// written first so a failing durable write never costs the driver visibility in
// nearby searches; the error is still returned so the client retries.
func (u *TrackedLocationUpdater) UpdateDriverLocation(ctx context.Context, driverID string, location Location) error {
	if err := u.index.UpdateDriverLocation(ctx, driverID, location); err != nil {
		return err
	}
	if err := u.last.UpdateLastLocation(ctx, driverID, location.Latitude, location.Longitude); err != nil {
		return fmt.Errorf("persist driver last location: %w", err)
	}
	if u.events != nil {
		// High-frequency path: keep a Redis outage from delaying the location
		// response. A dropped position is recoverable on the next update.
		publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 250*time.Millisecond)
		defer cancel()
		if err := u.events.PublishDriverLocation(publishCtx, driverID, location); err != nil {
			log.Printf("publish driver location for %s: %v", driverID, err)
		}
	}
	return nil
}

var _ LocationUpdater = (*TrackedLocationUpdater)(nil)
