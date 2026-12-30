// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
		"2026.12.30":  "2026.12.30",
		"dev":         strconv.FormatInt(start.UnixNano(), 36),
		"edge":        strconv.FormatInt(start.UnixNano(), 36),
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

// A tab from before an update runs the old scripts: its next boosted
// navigation loads the page in full.
func TestBoostedNavigationOfAnOldTabLoadsThePageInFull(t *testing.T) {
	h := newTestHandler(t, "/knx", time.UTC)
	_, page := get(t, h, "/knx/")
	_, rest, _ := strings.Cut(page, "/static/app.js?v=")
	version, _, _ := strings.Cut(rest, `"`)
	if version == "" {
		t.Fatal("no asset version in the page")
	}
	for name, tt := range map[string]struct {
		headers  map[string]string
		redirect string
	}{
		"same version": {map[string]string{"HX-Boosted": "true", assetsHeader: version}, ""},
		"old version":  {map[string]string{"HX-Boosted": "true", assetsHeader: "old"}, "/knx/live?q=a"},
		"no version":   {map[string]string{"HX-Boosted": "true"}, "/knx/live?q=a"},
		"full load":    {nil, ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/knx/live?q=a", nil)
		for k, v := range tt.headers {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if got := rec.Header().Get("HX-Redirect"); got != tt.redirect {
			t.Errorf("%s: HX-Redirect = %q, want %q", name, got, tt.redirect)
		}
		if shown := strings.Contains(rec.Body.String(), "<h1>Live</h1>"); shown == (tt.redirect != "") {
			t.Errorf("%s: page shown = %v", name, shown)
		}
	}
}
