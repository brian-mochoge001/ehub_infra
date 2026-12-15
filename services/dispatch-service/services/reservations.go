package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// ReservationKind identifies the job namespace used by an accept reservation.
const (
	ReservationKindRide     = "ride"
	ReservationKindDelivery = "delivery"
)

// reservationTTL bounds an in-flight accept. It is intentionally short: the
// reservation only covers the gap between the client's accept and the Postgres
// commit. Postgres row locks and partial unique indexes remain the final
// authority, so a lock that outlives a crashed request cannot strand a job.
const reservationTTL = 15 * time.Second

// Reservation conflicts are distinct from a driver who is already busy in
// Postgres: the caller can retry a job conflict after the competing accept
// finishes, while a driver conflict means this driver is accepting something
// else right now.
var (
	ErrReservationJobBusy    = errors.New("job is already being accepted")
	ErrReservationDriverBusy = errors.New("driver is already accepting another job")
)

// ReservationStore is the accept-time mutex around a job and a driver. Acquire
// returns a token that must be passed to Release; a non-conflict error means
// the store is unavailable and the caller should fall back to Postgres.
type ReservationStore interface {
	Acquire(ctx context.Context, kind, jobID, driverID string, ttl time.Duration) (token string, err error)
	Release(ctx context.Context, kind, jobID, driverID, token string) error
}

// RedisReservationStore implements ReservationStore with two SET NX EX keys:
// one per job and one per driver. The job key makes concurrent accepts of the
// same offer cheap to reject; the driver key catches a courier trying to accept
// a ride and a delivery at the same time across replicas.
type RedisReservationStore struct {
	client *redis.Client
}

func NewRedisReservationStore(client *redis.Client) *RedisReservationStore {
	return &RedisReservationStore{client: client}
}

// Acquire atomically claims both keys. A Lua script keeps the two SET NX EX
// operations together so a failed driver claim cannot leave the job key behind.
var acquireReservationScript = redis.NewScript(`
local job = KEYS[1]
local driver = KEYS[2]
local token = ARGV[1]
local ttl = tonumber(ARGV[2])
if not redis.call('SET', job, token, 'NX', 'EX', ttl) then
  return 0
end
if not redis.call('SET', driver, token, 'NX', 'EX', ttl) then
  redis.call('DEL', job)
  return -1
end
return 1
`)

// releaseReservationScript only deletes a key if this request still owns it, so
// an expired reservation that was re-acquired by someone else is not released
// by the old request.
var releaseReservationScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
  redis.call('DEL', KEYS[1])
end
if redis.call('GET', KEYS[2]) == ARGV[1] then
  redis.call('DEL', KEYS[2])
end
return 1
`)

func (r *RedisReservationStore) Acquire(ctx context.Context, kind, jobID, driverID string, ttl time.Duration) (string, error) {
	if r == nil || r.client == nil {
		return "", errors.New("reservation store is not configured")
	}
	if kind == "" || jobID == "" || driverID == "" {
		return "", errors.New("reservation kind, job and driver are required")
	}
	if ttl <= 0 {
		ttl = reservationTTL
	}
	seconds := int64(ttl / time.Second)
	if seconds < 1 {
		seconds = 1
	}

	token, err := newReservationToken()
	if err != nil {
		return "", fmt.Errorf("create reservation token: %w", err)
	}
	result, err := acquireReservationScript.Run(ctx, r.client,
		[]string{reservationJobKey(kind, jobID), reservationDriverKey(driverID)},
		token, seconds,
	).Int()
	if err != nil {
		return "", fmt.Errorf("acquire %s reservation for %s: %w", kind, jobID, err)
	}
	switch result {
	case 1:
		return token, nil
	case -1:
		return "", ErrReservationDriverBusy
	default:
		return "", ErrReservationJobBusy
	}
}

func (r *RedisReservationStore) Release(ctx context.Context, kind, jobID, driverID, token string) error {
	if r == nil || r.client == nil {
		return errors.New("reservation store is not configured")
	}
	if kind == "" || jobID == "" || driverID == "" || token == "" {
		return errors.New("reservation kind, job, driver and token are required")
	}
	if err := releaseReservationScript.Run(ctx, r.client,
		[]string{reservationJobKey(kind, jobID), reservationDriverKey(driverID)},
		token,
	).Err(); err != nil {
		return fmt.Errorf("release %s reservation for %s: %w", kind, jobID, err)
	}
	return nil
}

// reserveAcceptance acquires an accept reservation and returns a release
// function. A Redis failure is fail-open: Postgres row locks and unique indexes
// still prevent double-booking, so a transient cache outage must not stop
// drivers from accepting work. Conflicts are returned to the caller.
func reserveAcceptance(ctx context.Context, store ReservationStore, kind, jobID, driverID string) (func(), error) {
	if store == nil {
		return func() {}, nil
	}
	token, err := store.Acquire(ctx, kind, jobID, driverID, reservationTTL)
	if err != nil {
		if errors.Is(err, ErrReservationJobBusy) || errors.Is(err, ErrReservationDriverBusy) {
			return nil, err
		}
		log.Printf("dispatch reservation unavailable for %s %s: %v", kind, jobID, err)
		return func() {}, nil
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := store.Release(releaseCtx, kind, jobID, driverID, token); err != nil {
			log.Printf("release dispatch reservation for %s %s: %v", kind, jobID, err)
		}
	}, nil
}

func reservationJobKey(kind, jobID string) string {
	return "dispatch:reservation:" + kind + ":" + jobID
}

func reservationDriverKey(driverID string) string {
	return "dispatch:reservation:driver:" + driverID
}

func newReservationToken() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

var _ ReservationStore = (*RedisReservationStore)(nil)
