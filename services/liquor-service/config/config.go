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
	IdentityGRPCAddr string
	WalletGRPCAddr   string
	DispatchGRPCAddr string
	OrderHoldMinutes int
}

func Load() (Config, error) {
	cfg := Config{
		Port:             envOr("PORT", "9012"),
		GRPCPort:         envOr("GRPC_PORT", "9112"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		JWTSecret:        envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:            envOr("GO_ENV", "development"),
		IdentityGRPCAddr: envOr("IDENTITY_GRPC_ADDR", "localhost:9111"),
		WalletGRPCAddr:   envOr("WALLET_GRPC_ADDR", "localhost:9102"),
		DispatchGRPCAddr: envOr("DISPATCH_GRPC_ADDR", "localhost:9103"),
		OrderHoldMinutes: envInt("LIQUOR_ORDER_HOLD_MINUTES", 15),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	if cfg.OrderHoldMinutes <= 0 || cfg.OrderHoldMinutes > 120 {
		return Config{}, errors.New("LIQUOR_ORDER_HOLD_MINUTES must be between 1 and 120")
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
