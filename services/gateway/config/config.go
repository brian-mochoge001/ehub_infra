package config

import (
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config holds the gateway's HTTP settings. Service gRPC addresses come from
// packages/clients (via the *_GRPC_ADDR environment variables).
type Config struct {
	Port           string
	JWTSecret      string
	GoEnv          string
	RequestTimeout time.Duration
	// RedisURL backs the shared public-endpoint quota. An empty URL disables
	// the limiter; a Redis outage fails open.
	RedisURL                    string
	RateLimitDiscoveryPerMinute int
	RateLimitAuthPerMinute      int
	RateLimitWindow             time.Duration
}

func Load() (*Config, error) {
	viper.SetConfigFile(".env")
	viper.SetConfigType("env")
	_ = viper.ReadInConfig()
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	viper.SetDefault("PORT", "9010")
	viper.SetDefault("GO_ENV", "development")
	viper.SetDefault("JWT_SECRET", "ehub-dev-secret-change-me")
	viper.SetDefault("REQUEST_TIMEOUT_SECONDS", 5)
	viper.SetDefault("REDIS_URL", "redis://localhost:6379/0")
	viper.SetDefault("RATE_LIMIT_DISCOVERY_PER_MINUTE", 120)
	viper.SetDefault("RATE_LIMIT_AUTH_PER_MINUTE", 20)
	viper.SetDefault("RATE_LIMIT_WINDOW_SECONDS", 60)

	window := time.Duration(viper.GetInt("RATE_LIMIT_WINDOW_SECONDS")) * time.Second
	if window <= 0 {
		window = time.Minute
	}
	discoveryLimit := viper.GetInt("RATE_LIMIT_DISCOVERY_PER_MINUTE")
	if discoveryLimit < 0 {
		discoveryLimit = 0
	}
	authLimit := viper.GetInt("RATE_LIMIT_AUTH_PER_MINUTE")
	if authLimit < 0 {
		authLimit = 0
	}

	return &Config{
		Port:                        viper.GetString("PORT"),
		JWTSecret:                   viper.GetString("JWT_SECRET"),
		GoEnv:                       viper.GetString("GO_ENV"),
		RequestTimeout:              time.Duration(viper.GetInt("REQUEST_TIMEOUT_SECONDS")) * time.Second,
		RedisURL:                    viper.GetString("REDIS_URL"),
		RateLimitDiscoveryPerMinute: discoveryLimit,
		RateLimitAuthPerMinute:      authLimit,
		RateLimitWindow:             window,
	}, nil
}
