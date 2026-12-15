package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"ehub/platform/realtime"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type recordingPublisher struct {
	drivers   []string
	events    []Event
	locations []Location
	err       error
}

func (p *recordingPublisher) PublishDriver(_ context.Context, driverID string, event Event) error {
	p.drivers = append(p.drivers, driverID)
	p.events = append(p.events, event)
	return p.err
}

func (p *recordingPublisher) PublishDriverLocation(_ context.Context, driverID string, location Location) error {
	p.drivers = append(p.drivers, driverID)
	p.locations = append(p.locations, location)
	return p.err
}

type stubNearbyFinder struct {
	matches []DriverMatch
	err     error
	pickup  Location
	service string
	vehicle string
	limit   int
}

func (f *stubNearbyFinder) NearbyDrivers(_ context.Context, pickup Location, service, vehicle string, limit int) ([]DriverMatch, error) {
	f.pickup = pickup
	f.service = service
	f.vehicle = vehicle
	f.limit = limit
	return f.matches, f.err
}

func TestOfferNotifierPushesRideToEligibleDrivers(t *testing.T) {
	finder := &stubNearbyFinder{matches: []DriverMatch{
		{DriverID: "driver-1"},
		{DriverID: "driver-2"},
	}}
	publisher := &recordingPublisher{}
	notifier := NewOfferNotifier(finder, publisher)
	trip := Trip{
		ID:              "trip-1",
		Pickup:          Location{Latitude: -1.2864, Longitude: 36.8172},
		Dropoff:         Location{Latitude: -1.2635, Longitude: 36.8025},
		VehicleType:     "economy",
		TotalAmount:     "585.00",
		Currency:        "KES",
		DistanceKm:      8.4,
		DurationMinutes: 17,
	}

	if err := notifier.NotifyRideOffer(context.Background(), trip); err != nil {
		t.Fatal(err)
	}
	if len(publisher.drivers) != 2 || publisher.drivers[0] != "driver-1" || publisher.drivers[1] != "driver-2" {
		t.Fatalf("published drivers = %v, want driver-1 and driver-2", publisher.drivers)
	}
	if finder.service != ServiceRide || finder.vehicle != "economy" || finder.limit != 50 {
		t.Fatalf("finder call = service %q vehicle %q limit %d", finder.service, finder.vehicle, finder.limit)
	}
	offer, ok := publisher.events[0].Data.(RideOfferEvent)
	if !ok {
		t.Fatalf("event data type = %T, want RideOfferEvent", publisher.events[0].Data)
	}
	if publisher.events[0].Type != "ride_offer" || offer.TripID != "trip-1" || offer.TotalAmount != "585.00" {
		t.Fatalf("event = %+v", publisher.events[0])
	}
}

func TestOfferNotifierPushesEveryDeliveryToEveryCourier(t *testing.T) {
	publisher := &recordingPublisher{}
	notifier := NewOfferNotifier(nil, publisher)
	deliveries := []Delivery{
		{ID: "delivery-1", OrderID: "order-1", Service: "food", Pickup: Location{Latitude: -1.28, Longitude: 36.81}, DistanceKm: 3, DurationMinutes: 9, FareAmount: "180.00", FareCurrency: "KES"},
		{ID: "delivery-2", OrderID: "order-2", Service: "grocery", Pickup: Location{Latitude: -1.29, Longitude: 36.82}, DistanceKm: 4, DurationMinutes: 12, FareAmount: "220.00", FareCurrency: "KES"},
	}

	if err := notifier.NotifyDeliveryOffers(context.Background(), deliveries, []string{"driver-1", "driver-2"}); err != nil {
		t.Fatal(err)
	}
	if len(publisher.events) != 4 {
		t.Fatalf("published %d events, want 4", len(publisher.events))
	}
	for _, event := range publisher.events {
		offer, ok := event.Data.(DeliveryOfferEvent)
		if !ok {
			t.Fatalf("event data type = %T, want DeliveryOfferEvent", event.Data)
		}
		if event.Type != "delivery_offer" || offer.FareCurrency != "KES" {
			t.Fatalf("event = %+v", event)
		}
	}
}

func TestOfferNotifierReturnsFinderFailure(t *testing.T) {
	finder := &stubNearbyFinder{err: errors.New("index unavailable")}
	notifier := NewOfferNotifier(finder, &recordingPublisher{})
	if err := notifier.NotifyRideOffer(context.Background(), Trip{ID: "trip-1"}); err == nil {
		t.Fatal("NotifyRideOffer() error = nil, want finder failure")
	}
}

func TestRedisEventPublisherPublishesDriverLocation(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	ctx := context.Background()

	pubsub := client.Subscribe(ctx, realtime.DriverLocationChannel("driver-1"))
	defer pubsub.Close()
	if _, err := pubsub.Receive(ctx); err != nil {
		t.Fatal(err)
	}

	publisher := NewRedisEventPublisher(client)
	location := Location{Latitude: -1.2864, Longitude: 36.8172}
	if err := publisher.PublishDriverLocation(ctx, "driver-1", location); err != nil {
		t.Fatal(err)
	}

	select {
	case message := <-pubsub.Channel():
		var event Event
		if err := json.Unmarshal([]byte(message.Payload), &event); err != nil {
			t.Fatal(err)
		}
		if event.Type != "driver_location" {
			t.Fatalf("event type = %q, want driver_location", event.Type)
		}
		data, ok := event.Data.(map[string]any)
		if !ok {
			t.Fatalf("event data type = %T, want object", event.Data)
		}
		if data["driver_id"] != "driver-1" {
			t.Fatalf("driver_id = %v, want driver-1", data["driver_id"])
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for driver location event")
	}
}

func TestRedisEventPublisherRejectsEmptyDriver(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	publisher := NewRedisEventPublisher(client)
	if err := publisher.PublishDriver(context.Background(), " ", Event{Type: "test"}); err == nil {
		t.Fatal("PublishDriver() error = nil, want empty-driver error")
	}
}
