// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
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
		"HTTP_ADDR":     "127.0.0.1:9000",
		"BASE_PATH":     "knx/",
		"TZ":            "Europe/Vienna",
		"GATEWAY_URL":   "https://gateway.example.com:3000/",
		"POLL_INTERVAL": "1m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" || cfg.BasePath != "/knx" || cfg.Location.String() != "Europe/Vienna" ||
		cfg.GatewayURL != "https://gateway.example.com:3000" || cfg.PollInterval != time.Minute {
		t.Errorf("config = %+v", cfg)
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
		{"base path reserved for healthz", map[string]string{"BASE_PATH": "/healthz"}, "BASE_PATH"},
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

func TestLoadIgnoresBlankValues(t *testing.T) {
	cfg, err := Load(lookupFrom(map[string]string{"TZ": "  ", "HTTP_ADDR": "", "BASE_PATH": " / "}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8091" || cfg.BasePath != "" || cfg.Location.String() != "UTC" {
		t.Errorf("config = %+v", cfg)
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
