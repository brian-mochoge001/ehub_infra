package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ehub/platform/realtime"

	"github.com/redis/go-redis/v9"
)

// Event is the JSON envelope published to a driver's realtime channel. The
// gateway forwards it as a server-sent event without interpreting Data.
type Event struct {
	Type string    `json:"type"`
	At   time.Time `json:"at"`
	Data any       `json:"data"`
}

// GeoPoint is the wire shape for a coordinate in a realtime event.
type GeoPoint struct {
	Latitude  float64 `json:"lat"`
	Longitude float64 `json:"lng"`
}

func geoPoint(location Location) GeoPoint {
	return GeoPoint{Latitude: location.Latitude, Longitude: location.Longitude}
}

// RideOfferEvent is a new open ride request pushed to an eligible driver.
type RideOfferEvent struct {
	TripID          string    `json:"trip_id"`
	Pickup          GeoPoint  `json:"pickup"`
	Dropoff         GeoPoint  `json:"dropoff"`
	VehicleType     string    `json:"vehicle_type,omitempty"`
	TotalAmount     string    `json:"total_amount"`
	Currency        string    `json:"currency"`
	DistanceKm      float64   `json:"distance_km"`
	DurationMinutes float64   `json:"duration_minutes"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// DeliveryOfferEvent is a new open courier task pushed to an eligible courier.
type DeliveryOfferEvent struct {
	DeliveryID      string    `json:"delivery_id"`
	OrderID         string    `json:"order_id"`
	ParentOrderID   string    `json:"parent_order_id,omitempty"`
	Service         string    `json:"service"`
	Pickup          GeoPoint  `json:"pickup"`
	Dropoff         *GeoPoint `json:"dropoff,omitempty"`
	FareAmount      string    `json:"fare_amount"`
	FareCurrency    string    `json:"fare_currency"`
	DistanceKm      float64   `json:"distance_km"`
	DurationMinutes float64   `json:"duration_minutes"`
	ExpiresAt       time.Time `json:"expires_at"`
}

// DriverLocationEvent is the live position consumed by a rider's trip stream.
type DriverLocationEvent struct {
	DriverID  string    `json:"driver_id"`
	Latitude  float64   `json:"lat"`
	Longitude float64   `json:"lng"`
	At        time.Time `json:"at"`
}

// EventPublisher is the dispatch-side realtime seam. A nil or unavailable
// publisher is best-effort: polling remains the fallback.
type EventPublisher interface {
	PublishDriver(ctx context.Context, driverID string, event Event) error
	PublishDriverLocation(ctx context.Context, driverID string, location Location) error
}

// RedisEventPublisher publishes events to the same Redis instance the location
// index and reservations use.
type RedisEventPublisher struct {
	client *redis.Client
}

func NewRedisEventPublisher(client *redis.Client) *RedisEventPublisher {
	return &RedisEventPublisher{client: client}
}

func (p *RedisEventPublisher) PublishDriver(ctx context.Context, driverID string, event Event) error {
	if p == nil || p.client == nil {
		return errors.New("event publisher is not configured")
	}
	driverID = strings.TrimSpace(driverID)
	if driverID == "" {
		return errors.New("driver id is required")
	}
	if event.At.IsZero() {
		event.At = time.Now()
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode driver event: %w", err)
	}
	if err := p.client.Publish(ctx, realtime.DriverChannel(driverID), raw).Err(); err != nil {
		return fmt.Errorf("publish driver event: %w", err)
	}
	return nil
}

func (p *RedisEventPublisher) PublishDriverLocation(ctx context.Context, driverID string, location Location) error {
	if p == nil || p.client == nil {
		return errors.New("event publisher is not configured")
	}
	driverID = strings.TrimSpace(driverID)
	if driverID == "" {
		return errors.New("driver id is required")
	}
	event := Event{
		Type: "driver_location",
		At:   time.Now(),
		Data: DriverLocationEvent{
			DriverID:  driverID,
			Latitude:  location.Latitude,
			Longitude: location.Longitude,
			At:        time.Now(),
		},
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode driver location event: %w", err)
	}
	if err := p.client.Publish(ctx, realtime.DriverLocationChannel(driverID), raw).Err(); err != nil {
		return fmt.Errorf("publish driver location event: %w", err)
	}
	return nil
}

// RideOfferNotifier pushes a newly published ride to the drivers the finder
// considers eligible. It is deliberately separate from the polled feed: a
// dropped event must not lose the offer.
type RideOfferNotifier interface {
	NotifyRideOffer(ctx context.Context, trip Trip) error
}

// DeliveryOfferNotifier pushes a newly published delivery to its eligible
// couriers.
type DeliveryOfferNotifier interface {
	NotifyDeliveryOffers(ctx context.Context, deliveries []Delivery, driverIDs []string) error
}

// OfferNotifier implements both offer notifiers over the finder and publisher.
type OfferNotifier struct {
	finder    NearbyDriverFinder
	publisher EventPublisher
}

func NewOfferNotifier(finder NearbyDriverFinder, publisher EventPublisher) *OfferNotifier {
	return &OfferNotifier{finder: finder, publisher: publisher}
}

func (n *OfferNotifier) NotifyRideOffer(ctx context.Context, trip Trip) error {
	if n == nil || n.finder == nil || n.publisher == nil {
		return nil
	}
	matches, err := n.finder.NearbyDrivers(ctx, trip.Pickup, ServiceRide, trip.VehicleType, 50)
	if err != nil {
		return fmt.Errorf("find ride offer drivers: %w", err)
	}
	event := Event{
		Type: "ride_offer",
		At:   time.Now(),
		Data: RideOfferEvent{
			TripID:          trip.ID,
			Pickup:          geoPoint(trip.Pickup),
			Dropoff:         geoPoint(trip.Dropoff),
			VehicleType:     trip.VehicleType,
			TotalAmount:     trip.TotalAmount,
			Currency:        trip.Currency,
			DistanceKm:      trip.DistanceKm,
			DurationMinutes: trip.DurationMinutes,
			ExpiresAt:       trip.ExpiresAt,
		},
	}
	return n.publishToDrivers(ctx, matches, event)
}

func (n *OfferNotifier) NotifyDeliveryOffers(ctx context.Context, deliveries []Delivery, driverIDs []string) error {
	if n == nil || n.publisher == nil || len(deliveries) == 0 || len(driverIDs) == 0 {
		return nil
	}
	var failures []error
	for _, delivery := range deliveries {
		var dropoff *GeoPoint
		if delivery.Dropoff != nil {
			point := geoPoint(*delivery.Dropoff)
			dropoff = &point
		}
		event := Event{
			Type: "delivery_offer",
			At:   time.Now(),
			Data: DeliveryOfferEvent{
				DeliveryID:      delivery.ID,
				OrderID:         delivery.OrderID,
				ParentOrderID:   delivery.ParentOrderID,
				Service:         delivery.Service,
				Pickup:          geoPoint(delivery.Pickup),
				Dropoff:         dropoff,
				FareAmount:      delivery.FareAmount,
				FareCurrency:    delivery.FareCurrency,
				DistanceKm:      delivery.DistanceKm,
				DurationMinutes: delivery.DurationMinutes,
				ExpiresAt:       delivery.ExpiresAt,
			},
		}
		for _, driverID := range driverIDs {
			if err := n.publisher.PublishDriver(ctx, driverID, event); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

func (n *OfferNotifier) publishToDrivers(ctx context.Context, matches []DriverMatch, event Event) error {
	var failures []error
	for _, match := range matches {
		if err := n.publisher.PublishDriver(ctx, match.DriverID, event); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

var (
	_ EventPublisher        = (*RedisEventPublisher)(nil)
	_ RideOfferNotifier     = (*OfferNotifier)(nil)
	_ DeliveryOfferNotifier = (*OfferNotifier)(nil)
)
