// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"maps"
	"strings"
	"testing"
	"time"
)

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := env[name]
		return value, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(lookupFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8091" || cfg.BasePath != "" || cfg.GatewayURL != "" || cfg.PollInterval != 30*time.Second {
		t.Errorf("defaults = %+v", cfg)
	}
	if cfg.Location.String() != "UTC" {
		t.Errorf("Location = %s, want UTC", cfg.Location)
	}
}

func TestLoadValues(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{
		"HTTP_ADDR":             "127.0.0.1:9000",
		"BASE_PATH":             "knx/",
		"TZ":                    "Europe/Vienna",
		"GATEWAY_URL":           "https://gateway.example.com:3000/",
		"GATEWAY_CLIENT_ID":     "viewer-ro",
		"GATEWAY_CLIENT_SECRET": "gw-secret",
		"GATEWAY_TIMEOUT":       "20s",
		"POLL_INTERVAL":         "1m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" || cfg.BasePath != "/knx" || cfg.Location.String() != "Europe/Vienna" ||
		cfg.GatewayURL != "https://gateway.example.com:3000" || cfg.PollInterval != time.Minute {
		t.Errorf("config = %+v", cfg)
	}
	if cfg.GatewayClientID != "viewer-ro" || cfg.GatewayClientSecret != "gw-secret" || cfg.GatewayTimeout != 20*time.Second {
		t.Errorf("gateway client = %q, %q, %s", cfg.GatewayClientID, cfg.GatewayClientSecret, cfg.GatewayTimeout)
	}
}

func TestLoadMetricsSettings(t *testing.T) {
	cfg, err := Load(lookupFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MetricsTTL != time.Minute || cfg.MetricsTTLDaily != 15*time.Minute || cfg.LastEventWarnAfter != time.Hour || cfg.StructureTTL != 5*time.Minute {
		t.Errorf("defaults = %s, %s, %s, %s", cfg.MetricsTTL, cfg.MetricsTTLDaily, cfg.LastEventWarnAfter, cfg.StructureTTL)
	}
	cfg, err = Load(lookupFrom(map[string]string{
		"METRICS_CACHE_TTL": "30s", "METRICS_CACHE_TTL_DAILY": "1h", "LAST_EVENT_WARN_AFTER": "6h", "STRUCTURE_CACHE_TTL": "20m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MetricsTTL != 30*time.Second || cfg.MetricsTTLDaily != time.Hour || cfg.LastEventWarnAfter != 6*time.Hour || cfg.StructureTTL != 20*time.Minute {
		t.Errorf("values = %s, %s, %s, %s", cfg.MetricsTTL, cfg.MetricsTTLDaily, cfg.LastEventWarnAfter, cfg.StructureTTL)
	}
	for _, env := range []map[string]string{
		{"METRICS_CACHE_TTL": "1s"}, {"METRICS_CACHE_TTL": "2h"}, {"METRICS_CACHE_TTL": "often"},
		{"METRICS_CACHE_TTL_DAILY": "10s"}, {"LAST_EVENT_WARN_AFTER": "0s"}, {"LAST_EVENT_WARN_AFTER": "1000h"},
		{"STRUCTURE_CACHE_TTL": "1s"}, {"STRUCTURE_CACHE_TTL": "2h"},
	} {
		if _, err := Load(lookupFrom(env)); err == nil {
			t.Errorf("Load(%v) accepted", env)
		}
	}
}

func TestLoadGatewayDefaults(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{
		"GATEWAY_URL":           "http://gateway:3000",
		"GATEWAY_CLIENT_SECRET": "gw-secret",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GatewayClientID != "semantic-knx-viewer" || cfg.GatewayTimeout != 10*time.Second {
		t.Errorf("defaults = %q, %s", cfg.GatewayClientID, cfg.GatewayTimeout)
	}
}

func TestLoadOIDCErrorsDoNotEchoCredentials(t *testing.T) {
	valid := map[string]string{
		"OIDC_ISSUER_URL":    "https://auth.example.com/realms/home",
		"OIDC_CLIENT_SECRET": "s",
		"OIDC_CALLBACK_URL":  "https://knx.example.com/auth/callback",
	}
	for name, value := range map[string]string{
		// Credentials alone are rejected, also in an otherwise valid URL.
		"OIDC_ISSUER_URL":   "https://admin:hunter2@auth.example.com/realms/home",
		"OIDC_INTERNAL_URL": "http://kc:hunter2@keycloak:8080/realms/home#hunter2",
		"OIDC_CALLBACK_URL": "https://user:hunter2@knx.example.com/wrong?token=hunter2",
	} {
		env := maps.Clone(valid)
		env[name] = value
		_, err := Load(lookupFrom(env))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("%s=%q: error %v, want one naming %s", name, value, err, name)
		}
		if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "@") {
			t.Errorf("%s: error %q echoes a secret", name, err)
		}
	}
	// A callback with the wrong path names the redacted URL in the error.
	env := maps.Clone(valid)
	env["OIDC_CALLBACK_URL"] = "https://knx.example.com/wrong"
	if _, err := Load(lookupFrom(env)); err == nil || !strings.Contains(err.Error(), `"https://knx.example.com/wrong"`) {
		t.Errorf("wrong callback path: %v", err)
	}
}

func TestLoadGatewayErrorsDoNotEchoCredentials(t *testing.T) {
	for _, value := range []string{
		"https://viewer:hunter2@gateway.example.com",
		"https://viewer@gateway.example.com/?token=hunter2",
		"https://gateway.example.com/?access_token=hunter2",
		"https://gateway.example.com/#hunter2",
	} {
		_, err := Load(lookupFrom(map[string]string{"GATEWAY_URL": value}))
		if err == nil || !strings.Contains(err.Error(), "GATEWAY_URL") {
			t.Fatalf("Load(%q) error = %v, want a GATEWAY_URL error", value, err)
		}
		if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "viewer@") {
			t.Errorf("error %q echoes a secret", err)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"unknown time zone", map[string]string{"TZ": "Mars/Olympus"}, `TZ "Mars/Olympus"`},
		{"listen address without port", map[string]string{"HTTP_ADDR": "localhost"}, "HTTP_ADDR"},
		{"base path with query", map[string]string{"BASE_PATH": "/knx?x=1"}, "BASE_PATH"},
		{"base path with dots", map[string]string{"BASE_PATH": "/a/../b"}, "BASE_PATH"},
		{"gateway without scheme", map[string]string{"GATEWAY_URL": "gateway:3000"}, "GATEWAY_URL"},
		{"gateway with other scheme", map[string]string{"GATEWAY_URL": "ftp://gateway"}, "GATEWAY_URL"},
		{"poll interval not a duration", map[string]string{"POLL_INTERVAL": "often"}, "POLL_INTERVAL"},
		{"poll interval too short", map[string]string{"POLL_INTERVAL": "1s"}, "POLL_INTERVAL"},
		{"poll interval too long", map[string]string{"POLL_INTERVAL": "1h"}, "POLL_INTERVAL"},
		{"machine-local time zone", map[string]string{"TZ": "Local"}, "TZ"},
		{"gateway of slashes only", map[string]string{"GATEWAY_URL": "///"}, "GATEWAY_URL"},
		{"gateway with query", map[string]string{"GATEWAY_URL": "https://gateway?x=1"}, "GATEWAY_URL"},
		{"gateway with fragment", map[string]string{"GATEWAY_URL": "https://gateway#api"}, "GATEWAY_URL"},
		{"gateway without client secret", map[string]string{"GATEWAY_URL": "https://gateway"}, "GATEWAY_CLIENT_SECRET"},
		{"gateway client secret without gateway", map[string]string{"GATEWAY_CLIENT_SECRET": "s"}, "GATEWAY_CLIENT_SECRET"},
		{"gateway timeout not a duration", map[string]string{"GATEWAY_TIMEOUT": "slow"}, "GATEWAY_TIMEOUT"},
		{"gateway timeout too short", map[string]string{"GATEWAY_TIMEOUT": "10ms"}, "GATEWAY_TIMEOUT"},
		{"gateway timeout too long", map[string]string{"GATEWAY_TIMEOUT": "1h"}, "GATEWAY_TIMEOUT"},
		{"base path reserved for healthz", map[string]string{"BASE_PATH": "/healthz"}, "BASE_PATH"},
		{"issuer without client secret", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home"}, "OIDC_CLIENT_SECRET"},
		{"client secret without issuer", map[string]string{"OIDC_CLIENT_SECRET": "s"}, "OIDC_CLIENT_SECRET"},
		{"issuer without scheme", map[string]string{"OIDC_ISSUER_URL": "auth.example.com", "OIDC_CLIENT_SECRET": "s"}, "OIDC_ISSUER_URL"},
		{"internal URL with other scheme", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home", "OIDC_CLIENT_SECRET": "s", "OIDC_INTERNAL_URL": "ftp://keycloak"}, "OIDC_INTERNAL_URL"},
		{"callback without callback path", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home", "OIDC_CLIENT_SECRET": "s", "OIDC_CALLBACK_URL": "https://knx.example.com/"}, "OIDC_CALLBACK_URL"},
		{"callback misses the base path", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home", "OIDC_CLIENT_SECRET": "s", "BASE_PATH": "/knx", "OIDC_CALLBACK_URL": "https://knx.example.com/auth/callback"}, "/knx/auth/callback"},
		{"cookie secure not a bool", map[string]string{"OIDC_COOKIE_SECURE": "sometimes"}, "OIDC_COOKIE_SECURE"},
		{"session max age too short", map[string]string{"SESSION_MAX_AGE": "10s"}, "SESSION_MAX_AGE"},
		{"session idle timeout not a duration", map[string]string{"SESSION_IDLE_TIMEOUT": "soon"}, "SESSION_IDLE_TIMEOUT"},
		{"idle timeout longer than max age", map[string]string{"SESSION_MAX_AGE": "1h", "SESSION_IDLE_TIMEOUT": "2h"}, "SESSION_IDLE_TIMEOUT"},
		{"internal URL of slashes only", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home", "OIDC_CLIENT_SECRET": "s", "OIDC_INTERNAL_URL": "/"}, "OIDC_INTERNAL_URL"},
		{"issuer of slashes only", map[string]string{"OIDC_ISSUER_URL": "///", "OIDC_CLIENT_SECRET": "s"}, "OIDC_ISSUER_URL"},
		{"issuer with query", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home?x=1", "OIDC_CLIENT_SECRET": "s"}, "OIDC_ISSUER_URL"},
		{"issuer with fragment", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home#a", "OIDC_CLIENT_SECRET": "s"}, "OIDC_ISSUER_URL"},
		{"callback missing with issuer", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home", "OIDC_CLIENT_SECRET": "s"}, "OIDC_CALLBACK_URL is required"},
		{"callback with extra prefix", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home", "OIDC_CLIENT_SECRET": "s", "OIDC_CALLBACK_URL": "https://knx.example.com/x/auth/callback"}, "OIDC_CALLBACK_URL"},
		{"callback with query", map[string]string{"OIDC_ISSUER_URL": "https://auth.example.com/realms/home", "OIDC_CLIENT_SECRET": "s", "OIDC_CALLBACK_URL": "https://knx.example.com/auth/callback?x=1"}, "OIDC_CALLBACK_URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(lookupFrom(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load() error = %v, want it to mention %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadOIDCDefaultsWithoutIssuer(t *testing.T) {
	cfg, err := Load(lookupFrom(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.Enabled() {
		t.Error("sign-in enabled without OIDC_ISSUER_URL")
	}
	if cfg.OIDC.ClientID != "semantic-knx-viewer" || cfg.OIDC.RequiredRole != "knx-viewer" || !cfg.OIDC.CookieSecure ||
		cfg.OIDC.SessionMaxAge != 8*time.Hour || cfg.OIDC.SessionIdleTimeout != time.Hour {
		t.Errorf("OIDC defaults = %+v", cfg.OIDC)
	}
}

func TestLoadOIDC(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{
		"BASE_PATH":            "/knx",
		"OIDC_ISSUER_URL":      "https://auth.example.com/realms/home/",
		"OIDC_INTERNAL_URL":    "http://keycloak:8080/realms/home",
		"OIDC_CLIENT_SECRET":   "secret",
		"OIDC_CALLBACK_URL":    "https://knx.example.com/knx/auth/callback",
		"OIDC_CLIENT_ID":       "my-client",
		"OIDC_REQUIRED_ROLE":   "reader",
		"OIDC_COOKIE_SECURE":   "false",
		"SESSION_MAX_AGE":      "12h",
		"SESSION_IDLE_TIMEOUT": "15m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := OIDCConfig{
		IssuerURL: "https://auth.example.com/realms/home", InternalURL: "http://keycloak:8080/realms/home",
		ClientID: "my-client", ClientSecret: "secret", CallbackURL: "https://knx.example.com/knx/auth/callback",
		RequiredRole: "reader", SessionMaxAge: 12 * time.Hour, SessionIdleTimeout: 15 * time.Minute, BasePath: "/knx",
	}
	if cfg.OIDC != want || !cfg.OIDC.Enabled() {
		t.Errorf("OIDC = %+v, want %+v", cfg.OIDC, want)
	}
}

func TestLoadTakesEmptyValuesAsUnset(t *testing.T) {
	// Empty means the default; " / " is a value (the root), only padded.
	cfg, err := Load(lookupFrom(map[string]string{"TZ": "", "HTTP_ADDR": "", "BASE_PATH": " / "}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8091" || cfg.BasePath != "" || cfg.Location.String() != "UTC" {
		t.Errorf("config = %+v", cfg)
	}
}

// A setting of only spaces is an error, never the default: otherwise
// OIDC_ISSUER_URL=" " would pass the guard of docker-compose.yml and start
// the viewer without sign-in.
func TestLoadRejectsSettingsOfOnlySpaces(t *testing.T) {
	for _, env := range []map[string]string{
		{"OIDC_ISSUER_URL": "   "},
		{"OIDC_ISSUER_URL": " \t", "OIDC_CALLBACK_URL": "https://knx.example.com/auth/callback"},
		{"TZ": "  "},
		{"GATEWAY_URL": " "},
	} {
		_, err := Load(lookupFrom(env))
		if err == nil {
			t.Errorf("%q: started", env)
			continue
		}
		for name, value := range env {
			if strings.TrimSpace(value) == "" && !strings.Contains(err.Error(), name+" contains only spaces") {
				t.Errorf("%q: error %q does not name %s", env, err, name)
			}
		}
	}

	_, err := Load(lookupFrom(map[string]string{"TZ": " ", "BASE_PATH": "  "}))
	if err == nil || !strings.Contains(err.Error(), "BASE_PATH, TZ contain only spaces") {
		t.Errorf("two blank settings: %v, want both named", err)
	}
}

func TestNormalizeBasePath(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", "", false},
		{"/", "", false},
		{"knx", "/knx", false},
		{"/knx/", "/knx", false},
		{"/a/b-c_d.e~f", "/a/b-c_d.e~f", false},
		{"/a//b", "", true},
		{"/a b", "", true},
		{"/..", "", true},
		{"/a#b", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := NormalizeBasePath(tt.in)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("NormalizeBasePath(%q) = %q, %v; want %q, error %v", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestHealthAddr(t *testing.T) {
	for listen, want := range map[string]string{
		":8091":             "127.0.0.1:8091",
		"0.0.0.0:8091":      "127.0.0.1:8091",
		"[::]:8091":         "127.0.0.1:8091",
		"127.0.0.1:9000":    "127.0.0.1:9000",
		"192.168.1.5:8091":  "192.168.1.5:8091",
		"[::1]:8091":        "[::1]:8091",
		"viewer.local:8091": "viewer.local:8091",
	} {
		got, err := HealthAddr(listen)
		if err != nil || got != want {
			t.Errorf("HealthAddr(%q) = %q, %v; want %q", listen, got, err, want)
		}
	}
	if _, err := HealthAddr("localhost"); err == nil {
		t.Error("HealthAddr without port: want an error")
	}
}
