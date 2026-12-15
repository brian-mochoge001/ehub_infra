package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port               string
	GRPCPort           string
	DatabaseURL        string
	RedisURL           string
	JWTSecret          string
	GoEnv              string
	GooglePlacesAPIKey string
	// PlacesProvider selects "google" or "photon". When unset, a configured
	// PHOTON_URL selects Photon and otherwise Google is used.
	PlacesProvider    string
	PhotonURL         string
	PhotonCountryCode string
	// OSRMURL enables road distance, duration and geometry. When empty the
	// service keeps its straight-line fallback.
	OSRMURL     string
	OSRMTimeout time.Duration
	// Delivery offers. A request stops being offered after RequestTTL, an
	// accepted delivery is released back to the feed after AcceptTTL, and the
	// reaper sweeps at ReaperInterval. A soft-completed delivery is confirmed on
	// the customer's behalf after AutoConfirmTTL.
	DeliveryRequestTTL     time.Duration
	DeliveryAcceptTTL      time.Duration
	DeliveryAutoConfirmTTL time.Duration
	DeliveryReaperInterval time.Duration
	// Ride offers. A request stops being offered after RequestTTL, an accepted
	// trip is released back to the feed after AcceptTTL, and the reaper sweeps at
	// ReaperInterval.
	RideRequestTTL     time.Duration
	RideAcceptTTL      time.Duration
	RideReaperInterval time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		Port:               envOr("PORT", "9003"),
		GRPCPort:           envOr("GRPC_PORT", "9103"),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		RedisURL:           envOr("REDIS_URL", "redis://localhost:6379/0"),
		JWTSecret:          envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:              envOr("GO_ENV", "development"),
		GooglePlacesAPIKey: os.Getenv("GOOGLE_PLACES_API_KEY"),
		PlacesProvider:     strings.ToLower(strings.TrimSpace(os.Getenv("PLACES_PROVIDER"))),
		PhotonURL:          firstNonEmptyEnv("PHOTON_URL", "PHOTON_BASE_URL"),
		PhotonCountryCode:  envOr("PHOTON_COUNTRY_CODE", "KE"),
		OSRMURL:            firstNonEmptyEnv("OSRM_URL", "OSRM_BASE_URL"),
		OSRMTimeout:        envSeconds("OSRM_TIMEOUT_SECONDS", 3*time.Second),

		DeliveryRequestTTL:     envSeconds("DELIVERY_REQUEST_TTL_SECONDS", 15*time.Minute),
		DeliveryAcceptTTL:      envSeconds("DELIVERY_ACCEPT_TTL_SECONDS", 10*time.Minute),
		DeliveryAutoConfirmTTL: envSeconds("DELIVERY_AUTO_CONFIRM_SECONDS", 24*time.Hour),
		DeliveryReaperInterval: envSeconds("DELIVERY_REAPER_INTERVAL_SECONDS", time.Minute),
		RideRequestTTL:         envSeconds("RIDE_REQUEST_TTL_SECONDS", 15*time.Minute),
		RideAcceptTTL:          envSeconds("RIDE_ACCEPT_TTL_SECONDS", 10*time.Minute),
		RideReaperInterval:     envSeconds("RIDE_REAPER_INTERVAL_SECONDS", time.Minute),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	if cfg.PlacesProvider == "" {
		if cfg.PhotonURL != "" {
			cfg.PlacesProvider = "photon"
		} else {
			cfg.PlacesProvider = "google"
		}
	}
	if cfg.PlacesProvider != "google" && cfg.PlacesProvider != "photon" {
		return Config{}, fmt.Errorf("PLACES_PROVIDER must be google or photon, got %q", cfg.PlacesProvider)
	}
	if cfg.PlacesProvider == "photon" && cfg.PhotonURL == "" {
		cfg.PhotonURL = "http://localhost:2322"
	}
	return cfg, nil
}

func firstNonEmptyEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envSeconds(key string, fallback time.Duration) time.Duration {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}
