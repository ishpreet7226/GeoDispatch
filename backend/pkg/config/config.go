// Package config provides shared, environment-driven configuration loading
// for all GeoDispatch services.
package config

import (
	"os"
	"strconv"
)

// Config holds the environment-driven settings common to every service.
type Config struct {
	ServiceName string
	Port        string
	LogLevel    string
	Environment string
}

// Load reads common configuration from the environment, applying the given
// defaultPort when PORT is not set.
func Load(serviceName, defaultPort string) Config {
	return Config{
		ServiceName: serviceName,
		Port:        getEnv("PORT", defaultPort),
		LogLevel:    getEnv("LOG_LEVEL", "info"),
		Environment: getEnv("ENVIRONMENT", "development"),
	}
}

// GetEnv returns the environment variable value or fallback if unset/empty.
func GetEnv(key, fallback string) string {
	return getEnv(key, fallback)
}

// GetEnvInt returns the environment variable parsed as an int, or fallback
// if unset/empty/invalid.
func GetEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return i
}

// GetEnvFloat returns the environment variable parsed as a float64, or
// fallback if unset/empty/invalid.
func GetEnvFloat(key string, fallback float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
