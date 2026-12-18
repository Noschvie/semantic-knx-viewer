// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"net/url"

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
	root.Handle(basePath+"/", http.StripPrefix(basePath, handler))
	root.Handle(basePath, http.RedirectHandler(basePath+"/", http.StatusMovedPermanently))
	return root
}

// assetURL returns the URL of a static file with the asset version as query
// ("/static/app.css?v=0.1.0"), so browsers load the new file after an update
// instead of the cached one. Versioned URLs are cached for a year
// (cacheStatic).
func assetURL(ctx context.Context, version, p string) templ.SafeURL {
	return appURL(ctx, p+"?v="+url.QueryEscape(version))
}
