package config

import (
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	Port        string
	GRPCPort    string
	DatabaseURL string
	JWTSecret   string
	GoEnv       string
}

func Load() (*Config, error) {
	viper.SetConfigFile(".env")
	viper.SetConfigType("env")
	_ = viper.ReadInConfig()
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	viper.SetDefault("PORT", "9008")
	viper.SetDefault("GRPC_PORT", "9108")
	viper.SetDefault("GO_ENV", "development")
	viper.SetDefault("JWT_SECRET", "ehub-dev-secret-change-me")

	return &Config{
		Port:        viper.GetString("PORT"),
		GRPCPort:    viper.GetString("GRPC_PORT"),
		DatabaseURL: viper.GetString("DATABASE_URL"),
		JWTSecret:   viper.GetString("JWT_SECRET"),
		GoEnv:       viper.GetString("GO_ENV"),
	}, nil
}
