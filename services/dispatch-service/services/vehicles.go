package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// ErrUnknownVehicleType is returned when a caller names a tier that does not
// exist. Transports map it to 400 / InvalidArgument: a booking must not silently
// fall back to "match anything", which is what the previous lookup did.
var ErrUnknownVehicleType = errors.New("unknown vehicle type")

// ErrVehicleNotForDelivery is returned when the caller names a tier that exists
// but cannot be booked for deliveries (a car, for instance).
var ErrVehicleNotForDelivery = errors.New("vehicle type does not take deliveries")

// ErrVehicleNotForRide is the mirror for a delivery-only tier (a lorry) named
// for a ride. It is a bad request, not a silent "match anything".
var ErrVehicleNotForRide = errors.New("vehicle type does not take rides")

// ErrVehicleCannotServe is returned when an assigned driver's vehicle does not
// meet the booked tier (wrong class or too little capacity). The feed filters
// these out; accepting a stale offer must not bypass that check.
var ErrVehicleCannotServe = errors.New("driver's vehicle cannot serve this job")

// ErrNoVehicleForCargo is returned when nothing in the catalogue can carry the
// load. Like ErrUnknownVehicleType it is a request error, not an empty result:
// a delivery that no vehicle can serve must not be published.
var ErrNoVehicleForCargo = errors.New("no vehicle type can carry that load")

// Vehicle classes. A request is matched to the same class with at least the
// requested capacity, so a bike never serves a car request and a 4-seat car
// never serves an XL request.
const (
	VehicleClassBike   = "BIKE"
	VehicleClassCar    = "CAR"
	VehicleClassPickup = "PICKUP"
	VehicleClassLorry  = "LORRY"
)

// Services a vehicle can be booked for. Stored on vehicle_types.services, so a
// lorry is invisible to the ride request feed.
const (
	ServiceRide     = "ride"
	ServiceDelivery = "delivery"
)

// VehicleType is one bookable tier: the physical kind of vehicle plus what it
// is guaranteed to carry.
type VehicleType struct {
	ID                string
	Key               string
	Name              string
	Class             string
	PassengerCapacity int
	CargoCapacityKg   float64
	Services          []string
}

// Serves reports whether the tier can be booked for a service.
func (v VehicleType) Serves(service string) bool {
	if service == "" {
		return true
	}
	for _, candidate := range v.Services {
		if candidate == service {
			return true
		}
	}
	return false
}

// VehicleLookup resolves a tier from the key a client sent. The finder and the
// ride service both depend on it, so the transports never resolve tiers and the
// two never disagree about what a key means.
type VehicleLookup interface {
	ByKey(ctx context.Context, key string) (VehicleType, error)
}

// VehicleCatalogue is the Postgres-backed tier reference data. The rows are
// seeded by the bootstrap (services/dispatch-service/migrations/003_vehicle_tiers.sql);
// this type only reads them.
type VehicleCatalogue struct {
	db *sql.DB
}

func NewVehicleCatalogue(db *sql.DB) *VehicleCatalogue { return &VehicleCatalogue{db: db} }

const vehicleTypeColumns = `id, tier_key, name, vehicle_class, passenger_capacity, cargo_capacity_kg::float8, services`

func scanVehicleType(row rowScanner) (VehicleType, error) {
	var vehicle VehicleType
	if err := row.Scan(
		&vehicle.ID, &vehicle.Key, &vehicle.Name, &vehicle.Class,
		&vehicle.PassengerCapacity, &vehicle.CargoCapacityKg, pq.Array(&vehicle.Services),
	); err != nil {
		return VehicleType{}, err
	}
	return vehicle, nil
}

// List returns the bookable tiers, cheapest first. A non-empty service narrows
// the result to tiers that can be booked for it.
func (c *VehicleCatalogue) List(ctx context.Context, service string) ([]VehicleType, error) {
	rows, err := c.db.QueryContext(ctx, `
		SELECT `+vehicleTypeColumns+`
		FROM vehicle_types
		WHERE $1 = '' OR $1 = ANY(services)
		ORDER BY display_order ASC, name ASC`, strings.TrimSpace(service))
	if err != nil {
		return nil, fmt.Errorf("list vehicle types: %w", err)
	}
	defer rows.Close()

	vehicles := make([]VehicleType, 0)
	for rows.Next() {
		vehicle, err := scanVehicleType(rows)
		if err != nil {
			return nil, err
		}
		vehicles = append(vehicles, vehicle)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return vehicles, nil
}

// ByKey resolves a tier from the key the client sent. The row id and the display
// name are accepted as well, so a client that only knows the label still works.
func (c *VehicleCatalogue) ByKey(ctx context.Context, key string) (VehicleType, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return VehicleType{}, fmt.Errorf("%w: no tier supplied", ErrUnknownVehicleType)
	}
	vehicle, err := scanVehicleType(c.db.QueryRowContext(ctx, `
		SELECT `+vehicleTypeColumns+`
		FROM vehicle_types
		WHERE tier_key = lower($1) OR id = $1 OR lower(name) = lower($1)`, key))
	if err == sql.ErrNoRows {
		return VehicleType{}, fmt.Errorf("%w: %s", ErrUnknownVehicleType, key)
	}
	if err != nil {
		return VehicleType{}, fmt.Errorf("load vehicle type: %w", err)
	}
	return vehicle, nil
}

// CheapestForCargo returns the cheapest tier that can be booked for the service
// and carry the given weight, so a courier is chosen by the load rather than by
// a hardcoded class. Ordering is by display_order (cheapest first), with the
// name breaking ties so the result is deterministic.
//
// A load no tier can carry is ErrNoVehicleForCargo: publishing an order that no
// vehicle can serve would strand it.
func (c *VehicleCatalogue) CheapestForCargo(ctx context.Context, service string, cargoKg float64) (VehicleType, error) {
	service = strings.TrimSpace(service)
	if service == "" {
		return VehicleType{}, fmt.Errorf("%w: no service supplied", ErrNoVehicleForCargo)
	}
	if cargoKg < 0 {
		cargoKg = 0
	}
	vehicle, err := scanVehicleType(c.db.QueryRowContext(ctx, `
		SELECT `+vehicleTypeColumns+`
		FROM vehicle_types
		WHERE $1 = ANY(services) AND cargo_capacity_kg >= $2
		ORDER BY display_order ASC, name ASC
		LIMIT 1`, service, cargoKg))
	if err == sql.ErrNoRows {
		return VehicleType{}, fmt.Errorf("%w: %.1f kg on %s", ErrNoVehicleForCargo, cargoKg, service)
	}
	if err != nil {
		return VehicleType{}, fmt.Errorf("select vehicle type for cargo: %w", err)
	}
	return vehicle, nil
}

var _ VehicleLookup = (*VehicleCatalogue)(nil)
