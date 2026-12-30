// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command semantic-knx-viewer is the read-only web GUI for the
// semantic-knx-gateway.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"
	// The distroless image has no time zone database; TZ must work anyway.
	_ "time/tzdata"

	"github.com/noschvie/semantic-knx-viewer/internal/auth"
	"github.com/noschvie/semantic-knx-viewer/internal/config"
	"github.com/noschvie/semantic-knx-viewer/internal/dashboard"
	"github.com/noschvie/semantic-knx-viewer/internal/datapoints"
	"github.com/noschvie/semantic-knx-viewer/internal/gateway"
	"github.com/noschvie/semantic-knx-viewer/internal/history"
	"github.com/noschvie/semantic-knx-viewer/internal/live"
	"github.com/noschvie/semantic-knx-viewer/internal/structure"
	"github.com/noschvie/semantic-knx-viewer/internal/web"
)

// version is set at build time: -ldflags "-X main.version=2026.12.30".
var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		slog.Error("viewer stopped", "error", err)
		os.Exit(1)
	}
}

func run(args []string, stdout io.Writer) error {
	if len(args) > 0 {
		switch {
		case len(args) == 1 && (args[0] == "-version" || args[0] == "--version" || args[0] == "version"):
			fmt.Fprintln(stdout, version)
			return nil
		case len(args) == 1 && args[0] == "healthcheck":
			return healthcheck()
		default:
			return fmt.Errorf("unknown arguments %q (supported: -version, healthcheck)", args)
		}
	}

	slog.SetDefault(newLogger(stdout))

	cfg, err := config.FromEnvironment()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, cfg)
}

// newLogger writes JSON lines. Durations are written as Go durations
// ("24m0s", "10.407s"): the JSON handler would otherwise write them as
// nanoseconds, which nobody reads in a log.
func newLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Value.Kind() == slog.KindDuration {
				a.Value = slog.StringValue(a.Value.Duration().String())
			}
			return a
		},
	}))
}

func serve(ctx context.Context, cfg config.Config) error {
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}
	services, err := newServices(cfg)
	if err != nil {
		listener.Close()
		return err
	}

	srv := &http.Server{
		Handler: web.NewHandler(web.Dependencies{
			Version:      version,
			BasePath:     cfg.BasePath,
			Location:     cfg.Location,
			Auth:         auth.New(cfg.OIDC),
			Dashboard:    services.board,
			Datapoints:   services.catalog,
			History:      services.events,
			Structure:    services.structures,
			Live:         services.live,
			PollInterval: cfg.PollInterval,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		// A live reload waits up to 15 s for the gateway (web.fragmentWait).
		WriteTimeout: 30 * time.Second,
		// Closes idle keep-alive connections, so clients cannot hold sockets open.
		IdleTimeout: 60 * time.Second,
	}
	if services.hub != nil {
		// Shutdown waits for running requests; the streams of open Live pages
		// end only with the hub.
		srv.RegisterOnShutdown(services.hub.Close)
	}
	slog.Info("viewer started", "addr", listener.Addr().String(), "version", version,
		"base_path", cfg.BasePath, "time_zone", cfg.Location.String(), "sign_in", cfg.OIDC.Enabled(),
		"gateway_configured", cfg.GatewayURL != "")
	if !cfg.OIDC.Enabled() {
		slog.Warn("sign-in is disabled (OIDC_ISSUER_URL is not set): everyone who reaches the port can read the KNX data")
	}
	if cfg.GatewayURL == "" {
		slog.Warn("GATEWAY_URL is not set: the pages show no KNX data")
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(listener) }()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// services are the sources of the pages.
type services struct {
	board      web.Dashboard
	catalog    web.Catalog
	events     web.History
	structures web.Structure
	// live is hub, or a nil interface without a gateway.
	live web.LiveUpdates
	hub  *live.Hub
}

// newServices connects the pages to the gateway. Without GATEWAY_URL the
// source stays a nil interface (not a nil *gateway.Client), so every figure
// reads "Not available" and the status "Unknown".
func newServices(cfg config.Config) (services, error) {
	var out services
	var client *gateway.Client
	var source interface {
		dashboard.Source
		datapoints.Source
		history.Source
		structure.Source
	}
	if cfg.GatewayURL != "" {
		var err error
		client, err = gateway.New(gateway.Config{
			BaseURL:      cfg.GatewayURL,
			ClientID:     cfg.GatewayClientID,
			ClientSecret: cfg.GatewayClientSecret,
			Timeout:      cfg.GatewayTimeout,
			Logger:       slog.Default(),
		})
		if err != nil {
			return services{}, fmt.Errorf("gateway client: %w", err)
		}
		source = client
	}
	var boardSource dashboard.Source
	var listSource datapoints.Source
	var eventSource history.Source
	var structureSource structure.Source
	if source != nil {
		boardSource, listSource, eventSource, structureSource = source, source, source, source
	}
	board := dashboard.New(boardSource, dashboard.Config{
		TTL:                cfg.MetricsTTL,
		TTLDaily:           cfg.MetricsTTLDaily,
		GatewayTimeout:     cfg.GatewayTimeout,
		LastEventWarnAfter: cfg.LastEventWarnAfter,
		Location:           cfg.Location,
		Logger:             slog.Default(),
	})
	// Read the figures once now, so the first Overview does not wait for the
	// gateway; the start itself does not wait for it either.
	if boardSource != nil {
		board.Warm()
	}
	list := datapoints.New(listSource, datapoints.Config{TTL: cfg.MetricsTTL, Logger: slog.Default()})
	events := history.New(eventSource, history.Config{TTL: cfg.MetricsTTL, Location: cfg.Location, Logger: slog.Default()})
	structures := structure.New(structureSource, structure.Config{TTL: cfg.StructureTTL, Logger: slog.Default()})
	if client != nil {
		out.hub = live.NewHub(live.HubConfig{
			Gateway: client,
			IDs: func(ctx context.Context) []string {
				items := list.Snapshot(ctx, false).Items
				ids := make([]string, len(items))
				for i, dp := range items {
					ids[i] = dp.ID
				}
				return ids
			},
			Logger: slog.Default(),
		})
		out.live = out.hub
	}
	out.board, out.catalog, out.events, out.structures = board, list, events, structures
	return out, nil
}

// healthcheck is the Docker health check: the distroless image has no curl,
// so the binary calls its own /healthz (served at the root, also with a
// BASE_PATH). It reads HTTP_ADDR like the start-up does.
func healthcheck() error {
	cfg, err := config.FromEnvironment()
	if err != nil {
		return err
	}
	addr, err := config.HealthAddr(cfg.HTTPAddr)
	if err != nil {
		return err
	}
	// Never through HTTP_PROXY: the check is about this container.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{Timeout: 3 * time.Second, Transport: transport}
	// url.URL escapes the zone of a link-local IPv6 address ("%eth0" → "%25eth0").
	target := url.URL{Scheme: "http", Host: addr, Path: "/healthz"}
	resp, err := client.Get(target.String())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz returned %s", resp.Status)
	}
	return nil
}
