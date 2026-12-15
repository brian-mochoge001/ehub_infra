package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/lib/pq"
)

// Delivery lifecycle errors. The service layer translates these to gRPC status
// codes (grpcserver) and HTTP statuses (handlers).
var (
	ErrInvalidDelivery      = errors.New("invalid delivery request")
	ErrDeliveryNotFound     = errors.New("delivery not found")
	ErrDeliveryState        = errors.New("delivery is not in a state that allows this change")
	ErrCourierBusy          = errors.New("driver already has an active delivery")
	ErrOrderNotDispatchable = errors.New("order is not available for dispatch")
	ErrNoEligibleCouriers   = errors.New("no eligible nearby couriers")
	// ErrVendorNotReady is returned when a courier tries to collect a basket the
	// merchant has not yet marked ready. It is a conflict, not a bad request: the
	// action is valid, just not yet.
	ErrVendorNotReady = errors.New("merchant has not marked the order ready for pickup")
	// ErrDeliveryExpired is returned when a courier accepts a request after its
	// offer window has closed. The request is withdrawn; the sub-order can be
	// re-published.
	ErrDeliveryExpired = errors.New("delivery request has expired")
)

// DeliveryPolicy bounds an offer: how long it stays in the feed, and how long an
// accepted delivery may sit without being collected before the reaper releases
// the courier and re-offers it. The defaults live here so transports, tests and
// the reaper agree; main can override them from config.
type DeliveryPolicy struct {
	RequestTTL time.Duration
	AcceptTTL  time.Duration
	// AutoConfirmTTL is how long a soft-completed (delivered) order waits for the
	// customer's confirmation before the reaper confirms it on their behalf. The
	// dropoff photo is the evidence; this only closes an abandoned prompt.
	AutoConfirmTTL time.Duration
}

func DefaultDeliveryPolicy() DeliveryPolicy {
	return DeliveryPolicy{
		RequestTTL:     15 * time.Minute,
		AcceptTTL:      10 * time.Minute,
		AutoConfirmTTL: 24 * time.Hour,
	}
}

// Delivery statuses. The courier steps; orders.status is mirrored alongside
// them so the customer's order view keeps working.
const (
	DeliveryStatusRequested = "requested"
	DeliveryStatusAssigned  = "assigned"
	// PickedUp means the courier holds the goods and has submitted a pickup
	// photo. It is not yet on the road: a merchant member must verify the photo
	// and release the order.
	DeliveryStatusPickedUp = "picked_up"
	// OutForDelivery is set by the merchant's cashier once the pickup photo is
	// verified: the order is genuinely in transit.
	DeliveryStatusOutForDelivery = "out_for_delivery"
	// Delivered is the courier's soft completion: the dropoff photo is captured
	// and the customer is prompted to confirm receipt.
	DeliveryStatusDelivered = "delivered"
	// Completed is the customer's confirmation of receipt.
	DeliveryStatusCompleted = "completed"
	DeliveryStatusCancelled = "cancelled"
)

// orderStatusForDelivery maps a courier step onto the order status the customer
// sees. Both picked_up and out_for_delivery read as in_transit because that is
// the vocabulary the order side already used; the precise courier state lives on
// the delivery. completed keeps the order at delivered, because the monolith's
// order views treat that as terminal and the confirmation is recorded on the
// delivery (customer_confirmed_at). Cancelling a delivery re-opens the sub-order
// so it can be dispatched again.
var orderStatusForDelivery = map[string]string{
	DeliveryStatusRequested:      "requested",
	DeliveryStatusAssigned:       "assigned",
	DeliveryStatusPickedUp:       "in_transit",
	DeliveryStatusOutForDelivery: "in_transit",
	DeliveryStatusDelivered:      "delivered",
	DeliveryStatusCompleted:      "delivered",
	DeliveryStatusCancelled:      "pending",
}

// deliveryRequestRadiusMeters bounds the courier request feed to the same radius
// the driver search uses.
const deliveryRequestRadiusMeters = 5000

// deliveryLegSpeedKmH is the straight-line fallback when no router is
// configured or the routing provider cannot answer. It keeps the fare
// proportional to distance during a routing outage.
const deliveryLegSpeedKmH = 24.0

// deliveryFare prices one courier tier for a pickup -> dropoff leg. When a
// router is configured it uses the road distance and duration; otherwise it
// keeps the straight-line 24 km/h estimate. A delivery with no dropoff is priced
// at the tier's minimum fare: there is nothing to measure.
func deliveryFare(ctx context.Context, router Router, tierKey string, pickup Location, dropoff *Location, at time.Time) (FareBreakdown, float64, float64, error) {
	distanceKm := 0.0
	durationMinutes := 0.0
	if dropoff != nil {
		distanceKm, durationMinutes, _ = routeLeg(ctx, router, pickup, *dropoff, deliveryLegSpeedKmH)
	}
	_, breakdown, err := EstimateDeliveryFare(DeliveryFareRequest{
		TierKey:         tierKey,
		DistanceKm:      distanceKm,
		DurationMinutes: durationMinutes,
		At:              at,
	})
	if err != nil {
		return FareBreakdown{}, 0, 0, err
	}
	return breakdown, distanceKm, durationMinutes, nil
}

// Unique index names from migrations/004_delivery_lifecycle.sql. They are how a
// lost race is attributed to the right side of the reservation.
const (
	activeDeliveryDriverIndex = "deliveries_active_driver_idx"
	liveDeliveryOrderIndex    = "deliveries_order_idx"
)

// Delivery is one courier task: a single vendor sub-order in transit from the
// merchant to the customer.
type Delivery struct {
	ID            string
	OrderID       string
	ParentOrderID string
	Status        string
	// Service is the vertical the sub-order came from: food, grocery or liquor.
	Service      string
	MerchantName string
	// MerchantID is the business the sub-order belongs to, so the cashier queue
	// can be scoped to one business when a vendor runs several.
	MerchantID string
	CustomerID string
	// RecipientName is the KYC-verified account holder for a liquor order,
	// snapshotted from the owning service. Empty for non-liquor deliveries.
	RecipientName string
	// DriverID is the driver's user id, matching the dispatch contract. The
	// drivers row id never leaves the service.
	DriverID      string
	DriverName    string
	VehicleType   string
	CargoWeightKg float64
	TotalAmount   string
	Currency      string
	// FareAmount is the server-computed delivery fee for the pickup -> dropoff
	// leg, in FareCurrency. It is what the customer is charged for the courier
	// and is mirrored onto the sub-order's delivery_fee.
	FareAmount      string
	FareCurrency    string
	DistanceKm      float64
	DurationMinutes float64
	Pickup          Location
	// Dropoff is nil when neither the sub-order nor its parent named a shipping
	// address; the courier still needs the merchant pickup, so the task is
	// created either way.
	Dropoff        *Location
	DistanceMeters float64
	CreatedAt      time.Time
	AcceptedAt     *time.Time
	PickedUpAt     *time.Time
	// OutForDeliveryAt is when the merchant's cashier verified the pickup photo
	// and released the order.
	OutForDeliveryAt *time.Time
	DeliveredAt      *time.Time
	// CompletedAt is when the courier captured the dropoff photo; DeliveredAt
	// and CompletedAt are stamped together on the `delivered` step.
	CompletedAt *time.Time
	// CustomerConfirmedAt is when the customer confirmed receipt; it is what
	// distinguishes a soft-completed delivery from a confirmed one.
	CustomerConfirmedAt *time.Time
	CancelledAt         *time.Time
	// ReleasedBy is the merchant member (user id) who released the order.
	ReleasedBy string
	// VendorReadyAt is when the merchant confirmed the basket is packed and can
	// be collected. PickUp is refused until it is set.
	VendorReadyAt *time.Time
	// ExpiresAt is when an unaccepted request stops being offered. The feed
	// hides it, Accept refuses it, and the reaper cancels it.
	ExpiresAt time.Time
	// PickupProof, DropoffProof and RecipientIDProof are the latest photo of
	// each kind. They are populated on reads that need the evidence (Get, the
	// merchant queue, the customer's tracking) and on the transition that
	// produced them.
	PickupProof      *DeliveryProof
	DropoffProof     *DeliveryProof
	RecipientIDProof *DeliveryProof
}

// PublishRequest is the customer's courier preference for one checkout group.
type PublishRequest struct {
	ParentOrderID string
	// VehicleTypeKey names a tier; WeightKg lets the service pick the cheapest
	// tier that can carry the load. Neither means the cheapest delivery tier.
	VehicleTypeKey string
	WeightKg       float64
}

// LiquorOrderRequest carries service-owned details for an external order.
// The dispatcher owns only the delivery lifecycle.
type LiquorOrderRequest struct {
	OrderID       string
	MerchantID    string
	MerchantName  string
	RecipientName string
	TotalAmount   string
	Currency      string
	Pickup        Location
	Dropoff       Location
	WeightKg      float64
}

type FoodOrderRequest LiquorOrderRequest

// PublishResult reports what was published for the checkout group.
type PublishResult struct {
	ParentOrderID   string
	Status          string
	Deliveries      []Delivery
	CourierETA      float64
	NearbyCouriers  int
	VehicleType     string
	VehicleClass    string
	CargoCapacityKg float64
}

type NearbyDriverFinder interface {
	NearbyDrivers(context.Context, Location, string, string, int) ([]DriverMatch, error)
}

// courierVehicles is the slice of the vehicle catalogue the delivery service
// needs: resolve an explicit tier, or pick the cheapest that fits a load.
type courierVehicles interface {
	ByKey(ctx context.Context, key string) (VehicleType, error)
	CheapestForCargo(ctx context.Context, service string, cargoKg float64) (VehicleType, error)
}

// DeliveryService owns the deliveries table: publication from a checkout group,
// the courier request feed, and the assigned/picked_up/delivered transitions.
//
// Every write runs in a transaction that sets the RLS session context, so the
// service keeps working if BYPASSRLS is dropped later (see infra/db/OWNERSHIP.md).
type DeliveryService struct {
	db           *sql.DB
	finder       NearbyDriverFinder
	vehicles     courierVehicles
	policy       DeliveryPolicy
	router       Router
	reservations ReservationStore
	offers       DeliveryOfferNotifier
}

func NewDeliveryService(db *sql.DB, finder NearbyDriverFinder, vehicles courierVehicles, policy DeliveryPolicy) *DeliveryService {
	defaults := DefaultDeliveryPolicy()
	if policy.RequestTTL <= 0 {
		policy.RequestTTL = defaults.RequestTTL
	}
	if policy.AcceptTTL <= 0 {
		policy.AcceptTTL = defaults.AcceptTTL
	}
	if policy.AutoConfirmTTL <= 0 {
		policy.AutoConfirmTTL = defaults.AutoConfirmTTL
	}
	return &DeliveryService{db: db, finder: finder, vehicles: vehicles, policy: policy}
}

// WithReservations adds the Redis accept reservation. It is optional so unit
// tests and single-process development can run without it; Postgres remains the
// final authority either way.
func (s *DeliveryService) WithReservations(store ReservationStore) *DeliveryService {
	s.reservations = store
	return s
}

// WithRouter enables OSRM-backed delivery pricing. A nil router keeps the
// straight-line 24 km/h fallback.
func (s *DeliveryService) WithRouter(router Router) *DeliveryService {
	s.router = router
	return s
}

// WithOfferNotifier pushes newly published deliveries to the eligible couriers
// over Redis Pub/Sub. The polled feed remains the fallback.
func (s *DeliveryService) WithOfferNotifier(notifier DeliveryOfferNotifier) *DeliveryService {
	s.offers = notifier
	return s
}

// deliverySelect reads a delivery together with its assigned courier and the
// tier it was matched to.
const deliverySelect = `
	SELECT dl.id, dl.order_id, COALESCE(dl.parent_order_id, ''), dl.status,
	       dl.service, dl.merchant_name, COALESCE(dl.merchant_id, ''),
	       COALESCE(dl.recipient_name, ''), dl.customer_id,
	       COALESCE(d.user_id, '') AS driver_user_id,
	       COALESCE(d.name, '') AS driver_name,
	       COALESCE(v.tier_key, '') AS vehicle_type,
	       dl.cargo_weight_kg::float8, dl.total_amount::text, dl.currency,
	       dl.fare_amount::text, dl.fare_currency,
	       COALESCE(dl.distance_km, 0)::float8, COALESCE(dl.duration_minutes, 0)::float8,
	       ST_Y(dl.pickup_location::geometry), ST_X(dl.pickup_location::geometry),
	       ST_Y(dl.dropoff_location::geometry), ST_X(dl.dropoff_location::geometry),
	       dl.created_at, dl.accepted_at, dl.picked_up_at, dl.delivered_at, dl.cancelled_at,
	       dl.vendor_ready_at, dl.expires_at,
	       dl.out_for_delivery_at, dl.completed_at, dl.customer_confirmed_at,
	       COALESCE(dl.released_by, '')
	FROM deliveries dl
	LEFT JOIN drivers d ON d.id = dl.driver_id
	LEFT JOIN vehicle_types v ON v.id = dl.vehicle_type_id`

func scanDelivery(row rowScanner) (Delivery, error) {
	var delivery Delivery
	var dropoffLat, dropoffLng sql.NullFloat64
	var acceptedAt, pickedUpAt, deliveredAt, cancelledAt, vendorReadyAt sql.NullTime
	var outForDeliveryAt, completedAt, customerConfirmedAt sql.NullTime
	if err := row.Scan(
		&delivery.ID, &delivery.OrderID, &delivery.ParentOrderID, &delivery.Status,
		&delivery.Service, &delivery.MerchantName, &delivery.MerchantID, &delivery.RecipientName,
		&delivery.CustomerID,
		&delivery.DriverID, &delivery.DriverName, &delivery.VehicleType,
		&delivery.CargoWeightKg, &delivery.TotalAmount, &delivery.Currency,
		&delivery.FareAmount, &delivery.FareCurrency,
		&delivery.DistanceKm, &delivery.DurationMinutes,
		&delivery.Pickup.Latitude, &delivery.Pickup.Longitude,
		&dropoffLat, &dropoffLng,
		&delivery.CreatedAt, &acceptedAt, &pickedUpAt, &deliveredAt, &cancelledAt,
		&vendorReadyAt, &delivery.ExpiresAt,
		&outForDeliveryAt, &completedAt, &customerConfirmedAt,
		&delivery.ReleasedBy,
	); err != nil {
		return Delivery{}, err
	}
	if dropoffLat.Valid && dropoffLng.Valid {
		delivery.Dropoff = &Location{Latitude: dropoffLat.Float64, Longitude: dropoffLng.Float64}
	}
	delivery.AcceptedAt = nullableTime(acceptedAt)
	delivery.PickedUpAt = nullableTime(pickedUpAt)
	delivery.OutForDeliveryAt = nullableTime(outForDeliveryAt)
	delivery.DeliveredAt = nullableTime(deliveredAt)
	delivery.CompletedAt = nullableTime(completedAt)
	delivery.CustomerConfirmedAt = nullableTime(customerConfirmedAt)
	delivery.CancelledAt = nullableTime(cancelledAt)
	delivery.VendorReadyAt = nullableTime(vendorReadyAt)
	return delivery, nil
}

// resolveCourier turns the caller's preference into the tier to match on. An
// explicit tier must be one that can actually take deliveries; otherwise the
// weight decides, cheapest first.
func resolveCourier(ctx context.Context, vehicles courierVehicles, request PublishRequest) (VehicleType, error) {
	if key := strings.TrimSpace(request.VehicleTypeKey); key != "" {
		vehicle, err := vehicles.ByKey(ctx, key)
		if err != nil {
			return VehicleType{}, err
		}
		if !vehicle.Serves(ServiceDelivery) {
			return VehicleType{}, fmt.Errorf("%w: %s", ErrVehicleNotForDelivery, vehicle.Key)
		}
		return vehicle, nil
	}
	weight := request.WeightKg
	if weight < 0 {
		weight = 0
	}
	return vehicles.CheapestForCargo(ctx, ServiceDelivery, weight)
}

// pickup is one vendor sub-order queued for a courier.
type pendingDelivery struct {
	orderID       string
	parentOrderID string
	customerID    string
	merchantID    string
	merchantName  string
	recipientName string
	service       string
	totalAmount   string
	currency      string
	pickup        Location
	dropoff       *Location
}

// Publish creates a delivery for each pending vendor sub-order of a checkout
// group and marks those sub-orders requested. It is idempotent per sub-order:
// a sub-order that already has a live delivery is not pending, so it is skipped.
func (s *DeliveryService) Publish(ctx context.Context, customerID string, request PublishRequest) (PublishResult, error) {
	parentOrderID := strings.TrimSpace(request.ParentOrderID)
	if parentOrderID == "" || strings.TrimSpace(customerID) == "" {
		return PublishResult{}, ErrOrderNotDispatchable
	}

	// Resolve the vehicle before touching the orders: an unrealisable load is
	// the caller's mistake, and there is nothing to publish for it.
	courier, err := resolveCourier(ctx, s.vehicles, request)
	if err != nil {
		return PublishResult{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PublishResult{}, fmt.Errorf("begin delivery publish: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, customerID, "user"); err != nil {
		return PublishResult{}, err
	}

	pendings, err := pendingDeliveries(ctx, tx, parentOrderID, customerID)
	if err != nil {
		return PublishResult{}, err
	}
	if len(pendings) == 0 {
		return PublishResult{}, ErrOrderNotDispatchable
	}

	// Availability is a gate: publishing a delivery no courier can take would
	// strand the sub-order with no way to withdraw it. The search runs from the
	// first vendor pickup, which is the same point the customer sees.
	matches, err := s.finder.NearbyDrivers(ctx, pendings[0].pickup, ServiceDelivery, courier.Key, 20)
	if err != nil {
		return PublishResult{}, fmt.Errorf("find delivery couriers: %w", err)
	}
	if len(matches) == 0 {
		return PublishResult{}, fmt.Errorf("%w: no %s available", ErrNoEligibleCouriers, courier.Name)
	}

	published := make([]Delivery, 0, len(pendings))
	for _, pending := range pendings {
		delivery, err := insertDelivery(ctx, tx, pending, courier, request, s.policy.RequestTTL, s.router)
		if err != nil {
			return PublishResult{}, err
		}
		published = append(published, delivery)
	}

	if err := tx.Commit(); err != nil {
		return PublishResult{}, fmt.Errorf("commit delivery publish: %w", err)
	}

	if s.offers != nil {
		driverIDs := make([]string, 0, len(matches))
		for _, match := range matches {
			driverIDs = append(driverIDs, match.DriverID)
		}
		s.notifyDeliveryOffers(ctx, published, driverIDs)
	}

	return PublishResult{
		ParentOrderID:   parentOrderID,
		Status:          DeliveryStatusRequested,
		Deliveries:      published,
		CourierETA:      matches[0].ETAMinutes,
		NearbyCouriers:  len(matches),
		VehicleType:     courier.Key,
		VehicleClass:    courier.Class,
		CargoCapacityKg: courier.CargoCapacityKg,
	}, nil
}

// PublishLiquorOrder creates one dispatch-owned delivery for an already-paid
// eLiquor order. Retries return an existing live delivery and never alter the
// paid order's state.
func (s *DeliveryService) PublishLiquorOrder(ctx context.Context, customerID string, input LiquorOrderRequest, request PublishRequest) (PublishResult, error) {
	return s.publishExternalOrder(ctx, customerID, "liquor", input, request)
}

func (s *DeliveryService) PublishFoodOrder(ctx context.Context, customerID string, input FoodOrderRequest, request PublishRequest) (PublishResult, error) {
	return s.publishExternalOrder(ctx, customerID, "food", LiquorOrderRequest(input), request)
}

func (s *DeliveryService) publishExternalOrder(ctx context.Context, customerID, service string, input LiquorOrderRequest, request PublishRequest) (PublishResult, error) {
	customerID = strings.TrimSpace(customerID)
	input.OrderID = strings.TrimSpace(input.OrderID)
	input.MerchantID = strings.TrimSpace(input.MerchantID)
	input.MerchantName = strings.TrimSpace(input.MerchantName)
	input.RecipientName = strings.TrimSpace(input.RecipientName)
	input.Currency = strings.TrimSpace(input.Currency)
	if customerID == "" || input.OrderID == "" || input.MerchantID == "" || input.MerchantName == "" ||
		(service == "liquor" && input.RecipientName == "") ||
		input.Currency == "" || input.Pickup.Latitude < -90 || input.Pickup.Latitude > 90 ||
		input.Pickup.Longitude < -180 || input.Pickup.Longitude > 180 ||
		input.Dropoff.Latitude < -90 || input.Dropoff.Latitude > 90 ||
		input.Dropoff.Longitude < -180 || input.Dropoff.Longitude > 180 {
		return PublishResult{}, ErrOrderNotDispatchable
	}
	amount, err := strconv.ParseFloat(input.TotalAmount, 64)
	if err != nil || amount <= 0 {
		return PublishResult{}, ErrOrderNotDispatchable
	}
	input.TotalAmount = strconv.FormatFloat(amount, 'f', 2, 64)

	var existingID string
	err = s.db.QueryRowContext(ctx, `
		SELECT id FROM deliveries
		WHERE order_id = $1 AND customer_id = $2 AND service = $3
		  AND status <> 'cancelled'
		ORDER BY created_at DESC LIMIT 1`, input.OrderID, customerID, service).Scan(&existingID)
	if err == nil {
		existing, getErr := s.Get(ctx, customerID, existingID)
		if getErr != nil {
			return PublishResult{}, getErr
		}
		return PublishResult{
			ParentOrderID: input.OrderID,
			Status:        existing.Status,
			Deliveries:    []Delivery{existing},
			VehicleType:   existing.VehicleType,
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return PublishResult{}, fmt.Errorf("check existing external-order delivery: %w", err)
	}

	request.ParentOrderID = input.OrderID
	request.WeightKg = input.WeightKg
	courier, err := resolveCourier(ctx, s.vehicles, request)
	if err != nil {
		return PublishResult{}, err
	}
	matches, err := s.finder.NearbyDrivers(ctx, input.Pickup, ServiceDelivery, courier.Key, 20)
	if err != nil {
		return PublishResult{}, fmt.Errorf("find delivery couriers: %w", err)
	}
	if len(matches) == 0 {
		return PublishResult{}, fmt.Errorf("%w: no %s available", ErrNoEligibleCouriers, courier.Name)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PublishResult{}, fmt.Errorf("begin external-order delivery publish: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, customerID, "user"); err != nil {
		return PublishResult{}, err
	}
	pending := pendingDelivery{
		orderID:       input.OrderID,
		parentOrderID: input.OrderID,
		customerID:    customerID,
		merchantID:    input.MerchantID,
		merchantName:  input.MerchantName,
		recipientName: input.RecipientName,
		service:       service,
		totalAmount:   input.TotalAmount,
		currency:      input.Currency,
		pickup:        input.Pickup,
		dropoff:       &input.Dropoff,
	}
	delivery, err := insertDelivery(ctx, tx, pending, courier, request, s.policy.RequestTTL, s.router)
	if err != nil {
		if uniqueViolationOn(err, liveDeliveryOrderIndex) {
			_ = tx.Rollback()
			return s.publishExternalOrder(ctx, customerID, service, input, request)
		}
		return PublishResult{}, err
	}
	if err := tx.Commit(); err != nil {
		if uniqueViolationOn(err, liveDeliveryOrderIndex) {
			return s.publishExternalOrder(ctx, customerID, service, input, request)
		}
		return PublishResult{}, fmt.Errorf("commit external-order delivery publish: %w", err)
	}
	driverIDs := make([]string, 0, len(matches))
	for _, match := range matches {
		driverIDs = append(driverIDs, match.DriverID)
	}
	s.notifyDeliveryOffers(ctx, []Delivery{delivery}, driverIDs)
	return PublishResult{
		ParentOrderID:   input.OrderID,
		Status:          DeliveryStatusRequested,
		Deliveries:      []Delivery{delivery},
		CourierETA:      matches[0].ETAMinutes,
		NearbyCouriers:  len(matches),
		VehicleType:     courier.Key,
		VehicleClass:    courier.Class,
		CargoCapacityKg: courier.CargoCapacityKg,
	}, nil
}

func (s *DeliveryService) notifyDeliveryOffers(ctx context.Context, deliveries []Delivery, driverIDs []string) {
	if s.offers == nil {
		return
	}
	notifyCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := s.offers.NotifyDeliveryOffers(notifyCtx, deliveries, driverIDs); err != nil {
		log.Printf("notify delivery offers: %v", err)
	}
}

// pendingDeliveries loads the vendor sub-orders of a checkout group that still
// need a courier, locking them so two publishes cannot both claim them.
func pendingDeliveries(ctx context.Context, tx *sql.Tx, parentOrderID, customerID string) ([]pendingDelivery, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT child.id,
		       COALESCE(child.parent_order_id, ''),
		       child.user_id,
		       b.id, b.name, b.miniservice_type,
		       child.total_amount::text, child.currency,
		       a.latitude::float8, a.longitude::float8,
		       dest.latitude::float8, dest.longitude::float8
		FROM orders parent
		JOIN orders child ON child.parent_order_id = parent.id
		JOIN LATERAL (
		    SELECT item.business_id
		    FROM order_items item
		    WHERE item.order_id = child.id
		    ORDER BY item.business_id
		    LIMIT 1
		) pick ON TRUE
		JOIN businesses b ON b.id = pick.business_id
		JOIN addresses a ON a.id = b.address_id
		-- The dropoff falls back to the checkout group's address so a sub-order
		-- that carries none is still deliverable.
		LEFT JOIN addresses dest
		       ON dest.id = COALESCE(child.shipping_address_id, parent.shipping_address_id)
		WHERE parent.id = $1
		  AND parent.user_id = $2
		  AND child.status = 'pending'
		  AND b.miniservice_type IN ('food', 'grocery', 'liquor')
		  AND a.latitude IS NOT NULL AND a.longitude IS NOT NULL
		ORDER BY child.created_at ASC
		FOR UPDATE OF child`, parentOrderID, customerID)
	if err != nil {
		return nil, fmt.Errorf("load pending deliveries: %w", err)
	}
	defer rows.Close()

	pendings := make([]pendingDelivery, 0)
	for rows.Next() {
		var pending pendingDelivery
		var dropoffLat, dropoffLng sql.NullFloat64
		if err := rows.Scan(
			&pending.orderID, &pending.parentOrderID, &pending.customerID,
			&pending.merchantID, &pending.merchantName, &pending.service,
			&pending.totalAmount, &pending.currency,
			&pending.pickup.Latitude, &pending.pickup.Longitude,
			&dropoffLat, &dropoffLng,
		); err != nil {
			return nil, err
		}
		if dropoffLat.Valid && dropoffLng.Valid {
			pending.dropoff = &Location{Latitude: dropoffLat.Float64, Longitude: dropoffLng.Float64}
		}
		pendings = append(pendings, pending)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return pendings, nil
}

// insertDelivery writes the courier task and mirrors the sub-order's status.
func insertDelivery(ctx context.Context, tx *sql.Tx, pending pendingDelivery, courier VehicleType, request PublishRequest, requestTTL time.Duration, router Router) (Delivery, error) {
	weight := request.WeightKg
	if weight < 0 {
		weight = 0
	}
	var dropoffLng, dropoffLat *float64
	if pending.dropoff != nil {
		dropoffLng, dropoffLat = &pending.dropoff.Longitude, &pending.dropoff.Latitude
	}

	// The fare is computed here, not taken from the client: the quote the
	// customer saw and the charge on the sub-order come from the same function.
	breakdown, distanceKm, durationMinutes, err := deliveryFare(ctx, router, courier.Key, pending.pickup, pending.dropoff, time.Now())
	if err != nil {
		return Delivery{}, err
	}
	fareAmount := strconv.FormatFloat(breakdown.TotalFare, 'f', 2, 64)

	delivery := Delivery{
		OrderID:         pending.orderID,
		ParentOrderID:   pending.parentOrderID,
		Status:          DeliveryStatusRequested,
		Service:         pending.service,
		MerchantName:    pending.merchantName,
		CustomerID:      pending.customerID,
		RecipientName:   pending.recipientName,
		VehicleType:     courier.Key,
		CargoWeightKg:   weight,
		TotalAmount:     pending.totalAmount,
		Currency:        pending.currency,
		FareAmount:      fareAmount,
		FareCurrency:    breakdown.Currency,
		DistanceKm:      distanceKm,
		DurationMinutes: durationMinutes,
		Pickup:          pending.pickup,
		Dropoff:         pending.dropoff,
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO deliveries (
		    order_id, parent_order_id, customer_id, merchant_id, merchant_name,
		    recipient_name, status, service, vehicle_type_id, cargo_capacity_kg, cargo_weight_kg,
		    total_amount, currency, pickup_location, dropoff_location,
		    fare_amount, fare_currency, distance_km, duration_minutes, expires_at)
		VALUES ($1, NULLIF($2, ''), $3, $4, $5,
		        $6, 'requested', $7, $8, $9,
		        $11::numeric, $12,
		        ST_SetSRID(ST_MakePoint($13, $14), 4326)::geography,
		        CASE WHEN $15::float8 IS NULL THEN NULL
		             ELSE ST_SetSRID(ST_MakePoint($15::float8, $16::float8), 4326)::geography END,
		        $17::numeric, $18, $19, $20,
		        CURRENT_TIMESTAMP + make_interval(secs => $21))
		RETURNING id, created_at, expires_at`,
		pending.orderID, pending.parentOrderID, pending.customerID, pending.merchantID, pending.merchantName,
		pending.recipientName, pending.service, courier.ID, courier.CargoCapacityKg, weight,
		pending.totalAmount, pending.currency,
		pending.pickup.Longitude, pending.pickup.Latitude,
		dropoffLng, dropoffLat,
		fareAmount, breakdown.Currency, distanceKm, durationMinutes,
		int(requestTTL.Seconds()),
	).Scan(&delivery.ID, &delivery.CreatedAt, &delivery.ExpiresAt)
	if err != nil {
		if uniqueViolationOn(err, liveDeliveryOrderIndex) {
			// Another publish claimed this sub-order first.
			return Delivery{}, ErrOrderNotDispatchable
		}
		return Delivery{}, fmt.Errorf("create delivery: %w", err)
	}

	// Legacy marketplace orders mirror dispatch status and fare. Liquor owns a
	// separate paid order, so its status and payment total must remain untouched.
	if pending.service != "liquor" && pending.service != "food" {
		if _, err := tx.ExecContext(ctx, `
		UPDATE orders SET status = 'requested', delivery_fee = $2::numeric, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`, pending.orderID, fareAmount); err != nil {
			return Delivery{}, fmt.Errorf("mark sub-order requested: %w", err)
		}
	}
	return delivery, nil
}

// ListRequests returns open deliveries near the caller's last known location,
// nearest first. Driver-only.
func (s *DeliveryService) ListRequests(ctx context.Context, driverUserID string, limit int) ([]Delivery, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin delivery request feed: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, driverUserID, "driver"); err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT dl.id, dl.order_id, COALESCE(dl.parent_order_id, ''), dl.status,
		       dl.service, dl.merchant_name, COALESCE(dl.merchant_id, ''),
		       COALESCE(dl.recipient_name, ''), dl.customer_id,
		       '', '',
		       COALESCE(requested.tier_key, ''),
		       dl.cargo_weight_kg::float8, dl.total_amount::text, dl.currency,
		       dl.fare_amount::text, dl.fare_currency,
		       COALESCE(dl.distance_km, 0)::float8, COALESCE(dl.duration_minutes, 0)::float8,
		       ST_Y(dl.pickup_location::geometry), ST_X(dl.pickup_location::geometry),
		       ST_Y(dl.dropoff_location::geometry), ST_X(dl.dropoff_location::geometry),
		       dl.created_at, dl.accepted_at, dl.picked_up_at, dl.delivered_at, dl.cancelled_at,
		       dl.vendor_ready_at, dl.expires_at,
		       dl.out_for_delivery_at, dl.completed_at, dl.customer_confirmed_at,
		       COALESCE(dl.released_by, ''),
		       ST_Distance(dl.pickup_location, d.last_location) AS distance_meters
		FROM deliveries dl
		JOIN drivers d ON d.user_id = $1
		              AND d.last_location IS NOT NULL
		              AND d.status = 'online'
		              AND d.last_location_at > CURRENT_TIMESTAMP - make_interval(secs => $4)
		LEFT JOIN vehicle_types mine ON mine.id = d.vehicle_type_id
		LEFT JOIN vehicle_types requested ON requested.id = dl.vehicle_type_id
		WHERE dl.status = 'requested'
		  -- An expired request is no longer an offer, even before the reaper
		  -- has had a chance to cancel it.
		  AND dl.expires_at > CURRENT_TIMESTAMP
		  -- A courier who passed on this delivery is not shown it again.
		  AND NOT EXISTS (
			SELECT 1 FROM delivery_declines declined
			WHERE declined.delivery_id = dl.id AND declined.driver_user_id = $1
		  )
		  AND ST_DWithin(dl.pickup_location, d.last_location, $2)
		  -- Only show deliveries this driver's vehicle can actually carry. A
		  -- delivery with no tier is open to everyone; one with a tier needs the
		  -- same class with at least as much capacity.
		  AND (
			dl.vehicle_type_id IS NULL
			OR (mine.id IS NOT NULL
			    AND requested.vehicle_class = mine.vehicle_class
			    AND requested.passenger_capacity <= mine.passenger_capacity
			    AND requested.cargo_capacity_kg <= mine.cargo_capacity_kg)
		  )
		  -- A car drives riders, so delivery requests never reach it.
		  AND (mine.id IS NULL OR 'delivery' = ANY(mine.services))
		  -- A courier already carrying a ride or a delivery must not see new work.
		  AND NOT EXISTS (
			SELECT 1 FROM deliveries active
			WHERE active.status IN ('assigned', 'picked_up', 'out_for_delivery')
			  AND (active.driver_id = d.id OR active.driver_id = d.user_id)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM taxi_trips active
			WHERE active.status IN ('accepted', 'in_transit')
			  AND (active.driver_id = d.id OR active.driver_id = d.user_id)
		  )
		ORDER BY distance_meters ASC, dl.created_at ASC
		LIMIT $3`, driverUserID, deliveryRequestRadiusMeters, limit, int(ridePresenceWindow.Seconds()))
	if err != nil {
		return nil, fmt.Errorf("query delivery requests: %w", err)
	}
	defer rows.Close()

	deliveries := make([]Delivery, 0)
	for rows.Next() {
		var delivery Delivery
		var dropoffLat, dropoffLng sql.NullFloat64
		var acceptedAt, pickedUpAt, deliveredAt, cancelledAt, vendorReadyAt sql.NullTime
		var outForDeliveryAt, completedAt, customerConfirmedAt sql.NullTime
		// The feed selects the same columns as deliverySelect, plus the distance
		// from the driver, so it scans explicitly instead of via scanDelivery.
		if err := rows.Scan(
			&delivery.ID, &delivery.OrderID, &delivery.ParentOrderID, &delivery.Status,
			&delivery.Service, &delivery.MerchantName, &delivery.MerchantID, &delivery.CustomerID,
			&delivery.DriverID, &delivery.DriverName, &delivery.VehicleType,
			&delivery.CargoWeightKg, &delivery.TotalAmount, &delivery.Currency,
			&delivery.FareAmount, &delivery.FareCurrency,
			&delivery.DistanceKm, &delivery.DurationMinutes,
			&delivery.Pickup.Latitude, &delivery.Pickup.Longitude,
			&dropoffLat, &dropoffLng,
			&delivery.CreatedAt, &acceptedAt, &pickedUpAt, &deliveredAt, &cancelledAt,
			&vendorReadyAt, &delivery.ExpiresAt,
			&outForDeliveryAt, &completedAt, &customerConfirmedAt,
			&delivery.ReleasedBy,
			&delivery.DistanceMeters,
		); err != nil {
			return nil, err
		}
		if dropoffLat.Valid && dropoffLng.Valid {
			delivery.Dropoff = &Location{Latitude: dropoffLat.Float64, Longitude: dropoffLng.Float64}
		}
		delivery.AcceptedAt = nullableTime(acceptedAt)
		delivery.PickedUpAt = nullableTime(pickedUpAt)
		delivery.OutForDeliveryAt = nullableTime(outForDeliveryAt)
		delivery.DeliveredAt = nullableTime(deliveredAt)
		delivery.CompletedAt = nullableTime(completedAt)
		delivery.CustomerConfirmedAt = nullableTime(customerConfirmedAt)
		delivery.CancelledAt = nullableTime(cancelledAt)
		delivery.VendorReadyAt = nullableTime(vendorReadyAt)
		deliveries = append(deliveries, delivery)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit delivery request feed: %w", err)
	}
	return deliveries, nil
}

// Accept reserves the caller for a requested delivery.
func (s *DeliveryService) Accept(ctx context.Context, driverUserID, deliveryID string) (Delivery, error) {
	driverUserID = strings.TrimSpace(driverUserID)
	deliveryID = strings.TrimSpace(deliveryID)
	if driverUserID == "" || deliveryID == "" {
		return Delivery{}, ErrInvalidDelivery
	}
	release, err := reserveAcceptance(ctx, s.reservations, ReservationKindDelivery, deliveryID, driverUserID)
	if err != nil {
		if errors.Is(err, ErrReservationDriverBusy) {
			return Delivery{}, ErrCourierBusy
		}
		return Delivery{}, ErrDeliveryState
	}
	defer release()

	return s.transition(ctx, deliveryTransition{
		callerID:     driverUserID,
		deliveryID:   deliveryID,
		role:         "driver",
		fromStatuses: []string{DeliveryStatusRequested},
		toStatus:     DeliveryStatusAssigned,
		assignDriver: true,
	})
}

// PickUp records that the courier has the goods and attaches the required
// pickup photo. Driver-only. The delivery becomes `picked_up`, which is not yet
// in transit: a merchant member must verify the photo and release it (Release).
//
// Calling it again while `picked_up` re-submits the photo (a retake after a
// rejection, or a clearer angle); the previous pending proof is superseded.
func (s *DeliveryService) PickUp(ctx context.Context, driverUserID, deliveryID, photoURL, notes string) (Delivery, error) {
	return s.transition(ctx, deliveryTransition{
		callerID:     driverUserID,
		deliveryID:   deliveryID,
		role:         "driver",
		fromStatuses: []string{DeliveryStatusAssigned, DeliveryStatusPickedUp},
		toStatus:     DeliveryStatusPickedUp,
		mustBeDriver: true,
		proofKind:    ProofKindPickup,
		photoURL:     photoURL,
		proofNotes:   notes,
	})
}

// DeliveryCompletion is the courier's door-step evidence. PhotoURL is required
// for every delivery; RecipientIDPhotoURL and RecipientName are additionally
// required for liquor, where only the KYC-verified account holder may receive
// the order.
type DeliveryCompletion struct {
	PhotoURL            string
	Notes               string
	RecipientIDPhotoURL string
	RecipientName       string
}

// Deliver records that the courier reached the customer and attaches the
// required dropoff photo. For liquor it also requires the recipient's national-ID
// photo and a matching verified name. Driver-only, and only from
// `out_for_delivery`: the merchant must have released the order first. The step
// is a *soft* completion; the customer confirms receipt with Confirm.
func (s *DeliveryService) Deliver(ctx context.Context, driverUserID, deliveryID string, completion DeliveryCompletion) (Delivery, error) {
	return s.transition(ctx, deliveryTransition{
		callerID:            driverUserID,
		deliveryID:          deliveryID,
		role:                "driver",
		fromStatuses:        []string{DeliveryStatusOutForDelivery},
		toStatus:            DeliveryStatusDelivered,
		mustBeDriver:        true,
		proofKind:           ProofKindDropoff,
		photoURL:            completion.PhotoURL,
		proofNotes:          completion.Notes,
		recipientIDPhotoURL: completion.RecipientIDPhotoURL,
		recipientName:       completion.RecipientName,
	})
}

// Release is the merchant's cashier verifying the courier's pickup photo and
// marking the order out for delivery. Only the owner or an active manager/cashier
// may do it, and only while the delivery is `picked_up` with a pending pickup
// proof. The proof is stamped verified by the caller, so the release is
// attributable.
func (s *DeliveryService) Release(ctx context.Context, callerID, deliveryID string) (Delivery, error) {
	return s.transition(ctx, deliveryTransition{
		callerID:        callerID,
		deliveryID:      deliveryID,
		role:            "user",
		fromStatuses:    []string{DeliveryStatusPickedUp},
		toStatus:        DeliveryStatusOutForDelivery,
		merchantActor:   true,
		verifyProofKind: ProofKindPickup,
	})
}

// Confirm is the customer's confirmation that they received the order. Only the
// customer may call it, and only once the courier has marked the delivery
// delivered. It turns a soft-completed delivery into a confirmed one; the order
// side keeps reading `delivered`.
func (s *DeliveryService) Confirm(ctx context.Context, customerID, deliveryID string) (Delivery, error) {
	return s.transition(ctx, deliveryTransition{
		callerID:       customerID,
		deliveryID:     deliveryID,
		role:           "user",
		fromStatuses:   []string{DeliveryStatusDelivered},
		toStatus:       DeliveryStatusCompleted,
		mustBeCustomer: true,
	})
}

// RejectPickupProof is the merchant's cashier declining the courier's pickup
// photo (the wrong order, an unreadable shot). The delivery stays `picked_up`
// and the courier can take a new photo; the rejection reason is kept so the app
// can explain what to fix. Owner or active manager/cashier only.
func (s *DeliveryService) RejectPickupProof(ctx context.Context, callerID, deliveryID, reason string) (Delivery, error) {
	deliveryID = strings.TrimSpace(deliveryID)
	if deliveryID == "" || strings.TrimSpace(callerID) == "" {
		return Delivery{}, ErrInvalidDelivery
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Delivery{}, fmt.Errorf("begin proof rejection: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, callerID, "user"); err != nil {
		return Delivery{}, err
	}

	var status, merchantID string
	err = tx.QueryRowContext(ctx, `
		SELECT status, COALESCE(merchant_id, '') FROM deliveries WHERE id = $1 FOR UPDATE`, deliveryID,
	).Scan(&status, &merchantID)
	if err == sql.ErrNoRows {
		return Delivery{}, ErrDeliveryNotFound
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("load delivery: %w", err)
	}

	allowed, err := merchantCanManageTx(ctx, tx, merchantID, callerID)
	if err != nil {
		return Delivery{}, err
	}
	if !allowed {
		return Delivery{}, ErrDeliveryNotFound
	}
	if status != DeliveryStatusPickedUp {
		return Delivery{}, ErrDeliveryState
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE delivery_proofs
		SET status = 'rejected',
		    verified_by = $2,
		    verified_at = CURRENT_TIMESTAMP,
		    rejection_reason = $3
		WHERE id = (
		    SELECT id FROM delivery_proofs
		    WHERE delivery_id = $1 AND kind = 'pickup' AND status = 'pending'
		    ORDER BY created_at DESC
		    LIMIT 1
		)`, deliveryID, callerID, reason)
	if err != nil {
		return Delivery{}, fmt.Errorf("reject pickup proof: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return Delivery{}, fmt.Errorf("reject pickup proof: %w", err)
	} else if affected == 0 {
		return Delivery{}, ErrProofRequired
	}

	delivery, err := scanDelivery(tx.QueryRowContext(ctx, deliverySelect+` WHERE dl.id = $1`, deliveryID))
	if err != nil {
		return Delivery{}, fmt.Errorf("reload delivery: %w", err)
	}
	deliveries, err := attachProofs(ctx, tx, []Delivery{delivery})
	if err != nil {
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, fmt.Errorf("commit proof rejection: %w", err)
	}
	return deliveries[0], nil
}

// Cancel withdraws a delivery that has not been picked up. Either the customer
// or the assigned courier may cancel. The sub-order is re-opened so it can be
// dispatched again.
func (s *DeliveryService) Cancel(ctx context.Context, callerID, deliveryID string) (Delivery, error) {
	return s.transition(ctx, deliveryTransition{
		callerID:     callerID,
		deliveryID:   deliveryID,
		role:         "user",
		fromStatuses: []string{DeliveryStatusRequested, DeliveryStatusAssigned},
		toStatus:     DeliveryStatusCancelled,
		eitherParty:  true,
	})
}

// MarkReady records the merchant's confirmation that a sub-order is packed and
// can be collected. The caller must own the merchant the delivery belongs to.
//
// Readiness is deliberately independent of the courier state machine: a merchant
// prepares the basket while a courier is still being found, so it is accepted
// while the delivery is `requested` or `assigned`, and it does not change the
// status. `PickUp` is refused until it is set.
func (s *DeliveryService) MarkReady(ctx context.Context, callerID, deliveryID string) (Delivery, error) {
	deliveryID = strings.TrimSpace(deliveryID)
	if deliveryID == "" || strings.TrimSpace(callerID) == "" {
		return Delivery{}, ErrInvalidDelivery
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Delivery{}, fmt.Errorf("begin delivery ready: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, callerID, "user"); err != nil {
		return Delivery{}, err
	}

	var status, merchantID string
	var readyAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT status, COALESCE(merchant_id, ''), vendor_ready_at
		FROM deliveries WHERE id = $1 FOR UPDATE`, deliveryID,
	).Scan(&status, &merchantID, &readyAt)
	if err == sql.ErrNoRows {
		return Delivery{}, ErrDeliveryNotFound
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("load delivery: %w", err)
	}

	// Only the merchant that owns the sub-order, or an active manager/cashier on
	// its staff, may stamp it. Anyone else gets NotFound so the endpoint cannot
	// probe delivery ids.
	allowed, err := merchantCanManageTx(ctx, tx, merchantID, callerID)
	if err != nil {
		return Delivery{}, err
	}
	if !allowed {
		return Delivery{}, ErrDeliveryNotFound
	}

	if status != DeliveryStatusRequested && status != DeliveryStatusAssigned {
		return Delivery{}, ErrDeliveryState
	}

	if !readyAt.Valid {
		if _, err := tx.ExecContext(ctx, `
			UPDATE deliveries SET vendor_ready_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
			WHERE id = $1`, deliveryID); err != nil {
			return Delivery{}, fmt.Errorf("mark delivery ready: %w", err)
		}
	}

	delivery, err := scanDelivery(tx.QueryRowContext(ctx, deliverySelect+` WHERE dl.id = $1`, deliveryID))
	if err != nil {
		return Delivery{}, fmt.Errorf("reload delivery: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, fmt.Errorf("commit delivery ready: %w", err)
	}
	return delivery, nil
}

// Decline records that a courier passed on an offer. The delivery stays open to
// other couriers and disappears from this courier's feed. Declining the same
// offer twice is harmless.
func (s *DeliveryService) Decline(ctx context.Context, driverUserID, deliveryID, reason string) error {
	deliveryID = strings.TrimSpace(deliveryID)
	if deliveryID == "" || strings.TrimSpace(driverUserID) == "" {
		return ErrInvalidDelivery
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 200 {
		reason = reason[:200]
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delivery decline: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, driverUserID, "driver"); err != nil {
		return err
	}

	var status string
	var expiresAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT status, expires_at FROM deliveries WHERE id = $1 FOR UPDATE`, deliveryID,
	).Scan(&status, &expiresAt)
	if err == sql.ErrNoRows {
		return ErrDeliveryNotFound
	}
	if err != nil {
		return fmt.Errorf("load delivery: %w", err)
	}
	if status != DeliveryStatusRequested {
		return ErrDeliveryState
	}
	if expiresAt.Valid && !expiresAt.Time.After(time.Now()) {
		return ErrDeliveryExpired
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO delivery_declines (delivery_id, driver_user_id, reason)
		VALUES ($1, $2, $3)
		ON CONFLICT (delivery_id, driver_user_id) DO NOTHING`,
		deliveryID, driverUserID, reason); err != nil {
		return fmt.Errorf("record delivery decline: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delivery decline: %w", err)
	}
	return nil
}

// ExpireStale closes requests that aged out, re-offers deliveries whose courier
// accepted but never collected, and confirms soft-completed orders whose
// customer never answered the prompt. It is safe to run from every replica:
// rows are locked with SKIP LOCKED and every update is idempotent.
//
// Expiring a request cancels the delivery, which releases the sub-order's
// partial unique index, and re-opens the sub-order (`orders.status = 'pending'`)
// so it can be re-published. Re-offering a stale accept clears the courier and
// mirrors `orders.status = 'requested'`. Auto-confirming keeps the order at
// delivered (already mirrored) and stamps `customer_confirmed_at`.
func (s *DeliveryService) ExpireStale(ctx context.Context) (expired, reopened, confirmed int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("begin delivery reaper: %w", err)
	}
	defer tx.Rollback()

	expiredOrders, err := reapDeliveries(ctx, tx, `
		UPDATE deliveries
		SET status = 'cancelled', cancelled_at = CURRENT_TIMESTAMP, updated_at = CURRENT_TIMESTAMP
		WHERE id IN (
			SELECT id FROM deliveries
			WHERE status = 'requested' AND expires_at <= CURRENT_TIMESTAMP
			ORDER BY expires_at
			LIMIT 100
			FOR UPDATE SKIP LOCKED
		)
		RETURNING order_id`)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("expire delivery requests: %w", err)
	}
	if len(expiredOrders) > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE orders
			SET status = 'pending', delivery_fee = 0, updated_at = CURRENT_TIMESTAMP
			WHERE id = ANY($1)
			  AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.order_id = orders.id AND d.service = 'liquor')`, pq.Array(expiredOrders)); err != nil {
			return 0, 0, 0, fmt.Errorf("re-open expired sub-orders: %w", err)
		}
	}

	reopenedOrders, err := reapDeliveries(ctx, tx, `
		UPDATE deliveries
		SET status = 'requested', driver_id = NULL, accepted_at = NULL,
		    expires_at = CURRENT_TIMESTAMP + make_interval(secs => $1),
		    updated_at = CURRENT_TIMESTAMP
		WHERE id IN (
			SELECT id FROM deliveries
			WHERE status = 'assigned' AND accepted_at IS NOT NULL
			  AND accepted_at <= CURRENT_TIMESTAMP - make_interval(secs => $2)
			ORDER BY accepted_at
			LIMIT 100
			FOR UPDATE SKIP LOCKED
		)
		RETURNING order_id`,
		int(s.policy.RequestTTL.Seconds()), int(s.policy.AcceptTTL.Seconds()))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("re-open stale accepts: %w", err)
	}
	if len(reopenedOrders) > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE orders
			SET status = 'requested', driver_id = NULL, updated_at = CURRENT_TIMESTAMP
			WHERE id = ANY($1)
			  AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.order_id = orders.id AND d.service = 'liquor')`, pq.Array(reopenedOrders)); err != nil {
			return 0, 0, 0, fmt.Errorf("mirror re-opened sub-orders: %w", err)
		}
	}

	confirmedOrders, err := reapDeliveries(ctx, tx, `
		UPDATE deliveries
		SET status = 'completed',
		    customer_confirmed_at = CURRENT_TIMESTAMP,
		    completed_at = COALESCE(completed_at, delivered_at),
		    updated_at = CURRENT_TIMESTAMP
		WHERE id IN (
			SELECT id FROM deliveries
			WHERE status = 'delivered' AND delivered_at IS NOT NULL
			  AND delivered_at <= CURRENT_TIMESTAMP - make_interval(secs => $1)
			ORDER BY delivered_at
			LIMIT 100
			FOR UPDATE SKIP LOCKED
		)
		RETURNING order_id`, int(s.policy.AutoConfirmTTL.Seconds()))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("auto-confirm delivered orders: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, 0, fmt.Errorf("commit delivery reaper: %w", err)
	}
	return len(expiredOrders), len(reopenedOrders), len(confirmedOrders), nil
}

// reapDeliveries runs one reaper UPDATE and returns the affected sub-order ids.
func reapDeliveries(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orderIDs := make([]string, 0)
	for rows.Next() {
		var orderID string
		if err := rows.Scan(&orderID); err != nil {
			return nil, err
		}
		orderIDs = append(orderIDs, orderID)
	}
	return orderIDs, rows.Err()
}

type deliveryTransition struct {
	callerID     string
	deliveryID   string
	role         string
	fromStatuses []string
	toStatus     string
	// assignDriver stores the caller's drivers row id on the delivery.
	assignDriver bool
	// mustBeDriver requires the caller to be the assigned courier.
	mustBeDriver bool
	// mustBeCustomer requires the caller to be the delivery's customer.
	mustBeCustomer bool
	// eitherParty allows the customer or the assigned courier.
	eitherParty bool
	// merchantActor requires the caller to be the merchant's owner or an active
	// manager/cashier. Used by the cashier release.
	merchantActor bool
	// proofKind asks the step to record a photo of that kind (pickup/dropoff);
	// photoURL must be non-empty.
	proofKind  string
	photoURL   string
	proofNotes string
	// recipientIDPhotoURL and recipientName are the liquor door-step identity
	// evidence: the national-ID photo and the name the courier read from it.
	// They are required when a liquor delivery is marked delivered.
	recipientIDPhotoURL string
	recipientName       string
	// verifyProofKind asks the step to mark the latest pending proof of that
	// kind verified by the caller. It is how the cashier release blesses the
	// pickup photo. Missing pending proof -> ErrProofRequired.
	verifyProofKind string
}

// transition applies one delivery state change under a row lock, so two callers
// cannot both observe the same source status, and mirrors the sub-order status.
// It is also where a step's evidence is written or verified, in the same
// transaction as the status change.
func (s *DeliveryService) transition(ctx context.Context, req deliveryTransition) (Delivery, error) {
	deliveryID := strings.TrimSpace(req.deliveryID)
	if deliveryID == "" || strings.TrimSpace(req.callerID) == "" {
		return Delivery{}, ErrInvalidDelivery
	}
	// A courier step that carries evidence must actually carry it. Validate
	// before opening a transaction: the request is malformed. Proofs are URLs:
	// the client uploads the image to object storage and sends the reference, so
	// only http(s) references are accepted.
	if req.proofKind != "" {
		if strings.TrimSpace(req.photoURL) == "" {
			return Delivery{}, ErrProofRequired
		}
		if err := validateProofURL(req.photoURL); err != nil {
			return Delivery{}, err
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Delivery{}, fmt.Errorf("begin delivery transition: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, req.callerID, req.role); err != nil {
		return Delivery{}, err
	}

	var status, customerID, orderID, merchantID, service, recipientName string
	var driverID sql.NullString
	var vendorReadyAt, expiresAt sql.NullTime
	err = tx.QueryRowContext(ctx, `
		SELECT status, customer_id, order_id, COALESCE(merchant_id, ''), service,
		       COALESCE(recipient_name, ''), driver_id, vendor_ready_at, expires_at
		FROM deliveries WHERE id = $1 FOR UPDATE`, deliveryID,
	).Scan(&status, &customerID, &orderID, &merchantID, &service, &recipientName, &driverID, &vendorReadyAt, &expiresAt)
	if err == sql.ErrNoRows {
		return Delivery{}, ErrDeliveryNotFound
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("load delivery: %w", err)
	}

	needsDriverRow := req.assignDriver || req.mustBeDriver || req.eitherParty
	var driverRowID string
	if needsDriverRow {
		driverRowID, err = driverRowForTx(ctx, tx, req.callerID)
		if err != nil {
			return Delivery{}, err
		}
	}

	// Assigning needs a courier profile but not ownership: the delivery is
	// unclaimed, so any courier may accept it. Acting on an assigned delivery
	// needs ownership.
	if req.assignDriver && driverRowID == "" {
		return Delivery{}, ErrDriverProfile
	}
	if req.mustBeDriver {
		if driverRowID == "" {
			return Delivery{}, ErrDriverProfile
		}
		if !driverOwnsDelivery(driverID.String, driverRowID, req.callerID) {
			// Do not reveal that someone else's delivery exists.
			return Delivery{}, ErrDeliveryNotFound
		}
	}
	if req.mustBeCustomer && customerID != req.callerID {
		return Delivery{}, ErrDeliveryNotFound
	}
	if req.merchantActor {
		allowed, err := merchantCanManageTx(ctx, tx, merchantID, req.callerID)
		if err != nil {
			return Delivery{}, err
		}
		if !allowed {
			return Delivery{}, ErrDeliveryNotFound
		}
	}
	if req.eitherParty && customerID != req.callerID && !driverOwnsDelivery(driverID.String, driverRowID, req.callerID) {
		return Delivery{}, ErrDeliveryNotFound
	}

	if !containsStatus(req.fromStatuses, status) {
		return Delivery{}, ErrDeliveryState
	}

	// Liquor may only be handed to the KYC-verified account holder. The stored
	// name is the verified one, so the courier's ID name must have the same name
	// tokens. This is a document/name check, not a biometric match.
	if err := validateLiquorHandoff(service, recipientName, req); err != nil {
		return Delivery{}, err
	}

	// Collecting a basket needs the merchant to have packed it. Readiness is
	// stamped independently of the courier, so this is a gate, not a status:
	// the delivery stays `assigned` and the courier is told to wait.
	if req.toStatus == DeliveryStatusPickedUp && !vendorReadyAt.Valid {
		return Delivery{}, ErrVendorNotReady
	}

	// An offer that has aged out cannot be accepted. The reaper will cancel it
	// shortly; refusing here closes the window immediately.
	if req.toStatus == DeliveryStatusAssigned && expiresAt.Valid && !expiresAt.Time.After(time.Now()) {
		return Delivery{}, ErrDeliveryExpired
	}

	// Tell a courier who is already carrying something before the unique index
	// fires. The per-table indexes are the real guarantee; this only covers the
	// cross-table case (a ride and a delivery at once) and gives a clearer error.
	if req.assignDriver {
		online, err := driverIsOnlineTx(ctx, tx, driverRowID)
		if err != nil {
			return Delivery{}, err
		}
		if !online {
			return Delivery{}, ErrDriverOffline
		}
		if err := validateCourierTierTx(ctx, tx, deliveryID, driverRowID); err != nil {
			return Delivery{}, err
		}
		busy, err := driverIsBusy(ctx, tx, driverRowID, req.callerID)
		if err != nil {
			return Delivery{}, err
		}
		if busy {
			return Delivery{}, ErrCourierBusy
		}
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE deliveries
		SET status = $2,
		    driver_id = CASE WHEN $3 THEN $4::text ELSE driver_id END,
		    accepted_at = CASE WHEN $2 = 'assigned' THEN CURRENT_TIMESTAMP ELSE accepted_at END,
		    picked_up_at = CASE WHEN $2 = 'picked_up' THEN COALESCE(picked_up_at, CURRENT_TIMESTAMP) ELSE picked_up_at END,
		    out_for_delivery_at = CASE WHEN $2 = 'out_for_delivery' THEN CURRENT_TIMESTAMP ELSE out_for_delivery_at END,
		    delivered_at = CASE WHEN $2 = 'delivered' THEN CURRENT_TIMESTAMP ELSE delivered_at END,
		    completed_at = CASE WHEN $2 = 'delivered' THEN COALESCE(completed_at, CURRENT_TIMESTAMP) ELSE completed_at END,
		    customer_confirmed_at = CASE WHEN $2 = 'completed' THEN CURRENT_TIMESTAMP ELSE customer_confirmed_at END,
		    released_by = CASE WHEN $2 = 'out_for_delivery' THEN $5::text ELSE released_by END,
		    cancelled_at = CASE WHEN $2 = 'cancelled' THEN CURRENT_TIMESTAMP ELSE cancelled_at END,
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1`,
		deliveryID, req.toStatus, req.assignDriver, driverRowID, req.callerID,
	); err != nil {
		if uniqueViolationOn(err, activeDeliveryDriverIndex) {
			return Delivery{}, ErrCourierBusy
		}
		return Delivery{}, fmt.Errorf("update delivery status: %w", err)
	}

	if err := recordTransitionProof(ctx, tx, deliveryID, req); err != nil {
		return Delivery{}, err
	}
	if req.toStatus == DeliveryStatusDelivered && service == "liquor" {
		if err := recordDeliveryProof(ctx, tx, deliveryID, ProofKindRecipientID,
			req.recipientIDPhotoURL, req.callerID,
			"recipient national ID checked against the verified account holder"); err != nil {
			return Delivery{}, err
		}
	}

	// Mirror onto the sub-order so the customer's order view keeps working.
	if orderStatus, ok := orderStatusForDelivery[req.toStatus]; ok && service != "liquor" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE orders
			SET status = $2,
			    driver_id = CASE WHEN $3 THEN $4::text ELSE driver_id END,
			    -- A cancellation re-opens the sub-order, so the fee quote goes with
			    -- it; the next publish prices it afresh.
			    delivery_fee = CASE WHEN $2 = 'pending' THEN 0 ELSE delivery_fee END,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $1`, orderID, orderStatus, req.assignDriver, driverRowID); err != nil {
			return Delivery{}, fmt.Errorf("mirror sub-order status: %w", err)
		}
	}

	delivery, err := scanDelivery(tx.QueryRowContext(ctx, deliverySelect+` WHERE dl.id = $1`, deliveryID))
	if err != nil {
		return Delivery{}, fmt.Errorf("reload delivery: %w", err)
	}
	withProofs, err := attachProofs(ctx, tx, []Delivery{delivery})
	if err != nil {
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, fmt.Errorf("commit delivery transition: %w", err)
	}
	return withProofs[0], nil
}

// validateProofURL accepts only an absolute http(s) URL. The photo itself lives
// in object storage; storing a javascript:/data: URI here would turn a proof
// field into a script or an entire image in the database.
func validateProofURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if len(raw) > 2048 {
		return fmt.Errorf("%w: photo_url is too long", ErrInvalidDelivery)
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("%w: photo_url must be an http(s) URL", ErrInvalidDelivery)
	}
	return nil
}

// recordTransitionProof writes or verifies the evidence a step carries. A
// courier step inserts a new photo and supersedes any pending one of the same
// kind; a merchant release verifies the pending pickup proof, failing with
// ErrProofRequired when there is nothing to verify.
func recordTransitionProof(ctx context.Context, tx *sql.Tx, deliveryID string, req deliveryTransition) error {
	if req.proofKind != "" {
		if err := recordDeliveryProof(ctx, tx, deliveryID, req.proofKind,
			req.photoURL, req.callerID, req.proofNotes); err != nil {
			return err
		}
	}

	if req.verifyProofKind != "" {
		var verified string
		err := tx.QueryRowContext(ctx, `
			UPDATE delivery_proofs
			SET status = 'verified',
			    verified_by = $2,
			    verified_at = CURRENT_TIMESTAMP
			WHERE id = (
			    SELECT id FROM delivery_proofs
			    WHERE delivery_id = $1 AND kind = $3 AND status = 'pending'
			    ORDER BY created_at DESC
			    LIMIT 1
			)
			RETURNING id`, deliveryID, req.callerID, req.verifyProofKind).Scan(&verified)
		if err == sql.ErrNoRows {
			return ErrProofRequired
		}
		if err != nil {
			return fmt.Errorf("verify delivery proof: %w", err)
		}
	}
	return nil
}

// recordDeliveryProof appends a courier photo and supersedes an older pending
// proof of the same kind. It is used by the normal transition step and by the
// liquor-only recipient-ID evidence captured with the dropoff photo.
func recordDeliveryProof(ctx context.Context, tx *sql.Tx, deliveryID, kind, photoURL, takenBy, notes string) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE delivery_proofs
		SET status = 'rejected',
		    rejection_reason = 'superseded by a newer photo',
		    verified_at = CURRENT_TIMESTAMP
		WHERE delivery_id = $1 AND kind = $2 AND status = 'pending'`,
		deliveryID, kind); err != nil {
		return fmt.Errorf("supersede pending proof: %w", err)
	}
	notes = strings.TrimSpace(notes)
	if len(notes) > 280 {
		notes = notes[:280]
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO delivery_proofs (delivery_id, kind, photo_url, taken_by, notes)
		VALUES ($1, $2, $3, $4, $5)`,
		deliveryID, kind, strings.TrimSpace(photoURL), takenBy, notes); err != nil {
		return fmt.Errorf("record delivery proof: %w", err)
	}
	return nil
}

// validateLiquorHandoff enforces the extra door-step identity evidence a liquor
// delivery needs. The verified name comes from the customer's KYC record and is
// snapshotted on the delivery; the courier must supply both the national-ID
// photo and the name read from that ID.
func validateLiquorHandoff(service, verifiedRecipientName string, req deliveryTransition) error {
	if service != "liquor" || req.toStatus != DeliveryStatusDelivered {
		return nil
	}
	if strings.TrimSpace(verifiedRecipientName) == "" {
		return fmt.Errorf("%w: liquor delivery has no verified recipient", ErrInvalidDelivery)
	}
	if strings.TrimSpace(req.recipientIDPhotoURL) == "" {
		return fmt.Errorf("%w: recipient national-ID photo is required", ErrProofRequired)
	}
	if err := validateProofURL(req.recipientIDPhotoURL); err != nil {
		return err
	}
	if !deliveryRecipientMatches(verifiedRecipientName, req.recipientName) {
		return fmt.Errorf("%w: recipient name does not match the verified account holder", ErrInvalidDelivery)
	}
	return nil
}

// deliveryRecipientMatches compares name tokens, ignoring case and punctuation,
// the same way the liquor checkout gate does. It is order-insensitive but does
// not accept a subset: "John" does not match "John Peter Doe".
func deliveryRecipientMatches(verifiedName, presentedName string) bool {
	verified := deliveryNameTokens(verifiedName)
	presented := deliveryNameTokens(presentedName)
	if len(verified) == 0 || len(presented) == 0 || len(verified) != len(presented) {
		return false
	}
	counts := make(map[string]int, len(verified))
	for _, token := range verified {
		counts[token]++
	}
	for _, token := range presented {
		if counts[token] == 0 {
			return false
		}
		counts[token]--
	}
	return true
}

func deliveryNameTokens(value string) []string {
	normalized := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, value)
	return strings.Fields(normalized)
}

// validateCourierTierTx re-checks the delivery's booked tier against the
// courier's vehicle. The feed already filters, but a stale offer or a vehicle
// change between feed and accept must not let the wrong vehicle take the job.
func validateCourierTierTx(ctx context.Context, tx *sql.Tx, deliveryID, driverRowID string) error {
	var requestedClass, mineClass sql.NullString
	var requestedSeats, mineSeats sql.NullInt64
	var requestedCargo, mineCargo sql.NullFloat64
	var mineServices pq.StringArray
	err := tx.QueryRowContext(ctx, `
		SELECT requested.vehicle_class, requested.passenger_capacity, requested.cargo_capacity_kg,
		       mine.vehicle_class, mine.passenger_capacity, mine.cargo_capacity_kg,
		       COALESCE(mine.services, ARRAY[]::text[])
		FROM deliveries dl
		LEFT JOIN vehicle_types requested ON requested.id = dl.vehicle_type_id
		LEFT JOIN drivers d ON d.id = $2
		LEFT JOIN vehicle_types mine ON mine.id = d.vehicle_type_id
		WHERE dl.id = $1`, deliveryID, driverRowID,
	).Scan(&requestedClass, &requestedSeats, &requestedCargo,
		&mineClass, &mineSeats, &mineCargo, &mineServices)
	if err != nil {
		return fmt.Errorf("load delivery tier: %w", err)
	}
	// No tier preference means any delivery vehicle is acceptable.
	if !requestedClass.Valid {
		return nil
	}
	if !mineClass.Valid || !containsText(mineServices, ServiceDelivery) {
		return ErrVehicleCannotServe
	}
	if requestedClass.String != mineClass.String ||
		requestedSeats.Int64 > mineSeats.Int64 ||
		requestedCargo.Float64 > mineCargo.Float64 {
		return ErrVehicleCannotServe
	}
	return nil
}

// containsText reports whether values contains target.
func containsText(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// driverIsBusy reports whether the caller already holds an active delivery or
// ride. The delivery half is also enforced by a unique index; the ride half
// cannot be, since it lives in another table.
func driverIsBusy(ctx context.Context, tx *sql.Tx, driverRowID, callerID string) (bool, error) {
	var busy int
	if err := tx.QueryRowContext(ctx, `
		SELECT
		  (SELECT COUNT(*) FROM deliveries WHERE status IN ('assigned', 'picked_up', 'out_for_delivery')
		     AND (driver_id = $1 OR driver_id = $2))
		+ (SELECT COUNT(*) FROM taxi_trips WHERE status IN ('accepted', 'in_transit')
		     AND (driver_id = $1 OR driver_id = $2))`,
		driverRowID, callerID,
	).Scan(&busy); err != nil {
		return false, fmt.Errorf("check driver availability: %w", err)
	}
	return busy > 0, nil
}

// driverOwnsDelivery reports whether the driver_id stored on the row belongs to
// the caller.
func driverOwnsDelivery(storedDriverID, driverRowID, callerID string) bool {
	if storedDriverID == "" {
		return false
	}
	if driverRowID != "" && storedDriverID == driverRowID {
		return true
	}
	return storedDriverID == callerID
}

// Get returns a delivery the caller is party to. The customer and the assigned
// courier both read it; anyone else gets ErrDeliveryNotFound so the endpoint
// cannot probe ids.
func (s *DeliveryService) Get(ctx context.Context, callerID, deliveryID string) (Delivery, error) {
	deliveryID = strings.TrimSpace(deliveryID)
	if deliveryID == "" {
		return Delivery{}, ErrInvalidDelivery
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Delivery{}, fmt.Errorf("begin delivery read: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, callerID, "user"); err != nil {
		return Delivery{}, err
	}

	delivery, err := scanDelivery(tx.QueryRowContext(ctx, deliverySelect+`
		WHERE dl.id = $1 AND (
		    dl.customer_id = $2
		    OR d.user_id = $2
		    OR dl.driver_id = $2
		    OR EXISTS (SELECT 1 FROM businesses b WHERE b.id = dl.merchant_id AND b.owner_id = $2)
		    OR EXISTS (SELECT 1 FROM business_staff s
		               WHERE s.business_id = dl.merchant_id
		                 AND s.user_id = $2
		                 AND s.is_active
		                 AND s.role IN ('manager', 'cashier'))
		)`,
		deliveryID, callerID))
	if err == sql.ErrNoRows {
		return Delivery{}, ErrDeliveryNotFound
	}
	if err != nil {
		return Delivery{}, fmt.Errorf("load delivery: %w", err)
	}
	withProofs, err := attachProofs(ctx, tx, []Delivery{delivery})
	if err != nil {
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, fmt.Errorf("commit delivery read: %w", err)
	}
	return withProofs[0], nil
}

// ListOrderDeliveries returns the deliveries of one checkout group, for the
// customer tracking their order. Newest first.
func (s *DeliveryService) ListOrderDeliveries(ctx context.Context, customerID, parentOrderID string) ([]Delivery, error) {
	parentOrderID = strings.TrimSpace(parentOrderID)
	if parentOrderID == "" {
		return nil, ErrInvalidDelivery
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin order deliveries: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, customerID, "user"); err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, deliverySelect+`
		WHERE (dl.parent_order_id = $1 OR dl.order_id = $1) AND dl.customer_id = $2
		ORDER BY dl.created_at ASC`, parentOrderID, customerID)
	if err != nil {
		return nil, fmt.Errorf("query order deliveries: %w", err)
	}

	deliveries := make([]Delivery, 0)
	for rows.Next() {
		delivery, err := scanDelivery(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		deliveries = append(deliveries, delivery)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if deliveries, err = attachProofs(ctx, tx, deliveries); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit order deliveries: %w", err)
	}
	return deliveries, nil
}

// ListHistory returns the courier's finished deliveries, newest first.
func (s *DeliveryService) ListHistory(ctx context.Context, driverUserID string, limit int) ([]Delivery, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin delivery history: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, driverUserID, "driver"); err != nil {
		return nil, err
	}

	rows, err := tx.QueryContext(ctx, deliverySelect+`
		WHERE (dl.driver_id = $1 OR d.user_id = $1)
		  AND dl.status IN ('delivered', 'completed', 'cancelled')
		ORDER BY COALESCE(dl.completed_at, dl.delivered_at, dl.cancelled_at, dl.updated_at) DESC
		LIMIT $2`, driverUserID, limit)
	if err != nil {
		return nil, fmt.Errorf("query delivery history: %w", err)
	}

	deliveries := make([]Delivery, 0)
	for rows.Next() {
		delivery, err := scanDelivery(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		deliveries = append(deliveries, delivery)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if deliveries, err = attachProofs(ctx, tx, deliveries); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit delivery history: %w", err)
	}
	return deliveries, nil
}

// ListMerchantDeliveries returns the deliveries of every business the caller can
// manage: owned businesses plus those where they are an active manager/cashier.
// It is the cashier's order queue, so it is scoped by membership rather than by
// the driver/customer parties Get allows. Optional statuses narrow the queue
// (for example `picked_up` for orders waiting for release); an empty filter
// returns everything, newest first. businessID optionally narrows the queue to
// one business when a vendor runs several.
func (s *DeliveryService) ListMerchantDeliveries(ctx context.Context, callerID string, statuses []string, businessID string, limit int) ([]Delivery, error) {
	callerID = strings.TrimSpace(callerID)
	if callerID == "" {
		return nil, ErrInvalidDelivery
	}
	businessID = strings.TrimSpace(businessID)
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	statuses = validDeliveryStatuses(statuses)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin merchant deliveries: %w", err)
	}
	defer tx.Rollback()
	if err := setDeliveryContext(ctx, tx, callerID, "user"); err != nil {
		return nil, err
	}

	var filter any
	if len(statuses) > 0 {
		filter = pq.Array(statuses)
	}
	rows, err := tx.QueryContext(ctx, deliverySelect+`
		WHERE ($1::text[] IS NULL OR dl.status = ANY($1))
		  AND ($4::text = '' OR dl.merchant_id = $4)
		  AND (
		      EXISTS (SELECT 1 FROM businesses b
		              WHERE b.id = dl.merchant_id AND b.owner_id = $2)
		      OR EXISTS (SELECT 1 FROM business_staff s
		                 WHERE s.business_id = dl.merchant_id
		                   AND s.user_id = $2
		                   AND s.is_active
		                   AND s.role IN ('manager', 'cashier'))
		  )
		ORDER BY dl.created_at DESC
		LIMIT $3`, filter, callerID, limit, businessID)
	if err != nil {
		return nil, fmt.Errorf("query merchant deliveries: %w", err)
	}

	deliveries := make([]Delivery, 0)
	for rows.Next() {
		delivery, err := scanDelivery(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		deliveries = append(deliveries, delivery)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if deliveries, err = attachProofs(ctx, tx, deliveries); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit merchant deliveries: %w", err)
	}
	return deliveries, nil
}

// validDeliveryStatuses drops unknown statuses so a typo cannot silently widen
// a queue, and returns nil for an empty filter.
func validDeliveryStatuses(statuses []string) []string {
	if len(statuses) == 0 {
		return nil
	}
	known := map[string]bool{
		DeliveryStatusRequested:      true,
		DeliveryStatusAssigned:       true,
		DeliveryStatusPickedUp:       true,
		DeliveryStatusOutForDelivery: true,
		DeliveryStatusDelivered:      true,
		DeliveryStatusCompleted:      true,
		DeliveryStatusCancelled:      true,
	}
	out := make([]string, 0, len(statuses))
	seen := make(map[string]bool, len(statuses))
	for _, status := range statuses {
		status = strings.TrimSpace(status)
		if known[status] && !seen[status] {
			out = append(out, status)
			seen[status] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func setDeliveryContext(ctx context.Context, tx *sql.Tx, userID, role string) error {
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_user_id', $1, true)", userID); err != nil {
		return fmt.Errorf("set delivery access context: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SELECT set_config('app.current_user_roles', $1, true)", role); err != nil {
		return fmt.Errorf("set delivery role context: %w", err)
	}
	return nil
}
