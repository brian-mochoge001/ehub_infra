package config

import (
	"errors"
	"os"
)

type Config struct {
	Port        string
	GRPCPort    string
	DatabaseURL string
	JWTSecret   string
	GoEnv       string
}

func Load() (Config, error) {
	cfg := Config{
		Port:        envOr("PORT", "9004"),
		GRPCPort:    envOr("GRPC_PORT", "9104"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		JWTSecret:   envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:       envOr("GO_ENV", "development"),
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
