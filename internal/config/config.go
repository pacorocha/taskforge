package config

import (
	"fmt"
	"os"
	"time"
)

type Config struct {
	DatabaseURL     string
	HTTPAddr        string
	DBMaxConns      int32
	DBMinConns      int32
	ShutdownTimeout time.Duration
}

func Load() (*Config, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is not set")
	}

	maxConns := GetEnvInt32("DB_MAX_CONNS", 10)
	minConns := GetEnvInt32("DB_MIN_CONNS", 2)

	if maxConns <= 0 {
		return nil, fmt.Errorf("DB_MAX_CONNS must be greater than 0")
	}
	if minConns < 0 || minConns > maxConns {
		return nil, fmt.Errorf("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS")
	}

	host := os.Getenv("HTTP_ADDR")
	if host == "" {
		host = "localhost"
	}
	port := getPort()
	shutdownTimeout := GetEnvDuration("SHUTDOWN_TIMEOUT", 10*time.Second)
	return &Config{
		DatabaseURL:     dbURL,
		HTTPAddr:        fmt.Sprintf("%s:%s", host, port),
		DBMaxConns:      maxConns,
		DBMinConns:      minConns,
		ShutdownTimeout: shutdownTimeout,
	}, nil
}

func getPort() string {
	port := os.Getenv("HTTP_ADDR")
	if port == "" {
		port = "8080"
	}
	return port
}
