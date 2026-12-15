package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

// Ride lifecycle errors. The service layer translates these to gRPC status
// codes (grpcserver) and HTTP statuses (handlers).
var (
	ErrInvalidRide   = errors.New("invalid ride request")
	ErrRideNotFound  = errors.New("ride not found")
	ErrRideState     = errors.New("ride is not in a state that allows this change")
	ErrDriverBusy    = errors.New("driver already has an active ride")
	ErrRiderBusy     = errors.New("rider already has an open ride")
	ErrDriverProfile = errors.New("driver profile not found")
	// ErrRideExpired is returned when a driver accepts after the offer window
	// closed. The reaper cancels the request shortly; refusing here closes the
	// window immediately.
	ErrRideExpired = errors.New("ride request has expired")
	// ErrDriverOffline is returned when a driver who is not online tries to
	// accept an offer. Availability is a precondition, not a hint.
	ErrDriverOffline = errors.New("driver is offline")
)

// Ride statuses, matching the values taxi_trips already uses.
const (
	RideStatusRequested = "requested"
	RideStatusAccepted  = "accepted"
	RideStatusInTransit = "in_transit"
	RideStatusCompleted = "completed"
	RideStatusCancelled = "cancelled"
)

// rideRequestRadiusMeters bounds the driver request feed to the same radius the
// driver search uses.
const rideRequestRadiusMeters = 5000

// ridePresenceWindow is how long a driver's durable location is trusted for the
// feed. The live Redis index has a shorter TTL; this is the fallback for the
// request feed, which reads Postgres. A driver who stops reporting drops out
// instead of being offered jobs from where they were an hour ago.
const ridePresenceWindow = 10 * time.Minute

// rideLegSpeedKmH is the fallback speed used when OSRM is not configured or
// cannot answer. A routed leg replaces both the distance and this estimate.
const rideLegSpeedKmH = 28.0

// Unique index names from migrations/002_ride_lifecycle.sql. They are how a lost
// race is attributed to the right side of the reservation.
const (
	activeDriverIndex = "taxi_trips_active_driver_idx"
	activeRiderIndex  = "taxi_trips_active_rider_idx"
)

// RidePolicy bounds an offer: how long it stays in the feed, and how long an
// accepted trip may sit unstarted before the reaper releases the driver and
// re-offers it. The defaults live here so transports, tests and the reaper
// agree; main can override them from config.
type RidePolicy struct {
	RequestTTL time.Duration
	AcceptTTL  time.Duration
}

func DefaultRidePolicy() RidePolicy {
	return RidePolicy{RequestTTL: 15 * time.Minute, AcceptTTL: 10 * time.Minute}
}

// Trip is one taxi ride.
type Trip struct {
	ID     string
	Status string
	// DriverID is the driver's user id, matching the dispatch.Trip contract.
	// The drivers row id never leaves the service.
	DriverID    string
	DriverName  string
	TotalAmount string
	Currency    string
	// VehicleType is the tier key the rider asked for, empty when they did not
	// choose one. It is what the driver request feed is filtered on.
	VehicleType string
	Pickup      Location
	Dropoff     Location
	// DistanceKm and DurationMinutes are the server-priced leg. They are 0 for
	// legacy rows created before the fare was computed server-side.
	DistanceKm      float64
	DurationMinutes float64
	// DistanceMeters is the requesting driver's distance to the pickup; it is
	// only set on the driver request feed.
	DistanceMeters float64
	// ETAMinutes is the assigned driver's estimated time to the pickup (or to
	// the dropoff once in transit). It is 0 when no driver location is known.
	ETAMinutes float64
	// Polyline is the encoded road geometry returned by the router when the
	// ride is created. It is not persisted; later reads leave it empty.
	Polyline    string
	ExpiresAt   time.Time
	CreatedAt   time.Time
	AcceptedAt  *time.Time
	StartedAt   *time.Time
	CompletedAt *time.Time
	CancelledAt *time.Time
	// CancelledBy is the user id that withdrew the trip, or "system" when the
	// offer expired. CancelReason is the optional free-text reason.
	CancelledBy  string
	CancelReason string
}

// NewRide is the input for CreateTrip. Amount and Currency are accepted for
// compatibility with older clients but are deliberately ignored: the fare is
// computed server-side from the leg and the selected tier.
type NewRide struct {
	Pickup   Location
	Dropoff  Location
	Amount   float64
	Currency string
	// VehicleType is the tier key the rider chose. Empty means "no preference":
	// any ride tier may accept, and the fare is quoted at the economy rate.
	VehicleType string
}

// RideService owns the taxi_trips lifecycle: creation, the driver request feed,
// and the accepted/in_transit/completed transitions.
//
// Every write runs in a transaction that sets the RLS session context, so the
// service keeps working if BYPASSRLS is dropped later (see infra/db/OWNERSHIP.md).
type RideService struct {
	db           *sql.DB
	vehicles     VehicleLookup
	policy       RidePolicy
	router       Router
	reservations ReservationStore
	surge        SurgeIndex
	offers       RideOfferNotifier
}

func NewRideService(db *sql.DB, vehicles VehicleLookup, policy ...RidePolicy) *RideService {
	applied := DefaultRidePolicy()
	if len(policy) > 0 {
		if policy[0].RequestTTL > 0 {
			applied.RequestTTL = policy[0].RequestTTL
		}
		if policy[0].AcceptTTL > 0 {
			applied.AcceptTTL = policy[0].AcceptTTL
		}
	}
	return &RideService{db: db, vehicles: vehicles, policy: applied}
}

// WithRouter makes trip creation price the actual road leg and return its
// polyline. When the router is nil or cannot answer, the straight-line leg is
// used, so ride creation never depends on the routing provider being up.
func (s *RideService) WithRouter(router Router) *RideService {
	s.router = router
	return s
}

// WithReservations adds the Redis accept reservation. It is optional so unit
// tests and single-process development can run without it; Postgres remains the
// final authority either way.
func (s *RideService) WithReservations(store ReservationStore) *RideService {
	s.reservations = store
	return s
}

// WithSurge adds the live H3-zone demand multiplier. It is optional; without
// it rides keep the deterministic time-of-day peak only.
func (s *RideService) WithSurge(index SurgeIndex) *RideService {
	s.surge = index
	return s
}

// WithOfferNotifier pushes a new ride to eligible drivers over Redis Pub/Sub.
// The polled request feed remains the source of truth when a push is dropped.
func (s *RideService) WithOfferNotifier(notifier RideOfferNotifier) *RideService {
	s.offers = notifier
	return s
}

// surgeMultiplier resolves the live zone multiplier and fails open to 1.0.
// A surge provider outage must not block a booking or silently discount one.
func (s *RideService) surgeMultiplier(ctx context.Context, pickup Location) float64 {
	if s.surge == nil {
		return 1
	}
	lookupCtx, cancel := context.WithTimeout(ctx, surgeLookupTimeout)
	defer cancel()
	multiplier, err := s.surge.Multiplier(lookupCtx, pickup)
	if err != nil {
		log.Printf("dispatch surge unavailable for pickup: %v", err)
		return 1
	}
	if multiplier < 1 {
		return 1
	}
	if multiplier > surgeMaxMultiplier {
		return surgeMaxMultiplier
	}
	return multiplier
}

// recordRideDemand adds a committed open request to its pickup cell. It uses a
// short background context so a slow Redis instance cannot hold the HTTP
// response open after the booking has already been accepted.
func (s *RideService) recordRideDemand(ctx context.Context, tripID string, pickup Location) {
	if s.surge == nil || strings.TrimSpace(tripID) == "" {
		return
	}
	demandCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.surge.RecordDemand(demandCtx, tripID, pickup); err != nil {
		log.Printf("record dispatch surge demand for trip %s: %v", tripID, err)
	}
}

func (s *RideService) releaseRideDemand(ctx context.Context, tripID string) {
	if s.surge == nil || strings.TrimSpace(tripID) == "" {
		return
	}
	demandCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.surge.ReleaseDemand(demandCtx, tripID); err != nil {
		log.Printf("release dispatch surge demand for trip %s: %v", tripID, err)
	}
}

func (s *RideService) notifyRideOffer(ctx context.Context, trip Trip) {
	if s.offers == nil {
		return
	}
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.offers.NotifyRideOffer(notifyCtx, trip); err != nil {
		log.Printf("notify ride offer for trip %s: %v", trip.ID, err)
	}
}

// tripSelect reads a trip together with its assigned driver and the tier the
// rider asked for. The driver join tolerates the legacy rows where driver_id
// held a user id, so old trips still resolve.
const tripSelect = `
	SELECT t.id, t.status,
	       COALESCE(d.user_id, t.driver_id, '') AS driver_user_id,
	       COALESCE(d.name, '') AS driver_name,
	       COALESCE(v.tier_key, '') AS vehicle_type,
	       t.total_amount::text, t.currency,
	       ST_Y(t.pickup_location::geometry) AS pickup_lat,
	       ST_X(t.pickup_location::geometry) AS pickup_lng,
	       ST_Y(t.dropoff_location::geometry) AS dropoff_lat,
	       ST_X(t.dropoff_location::geometry) AS dropoff_lng,
	       t.created_at, t.accepted_at, t.started_at, t.completed_at,
	       COALESCE(t.distance_km, 0)::float8, COALESCE(t.duration_minutes, 0)::float8,
	       t.expires_at, t.cancelled_at,
	       COALESCE(t.cancelled_by, ''), COALESCE(t.cancel_reason, ''),
	       CASE
	           WHEN d.last_location IS NULL THEN 0
	           WHEN t.status = 'in_transit' THEN ST_Distance(t.dropoff_location, d.last_location) / 500.0
	           ELSE ST_Distance(t.pickup_location, d.last_location) / 500.0
	       END AS eta_minutes
	FROM taxi_trips t
	LEFT JOIN drivers d ON d.id = t.driver_id OR d.user_id = t.driver_id
	LEFT JOIN vehicle_types v ON v.id = t.vehicle_type_id`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTrip(row rowScanner) (Trip, error) {
	var trip Trip
	var acceptedAt, startedAt, completedAt, cancelledAt sql.NullTime
	if err := row.Scan(
		&trip.ID, &trip.Status, &trip.DriverID, &trip.DriverName,
		&trip.VehicleType,
		&trip.TotalAmount, &trip.Currency,
		&trip.Pickup.Latitude, &trip.Pickup.Longitude,
		&trip.Dropoff.Latitude, &trip.Dropoff.Longitude,
		&trip.CreatedAt, &acceptedAt, &startedAt, &completedAt,
		&trip.DistanceKm, &trip.DurationMinutes,
		&trip.ExpiresAt, &cancelledAt,
		&trip.CancelledBy, &trip.CancelReason,
		&trip.ETAMinutes,
	); err != nil {
		return Trip{}, err
	}
	trip.AcceptedAt = nullableTime(acceptedAt)
	trip.StartedAt = nullableTime(startedAt)
	trip.CompletedAt = nullableTime(completedAt)
	trip.CancelledAt = nullableTime(cancelledAt)
	trip.ETAMinutes = math.Round(trip.ETAMinutes*10) / 10
	return trip, nil
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	return &value.Time
}

// uniqueViolationOn reports whether err is a unique violation of index.
func uniqueViolationOn(err error, index string) bool {
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) || pqErr.Code != "23505" {
		return false
	}
	return pqErr.Constraint == index
}

// CreateTrip publishes a ride request for the caller. It fails with
// ErrRiderBusy when the rider already holds an open ride. The fare is computed
// from the pickup -> dropoff leg and the selected tier; the client cannot name
// its own price.
func (s *RideService) CreateTrip(ctx context.Context, userID string, ride NewRide) (Trip, error) {
	if strings.TrimSpace(userID) == "" {
		return Trip{}, ErrInvalidRide
	}
	if err := validateRideLocation(ride.Pickup); err != nil {
		return Trip{}, err
	}
	if err := validateRideLocation(ride.Dropoff); err != nil {
		return Trip{}, err
	}

	// Resolve the rider's choice before opening the transaction. An unknown or
	// non-ride tier is a bad request, not a ride with no preference. With no
	// choice, price at economy but leave the tier open so any ride vehicle can
	// accept; a motorbike should not be excluded because the rider was flexible.
	var vehicleTypeID *string
	vehicleTypeKey := ""
	pricingKey := "economy"
	if requested := strings.TrimSpace(ride.VehicleType); requested != "" {
		vehicle, err := s.vehicles.ByKey(ctx, requested)
		if err != nil {
			return Trip{}, err
		}
		if !vehicle.Serves(ServiceRide) {
			return Trip{}, fmt.Errorf("%w: %s", ErrVehicleNotForRide, vehicle.Key)
		}
		vehicleTypeID, vehicleTypeKey, pricingKey = &vehicle.ID, vehicle.Key, vehicle.Key
	}

	distanceKm, durationMinutes, polyline := routeLeg(ctx, s.router, ride.Pickup, ride.Dropoff, rideLegSpeedKmH)
	_, breakdown, err := EstimateRideFare(RideFareRequest{
		TierKey:         pricingKey,
		DistanceKm:      distanceKm,
		DurationMinutes: durationMinutes,
		SurgeMultiplier: s.surgeMultiplier(ctx, ride.Pickup),
		At:              time.Now(),
	})
	if err != nil {
		return Trip{}, err
	}
	amount := strconv.FormatFloat(breakdown.TotalFare, 'f', 2, 64)
	currency := "KES"

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Trip{}, fmt.Errorf("begin ride request: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, userID, "user"); err != nil {
		return Trip{}, err
	}

	trip := Trip{
		Status:          RideStatusRequested,
		Currency:        currency,
		Pickup:          ride.Pickup,
		Dropoff:         ride.Dropoff,
		VehicleType:     vehicleTypeKey,
		DistanceKm:      distanceKm,
		DurationMinutes: durationMinutes,
		Polyline:        polyline,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO taxi_trips (
		    user_id, pickup_location, dropoff_location, total_amount, currency, status,
		    vehicle_type_id, distance_km, duration_minutes, expires_at)
		VALUES ($1,
		        ST_SetSRID(ST_MakePoint($2, $3), 4326)::geography,
		        ST_SetSRID(ST_MakePoint($4, $5), 4326)::geography,
		        $6::numeric, $7, 'requested', $8, $9, $10,
		        CURRENT_TIMESTAMP + make_interval(secs => $11))
		RETURNING id, total_amount::text, created_at, expires_at`,
		userID, ride.Pickup.Longitude, ride.Pickup.Latitude,
		ride.Dropoff.Longitude, ride.Dropoff.Latitude,
		amount, currency, vehicleTypeID, distanceKm, durationMinutes,
		int(s.policy.RequestTTL.Seconds()),
	).Scan(&trip.ID, &trip.TotalAmount, &trip.CreatedAt, &trip.ExpiresAt)
	if err != nil {
		if uniqueViolationOn(err, activeRiderIndex) {
			return Trip{}, ErrRiderBusy
		}
		return Trip{}, fmt.Errorf("create ride request: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Trip{}, fmt.Errorf("commit ride request: %w", err)
	}
	// The request is now visible to drivers, so it becomes demand in its pickup
	// cell. This is deliberately best-effort: a Redis outage must not roll back
	// a booking that Postgres already accepted.
	s.recordRideDemand(ctx, trip.ID, ride.Pickup)
	s.notifyRideOffer(ctx, trip)
	return trip, nil
}

// ListRideRequests returns open ride requests near the caller's last known
// location, nearest first. Driver-only.
func (s *RideService) ListRideRequests(ctx context.Context, driverUserID string, limit int) ([]Trip, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin ride request feed: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, driverUserID, "driver"); err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT t.id, t.status, COALESCE(requested.tier_key, ''), t.total_amount::text, t.currency,
		       ST_Y(t.pickup_location::geometry), ST_X(t.pickup_location::geometry),
		       ST_Y(t.dropoff_location::geometry), ST_X(t.dropoff_location::geometry),
		       t.created_at,
		       ST_Distance(t.pickup_location, d.last_location) AS distance_meters,
		       COALESCE(t.distance_km, 0)::float8, COALESCE(t.duration_minutes, 0)::float8,
		       t.expires_at
		FROM taxi_trips t
		JOIN drivers d ON d.user_id = $1
		              AND d.last_location IS NOT NULL
		              AND d.status = 'online'
		              AND d.last_location_at > CURRENT_TIMESTAMP - make_interval(secs => $4)
		LEFT JOIN vehicle_types mine ON mine.id = d.vehicle_type_id
		LEFT JOIN vehicle_types requested ON requested.id = t.vehicle_type_id
		WHERE t.status = 'requested'
		  -- An expired request is no longer an offer, even before the reaper
		  -- has had a chance to cancel it.
		  AND t.expires_at > CURRENT_TIMESTAMP
		  AND ST_DWithin(t.pickup_location, d.last_location, $2)
		  -- Only show requests this driver's vehicle can actually serve. A
		  -- request with no tier is open to everyone; one with a tier needs the
		  -- same class with at least as much capacity.
		  AND (
			t.vehicle_type_id IS NULL
			OR (mine.id IS NOT NULL
			    AND requested.vehicle_class = mine.vehicle_class
			    AND requested.passenger_capacity <= mine.passenger_capacity
			    AND requested.cargo_capacity_kg <= mine.cargo_capacity_kg)
		  )
		  -- A lorry or pickup drives deliveries, so ride requests never reach it.
		  AND (mine.id IS NULL OR 'ride' = ANY(mine.services))
		  -- A driver who passed on this offer is not shown it again.
		  AND NOT EXISTS (
			SELECT 1 FROM ride_declines declined
			WHERE declined.trip_id = t.id AND declined.driver_user_id = $1
		  )
		  -- A driver already carrying a ride or a delivery must not see new work.
		  AND NOT EXISTS (
			SELECT 1 FROM taxi_trips active
			WHERE active.status IN ('accepted', 'in_transit')
			  AND (active.driver_id = d.id OR active.driver_id = d.user_id)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM deliveries active
			WHERE active.status IN ('assigned', 'picked_up', 'out_for_delivery')
			  AND (active.driver_id = d.id OR active.driver_id = d.user_id)
		  )
		ORDER BY distance_meters ASC, t.created_at ASC
		LIMIT $3`, driverUserID, rideRequestRadiusMeters, limit, int(ridePresenceWindow.Seconds()))
	if err != nil {
		return nil, fmt.Errorf("query ride requests: %w", err)
	}
	defer rows.Close()

	requests := make([]Trip, 0)
	for rows.Next() {
		var trip Trip
		if err := rows.Scan(
			&trip.ID, &trip.Status, &trip.VehicleType, &trip.TotalAmount, &trip.Currency,
			&trip.Pickup.Latitude, &trip.Pickup.Longitude,
			&trip.Dropoff.Latitude, &trip.Dropoff.Longitude,
			&trip.CreatedAt, &trip.DistanceMeters,
			&trip.DistanceKm, &trip.DurationMinutes, &trip.ExpiresAt,
		); err != nil {
			return nil, err
		}
		requests = append(requests, trip)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit ride request feed: %w", err)
	}
	return requests, nil
}

// AcceptTrip reserves the caller for a requested trip. Concurrent accepts of the
// same trip, or by a driver who is already riding, resolve to ErrRideState or
// ErrDriverBusy.
func (s *RideService) AcceptTrip(ctx context.Context, driverUserID, tripID string) (Trip, error) {
	driverUserID = strings.TrimSpace(driverUserID)
	tripID = strings.TrimSpace(tripID)
	if driverUserID == "" || tripID == "" {
		return Trip{}, ErrInvalidRide
	}
	release, err := reserveAcceptance(ctx, s.reservations, ReservationKindRide, tripID, driverUserID)
	if err != nil {
		if errors.Is(err, ErrReservationDriverBusy) {
			return Trip{}, ErrDriverBusy
		}
		return Trip{}, ErrRideState
	}
	defer release()

	trip, err := s.transition(ctx, transitionRequest{
		callerID:     driverUserID,
		tripID:       tripID,
		role:         "driver",
		fromStatuses: []string{RideStatusRequested},
		toStatus:     RideStatusAccepted,
		assignDriver: true,
	})
	if err != nil {
		return Trip{}, err
	}
	// The offer is no longer waiting for a driver, so it stops contributing to
	// zone demand. The operation is idempotent for a replayed accept.
	s.releaseRideDemand(ctx, trip.ID)
	return trip, nil
}

// StartTrip moves an accepted trip to in_transit. Driver-only.
func (s *RideService) StartTrip(ctx context.Context, driverUserID, tripID string) (Trip, error) {
	return s.transition(ctx, transitionRequest{
		callerID:     driverUserID,
		tripID:       tripID,
		role:         "driver",
		fromStatuses: []string{RideStatusAccepted},
		toStatus:     RideStatusInTransit,
		mustBeDriver: true,
	})
}

// CompleteTrip closes an in_transit trip. Driver-only.
func (s *RideService) CompleteTrip(ctx context.Context, driverUserID, tripID string) (Trip, error) {
	return s.transition(ctx, transitionRequest{
		callerID:     driverUserID,
		tripID:       tripID,
		role:         "driver",
		fromStatuses: []string{RideStatusInTransit},
		toStatus:     RideStatusCompleted,
		mustBeDriver: true,
	})
}

// CancelTrip withdraws an open trip. Either party may cancel while the ride has
// not completed. The reason is stored for support and disputes; an empty reason
// is allowed.
func (s *RideService) CancelTrip(ctx context.Context, callerID, tripID, reason string) (Trip, error) {
	trip, err := s.transition(ctx, transitionRequest{
		callerID:     callerID,
		tripID:       tripID,
		role:         "user",
		fromStatuses: []string{RideStatusRequested, RideStatusAccepted},
		toStatus:     RideStatusCancelled,
		eitherParty:  true,
		cancelReason: reason,
	})
	if err != nil {
		return Trip{}, err
	}
	// A cancelled request no longer needs a driver. If it had already been
	// accepted this is a no-op, because the accept path released it first.
	s.releaseRideDemand(ctx, trip.ID)
	return trip, nil
}

// DeclineTrip records that a driver passed on an offer. The trip stays open to
// other drivers and disappears from this driver's feed. Declining the same offer
// twice is harmless.
func (s *RideService) DeclineTrip(ctx context.Context, driverUserID, tripID, reason string) error {
	tripID = strings.TrimSpace(tripID)
	if tripID == "" || strings.TrimSpace(driverUserID) == "" {
		return ErrInvalidRide
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin ride decline: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, driverUserID, "driver"); err != nil {
		return err
	}

	var status string
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT status, expires_at FROM taxi_trips WHERE id = $1 FOR UPDATE`, tripID,
	).Scan(&status, &expiresAt)
	if err == sql.ErrNoRows {
		return ErrRideNotFound
	}
	if err != nil {
		return fmt.Errorf("load ride: %w", err)
	}
	if status != RideStatusRequested {
		return ErrRideState
	}
	if !expiresAt.After(time.Now()) {
		return ErrRideExpired
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO ride_declines (trip_id, driver_user_id, reason)
		VALUES ($1, $2, $3)
		ON CONFLICT (trip_id, driver_user_id) DO NOTHING`,
		tripID, driverUserID, reason); err != nil {
		return fmt.Errorf("record ride decline: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit ride decline: %w", err)
	}
	return nil
}

type transitionRequest struct {
	callerID     string
	tripID       string
	role         string
	fromStatuses []string
	toStatus     string
	// assignDriver stores the caller's drivers row id on the trip.
	assignDriver bool
	// mustBeDriver requires the caller to be the trip's assigned driver.
	mustBeDriver bool
	// eitherParty allows the rider or the assigned driver.
	eitherParty bool
	// cancelReason is stored when toStatus is cancelled.
	cancelReason string
}

// transition applies one ride state change under a row lock, so two callers
// cannot both observe the same source status.
func (s *RideService) transition(ctx context.Context, req transitionRequest) (Trip, error) {
	tripID := strings.TrimSpace(req.tripID)
	if tripID == "" || strings.TrimSpace(req.callerID) == "" {
		return Trip{}, ErrInvalidRide
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Trip{}, fmt.Errorf("begin ride transition: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, req.callerID, req.role); err != nil {
		return Trip{}, err
	}

	// Lock the trip so the status read and the update cannot interleave.
	var status, riderID string
	var driverID sql.NullString
	var expiresAt time.Time
	err = tx.QueryRowContext(ctx,
		`SELECT status, user_id, driver_id, expires_at FROM taxi_trips WHERE id = $1 FOR UPDATE`, tripID,
	).Scan(&status, &riderID, &driverID, &expiresAt)
	if err == sql.ErrNoRows {
		return Trip{}, ErrRideNotFound
	}
	if err != nil {
		return Trip{}, fmt.Errorf("load ride: %w", err)
	}

	needsDriverRow := req.assignDriver || req.mustBeDriver || req.eitherParty
	var driverRowID string
	if needsDriverRow {
		driverRowID, err = driverRowForTx(ctx, tx, req.callerID)
		if err != nil {
			return Trip{}, err
		}
	}

	// Assigning needs a driver row but not ownership: the trip is unclaimed, so
	// any driver may accept it. Acting on an assigned trip needs ownership.
	if req.assignDriver && driverRowID == "" {
		return Trip{}, ErrDriverProfile
	}
	if req.mustBeDriver {
		if driverRowID == "" {
			return Trip{}, ErrDriverProfile
		}
		if !driverOwnsTrip(driverID.String, driverRowID, req.callerID) {
			return Trip{}, ErrRideNotFound
		}
	}
	if req.eitherParty && riderID != req.callerID && !driverOwnsTrip(driverID.String, driverRowID, req.callerID) {
		// Do not reveal that someone else's ride exists.
		return Trip{}, ErrRideNotFound
	}

	if !containsStatus(req.fromStatuses, status) {
		return Trip{}, ErrRideState
	}

	// An offer that has aged out cannot be accepted. The reaper will cancel it
	// shortly; refusing here closes the window immediately.
	if req.toStatus == RideStatusAccepted && !expiresAt.After(time.Now()) {
		return Trip{}, ErrRideExpired
	}

	// Tell a driver who is already carrying a ride or delivery before the
	// unique index fires. The per-table indexes are the real guarantee; the
	// shared check also covers the cross-table case.
	if req.assignDriver {
		online, err := driverIsOnlineTx(ctx, tx, driverRowID)
		if err != nil {
			return Trip{}, err
		}
		if !online {
			return Trip{}, ErrDriverOffline
		}
		if err := validateRideTierTx(ctx, tx, tripID, driverRowID); err != nil {
			return Trip{}, err
		}
		busy, err := driverIsBusy(ctx, tx, driverRowID, req.callerID)
		if err != nil {
			return Trip{}, err
		}
		if busy {
			return Trip{}, ErrDriverBusy
		}
	}

	reason := strings.TrimSpace(req.cancelReason)
	if len(reason) > 200 {
		reason = reason[:200]
	}

	// Unqualified columns in the SET expressions are the pre-update values, so
	// each transition only stamps its own timestamp.
	if _, err := tx.ExecContext(ctx, `
		UPDATE taxi_trips
		SET status = $2,
		    driver_id = CASE WHEN $3 THEN $4::text ELSE driver_id END,
		    accepted_at = CASE WHEN $2 = 'accepted' THEN CURRENT_TIMESTAMP ELSE accepted_at END,
		    started_at = CASE WHEN $2 = 'in_transit' THEN CURRENT_TIMESTAMP ELSE started_at END,
		    completed_at = CASE WHEN $2 = 'completed' THEN CURRENT_TIMESTAMP ELSE completed_at END,
		    cancelled_at = CASE WHEN $2 = 'cancelled' THEN CURRENT_TIMESTAMP ELSE cancelled_at END,
		    cancelled_by = CASE WHEN $2 = 'cancelled' THEN $5::text ELSE cancelled_by END,
		    cancel_reason = CASE WHEN $2 = 'cancelled' THEN $6::text ELSE cancel_reason END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`,
		tripID, req.toStatus, req.assignDriver, driverRowID, req.callerID, reason,
	); err != nil {
		if uniqueViolationOn(err, activeDriverIndex) {
			return Trip{}, ErrDriverBusy
		}
		if uniqueViolationOn(err, activeRiderIndex) {
			return Trip{}, ErrRiderBusy
		}
		return Trip{}, fmt.Errorf("update ride status: %w", err)
	}

	trip, err := scanTrip(tx.QueryRowContext(ctx, tripSelect+` WHERE t.id = $1`, tripID))
	if err != nil {
		return Trip{}, fmt.Errorf("reload ride: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Trip{}, fmt.Errorf("commit ride transition: %w", err)
	}
	return trip, nil
}

// driverOwnsTrip reports whether the driver_id stored on the row belongs to the
// caller. Legacy rows may hold the caller's user id directly.
func driverOwnsTrip(storedDriverID, driverRowID, callerID string) bool {
	if storedDriverID == "" {
		return false
	}
	if driverRowID != "" && storedDriverID == driverRowID {
		return true
	}
	return storedDriverID == callerID
}

// driverRowForTx resolves the caller's drivers row id, or "" when they have no
// driver profile.
func driverRowForTx(ctx context.Context, tx *sql.Tx, userID string) (string, error) {
	var driverRowID string
	err := tx.QueryRowContext(ctx, `SELECT id FROM drivers WHERE user_id = $1`, userID).Scan(&driverRowID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("load driver profile: %w", err)
	}
	return driverRowID, nil
}

// driverIsOnlineTx reports whether the driver row is currently accepting work.
func driverIsOnlineTx(ctx context.Context, tx *sql.Tx, driverRowID string) (bool, error) {
	if driverRowID == "" {
		return false, nil
	}
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM drivers WHERE id = $1`, driverRowID).Scan(&status)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load driver availability: %w", err)
	}
	return status == "online", nil
}

// validateRideTierTx re-checks the trip's booked tier against the driver's
// vehicle. The feed already filters, but a stale offer or a vehicle change
// between feed and accept must not let the wrong vehicle take the ride.
func validateRideTierTx(ctx context.Context, tx *sql.Tx, tripID, driverRowID string) error {
	var requestedClass, mineClass sql.NullString
	var requestedSeats, mineSeats sql.NullInt64
	var requestedCargo, mineCargo sql.NullFloat64
	var mineServices pq.StringArray
	err := tx.QueryRowContext(ctx, `
		SELECT requested.vehicle_class, requested.passenger_capacity, requested.cargo_capacity_kg,
		       mine.vehicle_class, mine.passenger_capacity, mine.cargo_capacity_kg,
		       COALESCE(mine.services, ARRAY[]::text[])
		FROM taxi_trips t
		LEFT JOIN vehicle_types requested ON requested.id = t.vehicle_type_id
		LEFT JOIN drivers d ON d.id = $2
		LEFT JOIN vehicle_types mine ON mine.id = d.vehicle_type_id
		WHERE t.id = $1`, tripID, driverRowID,
	).Scan(&requestedClass, &requestedSeats, &requestedCargo,
		&mineClass, &mineSeats, &mineCargo, &mineServices)
	if err != nil {
		return fmt.Errorf("load ride tier: %w", err)
	}
	// No tier preference means any ride vehicle is acceptable.
	if !requestedClass.Valid {
		return nil
	}
	if !mineClass.Valid || !containsText(mineServices, ServiceRide) {
		return ErrVehicleCannotServe
	}
	if requestedClass.String != mineClass.String ||
		requestedSeats.Int64 > mineSeats.Int64 ||
		requestedCargo.Float64 > mineCargo.Float64 {
		return ErrVehicleCannotServe
	}
	return nil
}

// ExpireStale closes requests that aged out and releases accepted trips whose
// driver never started. It is safe to run from every replica: rows are locked
// with SKIP LOCKED and both updates are idempotent.
func (s *RideService) ExpireStale(ctx context.Context) (expired, reopened int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("begin ride reaper: %w", err)
	}
	defer tx.Rollback()

	expiredIDs := make([]string, 0)
	rows, err := tx.QueryContext(ctx, `
		UPDATE taxi_trips
		SET status = 'cancelled',
		    cancelled_at = CURRENT_TIMESTAMP,
		    cancelled_by = 'system',
		    cancel_reason = 'offer expired',
		    updated_at = CURRENT_TIMESTAMP
		WHERE id IN (
			SELECT id FROM taxi_trips
			WHERE status = 'requested' AND expires_at <= CURRENT_TIMESTAMP
			ORDER BY expires_at
			LIMIT 100
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id`)
	if err != nil {
		return 0, 0, fmt.Errorf("expire ride requests: %w", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("read expired ride request: %w", err)
		}
		expiredIDs = append(expiredIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, fmt.Errorf("iterate expired ride requests: %w", err)
	}
	rows.Close()

	type reopenedRide struct {
		id     string
		pickup Location
	}
	reopenedRides := make([]reopenedRide, 0)
	rows, err = tx.QueryContext(ctx, `
		UPDATE taxi_trips
		SET status = 'requested',
		    driver_id = NULL,
		    accepted_at = NULL,
		    expires_at = CURRENT_TIMESTAMP + make_interval(secs => $1),
		    updated_at = CURRENT_TIMESTAMP
		WHERE id IN (
			SELECT id FROM taxi_trips
			WHERE status = 'accepted' AND accepted_at IS NOT NULL
			  AND accepted_at <= CURRENT_TIMESTAMP - make_interval(secs => $2)
			ORDER BY accepted_at
			LIMIT 100
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id,
		          ST_Y(pickup_location::geometry),
		          ST_X(pickup_location::geometry)`,
		int(s.policy.RequestTTL.Seconds()), int(s.policy.AcceptTTL.Seconds()))
	if err != nil {
		return 0, 0, fmt.Errorf("re-open stale ride accepts: %w", err)
	}
	for rows.Next() {
		var ride reopenedRide
		if err := rows.Scan(&ride.id, &ride.pickup.Latitude, &ride.pickup.Longitude); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("read re-opened ride accept: %w", err)
		}
		reopenedRides = append(reopenedRides, ride)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, fmt.Errorf("iterate re-opened ride accepts: %w", err)
	}
	rows.Close()

	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("commit ride reaper: %w", err)
	}
	for _, id := range expiredIDs {
		s.releaseRideDemand(ctx, id)
	}
	for _, ride := range reopenedRides {
		s.recordRideDemand(ctx, ride.id, ride.pickup)
	}
	return len(expiredIDs), len(reopenedRides), nil
}

// GetTrip returns a trip the caller is party to. Riders and drivers both read
// it; anyone else gets ErrRideNotFound so the endpoint cannot probe trip ids.
func (s *RideService) GetTrip(ctx context.Context, callerID, tripID string) (Trip, error) {
	tripID = strings.TrimSpace(tripID)
	if tripID == "" {
		return Trip{}, ErrInvalidRide
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Trip{}, fmt.Errorf("begin ride read: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, callerID, "user"); err != nil {
		return Trip{}, err
	}

	trip, err := scanTrip(tx.QueryRowContext(ctx, tripSelect+`
		WHERE t.id = $1 AND (t.user_id = $2 OR d.user_id = $2 OR t.driver_id = $2)`,
		tripID, callerID))
	if err == sql.ErrNoRows {
		return Trip{}, ErrRideNotFound
	}
	if err != nil {
		return Trip{}, fmt.Errorf("load ride: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Trip{}, fmt.Errorf("commit ride read: %w", err)
	}
	return trip, nil
}

// ListRideHistory returns the caller's completed rides, newest first.
func (s *RideService) ListRideHistory(ctx context.Context, userID string, limit int) ([]Trip, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin ride history: %w", err)
	}
	defer tx.Rollback()
	if err := setRideContext(ctx, tx, userID, "user"); err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, tripSelect+`
		WHERE t.user_id = $1 AND t.status = 'completed'
		ORDER BY t.completed_at DESC NULLS LAST, t.created_at DESC
		LIMIT $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("query ride history: %w", err)
	}
	defer rows.Close()

	trips := make([]Trip, 0)
	for rows.Next() {
		trip, err := scanTrip(rows)
		if err != nil {
			return nil, err
		}
		trips = append(trips, trip)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit ride history: %w", err)
	}
	return trips, nil
}

func setRideContext(ctx context.Context, tx *sql.Tx, userID, role string) error {
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_user_id', $1, true)", userID); err != nil {
		return fmt.Errorf("set ride access context: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_user_roles', $1, true)", role); err != nil {
		return fmt.Errorf("set ride role context: %w", err)
	}
	return nil
}

// validateRideLocation rejects coordinates that cannot be a real point. Presence
// (non-zero) is enforced at the API boundary, matching the other dispatch reads.
func validateRideLocation(location Location) error {
	if math.IsNaN(location.Latitude) || math.IsInf(location.Latitude, 0) || location.Latitude < -90 || location.Latitude > 90 {
		return fmt.Errorf("%w: lat must be between -90 and 90", ErrInvalidRide)
	}
	if math.IsNaN(location.Longitude) || math.IsInf(location.Longitude, 0) || location.Longitude < -180 || location.Longitude > 180 {
		return fmt.Errorf("%w: lng must be between -180 and 180", ErrInvalidRide)
	}
	return nil
}

func containsStatus(statuses []string, status string) bool {
	for _, candidate := range statuses {
		if candidate == status {
			return true
		}
	}
	return false
}
