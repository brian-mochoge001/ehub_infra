package config

import (
	"errors"
	"os"
	"strconv"
)

// Config is the cinema service's environment. The service owns its database and
// listeners and shares the session secret used by the gateway and other
// services.
type Config struct {
	Port               string
	GRPCPort           string
	DatabaseURL        string
	WalletGRPCAddr     string
	JWTSecret          string
	GoEnv              string
	BookingHoldMinutes int
}

func Load() (Config, error) {
	cfg := Config{
		Port:               envOr("PORT", "9009"),
		GRPCPort:           envOr("GRPC_PORT", "9109"),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		WalletGRPCAddr:     envOr("WALLET_GRPC_ADDR", "localhost:9102"),
		JWTSecret:          envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:              envOr("GO_ENV", "development"),
		BookingHoldMinutes: envInt("BOOKING_HOLD_MINUTES", 15),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
