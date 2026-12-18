// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHealthz(t *testing.T) {
	for _, basePath := range []string{"", "/knx"} {
		resp, body := get(t, newTestHandler(t, basePath, time.UTC), basePath+"/healthz")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("base path %q: status %d", basePath, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q", got)
		}
		var health map[string]string
		if err := json.Unmarshal([]byte(body), &health); err != nil {
			t.Fatal(err)
		}
		if health["status"] != "ok" || health["version"] != "test" {
			t.Errorf("health = %v", health)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	for _, path := range []string{"/", "/datapoints", "/service", "/healthz", "/static/app.css", "/nothing"} {
		resp, _ := get(t, h, path)
		csp := resp.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self'", "style-src 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", path, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe-") {
			t.Errorf("%s: CSP allows unsafe sources: %q", path, csp)
		}
		for name, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"Referrer-Policy":        "same-origin",
			"X-Frame-Options":        "DENY",
		} {
			if got := resp.Header.Get(name); got != want {
				t.Errorf("%s: %s = %q, want %q", path, name, got, want)
			}
		}
	}
}

func TestPagesAreNotCached(t *testing.T) {
	resp, _ := get(t, newTestHandler(t, "", time.UTC), "/")
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

func TestStaticFilesAreCached(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	resp, _ := get(t, h, "/static/app.css?v=1")
	if got := resp.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("versioned Cache-Control = %q", got)
	}
	resp, _ = get(t, h, "/static/geist-latin.woff2")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "public, max-age=3600" {
		t.Errorf("font: status %d, Cache-Control %q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
}

func TestUnknownPathIsNotFound(t *testing.T) {
	resp, _ := get(t, newTestHandler(t, "", time.UTC), "/nothing")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status %d, want 404", resp.StatusCode)
	}
}

func TestAssetVersion(t *testing.T) {
	start := time.Unix(1_700_000_000, 0)
	for version, want := range map[string]string{
		"0.2.0":       "0.2.0",
		"dev":         strconv.FormatInt(start.UnixNano(), 36),
		"development": strconv.FormatInt(start.UnixNano(), 36),
		"":            strconv.FormatInt(start.UnixNano(), 36),
	} {
		if got := assetVersion(version, start); got != want {
			t.Errorf("assetVersion(%q) = %q, want %q", version, got, want)
		}
	}
}

func TestInitial(t *testing.T) {
	for name, want := range map[string]string{"alice": "A", " bob": "B", "élise": "É", "": "?"} {
		if got := initial(name); got != want {
			t.Errorf("initial(%q) = %q, want %q", name, got, want)
		}
	}
}
