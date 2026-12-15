package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func newTestLimiter(t *testing.T, limit int, window time.Duration) (*RedisLimiter, *miniredis.Miniredis) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return NewRedisLimiter(client, "discovery", limit, window), server
}

func TestRedisLimiterEnforcesAndExpiresTheWindow(t *testing.T) {
	limiter, server := newTestLimiter(t, 2, time.Minute)
	ctx := context.Background()

	first, err := limiter.Allow(ctx, "203.0.113.7")
	if err != nil {
		t.Fatalf("first allow: %v", err)
	}
	if !first.Allowed || first.Remaining != 1 || first.Limit != 2 {
		t.Fatalf("first decision = %+v", first)
	}
	second, err := limiter.Allow(ctx, "203.0.113.7")
	if err != nil {
		t.Fatalf("second allow: %v", err)
	}
	if !second.Allowed || second.Remaining != 0 {
		t.Fatalf("second decision = %+v", second)
	}
	third, err := limiter.Allow(ctx, "203.0.113.7")
	if err != nil {
		t.Fatalf("third allow: %v", err)
	}
	if third.Allowed || third.Remaining != 0 || third.Reset <= 0 {
		t.Fatalf("third decision = %+v, want denied with a reset", third)
	}

	server.FastForward(time.Minute + time.Second)
	after, err := limiter.Allow(ctx, "203.0.113.7")
	if err != nil {
		t.Fatalf("allow after expiry: %v", err)
	}
	if !after.Allowed || after.Remaining != 1 {
		t.Fatalf("after expiry = %+v", after)
	}
}

func TestRedisLimiterSeparatesClientsAndDoesNotStoreRawIPs(t *testing.T) {
	limiter, server := newTestLimiter(t, 1, time.Minute)
	ctx := context.Background()

	if decision, err := limiter.Allow(ctx, "203.0.113.1"); err != nil || !decision.Allowed {
		t.Fatalf("first client: decision=%+v err=%v", decision, err)
	}
	if decision, err := limiter.Allow(ctx, "203.0.113.2"); err != nil || !decision.Allowed {
		t.Fatalf("second client: decision=%+v err=%v", decision, err)
	}
	if decision, err := limiter.Allow(ctx, "203.0.113.1"); err != nil || decision.Allowed {
		t.Fatalf("first client second request: decision=%+v err=%v", decision, err)
	}

	keys := server.Keys()
	if len(keys) != 2 {
		t.Fatalf("keys = %v, want two per-client keys", keys)
	}
	for _, key := range keys {
		if strings.Contains(key, "203.0.113") {
			t.Fatalf("rate-limit key exposes the client IP: %s", key)
		}
	}
}

func TestMiddlewareReturns429AndHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter, _ := newTestLimiter(t, 1, time.Minute)
	engine := gin.New()
	if err := engine.SetTrustedProxies(nil); err != nil {
		t.Fatalf("SetTrustedProxies: %v", err)
	}
	engine.Use(limiter.Middleware())
	engine.GET("/discover", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	first := httptest.NewRequest(http.MethodGet, "/discover", nil)
	first.RemoteAddr = "198.51.100.9:4321"
	firstRecorder := httptest.NewRecorder()
	engine.ServeHTTP(firstRecorder, first)
	if firstRecorder.Code != http.StatusOK {
		t.Fatalf("first status = %d, body = %s", firstRecorder.Code, firstRecorder.Body.String())
	}
	if firstRecorder.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("first remaining = %q", firstRecorder.Header().Get("X-RateLimit-Remaining"))
	}

	second := httptest.NewRequest(http.MethodGet, "/discover", nil)
	second.RemoteAddr = "198.51.100.9:4321"
	secondRecorder := httptest.NewRecorder()
	engine.ServeHTTP(secondRecorder, second)
	if secondRecorder.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", secondRecorder.Code)
	}
	if secondRecorder.Header().Get("Retry-After") == "" {
		t.Fatal("429 response is missing Retry-After")
	}
	if secondRecorder.Header().Get("X-RateLimit-Limit") != "1" {
		t.Fatalf("limit header = %q", secondRecorder.Header().Get("X-RateLimit-Limit"))
	}
}

func TestMiddlewareFailsOpenWhenRedisIsUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 10 * time.Millisecond})
	if err := client.Close(); err != nil {
		t.Fatalf("close client: %v", err)
	}
	limiter := NewRedisLimiter(client, "discovery", 1, time.Minute)
	engine := gin.New()
	engine.Use(limiter.Middleware())
	engine.GET("/discover", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	request := httptest.NewRequest(http.MethodGet, "/discover", nil)
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("fail-open status = %d, want 200", recorder.Code)
	}
}
