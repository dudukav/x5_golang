package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

const DefaultHTTPAddr = ":8080"

type Config struct {
	HTTPAddr    string
	DatabaseURL string
	DBTimeout   time.Duration
}

func Load() (Config, error) {
	httpAddr := strings.TrimSpace(os.Getenv("HTTP_ADDR"))
	if httpAddr == "" {
		httpAddr = DefaultHTTPAddr
	}

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	dbTimeout := 3 * time.Second
	if value := strings.TrimSpace(os.Getenv("DB_TIMEOUT")); value != "" {
		duration, err := time.ParseDuration(value)
		if err != nil || duration <= 0 {
			return Config{}, fmt.Errorf("DB_TIMEOUT must be a positive duration")
		}
		dbTimeout = duration
	}

	return Config{HTTPAddr: httpAddr, DatabaseURL: databaseURL, DBTimeout: dbTimeout}, nil
}
