// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config reads the viewer configuration from the environment.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config is the viewer configuration.
type Config struct {
	// HTTPAddr is the listen address, default ":8091".
	HTTPAddr string
	// BasePath is the path prefix under which a reverse proxy publishes the
	// viewer (BASE_PATH), e.g. "/knx"; empty means the root. It always starts
	// with a slash and never ends with one.
	BasePath string
	// Location is the time zone for displayed times and time ranges (TZ, D6).
	Location *time.Location
	// GatewayURL is the base URL of the semantic-knx-gateway (GATEWAY_URL),
	// without a trailing slash. The gateway client (phase 3) requires it.
	GatewayURL string
	// PollInterval is how often visible pages refresh themselves (D5),
	// default 30s.
	PollInterval time.Duration
}

const (
	minPollInterval = 5 * time.Second
	maxPollInterval = 10 * time.Minute
)

// Load reads and validates the configuration. lookup is os.LookupEnv in production.
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(name, fallback string) string {
		if value, ok := lookup(name); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
		return fallback
	}

	cfg := Config{
		HTTPAddr:   get("HTTP_ADDR", ":8091"),
		GatewayURL: strings.TrimRight(get("GATEWAY_URL", ""), "/"),
	}

	if _, _, err := net.SplitHostPort(cfg.HTTPAddr); err != nil {
		return Config{}, fmt.Errorf("HTTP_ADDR must be a listen address like :8091 or 127.0.0.1:8091, got %q", cfg.HTTPAddr)
	}

	basePath, err := NormalizeBasePath(get("BASE_PATH", ""))
	if err != nil {
		return Config{}, err
	}
	cfg.BasePath = basePath

	if cfg.GatewayURL != "" {
		parsed, err := url.Parse(cfg.GatewayURL)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
			return Config{}, fmt.Errorf("GATEWAY_URL must be an http(s) URL, got %q", cfg.GatewayURL)
		}
	}

	value := get("POLL_INTERVAL", "30s")
	interval, err := time.ParseDuration(value)
	if err != nil || interval < minPollInterval || interval > maxPollInterval {
		return Config{}, fmt.Errorf("POLL_INTERVAL must be a duration between %s and %s (e.g. 30s), got %q",
			minPollInterval, maxPollInterval, value)
	}
	cfg.PollInterval = interval

	// The binary embeds the time zone database (time/tzdata), so every IANA
	// name works in the distroless image. An unknown name stops the start
	// instead of silently falling back to UTC (K14).
	tz := get("TZ", "UTC")
	location, err := time.LoadLocation(tz)
	if err != nil {
		return Config{}, fmt.Errorf("TZ %q is not a known IANA time zone (e.g. Europe/Vienna): %w", tz, err)
	}
	cfg.Location = location

	return cfg, nil
}

// NormalizeBasePath checks BASE_PATH and returns it with a leading slash and
// without a trailing slash; "" and "/" mean the root and return "". Only
// plain path segments are allowed (letters, digits, "-", "_", ".", "~"), so
// the value can be used in URLs, cookie paths and route patterns as is.
func NormalizeBasePath(value string) (string, error) {
	trimmed := strings.Trim(strings.TrimSpace(value), "/")
	if trimmed == "" {
		return "", nil
	}
	for segment := range strings.SplitSeq(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.TrimLeft(segment,
			"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.~") != "" {
			return "", fmt.Errorf("BASE_PATH must be a path like /knx (letters, digits, - _ . ~ and single slashes), got %q", value)
		}
	}
	return "/" + trimmed, nil
}

// FromEnvironment loads the configuration from the process environment.
func FromEnvironment() (Config, error) {
	return Load(os.LookupEnv)
}
