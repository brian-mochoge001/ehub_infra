package config

import (
	"errors"
	"os"
	"strconv"
)

type Config struct {
	Port          string
	GRPCPort      string
	DatabaseURL   string
	JWTSecret     string
	GoEnv         string
	AuthGRPCAddr  string
	EvidenceDir   string
	EvidenceBytes int64
	IDPepper      string
	Provider      string
}

func Load() (Config, error) {
	cfg := Config{
		Port:          envOr("PORT", "9011"),
		GRPCPort:      envOr("GRPC_PORT", "9111"),
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		JWTSecret:     envOr("JWT_SECRET", "ehub-dev-secret-change-me"),
		GoEnv:         envOr("GO_ENV", "development"),
		AuthGRPCAddr:  envOr("AUTH_GRPC_ADDR", "localhost:9101"),
		EvidenceDir:   envOr("IDENTITY_EVIDENCE_DIR", "data/identity-evidence"),
		EvidenceBytes: envInt64("IDENTITY_EVIDENCE_MAX_BYTES", 5<<20),
		IDPepper:      envOr("IDENTITY_ID_PEPPER", "ehub-dev-identity-pepper"),
		Provider:      envOr("KYC_PROVIDER", "manual"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL must be configured")
	}
	if cfg.EvidenceBytes <= 0 || cfg.EvidenceBytes > 5<<20 {
		return Config{}, errors.New("IDENTITY_EVIDENCE_MAX_BYTES must be between 1 and 5242880")
	}
	if cfg.Provider != "manual" {
		return Config{}, errors.New("KYC_PROVIDER adapter is not configured; set KYC_PROVIDER=manual until a provider is wired")
	}
	if cfg.GoEnv != "development" && cfg.IDPepper == "ehub-dev-identity-pepper" {
		return Config{}, errors.New("IDENTITY_ID_PEPPER must be changed outside development")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt64(key string, fallback int64) int64 {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fallback
	}
	return parsed
}
