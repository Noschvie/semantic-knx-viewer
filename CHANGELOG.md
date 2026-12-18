# Changelog

All notable changes to this project will be documented in this file.

The format is based on "Keep a Changelog" and aims to make it easy for
contributors and users to follow meaningful changes over time.

Unreleased
----------

### Added
- **Gateway client** (#4): `internal/gateway` with an OAuth token source (`client_credentials`, scope `read`, cached and renewed before expiry, one renewal per rejected token, fail-fast cooldown for rejected credentials), an HTTP client with per-attempt timeout, bounded retries with backoff and `Retry-After`, no redirects, JSON:API decoding with paging (`EachPage`) and a typed error mapping (unauthorized, forbidden, not found, rate limited, server, timeout, network, invalid, canceled) whose messages never expose gateway internals, tokens or secrets. Configured through `GATEWAY_CLIENT_ID`, `GATEWAY_CLIENT_SECRET` (required with `GATEWAY_URL`) and `GATEWAY_TIMEOUT`. The fake gateway `gatewaytest` covers every error class in Go tests. The client is not used by a page yet (phase 4).
- **Sign-in with Keycloak** (#3): OIDC Authorization Code with PKCE (`S256`), `state`, `nonce`, issuer, audience and expiry checks, access only with the client role `knx-viewer`, server-side sessions (`Secure`, `HttpOnly`, `SameSite=Lax`, new ID on every sign-in, absolute and idle timeout), CSRF-protected sign-out that also ends the Keycloak session, sign-in and access-denied pages, strict redirect targets. Configured through `OIDC_ISSUER_URL`, `OIDC_INTERNAL_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_CALLBACK_URL`, `OIDC_REQUIRED_ROLE`, `OIDC_COOKIE_SECURE`, `SESSION_MAX_AGE` and `SESSION_IDLE_TIMEOUT`; without `OIDC_ISSUER_URL` the viewer runs without sign-in and shows a "No sign-in" badge (development only). Go tests with a mock provider (`authtest`) and Playwright tests against `mock-oidc.js`.
- **Skeleton and app shell** (#2): configuration (`HTTP_ADDR`, `BASE_PATH`, `TZ`, `GATEWAY_URL`, `POLL_INTERVAL`, an unknown `TZ` stops the start-up), templ app shell with top bar, user menu, phone header and drawer, status bar (time zone with UTC offset, version), skip link and light/dark/auto theme, empty Overview, Datapoints and Service pages with the "Read-only" marker, `/healthz` at `/` and under `BASE_PATH`, `healthcheck` subcommand with Docker `HEALTHCHECK`, security headers, and Playwright tests for the shell and the base path.
- **Project setup** (#1): Go module with the `semantic-knx-viewer` command (`-version`, `/healthz`), GitHub workflows for tests, multi-arch Docker images (`linux/amd64`, `linux/arm64`), releases and GHCR cleanup, Dockerfile, `docker-compose.yml` and `.env.example`.
