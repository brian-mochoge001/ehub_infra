package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type stubReservationStore struct {
	token      string
	acquireErr error
	releases   []string
	releaseErr error
}

func (s *stubReservationStore) Acquire(_ context.Context, _, _, _ string, _ time.Duration) (string, error) {
	return s.token, s.acquireErr
}

func (s *stubReservationStore) Release(_ context.Context, kind, jobID, driverID, token string) error {
	s.releases = append(s.releases, kind+":"+jobID+":"+driverID+":"+token)
	return s.releaseErr
}

func TestRedisReservationStoreRejectsConcurrentJobAccepts(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	store := NewRedisReservationStore(client)
	ctx := context.Background()

	token, err := store.Acquire(ctx, ReservationKindRide, "trip-1", "driver-1", reservationTTL)
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	if token == "" {
		t.Fatal("first acquire returned an empty token")
	}
	if _, err := store.Acquire(ctx, ReservationKindRide, "trip-1", "driver-2", reservationTTL); !errors.Is(err, ErrReservationJobBusy) {
		t.Fatalf("second acquire error = %v, want ErrReservationJobBusy", err)
	}

	if err := store.Release(ctx, ReservationKindRide, "trip-1", "driver-1", token); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := store.Acquire(ctx, ReservationKindRide, "trip-1", "driver-2", reservationTTL); err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
}

func TestRedisReservationStoreRejectsOneDriverAcceptingTwoJobs(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	store := NewRedisReservationStore(client)
	ctx := context.Background()

	if _, err := store.Acquire(ctx, ReservationKindRide, "trip-1", "driver-1", reservationTTL); err != nil {
		t.Fatalf("acquire ride: %v", err)
	}
	if _, err := store.Acquire(ctx, ReservationKindDelivery, "delivery-1", "driver-1", reservationTTL); !errors.Is(err, ErrReservationDriverBusy) {
		t.Fatalf("second acquire error = %v, want ErrReservationDriverBusy", err)
	}

	// The failed delivery acquire must not leave its job key behind.
	if _, err := store.Acquire(ctx, ReservationKindDelivery, "delivery-1", "driver-2", reservationTTL); err != nil {
		t.Fatalf("acquire delivery with another driver: %v", err)
	}
}

func TestRedisReservationStoreExpiresAndDoesNotReleaseAnotherToken(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	store := NewRedisReservationStore(client)
	ctx := context.Background()

	first, err := store.Acquire(ctx, ReservationKindRide, "trip-1", "driver-1", 10*time.Second)
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	server.FastForward(11 * time.Second)

	second, err := store.Acquire(ctx, ReservationKindRide, "trip-1", "driver-2", 10*time.Second)
	if err != nil {
		t.Fatalf("acquire after expiry: %v", err)
	}
	if second == first {
		t.Fatal("re-acquired reservation reused the old token")
	}

	// The old request must not delete the new owner's reservation.
	if err := store.Release(ctx, ReservationKindRide, "trip-1", "driver-1", first); err != nil {
		t.Fatalf("stale release: %v", err)
	}
	if _, err := store.Acquire(ctx, ReservationKindRide, "trip-1", "driver-3", reservationTTL); !errors.Is(err, ErrReservationJobBusy) {
		t.Fatalf("acquire after stale release error = %v, want ErrReservationJobBusy", err)
	}
}

func TestReserveAcceptanceFailsOpenWhenRedisIsUnavailable(t *testing.T) {
	store := &stubReservationStore{acquireErr: errors.New("redis unavailable")}
	release, err := reserveAcceptance(context.Background(), store, ReservationKindRide, "trip-1", "driver-1")
	if err != nil {
		t.Fatalf("reserveAcceptance error = %v, want fail-open", err)
	}
	if release == nil {
		t.Fatal("reserveAcceptance returned a nil release function")
	}
	release()
	if len(store.releases) != 0 {
		t.Fatalf("fail-open release called Redis: %v", store.releases)
	}
}

func TestReserveAcceptanceReleasesTheAcquiredToken(t *testing.T) {
	store := &stubReservationStore{token: "token-1"}
	release, err := reserveAcceptance(context.Background(), store, ReservationKindRide, "trip-1", "driver-1")
	if err != nil {
		t.Fatalf("reserveAcceptance: %v", err)
	}
	release()
	if len(store.releases) != 1 || store.releases[0] != "ride:trip-1:driver-1:token-1" {
		t.Fatalf("releases = %v, want one release with the acquired token", store.releases)
	}
}

func TestAcceptTripMapsReservationConflicts(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"driver conflict", ErrReservationDriverBusy, ErrDriverBusy},
		{"job conflict", ErrReservationJobBusy, ErrRideState},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service := &RideService{reservations: &stubReservationStore{acquireErr: tc.err}}
			_, err := service.AcceptTrip(context.Background(), "driver-1", "trip-1")
			if !errors.Is(err, tc.want) {
				t.Fatalf("AcceptTrip error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestDeliveryAcceptMapsReservationConflicts(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"driver conflict", ErrReservationDriverBusy, ErrCourierBusy},
		{"job conflict", ErrReservationJobBusy, ErrDeliveryState},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service := &DeliveryService{reservations: &stubReservationStore{acquireErr: tc.err}}
			_, err := service.Accept(context.Background(), "driver-1", "delivery-1")
			if !errors.Is(err, tc.want) {
				t.Fatalf("Accept error = %v, want %v", err, tc.want)
			}
		})
	}
}
