// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves the pages of the Semantic KNX Viewer.
package web

//go:generate go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/auth"
)

//go:embed static/*
var staticFiles embed.FS

// Dependencies are what the handler needs from the outside.
type Dependencies struct {
	Version string
	// BasePath is the normalised BASE_PATH ("" or "/knx").
	BasePath string
	// Location is the time zone of all displayed times (TZ).
	Location *time.Location
	// Now returns the current time; tests replace it.
	Now    func() time.Time
	Logger *slog.Logger
	// Auth signs users in; nil or not enabled means no sign-in.
	Auth *auth.Service
}

type handler struct {
	Dependencies
	assetVersion string
}

// NewHandler returns the HTTP handler with all routes and security headers.
func NewHandler(deps Dependencies) http.Handler {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if deps.Location == nil {
		deps.Location = time.UTC
	}
	h := &handler{Dependencies: deps, assetVersion: assetVersion(deps.Version, deps.Now())}

	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err)
	}

	// Pages require a session with the client role when sign-in is enabled;
	// static files, the health check and the sign-in routes do not.
	pages := http.NewServeMux()
	pages.HandleFunc("GET /datapoints", h.datapoints)
	pages.HandleFunc("GET /service", h.service)
	pages.HandleFunc("GET /{$}", h.overview)
	pages.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Not found", http.StatusNotFound)
	})

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(http.FileServerFS(static))))
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /auth/login", h.login)
	mux.HandleFunc("GET /auth/callback", h.callback)
	mux.HandleFunc("POST /auth/logout", h.logout)
	mux.Handle("/", h.requireSession(pages))

	formAction := "'self'"
	if h.authEnabled() {
		// The logout form redirects to Keycloak; browsers apply form-action
		// to redirects after a form submission.
		formAction += " " + h.Auth.ProviderOrigin()
	}
	root := mount(h.BasePath, mux, http.HandlerFunc(h.healthz))
	return securityHeaders(withBasePath(h.BasePath, root), formAction)
}

func (h *handler) meta(r *http.Request, title, nav string) PageMeta {
	meta := PageMeta{
		Title:        title,
		Nav:          nav,
		Version:      h.Version,
		AssetVersion: h.assetVersion,
		TimeZone:     zoneLabel(h.Location, h.Now()),
		AuthEnabled:  h.authEnabled(),
	}
	if session := sessionFrom(r); session != nil {
		meta.Username = session.Username
		meta.CSRFToken = session.CSRFToken
		meta.Role = "no access"
		if session.Authorized {
			meta.Role = h.Auth.RequiredRole()
		}
	}
	return meta
}

func (h *handler) overview(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, OverviewPage(h.meta(r, "Overview", "overview")))
}

func (h *handler) datapoints(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, DatapointsPage(h.meta(r, "Datapoints", "datapoints")))
}

func (h *handler) service(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, ServicePage(h.meta(r, "Service", "service")))
}

// healthz is the liveness check of the viewer container. The viewer does not
// depend on the gateway to run, so it answers 200 whenever it serves requests.
func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": h.Version}); err != nil {
		h.Logger.Error("healthz failed", "error", err)
	}
}

func (h *handler) render(w http.ResponseWriter, r *http.Request, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := component.Render(r.Context(), w); err != nil {
		h.Logger.Error("render failed", "path", r.URL.Path, "error", err)
	}
}

// securityHeaders sets a strict Content Security Policy (no inline scripts or
// styles; htmx indicator styles are disabled in the htmx-config meta tag) and
// the usual hardening headers.
func securityHeaders(next http.Handler, formAction string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; "+
				"connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action "+formAction)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Cross-Origin-Opener-Policy", "same-origin")
		header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
		next.ServeHTTP(w, r)
	})
}

// cacheStatic lets browsers cache static files. URLs with the asset version
// (assetURL) change with every release, so they are cached for a year; other
// URLs, e.g. the fonts referenced by app.css, for an hour.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}
		next.ServeHTTP(w, r)
	})
}

// assetVersion is the release version for release builds (they start with a
// digit, e.g. "0.2.0"). Development builds ("dev", a branch name) change
// without a new version, so they use the start time instead: every restart
// loads the static files again.
func assetVersion(version string, start time.Time) string {
	if version != "" && version[0] >= '0' && version[0] <= '9' {
		return version
	}
	return strconv.FormatInt(start.UnixNano(), 36)
}
