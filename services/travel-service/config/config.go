package config

import (
	"errors"
	"os"
	"strconv"
)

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
		Port:               envOr("PORT", "9013"),
		GRPCPort:           envOr("GRPC_PORT", "9113"),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		WalletGRPCAddr:     envOr("WALLET_GRPC_ADDR", "localhost:9102"),
		JWTSecret:          envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:              envOr("GO_ENV", "development"),
		BookingHoldMinutes: envInt("BOOKING_HOLD_MINUTES", 15),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	if cfg.BookingHoldMinutes < 1 || cfg.BookingHoldMinutes > 60 {
		return Config{}, errors.New("BOOKING_HOLD_MINUTES must be between 1 and 60")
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
