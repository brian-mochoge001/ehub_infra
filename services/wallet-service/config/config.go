package config

import (
	"strings"

	"github.com/spf13/viper"
)

type DarajaConfig struct {
	ConsumerKey    string
	ConsumerSecret string
	Passkey        string
	ShortCode      string
	InitiatorName  string
	SecurityKey    string
	BaseURL        string
	CallbackURL    string
	ResultURL      string
	TimeoutURL     string
	CallbackToken  string
	Environment    string
}

type Config struct {
	Port        string
	GRPCPort    string
	DatabaseURL string
	JWTSecret   string
	GoEnv       string
	Daraja      DarajaConfig
}

func Load() (*Config, error) {
	viper.SetConfigFile(".env")
	viper.SetConfigType("env")
	_ = viper.ReadInConfig()
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	viper.SetDefault("PORT", "9002")
	viper.SetDefault("GRPC_PORT", "9102")
	viper.SetDefault("GO_ENV", "development")
	viper.SetDefault("JWT_SECRET", "ehub-dev-secret-change-me")
	viper.SetDefault("DARAJA_ENVIRONMENT", "sandbox")
	viper.SetDefault("DARAJA_BASE_URL", "https://sandbox.safaricom.co.ke")
	viper.SetDefault("DARAJA_CALLBACK_URL", "https://example.com/wallet/daraja/callback")
	viper.SetDefault("DARAJA_RESULT_URL", "https://example.com/wallet/daraja/result")
	viper.SetDefault("DARAJA_TIMEOUT_URL", "https://example.com/wallet/daraja/timeout")

	cfg := &Config{
		Port:        viper.GetString("PORT"),
		GRPCPort:    viper.GetString("GRPC_PORT"),
		DatabaseURL: viper.GetString("DATABASE_URL"),
		JWTSecret:   viper.GetString("JWT_SECRET"),
		GoEnv:       viper.GetString("GO_ENV"),
		Daraja: DarajaConfig{
			ConsumerKey:    viper.GetString("DARAJA_CONSUMER_KEY"),
			ConsumerSecret: viper.GetString("DARAJA_CONSUMER_SECRET"),
			Passkey:        viper.GetString("DARAJA_PASSKEY"),
			ShortCode:      viper.GetString("DARAJA_SHORTCODE"),
			InitiatorName:  viper.GetString("DARAJA_INITIATOR_NAME"),
			SecurityKey:    viper.GetString("DARAJA_SECURITY_CREDENTIAL"),
			BaseURL:        viper.GetString("DARAJA_BASE_URL"),
			CallbackURL:    viper.GetString("DARAJA_CALLBACK_URL"),
			ResultURL:      viper.GetString("DARAJA_RESULT_URL"),
			TimeoutURL:     viper.GetString("DARAJA_TIMEOUT_URL"),
			CallbackToken:  viper.GetString("DARAJA_CALLBACK_TOKEN"),
			Environment:    viper.GetString("DARAJA_ENVIRONMENT"),
		},
	}
	return cfg, nil
}
