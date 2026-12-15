package config

import (
	"errors"
	"os"
	"strconv"
)

// Config is the estay service's environment. The service owns its database and
// listeners, shares the session secret, and calls the merchant registry to
// enforce the host onboarding/publish approval gate.
type Config struct {
	Port               string
	GRPCPort           string
	DatabaseURL        string
	WalletGRPCAddr     string
	BookingHoldMinutes int
	JWTSecret          string
	GoEnv              string
	ServiceFeePercent  float64
	MerchantGRPCAddr   string
	MerchantTimeoutSec int
}

func Load() (Config, error) {
	cfg := Config{
		Port:               envOr("PORT", "9007"),
		GRPCPort:           envOr("GRPC_PORT", "9107"),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		WalletGRPCAddr:     envOr("WALLET_GRPC_ADDR", "localhost:9102"),
		BookingHoldMinutes: envInt("BOOKING_HOLD_MINUTES", 15),
		JWTSecret:          envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:              envOr("GO_ENV", "development"),
		ServiceFeePercent:  envFloat("ESTAY_SERVICE_FEE_PERCENT", 5),
		MerchantGRPCAddr:   envOr("MERCHANT_GRPC_ADDR", ""),
		MerchantTimeoutSec: envInt("MERCHANT_TIMEOUT_SECONDS", 3),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	if cfg.BookingHoldMinutes < 1 || cfg.BookingHoldMinutes > 120 {
		return Config{}, errors.New("BOOKING_HOLD_MINUTES must be between 1 and 120")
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
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func envFloat(key string, fallback float64) float64 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value < 0 || value > 100 {
		return fallback
	}
	return value
}
