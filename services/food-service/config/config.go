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
	DispatchGRPCAddr string
	OrderHoldMinutes int
}

func Load() (Config, error) {
	cfg := Config{
		Port:             envOr("PORT", "9014"),
		GRPCPort:         envOr("GRPC_PORT", "9114"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		JWTSecret:        envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:            envOr("GO_ENV", "development"),
		WalletGRPCAddr:   envOr("WALLET_GRPC_ADDR", "localhost:9102"),
		DispatchGRPCAddr: envOr("DISPATCH_GRPC_ADDR", "localhost:9103"),
		OrderHoldMinutes: envIntOr("ORDER_HOLD_MINUTES", 15),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	return cfg, nil
}

func envIntOr(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
