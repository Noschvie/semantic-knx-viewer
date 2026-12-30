// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
)

// The viewer can be published by a reverse proxy below a path prefix
// (BASE_PATH, e.g. "/knx"). Routes and the views work with paths relative
// to that prefix ("/datapoints"); appURL adds it wherever a URL leaves the
// server: in templates and redirects. The prefix comes from the configuration
// only, never from X-Forwarded-* headers.

type basePathKey struct{}

// withBasePath puts the base path into the request context for the templates.
func withBasePath(basePath string, next http.Handler) http.Handler {
	if basePath == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), basePathKey{}, basePath)))
	})
}

// basePathFrom returns the base path of the request, "" at the root.
func basePathFrom(ctx context.Context) string {
	basePath, _ := ctx.Value(basePathKey{}).(string)
	return basePath
}

// appURL returns the URL of the viewer path p (which starts with "/") below
// the base path: "/datapoints" becomes "/knx/datapoints". It is the only way
// templates build links, form actions and asset URLs.
func appURL(ctx context.Context, p string) templ.SafeURL {
	return templ.SafeURL(basePathFrom(ctx) + p)
}

// mount serves handler below basePath. Requests outside the base path get
// 404, except /healthz, which the Docker health check calls at the root.
// The base path without trailing slash redirects to the start page.
func mount(basePath string, handler, healthz http.Handler) http.Handler {
	if basePath == "" {
		return handler
	}
	root := http.NewServeMux()
	root.Handle("GET /healthz", healthz)
	root.Handle(basePath+"/", http.StripPrefix(basePath, prefixRedirects(basePath, handler)))
	// 302, not 301: browsers would remember a permanent redirect even after
	// BASE_PATH changes.
	root.Handle(basePath, http.RedirectHandler(basePath+"/", http.StatusFound))
	return root
}

// prefixRedirects adds the base path to absolute redirects of the inner
// handler, which only knows paths without it (e.g. ServeMux redirecting
// "/static" to "/static/").
func prefixRedirects(basePath string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&redirectWriter{ResponseWriter: w, basePath: basePath}, r)
	})
}

type redirectWriter struct {
	http.ResponseWriter
	basePath string
}

func (w *redirectWriter) WriteHeader(status int) {
	if status >= 300 && status < 400 {
		if location := w.Header().Get("Location"); strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "//") {
			w.Header().Set("Location", w.basePath+location)
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *redirectWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// assetURL returns the URL of a static file with the asset version as query
// ("/static/app.css?v=2026.12.30"), so browsers load the new file after an update
// instead of the cached one. Versioned URLs are cached for a year
// (cacheStatic).
func assetURL(ctx context.Context, version, p string) templ.SafeURL {
	return appURL(ctx, p+"?v="+url.QueryEscape(version))
}
