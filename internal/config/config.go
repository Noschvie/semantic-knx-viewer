// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config reads the viewer configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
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
	// without a trailing slash. Empty means no gateway is configured.
	GatewayURL string
	// GatewayClientID and GatewayClientSecret are the gateway OAuth client that
	// the viewer uses with the read scope only (GATEWAY_CLIENT_ID,
	// GATEWAY_CLIENT_SECRET). The secret is required with GATEWAY_URL.
	GatewayClientID     string
	GatewayClientSecret string
	// GatewayTimeout bounds one gateway request attempt (GATEWAY_TIMEOUT).
	GatewayTimeout time.Duration
	// PollInterval is how often visible pages refresh themselves (D5),
	// default 30s.
	PollInterval time.Duration
	// MetricsTTL is how long a cached gateway statistic (events, health) stays
	// fresh and is shared between all sessions (METRICS_CACHE_TTL, spec 4.1).
	MetricsTTL time.Duration
	// MetricsTTLDaily is the same for the 31-day chart, which reads a lot of
	// history (METRICS_CACHE_TTL_DAILY).
	MetricsTTLDaily time.Duration
	// StructureTTL is how long the cached devices, locations and functions
	// stay fresh and are shared between all sessions (STRUCTURE_CACHE_TTL,
	// spec D14). The structure changes rarely, so the default is long.
	StructureTTL time.Duration
	// LastEventWarnAfter is the age of the newest event from which the
	// "last-event" service check warns (LAST_EVENT_WARN_AFTER).
	LastEventWarnAfter time.Duration
	// OIDC is the Keycloak sign-in; disabled (development mode, "No sign-in")
	// when OIDC_ISSUER_URL is empty.
	OIDC OIDCConfig
}

// OIDCConfig configures the sign-in with Keycloak (spec 5.1).
type OIDCConfig struct {
	// IssuerURL is the realm URL as the browser sees it, e.g.
	// https://auth.example.com/realms/home (OIDC_ISSUER_URL). Empty disables
	// sign-in. The realm is deployment-specific and never hard-coded.
	IssuerURL string
	// InternalURL optionally reaches the same realm from the container,
	// e.g. http://keycloak:8080/realms/home (OIDC_INTERNAL_URL).
	InternalURL string
	// ClientID is the confidential Keycloak client (OIDC_CLIENT_ID).
	ClientID     string
	ClientSecret string
	// CallbackURL is the redirect URI registered in Keycloak, ending in
	// BASE_PATH + /auth/callback (OIDC_CALLBACK_URL).
	CallbackURL string
	// CookieSecure marks the session cookie Secure (HTTPS only), default true.
	CookieSecure bool
	// RequiredRole is the client role of ClientID that grants access
	// (OIDC_REQUIRED_ROLE).
	RequiredRole string
	// SessionMaxAge is the absolute lifetime of a session (SESSION_MAX_AGE).
	// The role is checked at sign-in only, so it also bounds how long a
	// revoked role stays effective.
	SessionMaxAge time.Duration
	// SessionIdleTimeout ends a session without requests (SESSION_IDLE_TIMEOUT).
	SessionIdleTimeout time.Duration
	// BasePath is Config.BasePath; it sets the cookie paths.
	BasePath string
}

// Enabled reports whether sign-in is configured.
func (c OIDCConfig) Enabled() bool { return c.IssuerURL != "" }

const (
	minPollInterval = 5 * time.Second
	maxPollInterval = 10 * time.Minute

	minGatewayTimeout = time.Second
	maxGatewayTimeout = 2 * time.Minute

	minSessionTime = time.Minute
	maxSessionTime = 30 * 24 * time.Hour
)

// Load reads and validates the configuration. lookup is os.LookupEnv in production.
func Load(lookup func(string) (string, bool)) (Config, error) {
	cfg, blank, err := load(lookup)
	if err != nil {
		return Config{}, err
	}
	// A setting of only spaces is neither empty nor a value. Taking it as
	// empty would let OIDC_ISSUER_URL=" " pass the guard of
	// docker-compose.yml and then run without sign-in.
	switch len(blank) {
	case 0:
	case 1:
		return Config{}, fmt.Errorf("%s contains only spaces: give a value, or leave it empty to use the default", blank[0])
	default:
		return Config{}, fmt.Errorf("%s contain only spaces: give values, or leave them empty to use the defaults", strings.Join(blank, ", "))
	}
	return cfg, nil
}

func load(lookup func(string) (string, bool)) (Config, []string, error) {
	var blank []string
	get := func(name, fallback string) string {
		value, ok := lookup(name)
		if !ok || value == "" {
			return fallback
		}
		if strings.TrimSpace(value) == "" {
			blank = append(blank, name)
			return fallback
		}
		return strings.TrimSpace(value)
	}
	cfg, err := loadWith(get)
	return cfg, blank, err
}

func loadWith(get func(name, fallback string) string) (Config, error) {

	cfg := Config{
		HTTPAddr: get("HTTP_ADDR", ":8091"),
	}

	if _, _, err := net.SplitHostPort(cfg.HTTPAddr); err != nil {
		return Config{}, fmt.Errorf("HTTP_ADDR must be a listen address like :8091 or 127.0.0.1:8091, got %q", cfg.HTTPAddr)
	}

	basePath, err := NormalizeBasePath(get("BASE_PATH", ""))
	if err != nil {
		return Config{}, err
	}
	cfg.BasePath = basePath

	// Validated as given, so a malformed value (e.g. only slashes) fails the
	// start instead of silently disabling the gateway.
	if gatewayURL := get("GATEWAY_URL", ""); gatewayURL != "" {
		parsed, err := url.Parse(gatewayURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
			parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || parsed.User != nil {
			return Config{}, fmt.Errorf("GATEWAY_URL must be an http(s) URL without credentials, query or fragment, got %q", redactURL(gatewayURL))
		}
		cfg.GatewayURL = strings.TrimRight(gatewayURL, "/")
	}

	cfg.GatewayClientID = get("GATEWAY_CLIENT_ID", "semantic-knx-viewer")
	cfg.GatewayClientSecret = get("GATEWAY_CLIENT_SECRET", "")
	switch {
	case cfg.GatewayURL != "" && cfg.GatewayClientSecret == "":
		return Config{}, errors.New("GATEWAY_CLIENT_SECRET is required when GATEWAY_URL is set")
	case cfg.GatewayURL == "" && cfg.GatewayClientSecret != "":
		return Config{}, errors.New("GATEWAY_CLIENT_SECRET is set but GATEWAY_URL is empty")
	}

	timeout := get("GATEWAY_TIMEOUT", "10s")
	gatewayTimeout, err := time.ParseDuration(timeout)
	if err != nil || gatewayTimeout < minGatewayTimeout || gatewayTimeout > maxGatewayTimeout {
		return Config{}, fmt.Errorf("GATEWAY_TIMEOUT must be a duration between %s and %s (e.g. 10s), got %q",
			minGatewayTimeout, maxGatewayTimeout, timeout)
	}
	cfg.GatewayTimeout = gatewayTimeout

	value := get("POLL_INTERVAL", "30s")
	interval, err := time.ParseDuration(value)
	if err != nil || interval < minPollInterval || interval > maxPollInterval {
		return Config{}, fmt.Errorf("POLL_INTERVAL must be a duration between %s and %s (e.g. 30s), got %q",
			minPollInterval, maxPollInterval, value)
	}
	cfg.PollInterval = interval

	for _, d := range []struct {
		name, fallback string
		min, max       time.Duration
		dst            *time.Duration
	}{
		{"METRICS_CACHE_TTL", "60s", 5 * time.Second, time.Hour, &cfg.MetricsTTL},
		{"METRICS_CACHE_TTL_DAILY", "15m", time.Minute, 24 * time.Hour, &cfg.MetricsTTLDaily},
		{"STRUCTURE_CACHE_TTL", "5m", 5 * time.Second, time.Hour, &cfg.StructureTTL},
		{"LAST_EVENT_WARN_AFTER", "60m", time.Minute, 30 * 24 * time.Hour, &cfg.LastEventWarnAfter},
	} {
		value := get(d.name, d.fallback)
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed < d.min || parsed > d.max {
			return Config{}, fmt.Errorf("%s must be a duration between %s and %s (e.g. %s), got %q",
				d.name, d.min, d.max, d.fallback, value)
		}
		*d.dst = parsed
	}

	oidc, err := loadOIDC(get, cfg.BasePath)
	if err != nil {
		return Config{}, err
	}
	cfg.OIDC = oidc

	// The binary embeds the time zone database (time/tzdata), so every IANA
	// name works in the distroless image. An unknown name stops the start
	// instead of silently falling back to UTC (K14).
	tz := get("TZ", "UTC")
	// "Local" would select the machine's zone, which is not deterministic.
	if tz == "Local" {
		return Config{}, fmt.Errorf("TZ must be an IANA time zone name such as Europe/Vienna, got %q", tz)
	}
	location, err := time.LoadLocation(tz)
	if err != nil {
		return Config{}, fmt.Errorf("TZ %q is not a known IANA time zone (e.g. Europe/Vienna): %w", tz, err)
	}
	cfg.Location = location

	return cfg, nil
}

func loadOIDC(get func(name, fallback string) string, basePath string) (OIDCConfig, error) {
	cfg := OIDCConfig{
		BasePath:     basePath,
		IssuerURL:    get("OIDC_ISSUER_URL", ""),
		InternalURL:  get("OIDC_INTERNAL_URL", ""),
		ClientID:     get("OIDC_CLIENT_ID", "semantic-knx-viewer"),
		ClientSecret: get("OIDC_CLIENT_SECRET", ""),
		CallbackURL:  get("OIDC_CALLBACK_URL", ""),
		RequiredRole: get("OIDC_REQUIRED_ROLE", "knx-viewer"),
	}

	secure := get("OIDC_COOKIE_SECURE", "true")
	parsed, err := strconv.ParseBool(secure)
	if err != nil {
		return OIDCConfig{}, fmt.Errorf("OIDC_COOKIE_SECURE must be true or false, got %q", secure)
	}
	cfg.CookieSecure = parsed

	for _, d := range []struct {
		name, fallback string
		target         *time.Duration
	}{
		{"SESSION_MAX_AGE", "8h", &cfg.SessionMaxAge},
		{"SESSION_IDLE_TIMEOUT", "1h", &cfg.SessionIdleTimeout},
	} {
		value := get(d.name, d.fallback)
		duration, err := time.ParseDuration(value)
		if err != nil || duration < minSessionTime || duration > maxSessionTime {
			return OIDCConfig{}, fmt.Errorf("%s must be a duration between %s and %s (e.g. %s), got %q",
				d.name, minSessionTime, maxSessionTime, d.fallback, value)
		}
		*d.target = duration
	}
	if cfg.SessionIdleTimeout > cfg.SessionMaxAge {
		return OIDCConfig{}, fmt.Errorf("SESSION_IDLE_TIMEOUT (%s) must not exceed SESSION_MAX_AGE (%s)",
			cfg.SessionIdleTimeout, cfg.SessionMaxAge)
	}

	if !cfg.Enabled() {
		if cfg.ClientSecret != "" {
			return OIDCConfig{}, errors.New("OIDC_CLIENT_SECRET is set but OIDC_ISSUER_URL is empty")
		}
		return cfg, nil
	}
	if cfg.ClientSecret == "" {
		return OIDCConfig{}, errors.New("OIDC_CLIENT_SECRET is required with OIDC_ISSUER_URL (confidential client)")
	}
	// Validated as given: a malformed value (e.g. only slashes) must fail the
	// start, never turn sign-in off. Issuer identifiers and the callback have
	// no query or fragment, and none of them carries credentials. Errors show
	// the value redacted, so a password in a URL never reaches the log.
	for _, check := range []struct {
		name, value string
		plain       bool
	}{
		{"OIDC_ISSUER_URL", cfg.IssuerURL, true},
		{"OIDC_INTERNAL_URL", cfg.InternalURL, true},
		{"OIDC_CALLBACK_URL", cfg.CallbackURL, true},
	} {
		if check.value == "" {
			continue
		}
		u, err := url.Parse(check.value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
			(check.plain && (u.RawQuery != "" || u.ForceQuery || u.Fragment != "")) {
			return OIDCConfig{}, fmt.Errorf("%s must be an http(s) URL without credentials, query or fragment, got %q", check.name, redactURL(check.value))
		}
	}
	cfg.IssuerURL = strings.TrimRight(cfg.IssuerURL, "/")
	cfg.InternalURL = strings.TrimRight(cfg.InternalURL, "/")

	// The callback is the address the browser reaches the viewer at, so there
	// is no sensible default. It must be exactly the callback route below the
	// base path; a mismatch would only show up as a failed sign-in.
	callbackPath := basePath + "/auth/callback"
	if cfg.CallbackURL == "" {
		return OIDCConfig{}, fmt.Errorf("OIDC_CALLBACK_URL is required with OIDC_ISSUER_URL, e.g. https://knx.example.com%s", callbackPath)
	}
	callback, _ := url.Parse(cfg.CallbackURL)
	if callback.Path != callbackPath {
		return OIDCConfig{}, fmt.Errorf("OIDC_CALLBACK_URL must have the path %s, got %q", callbackPath, redactURL(cfg.CallbackURL))
	}
	return cfg, nil
}

// redactURL shows only scheme, host and path of a URL for error messages:
// user info, query and fragment may carry credentials or tokens. A value that
// does not parse is not echoed at all.
func redactURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return "(unparsable)"
	}
	safe := url.URL{Scheme: parsed.Scheme, Host: parsed.Host, Path: parsed.Path}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return safe.String() + " (credentials, query or fragment hidden)"
	}
	return safe.String()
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
	// /healthz is served at the root for the Docker health check.
	if first, _, _ := strings.Cut(trimmed, "/"); first == "healthz" {
		return "", fmt.Errorf("BASE_PATH must not start with /healthz, got %q", value)
	}
	return "/" + trimmed, nil
}

// HealthAddr returns the address the Docker health check calls for a listen
// address: the configured host, or the loopback address for a wildcard bind
// (":8091", "0.0.0.0:8091", "[::]:8091").
func HealthAddr(listenAddr string) (string, error) {
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "", fmt.Errorf("HTTP_ADDR %q: %w", listenAddr, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port), nil
}

// FromEnvironment loads the configuration from the process environment.
func FromEnvironment() (Config, error) {
	return Load(os.LookupEnv)
}
