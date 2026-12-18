# Changelog

All notable changes to this project will be documented in this file.

The format is based on "Keep a Changelog" and aims to make it easy for
contributors and users to follow meaningful changes over time.

Unreleased
----------

### Added
- **Skeleton and app shell** (#2): configuration (`HTTP_ADDR`, `BASE_PATH`, `TZ`, `GATEWAY_URL`, `POLL_INTERVAL`, an unknown `TZ` stops the start-up), templ app shell with top bar, user menu, phone header and drawer, status bar (time zone with UTC offset, version), skip link and light/dark/auto theme, empty Overview, Datapoints and Service pages with the "Read-only" marker, `/healthz` at `/` and under `BASE_PATH`, `healthcheck` subcommand with Docker `HEALTHCHECK`, security headers, and Playwright tests for the shell and the base path.
- **Project setup** (#1): Go module with the `semantic-knx-viewer` command (`-version`, `/healthz`), GitHub workflows for tests, multi-arch Docker images (`linux/amd64`, `linux/arm64`), releases and GHCR cleanup, Dockerfile, `docker-compose.yml` and `.env.example`.
