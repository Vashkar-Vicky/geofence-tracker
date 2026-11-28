// Package config reads service configuration from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config is the runtime configuration of the API server.
type Config struct {
	Port        string
	DatabaseURL string

	// AllowedOrigins lists browser origins allowed by CORS and the WebSocket
	// origin check. "*" allows any origin.
	AllowedOrigins []string

	// APIKey, when set, is required on every request (X-API-Key header, or
	// api_key query parameter for WebSocket connections).
	APIKey string

	// LocationRatePerSec / LocationBurst bound POST /vehicles/location per client.
	LocationRatePerSec float64
	LocationBurst      int

	// TrustProxyHeaders makes the rate limiter key clients by X-Forwarded-For
	// (only enable behind a proxy that sets it).
	TrustProxyHeaders bool

	// AlwaysAlertRestricted pushes alerts for restricted-zone entries/exits
	// even when no alert rule is configured for them.
	AlwaysAlertRestricted bool
}

// Load reads the configuration from the environment.
func Load() (Config, error) {
	cfg := Config{
		Port:                  getenv("PORT", "8080"),
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		APIKey:                os.Getenv("API_KEY"),
		AllowedOrigins:        splitList(getenv("CORS_ALLOWED_ORIGINS", "*")),
		LocationRatePerSec:    20,
		LocationBurst:         40,
		AlwaysAlertRestricted: true,
	}
	if cfg.DatabaseURL == "" {
		return cfg, fmt.Errorf("DATABASE_URL is required, e.g. postgres://geofence:geofence@localhost:5432/geofence?sslmode=disable")
	}
	var err error
	if cfg.LocationRatePerSec, err = floatEnv("LOCATION_RATE_LIMIT_PER_SEC", cfg.LocationRatePerSec); err != nil {
		return cfg, err
	}
	if cfg.LocationBurst, err = intEnv("LOCATION_RATE_LIMIT_BURST", cfg.LocationBurst); err != nil {
		return cfg, err
	}
	if cfg.TrustProxyHeaders, err = boolEnv("TRUST_PROXY_HEADERS", false); err != nil {
		return cfg, err
	}
	if cfg.AlwaysAlertRestricted, err = boolEnv("ALWAYS_ALERT_RESTRICTED", cfg.AlwaysAlertRestricted); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimRight(strings.TrimSpace(part), "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func floatEnv(key string, fallback float64) (float64, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f <= 0 {
		return 0, fmt.Errorf("%s must be a positive number", key)
	}
	return f, nil
}

func intEnv(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return n, nil
}

func boolEnv(key string, fallback bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return b, nil
}
