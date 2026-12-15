package clients

import (
	"os"
	"time"
)

// Config holds the gRPC addresses of the ecosystem services. Every field has a
// local-development default, so a zero Config is still usable via DefaultConfig.
type Config struct {
	Auth        string
	Wallet      string
	Dispatch    string
	Fulfillment string
	MarketB2B   string
	MarketC2C   string
	Estay       string
	Merchant    string
	Cinema      string
	Travel      string
	Food        string
	Grocery     string
	Identity    string
	Liquor      string

	// Timeout bounds each individual RPC. Defaults to 5s.
	Timeout time.Duration
}

// DefaultConfig returns the service addresses, honouring the *_GRPC_ADDR
// environment variables and falling back to the local-development ports.
func DefaultConfig() Config {
	return Config{
		Auth:        env("AUTH_GRPC_ADDR", "localhost:9101"),
		Wallet:      env("WALLET_GRPC_ADDR", "localhost:9102"),
		Dispatch:    env("DISPATCH_GRPC_ADDR", "localhost:9103"),
		Fulfillment: env("FULFILLMENT_GRPC_ADDR", "localhost:9104"),
		MarketB2B:   env("MARKETPLACE_B2B_GRPC_ADDR", "localhost:9105"),
		MarketC2C:   env("MARKETPLACE_C2C_GRPC_ADDR", "localhost:9106"),
		Estay:       env("ESTAY_GRPC_ADDR", "localhost:9107"),
		Merchant:    env("MERCHANT_GRPC_ADDR", "localhost:9108"),
		Cinema:      env("CINEMA_GRPC_ADDR", "localhost:9109"),
		Travel:      env("TRAVEL_GRPC_ADDR", "localhost:9113"),
		Food:        env("FOOD_GRPC_ADDR", "localhost:9114"),
		Grocery:     env("GROCERY_GRPC_ADDR", "localhost:9115"),
		Identity:    env("IDENTITY_GRPC_ADDR", "localhost:9111"),
		Liquor:      env("LIQUOR_GRPC_ADDR", "localhost:9112"),
		Timeout:     5 * time.Second,
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
