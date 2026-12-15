package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

type DriverRepository struct {
	conn *sql.DB
}

var ErrDriverNotFound = errors.New("driver not found")

func NewDriverRepository(conn *sql.DB) *DriverRepository {
	return &DriverRepository{conn: conn}
}

// EligibleDriverIDs reports which of the candidate drivers may serve a request.
//
// A driver is eligible when they are online, their vehicle can be booked for the
// requested service, and their vehicle is the same class as the requested tier
// with at least as much passenger and cargo capacity. That is what makes "I want
// an XL (6 seats)" match a 7-seater and reject a 4-seat car.
//
// An empty service and an empty tier mean "no constraint" and keep the previous
// behaviour of every online driver being eligible. A driver with no vehicle on
// file is only excluded once something is actually being asked for: we cannot
// promise a tier we do not know they can serve.
//
// The caller resolves vehicleTypeKey against the catalogue first, so an unknown
// key is a request error there rather than an empty result here.
func (r *DriverRepository) EligibleDriverIDs(ctx context.Context, driverIDs []string, serviceType, vehicleTypeKey string) (map[string]bool, error) {
	eligible := make(map[string]bool, len(driverIDs))
	if len(driverIDs) == 0 {
		return eligible, nil
	}
	rows, err := r.conn.QueryContext(ctx, `
		SELECT d.user_id
		FROM drivers d
		LEFT JOIN vehicle_types v ON v.id = d.vehicle_type_id
		WHERE d.user_id = ANY($1)
		  AND d.status = 'online'
		  AND ($2 = '' OR $2 = ANY(COALESCE(v.services, ARRAY[]::text[])))
		  AND (
			$3 = ''
			OR EXISTS (
				SELECT 1 FROM vehicle_types requested
				WHERE requested.tier_key = $3
				  AND requested.vehicle_class = v.vehicle_class
				  AND requested.passenger_capacity <= v.passenger_capacity
				  AND requested.cargo_capacity_kg <= v.cargo_capacity_kg
			)
		  )
		  -- A driver already carrying a ride or delivery is not a candidate,
		  -- even if the live location index still has them.
		  AND NOT EXISTS (
			SELECT 1 FROM deliveries dl
			WHERE dl.status IN ('assigned', 'picked_up', 'out_for_delivery')
			  AND (dl.driver_id = d.id OR dl.driver_id = d.user_id)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM taxi_trips t
			WHERE t.status IN ('accepted', 'in_transit')
			  AND (t.driver_id = d.id OR t.driver_id = d.user_id)
		  )`, pq.Array(driverIDs), strings.TrimSpace(serviceType), strings.TrimSpace(vehicleTypeKey))
	if err != nil {
		return nil, fmt.Errorf("query eligible drivers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var userID string
		if err := rows.Scan(&userID); err != nil {
			return nil, err
		}
		eligible[userID] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return eligible, nil
}

func (r *DriverRepository) SetDriverStatus(ctx context.Context, userID, status string) error {
	result, err := r.conn.ExecContext(ctx,
		`UPDATE drivers SET status = $1, updated_at = CURRENT_TIMESTAMP WHERE user_id = $2`,
		status, userID,
	)
	if err != nil {
		return fmt.Errorf("update driver availability: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check driver availability update: %w", err)
	}
	if rows == 0 {
		return ErrDriverNotFound
	}
	return nil
}

// UpdateLastLocation records the driver's durable last known position. The
// Redis index holds live presence with a short TTL; this column is what the
// ride request feed and the monolith's nearby queries read, so both writers
// have to keep it current.
func (r *DriverRepository) UpdateLastLocation(ctx context.Context, userID string, latitude, longitude float64) error {
	result, err := r.conn.ExecContext(ctx, `
		UPDATE drivers
		SET last_location = ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography,
		    last_location_at = CURRENT_TIMESTAMP,
		    updated_at = CURRENT_TIMESTAMP
		WHERE user_id = $1`, userID, longitude, latitude)
	if err != nil {
		return fmt.Errorf("update driver last location: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check driver location update: %w", err)
	}
	if rows == 0 {
		return ErrDriverNotFound
	}
	return nil
}
