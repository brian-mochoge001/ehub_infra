package config

import (
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	DatabaseURL                string
	FirebaseServiceAccountPath string
	JWTSecret                  string
	Port                       string
	GRPCPort                   string
	GoEnv                      string
}

func Load() (*Config, error) {
	viper.SetConfigFile(".env")
	viper.SetConfigType("env")
	_ = viper.ReadInConfig()
	viper.AutomaticEnv()
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	viper.SetDefault("PORT", "9001")
	viper.SetDefault("GRPC_PORT", "9101")
	viper.SetDefault("JWT_SECRET", "ehub-dev-secret-change-me")
	viper.SetDefault("GO_ENV", "development")

	return &Config{
		DatabaseURL:                viper.GetString("DATABASE_URL"),
		FirebaseServiceAccountPath: viper.GetString("FIREBASE_SERVICE_ACCOUNT_PATH"),
		JWTSecret:                  viper.GetString("JWT_SECRET"),
		Port:                       viper.GetString("PORT"),
		GRPCPort:                   viper.GetString("GRPC_PORT"),
		GoEnv:                      viper.GetString("GO_ENV"),
	}, nil
}
