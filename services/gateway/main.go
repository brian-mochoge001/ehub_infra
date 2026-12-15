package main

import (
	"log"
	"net/http"

	"ehub/clients"
	"ehub/gateway/config"
	"ehub/gateway/eventstream"
	"ehub/gateway/handlers"
	"ehub/gateway/ratelimit"
	"ehub/platform/auth"

	"github.com/gin-gonic/gin"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.GoEnv != "development" && cfg.JWTSecret == "ehub-dev-secret-change-me" {
		log.Fatal("JWT_SECRET must be changed outside development")
	}

	validator, err := auth.NewValidator(cfg.JWTSecret)
	if err != nil {
		log.Fatalf("configure JWT: %v", err)
	}

	clientsCfg := clients.DefaultConfig()
	clientsCfg.Timeout = cfg.RequestTimeout
	serviceClients, err := clients.New(clientsCfg)
	if err != nil {
		log.Fatalf("connect to services: %v", err)
	}
	defer serviceClients.Close()

	// Public discovery and auth routes get separate per-IP budgets. The limiter
	// is best-effort: an unavailable Redis is logged once and requests continue
	// to the owning service.
	var discoveryLimiter, authLimiter gin.HandlerFunc
	if cfg.RedisURL != "" && (cfg.RateLimitDiscoveryPerMinute > 0 || cfg.RateLimitAuthPerMinute > 0) {
		redisClient, err := ratelimit.NewRedisClient(cfg.RedisURL)
		if err != nil {
			log.Printf("gateway rate limiting disabled: %v", err)
		} else {
			defer redisClient.Close()
			if cfg.RateLimitDiscoveryPerMinute > 0 {
				discoveryLimiter = ratelimit.NewRedisLimiter(redisClient, "discovery",
					cfg.RateLimitDiscoveryPerMinute, cfg.RateLimitWindow).Middleware()
			}
			if cfg.RateLimitAuthPerMinute > 0 {
				authLimiter = ratelimit.NewRedisLimiter(redisClient, "auth",
					cfg.RateLimitAuthPerMinute, cfg.RateLimitWindow).Middleware()
			}
			log.Printf("gateway rate limiting: discovery=%d/min auth=%d/min window=%s",
				cfg.RateLimitDiscoveryPerMinute, cfg.RateLimitAuthPerMinute, cfg.RateLimitWindow)
		}
	}

	// Realtime streams use the same Redis instance as dispatch. A Redis outage
	// disables SSE but leaves the polled feeds and the rest of the gateway up.
	var realtimeBroker eventstream.Broker
	if cfg.RedisURL != "" {
		broker, err := eventstream.NewRedisBroker(cfg.RedisURL)
		if err != nil {
			log.Printf("gateway realtime disabled: %v", err)
		} else {
			defer broker.Close()
			realtimeBroker = broker
			log.Printf("gateway realtime: enabled")
		}
	}

	router := gin.New()
	router.Use(gin.Logger(), gin.Recovery(), sessionContextMiddleware())

	api := router.Group("/api/v1/gateway")
	api.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "gateway"})
	})
	handlers.New(serviceClients).
		WithRateLimiters(discoveryLimiter, authLimiter).
		WithRealtime(realtimeBroker).
		Register(api, validator)

	log.Printf("gateway listening on :%s", cfg.Port)
	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("run gateway: %v", err)
	}
}

// sessionContextMiddleware puts the caller's session token on the request
// context so the gRPC client interceptor forwards it to the services, which
// re-validate it (defence in depth).
func sessionContextMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if token := auth.TokenFromGin(c, ""); token != "" {
			c.Request = c.Request.WithContext(clients.WithSessionToken(c.Request.Context(), token))
		}
		c.Next()
	}
}
