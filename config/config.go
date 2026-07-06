package config

import (
	"context"
	"sync"

	"github.com/sethvargo/go-envconfig"
)

type Config struct {
	Port           string `env:"PORT, default=3000"`
	DBHost         string `env:"DB_HOST, default=localhost"`
	DBPort         int    `env:"DB_PORT, default=5432"`
	DBUser         string `env:"DB_USER, required"`
	DBPass         string `env:"DB_PASS, required"`
	DBName         string `env:"DB_NAME, default=bayse-alerter"`
	PollInterval   int    `env:"POLL_INTERVAL, default=15"` // in seconds
	BaysePublicKey string `env:"BAYSE_PUBLIC_KEY, required"`
	BayseAPIURL    string `env:"BAYSE_API_URL, default=https://relay.bayse.markets/v1"`
}

var (
	cfg  *Config
	once sync.Once
)

func GetConfig() *Config {
	if cfg != nil {
		return cfg
	}

	once.Do(func() {
		cfg = envconfig.MustProcess(context.Background(), &Config{})
	})

	return cfg
}
