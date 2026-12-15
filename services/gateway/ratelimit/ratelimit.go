// Package ratelimit implements the gateway's public-endpoint quota. It uses a
// Redis fixed-window counter so every gateway replica sees the same budget. A
// Redis failure is fail-open: the gateway stays available and the owning
// service's own limits remain in force.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// Decision is the result of one rate-limit check.
type Decision struct {
	Allowed   bool
	Limit     int
	Remaining int
	Reset     time.Duration
}

// RedisLimiter applies one fixed-window budget to a named bucket.
type RedisLimiter struct {
	client *redis.Client
	bucket string
	limit  int
	window time.Duration
	logOne sync.Once
}

// NewRedisClient parses a Redis URL and applies short timeouts. The limiter is
// best-effort; a slow Redis must not become the gateway's bottleneck.
func NewRedisClient(rawURL string) (*redis.Client, error) {
	if rawURL == "" {
		return nil, errors.New("REDIS_URL is empty")
	}
	options, err := redis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	options.DialTimeout = 250 * time.Millisecond
	options.ReadTimeout = 250 * time.Millisecond
	options.WriteTimeout = 250 * time.Millisecond
	options.MaxRetries = 1
	return redis.NewClient(options), nil
}

func NewRedisLimiter(client *redis.Client, bucket string, limit int, window time.Duration) *RedisLimiter {
	if window <= 0 {
		window = time.Minute
	}
	if limit < 0 {
		limit = 0
	}
	return &RedisLimiter{client: client, bucket: bucket, limit: limit, window: window}
}

// fixedWindowScript increments the counter and sets its expiry atomically. The
// window starts with the first request, so a burst cannot reset the TTL.
var fixedWindowScript = redis.NewScript(`
local current = redis.call('INCR', KEYS[1])
if current == 1 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
local ttl = redis.call('PTTL', KEYS[1])
return {current, ttl}
`)

// Allow checks one client against the bucket. A limit of zero disables the
// bucket and allows every request.
func (l *RedisLimiter) Allow(ctx context.Context, clientID string) (Decision, error) {
	if l == nil || l.client == nil {
		return Decision{}, errors.New("rate limiter is not configured")
	}
	if l.limit <= 0 {
		return Decision{Allowed: true, Limit: 0, Remaining: 0, Reset: l.window}, nil
	}
	if clientID == "" {
		clientID = "unknown"
	}

	key := l.key(clientID)
	result, err := fixedWindowScript.Run(ctx, l.client, []string{key}, l.window.Milliseconds()).Result()
	if err != nil {
		return Decision{}, fmt.Errorf("rate limit %s: %w", l.bucket, err)
	}
	values, ok := result.([]interface{})
	if !ok || len(values) != 2 {
		return Decision{}, fmt.Errorf("rate limit %s: unexpected Redis reply %T", l.bucket, result)
	}
	current, ok := values[0].(int64)
	if !ok {
		return Decision{}, fmt.Errorf("rate limit %s: unexpected counter %T", l.bucket, values[0])
	}
	ttlMillis, ok := values[1].(int64)
	if !ok || ttlMillis <= 0 {
		ttlMillis = l.window.Milliseconds()
	}

	remaining := l.limit - int(current)
	if remaining < 0 {
		remaining = 0
	}
	return Decision{
		Allowed:   current <= int64(l.limit),
		Limit:     l.limit,
		Remaining: remaining,
		Reset:     time.Duration(ttlMillis) * time.Millisecond,
	}, nil
}

// Middleware rejects a client once the bucket is exhausted. The client identity
// is the remote IP (or the trusted proxy-resolved client IP); the key is hashed
// so raw addresses are not stored in Redis.
func (l *RedisLimiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		decision, err := l.Allow(c.Request.Context(), c.ClientIP())
		if err != nil {
			l.logOne.Do(func() {
				log.Printf("gateway rate limiting is failing open: %v", err)
			})
			c.Next()
			return
		}

		reset := time.Now().Add(decision.Reset)
		c.Header("X-RateLimit-Limit", strconv.Itoa(decision.Limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(decision.Remaining))
		c.Header("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		if decision.Allowed {
			c.Next()
			return
		}

		retryAfter := int(math.Ceil(decision.Reset.Seconds()))
		if retryAfter < 1 {
			retryAfter = 1
		}
		c.Header("Retry-After", strconv.Itoa(retryAfter))
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "rate limit exceeded"})
	}
}

func (l *RedisLimiter) key(clientID string) string {
	sum := sha256.Sum256([]byte(clientID))
	return "gateway:ratelimit:" + l.bucket + ":" + hex.EncodeToString(sum[:])
}
