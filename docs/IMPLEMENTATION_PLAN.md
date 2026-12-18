# Implementation Plan

**Status:** Draft (decisions in section 6 accepted)  
**Date:** 2026-12-18  
**Basis:** [Web GUI specification v0.2](https://github.com/Noschvie/semantic-knx-gateway/blob/docs/web-gui-specification/docs/specifications/web-gui/WEB_GUI_SPECIFICATION.md) (German; referred to below as "spec")

This plan splits the first version of the viewer into phases that can each be reviewed, tested and released on their own. Requirements are defined in the spec; this document only says in which order they are built, what each phase delivers and when it counts as done. Where this plan and the spec disagree, the spec wins.

Identifiers such as D6, A1 or K12 refer to the spec's design decisions (D), integration findings (A) and acceptance criteria (K).

## 1. Ground Rules

- **Read-only.** The viewer never writes to the KNX bus and uses a gateway client with `read` scope only (D2).
- **API only.** All data comes from the gateway REST API under `/api/v2`. No database access, no gateway internals.
- **No invented data.** Errors, missing values and incomplete results stay visible as such; no `0` as a fallback (spec 3.2, 3.6, 3.7).
- **Reuse before inventing.** App shell, styles, theme handling, sign-in and test setup are taken from `phylax-syslog-viewer` (D7) and adapted. Deviations are noted in the pull request.
- **Tests belong to every phase.** Each phase adds unit tests for the code it introduces (table-driven Go tests, fake gateway and mock OIDC instead of real services) and, from phase 1 on, Playwright tests for the pages it touches. A pull request is merged only when all CI jobs pass; no test is skipped or disabled to get a green build. Phase 7 completes the suite (all viewports, visual snapshots, load test) but does not replace the tests of earlier phases.
- **CI as in `phylax-syslog-service`.** The workflows are taken from there and adapted, because they have proven themselves: `test.yml`, `docker-build.yml`, `create-release.yml`, `cleanup-ghcr.yml`.
- **Gateway dependencies are explicit.** Features that depend on [gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83) or [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) ship with a visible limitation notice until the gateway change is released (section 5).

## 2. Technology

| Area | Choice | Source |
|---|---|---|
| Language | Go 1.26+, one module, one binary | as `phylax-syslog-viewer` |
| HTML | [templ](https://templ.guide/) components, server-rendered; generated `*_templ.go` committed, CI checks they are current | as `phylax-syslog-viewer` |
| Interaction | HTMX for partial refresh and polling, small `app.js`; no SPA framework, no npm bundling | D1 |
| Charts | Server-side SVG, no chart library, table alternative for every chart | D11 |
| Sign-in | `coreos/go-oidc/v3`, `golang.org/x/oauth2` (Authorization Code with PKCE) | D3 |
| Gateway token | `golang.org/x/oauth2/clientcredentials` | D2 |
| Storage | none; sessions and caches in memory | spec 5.2 |
| Container | multi-stage build, `distroless/static:nonroot`, `healthcheck` subcommand | D9 |
| Tests | Go tests with a fake gateway (`httptest`), Playwright for flows, visual snapshots, contrast and responsive layout | as `phylax-syslog-viewer` |

## 3. Repository Layout

```text
semantic-knx-viewer/
├── cmd/semantic-knx-viewer/main.go   # start-up, healthcheck subcommand
├── internal/
│   ├── config/        # environment, validation, TZ, BASE_PATH
│   ├── auth/          # OIDC sign-in, sessions, role check, CSRF
│   ├── gateway/       # API client, token source, JSON:API decoding, error mapping
│   ├── stats/         # shared cache, daily aggregation, health derivation
│   ├── datapoints/    # full scan, search, paging, value formatting, DPT table
│   ├── history/       # time ranges, preview and final history source
│   └── web/           # handlers, templ components, SVG charts, static assets
├── e2e/               # Playwright: fake gateway, mock OIDC, specs, snapshots
├── docs/              # this plan, configuration, deployment, development
├── .github/workflows/ # test, docker build, release, GHCR cleanup
├── Dockerfile
├── docker-compose.yml
└── .env.example
```

## 4. Phases

Each phase has a tracking issue and is delivered as one or more pull requests to `development`; the last pull request of a phase closes its issue. Every phase includes its unit tests and, from phase 1 on, its Playwright tests (section 1). The task lists below are the single source; the issues do not repeat them. A phase is done when its tasks are complete, its tests pass in CI and the listed acceptance criteria are met.

### Phase 0 — Project Setup

Issue: [#1](https://github.com/Noschvie/semantic-knx-viewer/issues/1)

- [x] Create branch `development` and make it the working branch
- [ ] Go module `github.com/noschvie/semantic-knx-viewer`, `cmd/` with version flag (`-ldflags -X main.version`)
- [ ] SPDX headers (`AGPL-3.0-or-later`, `Noschvie`) in all source files
- [ ] Workflow `test.yml` adapted from `phylax-syslog-service` (viewer job): `go mod tidy -diff`, check that generated templ files are current, `gofmt`, `go vet ./...`, `go test -race ./...`, build; plus a Playwright job in the Playwright container, uploading the report as an artifact
- [ ] Branch protection for `main` and `development`: the test jobs must pass before merging
- [ ] Workflow `docker-build.yml`: multi-arch build (`linux/amd64`, `linux/arm64`) to `ghcr.io/noschvie/semantic-knx-viewer` for `main`, `development`, `feature/**` and `v*` tags
- [ ] Workflows `create-release.yml` and `cleanup-ghcr.yml` taken from `phylax-syslog-service`
- [ ] `CHANGELOG.md`, `.env.example`, `docker-compose.yml`, `.gitignore`, `.dockerignore`
- [ ] README badges for tests and Docker build

**Done when:** an empty server builds into images for both architectures in CI (K11).

### Phase 1 — Skeleton and App Shell

Issue: [#2](https://github.com/Noschvie/semantic-knx-viewer/issues/2)

- [ ] Configuration loader with validation: `HTTP_ADDR` (default `:8091`), `BASE_PATH`, `TZ`, `GATEWAY_URL`, poll interval; unknown `TZ` stops start-up (D6, K14)
- [ ] App shell from `phylax-syslog-viewer`: top bar with Overview / Datapoints / Service, user menu, phone header and drawer, status bar, skip link, light/dark/auto theme, design tokens and breakpoints
- [ ] Status bar: gateway and database status (placeholders until phase 4), "times in <TZ> (UTC±hh:mm)", version
- [ ] `/healthz` at `/` and under `BASE_PATH`; `healthcheck` subcommand for Docker
- [ ] Security headers (CSP, `X-Content-Type-Options`, `Referrer-Policy`, frame options)
- [ ] Empty pages for Overview, Datapoints and Service with the "Read-only" marker

**Done when:** the shell renders at all breakpoints with both themes, and the base-path and shell tests from the template pass.

### Phase 2 — Sign-in with Keycloak

Issue: [#3](https://github.com/Noschvie/semantic-knx-viewer/issues/3)

The gateway data must not be visible without sign-in, so sign-in comes before any real data.

- [ ] Port `internal/auth` from `phylax-syslog-viewer`: Authorization Code with PKCE (`S256`), `state`, `nonce`, issuer/audience/expiry checks, `OIDC_INTERNAL_URL` for container networks
- [ ] Realm only through configuration (`OIDC_ISSUER_URL`, e.g. `https://auth.example.com/realms/home`), never hard-coded; confidential client `semantic-knx-viewer` (`OIDC_CLIENT_ID`), required client role `knx-viewer` (`OIDC_REQUIRED_ROLE`), both as overridable defaults; missing role gives "access denied"
- [ ] Server-side sessions: random ID, `Secure`, `HttpOnly`, `SameSite`, new ID after sign-in, absolute and idle timeouts
- [ ] CSRF protection for state-changing actions, including sign-out; strict redirect targets
- [ ] Sign-in, access-denied and session-expired pages
- [ ] Mock OIDC provider for Go tests and Playwright (`authtest`, `mock-oidc.js`)
- [ ] No-sign-in mode for development: only when `OIDC_ISSUER_URL` is empty, with the "No sign-in" badge as in the template (section 6)
- [ ] Sign-out ends the local session and signs out at Keycloak (RP-initiated logout)

**Done when:** K8 is met: no protected URL is reachable without a valid session and the role, invalid OIDC responses are rejected, and neither tokens nor secrets appear in HTML, browser storage or logs.

### Phase 3 — Gateway Client

Issue: [#4](https://github.com/Noschvie/semantic-knx-viewer/issues/4)

- [ ] Token source with `client_credentials` and `read` scope at `/oauth/access`; on `401` renew the token once and repeat a safe read request
- [ ] HTTP client with timeouts, `Accept: application/vnd.api+json`, bounded retry with backoff for `429` and `5xx`, no rapid endless retries
- [ ] JSON:API decoding for collections and single resources, `meta.collection` paging, plain JSON for vendor extensions
- [ ] Error mapping to the states of spec 3.7 (401/403/404/429/5xx/timeout/network); gateway details are not passed to the browser
- [ ] Fake gateway (`httptest`) with fixtures taken from a real installation; scenarios for errors, slow answers and more than 1000 datapoints
- [ ] Logging without tokens, secrets or authorization codes

**Done when:** every error class of K6 is covered by tests against the fake gateway.

### Phase 4 — Overview and Service

Issue: [#5](https://github.com/Noschvie/semantic-knx-viewer/issues/5)

- [ ] Shared statistics cache: one fetch per metric and cache period for all sessions (single-flight), configurable periods (default 60 s and 15 min), timestamp per value (D11, K15)
- [ ] Tiles: Gateway status, Events · 24 h, Datapoints with state / total, Database (spec 3.2)
- [ ] Events per hour (24 h): SVG bar chart, current hour marked as partial, "Show as table"
- [ ] Events per day (31 days): hourly buckets from `stats/events` summed per calendar day in `TZ`, correct across DST changes, "No data" before the oldest event, today marked as partial, "approximate" for non-whole-hour offsets
- [ ] Top 5 datapoints (24 h): mapping group address → resource ID through the datapoint list until [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) delivers the ID; ambiguous entries are shown without a link
- [ ] Service page: checks `api`, `database`, `knx`, `semantic`, `last-event` with status text; derivation of Healthy / Degraded / Down / Unknown (spec 3.3)
- [ ] Without [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98): health from `/health`, `/api/v2/database/health` and `stats`; `knx` shows "Unknown", the overall status is never "Healthy"; figures of `0` together with an unhealthy database are shown as "Not available"
- [ ] Status bar shows the same overall status as the tile
- [ ] Refresh every 30 s only while the page is visible, refresh when the tab becomes visible again (D5, K9)

**Done when:** K12 to K15 are met. K12 and K13 can only be accepted with the gateway release of [#98](https://github.com/Noschvie/semantic-knx-gateway/issues/98); until then the phase ships with the limitation notices above.

### Phase 5 — Datapoints List and Detail

Issue: [#6](https://github.com/Noschvie/semantic-knx-viewer/issues/6)

- [ ] Full scan of `GET /api/v2/datapoints` across all pages (`page[size]` 1000), with progress and a shared short-lived cache
- [ ] Case-insensitive substring search over name, group address, DPT and resource ID; paging of 50 after the search; "results may be incomplete" instead of "no matches" after a failed or partial scan (spec 3.4)
- [ ] Search and page in the URL, browser back restores them
- [ ] Table on large screens, card list or horizontal scrolling on phones without losing information
- [ ] Value formatting: DPT table for the agreed common types (`1.x`, `5.001`, `9.001`, `9.004`, `9.007`), unit only when reliably known, original value otherwise, `null` is not `0`
- [ ] Detail page by resource ID: header with value and timestamp, properties, semantic context only where the gateway resolves it reliably (A2), "Not found" with a way back
- [ ] Breadcrumb `Datapoints / <name>` that restores the list state

**Done when:** K1, K2 and the value cases of K3 for current values are met.

### Phase 6 — History

**6a — Preview with the current API (before [gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83)).** Issue: [#7](https://github.com/Noschvie/semantic-knx-viewer/issues/7)

- [ ] History source based on `GET /api/v2/datapoints/{id}/timeseries`, limited to the last 24 hours
- [ ] Clearly visible notice "History may be incomplete; currently last 24 hours only"; no other ranges offered, no claim of completeness
- [ ] Charts by type: numeric step chart with points, binary state chart, table for text, objects, unknown and mixed types
- [ ] Event table with timestamp, original value and DPT at capture when delivered; uncertain interpretation marked when the DPT may have changed

**6b — Full history (after [gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83)).** Issue: [#8](https://github.com/Noschvie/semantic-knx-viewer/issues/8)

- [ ] History source for the agreed contract (A1.1 or the result of [gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83)): `[start, end)`, cursor paging, snapshot, `410 Gone` handling
- [ ] Ranges 24 hours, 7 days, 1 month and custom up to one calendar month; longer ranges rejected with a message
- [ ] Time input in `TZ` and conversion to RFC 3339; ambiguous or non-existent local times at DST changes are rejected, not guessed
- [ ] Chart reduction only when visible and with the full table still reachable
- [ ] Empty result and incomplete result can be told apart

**Done when:** 6a meets K3 for history values; 6b meets K4 and K5.

### Phase 7 — Quality, Documentation and Release

Issue: [#9](https://github.com/Noschvie/semantic-knx-viewer/issues/9)

- [ ] Playwright projects for desktop, laptop, iPad portrait/landscape (Chromium and WebKit) and phone, as in the template
- [ ] Flows: sign-in, overview, service, search, detail, history, errors and recovery, base path
- [ ] Visual snapshots of all pages in both themes; WCAG 2.2 AA contrast checks on the design tokens; keyboard operation and visible focus (K7)
- [ ] Load test with five parallel sessions against the fake gateway: number of gateway requests per cache period (K15) and response times
- [ ] Documentation: `docs/configuration.md`, `docs/deployment.md` (including Nginx Proxy Manager and Keycloak client), `docs/development.md`
- [ ] Release `v0.1.0` with images for both architectures

**Done when:** all acceptance criteria planned for the release are met and documented.

## 5. Dependencies on the Gateway

| Gateway change | Needed for | Until then |
|---|---|---|
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.1 health with individual checks | Phase 4: overall status, `knx` check (K13) | status "Unknown" for KNX, overall status never "Healthy" |
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.2 errors instead of zeros | Phase 4: reliable figures (K12) | "Not available" for zeros combined with an unhealthy database |
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.3 top-active with resource ID | Phase 4: links in the top 5 | mapping by group address, no link when ambiguous |
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.4 daily buckets (optional) | exact days for non-whole-hour time zones | "approximate" marker |
| [gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83) complete history | Phase 6b (K4, K5) | Phase 6a preview with notice |

The viewer checks at start-up and on every refresh which gateway features are available (for example whether `GET /api/v2/health` answers) and switches from the fallback automatically, so it does not need a new release when the gateway is updated.

## 6. Decisions

The proposals below were reviewed and accepted on 2026-12-18. Items that change the spec are carried over to it (see notes).

| Topic | Needed by | Decision |
|---|---|---|
| HTTP port | Phase 1 | ✅ `8091` (Phylax viewer uses `8090`) |
| Keycloak realm, client ID, required role | Phase 2 | ✅ realm is deployment-specific and set only through `OIDC_ISSUER_URL`; code, tests and documentation use the neutral example realm `home` (`https://auth.example.com/realms/home`). Defaults: client `semantic-knx-viewer`, client role `knx-viewer`, both overridable |
| No-sign-in mode for development | Phase 2 | ✅ allowed only when `OIDC_ISSUER_URL` is empty, with a visible "No sign-in" badge as in the template. Not for production; the spec needs a matching exception to "no anonymous access" (spec 3.7, K8) |
| Keycloak-wide sign-out | Phase 2 | ✅ local sign-out plus RP-initiated logout at Keycloak, as in the template (spec 5.1, item 3) |
| Route and format of the health endpoint ([gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98)) | Phase 4 | ✅ as in spec A5.1 (`GET /api/v2/health`) |
| Cache periods and `last-event` threshold | Phase 4 | ✅ 60 s / 15 min / 60 min, configurable |
| Retention of events covers 31 days | Phase 4 | ✅ to be checked on the production gateway before phase 4 is accepted |
| DPT and unit matrix | Phase 5 | ✅ the five types of spec 3.6 as a start (`1.x`, `5.001`, `9.001`, `9.004`, `9.007`) |
| API contract for history ([gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83)) | Phase 6b | ✅ spec A1.1 |
| Supported browsers and performance targets | Phase 7 | ✅ current Chromium, Firefox, Safari/WebKit; performance targets from real installation size and event rate |
| Reuse of code from `phylax-syslog-viewer` | Phase 1 | ✅ copy and adapt now; extract a shared Go module only when a third project needs it |

## 7. Releases

| Version | Content |
|---|---|
| `v0.1.0` | Phases 0–5, 6a and 7: overview, service, datapoints, history preview with notice (milestone `v0.1.0`: [#1](https://github.com/Noschvie/semantic-knx-viewer/issues/1)–[#7](https://github.com/Noschvie/semantic-knx-viewer/issues/7), [#9](https://github.com/Noschvie/semantic-knx-viewer/issues/9)) |
| `v0.2.0` | Phase 6b after the gateway release of [#83](https://github.com/Noschvie/semantic-knx-gateway/issues/83): full history up to one month (milestone `v0.2.0`: [#8](https://github.com/Noschvie/semantic-knx-viewer/issues/8)) |

`development` holds the current state and publishes the image tag `development`; releases are tagged on `main`.

## 8. Risks

| Risk | Effect | Mitigation |
|---|---|---|
| [gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83) or [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) is delayed | history or status stays limited | fallbacks with notices (section 5); phases 4–6a do not wait for the gateway |
| Full scan of the datapoint list is slow for large installations | search and top-5 mapping are slow | shared cache, progress display, measure with real ETS projects (A3) |
| `stats` counts the whole `knx_events` table | load on the gateway database | shared cache (D11), cache period configurable |
| Divergence from the Phylax viewer after copying | two shells drift apart | note the template version in the code; compare at each release |
| Daily aggregation from UTC hourly buckets | inexact days for some time zones | A5.4 or "approximate" marker |
