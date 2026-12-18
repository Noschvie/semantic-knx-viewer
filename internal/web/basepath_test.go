// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestAppURL(t *testing.T) {
	root := context.Background()
	below := context.WithValue(root, basePathKey{}, "/knx")
	for _, tc := range []struct {
		ctx  context.Context
		path string
		want string
	}{
		{root, "/", "/"},
		{root, "/datapoints?room=kitchen", "/datapoints?room=kitchen"},
		{below, "/", "/knx/"},
		{below, "/datapoints?room=kitchen", "/knx/datapoints?room=kitchen"},
		{below, "/static/app.css", "/knx/static/app.css"},
	} {
		if got := string(appURL(tc.ctx, tc.path)); got != tc.want {
			t.Errorf("appURL(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// internalURL finds URLs in attributes that point into the viewer.
var internalURL = regexp.MustCompile(`(?:href|src|action|hx-get)="(/[^"]*)"`)

func TestBasePathPagesLinkBelowBasePath(t *testing.T) {
	h := newTestHandler(t, "/knx", time.UTC)
	for _, path := range []string{"/knx/", "/knx/datapoints", "/knx/service"} {
		resp, body := get(t, h, path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
		matches := internalURL.FindAllStringSubmatch(body, -1)
		if len(matches) == 0 {
			t.Fatalf("%s: no internal links found", path)
		}
		for _, m := range matches {
			if !strings.HasPrefix(m[1], "/knx/") {
				t.Errorf("%s: link %q is not below the base path", path, m[1])
			}
		}
	}

	_, body := get(t, h, "/knx/")
	assertContains(t, body, `href="/knx/static/app.css?v=`, `src="/knx/static/htmx.min.js?v=`,
		`href="/knx/"`, `href="/knx/datapoints"`, `href="/knx/service"`)
}

func TestBasePathRouting(t *testing.T) {
	h := newTestHandler(t, "/knx", time.UTC)
	for path, want := range map[string]int{
		"/knx/":               http.StatusOK,
		"/knx/datapoints":     http.StatusOK,
		"/knx/static/app.css": http.StatusOK,
		"/knx/healthz":        http.StatusOK,
		"/healthz":            http.StatusOK, // Docker health check
		"/":                   http.StatusNotFound,
		"/datapoints":         http.StatusNotFound,
		"/static/app.css":     http.StatusNotFound,
		"/knxx/":              http.StatusNotFound,
		"/knx/nothing":        http.StatusNotFound,
	} {
		resp, _ := get(t, h, path)
		if resp.StatusCode != want {
			t.Errorf("%s: status %d, want %d", path, resp.StatusCode, want)
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: security headers missing", path)
		}
	}
	resp, _ := get(t, h, "/knx")
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/knx/" {
		t.Errorf("/knx: status %d, location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestRootWithoutBasePathIsUnchanged(t *testing.T) {
	h := newTestHandler(t, "", time.UTC)
	_, body := get(t, h, "/")
	for _, m := range internalURL.FindAllStringSubmatch(body, -1) {
		if strings.HasPrefix(m[1], "/knx") {
			t.Errorf("link %q has a base path", m[1])
		}
	}
	assertContains(t, body, `href="/static/app.css?v=`, `href="/datapoints"`)
}

func TestBasePathKeepsPrefixOnInnerRedirects(t *testing.T) {
	h := newTestHandler(t, "/knx", time.UTC)
	// ServeMux redirects "/static" to "/static/"; behind the prefix it must
	// stay below the base path.
	resp, _ := get(t, h, "/knx/static")
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		t.Fatalf("status %d, want a redirect", resp.StatusCode)
	}
	if got := resp.Header.Get("Location"); got != "/knx/static/" {
		t.Errorf("Location = %q, want /knx/static/", got)
	}
}
