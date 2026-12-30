// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package web serves the pages of the Semantic KNX Viewer.
package web

//go:generate go run github.com/a-h/templ/cmd/templ@v0.3.1118 generate

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/noschvie/semantic-knx-viewer/internal/auth"
	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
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
	// Dashboard supplies statistics and health; nil means no gateway is
	// configured, so every metric is "Not available" and the status Unknown.
	Dashboard Dashboard
	// Datapoints supplies the datapoint list and details; nil means no
	// gateway is configured.
	Datapoints Catalog
	// History supplies the events of a datapoint for a range of up to one
	// calendar month; nil means no gateway is configured.
	History History
	// Structure supplies devices, locations and functions; nil means no
	// gateway is configured.
	Structure Structure
	// Live supplies the value changes of the Live page; nil means no gateway is
	// configured.
	Live LiveUpdates
	// PollInterval is how often visible pages reload their live parts (D5);
	// 30 seconds if zero.
	PollInterval time.Duration
}

const (
	// pageWait bounds how long a page waits for the first statistics before it
	// renders "Loading…" and lets the browser ask again.
	pageWait = 2 * time.Second
	// fragmentWait bounds the same for a reload by app.js.
	fragmentWait = 15 * time.Second
)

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
	if deps.PollInterval <= 0 {
		deps.PollInterval = 30 * time.Second
	}
	if deps.Dashboard == nil {
		deps.Dashboard = dashboard.New(nil, dashboard.Config{Location: deps.Location, Now: deps.Now})
	}
	if deps.Datapoints == nil {
		deps.Datapoints = datapoints.New(nil, datapoints.Config{Now: deps.Now, Logger: deps.Logger})
	}
	if deps.History == nil {
		deps.History = history.New(nil, history.Config{Location: deps.Location, Now: deps.Now, Logger: deps.Logger})
	}
	if deps.Structure == nil {
		deps.Structure = structure.New(nil, structure.Config{Now: deps.Now, Logger: deps.Logger})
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
	pages.HandleFunc("GET /datapoints/{id}", h.datapoint)
	pages.HandleFunc("GET /service", h.service)
	pages.HandleFunc("GET /live", h.live)
	pages.HandleFunc("GET "+liveEventsPath, h.liveEvents)
	pages.Handle("POST /live/retry", http.NewCrossOriginProtection().Handler(http.HandlerFunc(h.liveRetry)))
	pages.HandleFunc("GET /devices", h.devices)
	pages.HandleFunc("GET /devices/{id}", h.device)
	pages.HandleFunc("GET /fragments/devices", h.devicesFragment)
	pages.HandleFunc("GET /fragments/devices/{id}", h.deviceFragment)
	pages.HandleFunc("GET /locations", h.locations)
	pages.HandleFunc("GET /locations/{id}", h.location)
	pages.HandleFunc("GET /fragments/locations", h.locationsFragment)
	pages.HandleFunc("GET /fragments/locations/{id}", h.locationFragment)
	pages.HandleFunc("GET /functions", h.functions)
	pages.HandleFunc("GET /functions/{id}", h.function)
	pages.HandleFunc("GET /fragments/functions", h.functionsFragment)
	pages.HandleFunc("GET /fragments/functions/{id}", h.functionFragment)
	pages.HandleFunc("GET /fragments/datapoints", h.datapointsFragment)
	pages.HandleFunc("GET /fragments/datapoints/{id}", h.datapointFragment)
	pages.HandleFunc("GET /fragments/datapoints/{id}/history", h.historyFragment)
	pages.HandleFunc("GET /fragments/overview", h.overviewFragment)
	pages.HandleFunc("GET /fragments/service", h.serviceFragment)
	pages.HandleFunc("GET /fragments/status", h.statusFragment)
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
	mux.Handle("/", h.requireSession(h.freshAssets(pages)))

	formAction := "'self'"
	if h.authEnabled() {
		// The logout form redirects to Keycloak; browsers apply form-action
		// to redirects after a form submission.
		formAction += " " + h.Auth.ProviderOrigin()
	}
	root := mount(h.BasePath, mux, http.HandlerFunc(h.healthz))
	return securityHeaders(withBasePath(h.BasePath, root), formAction)
}

// assetsHeader is the asset version of the script that sends a request
// (app.js).
const assetsHeader = "X-Viewer-Assets"

// freshAssets makes a tab that was open during an update load its next page in
// full. A boosted navigation replaces only <body>, so the tab would keep the
// scripts and styles of the old version, under which a new page may not work.
// A script from before this header sends none, which counts as old.
func (h *handler) freshAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("HX-Boosted") == "true" && r.Header.Get(assetsHeader) != h.assetVersion {
			w.Header().Set("HX-Redirect", string(appURL(r.Context(), r.URL.RequestURI())))
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *handler) meta(r *http.Request, title, nav string) PageMeta {
	meta := PageMeta{
		Title:        title,
		Nav:          nav,
		Version:      h.Version,
		AssetVersion: h.assetVersion,
		TimeZone:     zoneLabel(h.Location, h.Now()),
		AuthEnabled:  h.authEnabled(),
		// Rounded up: the browser never polls more often than configured.
		PollSeconds: int((h.PollInterval + time.Second - 1) / time.Second),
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
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	o := h.Dashboard.Overview(ctx, false)
	meta := h.meta(r, "Overview", "overview")
	meta.Status = o.Status
	h.render(w, r, OverviewPage(meta, newOverviewView(o, h.Location)))
}

func (h *handler) service(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	status := h.Dashboard.Status(ctx, false)
	meta := h.meta(r, "Service", "service")
	meta.Status = status
	h.render(w, r, ServicePage(meta, ServiceView{Status: status, Loc: h.Location}))
}

// The fragments are the live parts of the pages, reloaded by app.js. They sit
// behind the same sign-in as the pages. "force=1" is the Retry button: it
// asks the gateway again as far as the minimum age of the cache allows.

func forced(r *http.Request) bool { return r.URL.Query().Get("force") == "1" }

func (h *handler) overviewFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	o := h.Dashboard.Overview(ctx, forced(r))
	h.render(w, r, overviewContent(newOverviewView(o, h.Location)))
}

func (h *handler) serviceFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	status := h.Dashboard.Status(ctx, forced(r))
	h.render(w, r, serviceContent(ServiceView{Status: status, Loc: h.Location}))
}

func (h *handler) statusFragment(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), fragmentWait)
	defer cancel()
	status := h.Dashboard.Status(ctx, forced(r))
	h.render(w, r, statusSegments(StatusView{Status: status, TimeZone: zoneLabel(h.Location, h.Now())}))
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
// digit, e.g. "2026.12.30"). Development builds ("dev", a branch name) change
// without a new version, so they use the start time instead: every restart
// loads the static files again.
func assetVersion(version string, start time.Time) string {
	if version != "" && version[0] >= '0' && version[0] <= '9' {
		return version
	}
	return strconv.FormatInt(start.UnixNano(), 36)
}
