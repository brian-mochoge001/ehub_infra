package config

import (
	"errors"
	"os"
	"strconv"
)

type Config struct {
	Port             string
	GRPCPort         string
	DatabaseURL      string
	JWTSecret        string
	GoEnv            string
	WalletGRPCAddr   string
	OrderHoldMinutes int
}

func Load() (Config, error) {
	cfg := Config{
		Port:             envOr("PORT", "9015"),
		GRPCPort:         envOr("GRPC_PORT", "9115"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		JWTSecret:        envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:            envOr("GO_ENV", "development"),
		WalletGRPCAddr:   envOr("WALLET_GRPC_ADDR", "localhost:9102"),
		OrderHoldMinutes: envInt("GROCERY_ORDER_HOLD_MINUTES", 15),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	if cfg.OrderHoldMinutes <= 0 || cfg.OrderHoldMinutes > 120 {
		return Config{}, errors.New("GROCERY_ORDER_HOLD_MINUTES must be between 1 and 120")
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
