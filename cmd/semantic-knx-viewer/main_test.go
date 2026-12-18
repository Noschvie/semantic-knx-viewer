// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/semantic-knx-viewer/internal/config"
)

func TestRunVersion(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    string
		wantErr bool
	}{
		{name: "flag", args: []string{"-version"}, want: "dev\n"},
		{name: "long flag", args: []string{"--version"}, want: "dev\n"},
		{name: "command", args: []string{"version"}, want: "dev\n"},
		{name: "unknown argument", args: []string{"bogus"}, wantErr: true},
		{name: "trailing argument", args: []string{"-version", "typo"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			err := run(tt.args, &out)
			if (err != nil) != tt.wantErr {
				t.Fatalf("run() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got := out.String(); got != tt.want {
				t.Errorf("output = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunRejectsUnknownTimeZone(t *testing.T) {
	t.Setenv("TZ", "Mars/Olympus")
	var out bytes.Buffer
	err := run(nil, &out)
	if err == nil || !strings.Contains(err.Error(), "Mars/Olympus") {
		t.Fatalf("run() = %v, want an error naming the time zone", err)
	}
}

func testConfig(t *testing.T, addr string) config.Config {
	t.Helper()
	cfg, err := config.Load(func(name string) (string, bool) {
		if name == "HTTP_ADDR" {
			return addr, true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestServeStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, testConfig(t, "127.0.0.1:0")) }()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve() = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve() did not return after cancel")
	}
}

func TestServeAddressInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	err = serve(context.Background(), testConfig(t, l.Addr().String()))
	if err == nil || !strings.Contains(err.Error(), "listen on") {
		t.Fatalf("serve() = %v, want listen error", err)
	}
}

func TestHealthcheck(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{name: "healthy", status: http.StatusOK},
		{name: "unhealthy", status: http.StatusServiceUnavailable, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/healthz" {
					t.Errorf("path = %q, want /healthz", r.URL.Path)
				}
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()

			_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("HTTP_ADDR", " :"+port+" ") // trimmed like at start-up
			if err := healthcheck(); (err != nil) != tt.wantErr {
				t.Errorf("healthcheck() = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	t.Run("nothing listening", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		l.Close()
		t.Setenv("HTTP_ADDR", addr)
		if err := healthcheck(); err == nil {
			t.Error("healthcheck() = nil, want error")
		}
	})

	t.Run("invalid address", func(t *testing.T) {
		t.Setenv("HTTP_ADDR", "8091")
		if err := healthcheck(); err == nil {
			t.Error("healthcheck() = nil, want error")
		}
	})
}

// Durations are written as Go durations, also inside groups, never as
// nanoseconds; other values keep their JSON type.
func TestLoggerWritesReadableDurations(t *testing.T) {
	var buf bytes.Buffer
	logger := newLogger(&buf)
	logger.Warn("gateway request failed", "duration", 10407*time.Millisecond, "attempts", 1,
		slog.Group("token", "expires_in", 24*time.Minute))

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, buf.String())
	}
	token, _ := line["token"].(map[string]any)
	if line["duration"] != "10.407s" || token["expires_in"] != "24m0s" || line["attempts"] != float64(1) {
		t.Errorf("log line = %s", buf.String())
	}
}
