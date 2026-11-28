package config

import (
	"fmt"
	"os"
	"time"

	"github.com/pacorocha/taskforge/internal/shared/utils"
)

type Config struct {
	DatabaseURL     string
	HTTPPort        string
	DBMaxConns      int32
	DBMinConns      int32
	ShutdownTimeout time.Duration
}

func Load() (*Config, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is not set")
	}

	maxConns := utils.GetEnvInt32("DB_MAX_CONNS", 10)
	minConns := utils.GetEnvInt32("DB_MIN_CONNS", 2)

	if maxConns <= 0 {
		return nil, fmt.Errorf("DB_MAX_CONNS must be greater than 0")
	}
	if minConns < 0 || minConns > maxConns {
		return nil, fmt.Errorf("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS")
	}

	shutdownTimeout := utils.GetEnvDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	return &Config{
		DatabaseURL:     dbURL,
		HTTPPort:        GetPort(),
		DBMaxConns:      maxConns,
		DBMinConns:      minConns,
		ShutdownTimeout: shutdownTimeout,
	}, nil
}

func GetPort() string {
	port := os.Getenv("HTTP_ADDR")
	if port == "" {
		port = "8080"
	}
	return port
}
