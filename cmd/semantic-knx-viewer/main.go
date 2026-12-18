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
	"os"
	"os/signal"
	"syscall"
	"time"
	// The distroless image has no time zone database; TZ must work anyway.
	_ "time/tzdata"

	"github.com/noschvie/semantic-knx-viewer/internal/config"
	"github.com/noschvie/semantic-knx-viewer/internal/web"
)

// version is set at build time: -ldflags "-X main.version=0.1.0".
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
			return healthcheck(os.Getenv("HTTP_ADDR"))
		default:
			return fmt.Errorf("unknown arguments %q (supported: -version, healthcheck)", args)
		}
	}

	slog.SetDefault(slog.New(slog.NewJSONHandler(stdout, nil)))

	cfg, err := config.FromEnvironment()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, cfg)
}

func serve(ctx context.Context, cfg config.Config) error {
	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}

	srv := &http.Server{
		Handler: web.NewHandler(web.Dependencies{
			Version:  version,
			BasePath: cfg.BasePath,
			Location: cfg.Location,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		// Closes idle keep-alive connections, so clients cannot hold sockets open.
		IdleTimeout: 60 * time.Second,
	}
	slog.Info("viewer started", "addr", listener.Addr().String(), "version", version,
		"base_path", cfg.BasePath, "time_zone", cfg.Location.String())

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

// healthcheck is the Docker health check: the distroless image has no curl,
// so the binary calls its own /healthz (served at the root, also with a
// BASE_PATH) on the port of HTTP_ADDR.
func healthcheck(addr string) error {
	if addr == "" {
		addr = ":8091"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("HTTP_ADDR %q: %w", addr, err)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz returned %s", resp.Status)
	}
	return nil
}
