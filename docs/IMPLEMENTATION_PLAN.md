# Implementation Plan

**Status:** Draft (decisions in section 6 accepted)  
**Date:** 2026-12-24  
**Basis:** [Web GUI specification v0.4](WEB_GUI_SPECIFICATION_EN.md) (referred to below as "spec"; the German original is frozen and no longer updated)  
**Gateway:** semantic-knx-gateway [`v2026.12.18`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.18) or later; [`v2026.12.24`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.24) or later for the relations (phase 8e) and the Live page (phase 9)

This plan splits the first version of the viewer into phases that can each be reviewed, tested and released on their own. Requirements are defined in the spec; this document only says in which order they are built, what each phase delivers and when it counts as done. Where this plan and the spec disagree, the spec wins.

Identifiers such as D6, A1 or K12 refer to the spec's design decisions (D), integration findings (A) and acceptance criteria (K).

## 1. Ground Rules

- **Read-only.** The viewer never writes to the KNX bus and uses a gateway client with `read` scope only (D2).
- **API only.** All data comes from the gateway REST API under `/api/v2`. No database access, no gateway internals.
- **No invented data.** Errors, missing values and incomplete results stay visible as such; no `0` as a fallback (spec 3.2, 3.6, 3.7).
- **Reuse before inventing.** App shell, styles, theme handling, sign-in and test setup are taken from `phylax-syslog-viewer` (D7) and adapted. Deviations are noted in the pull request.
- **Tests belong to every phase.** Each phase adds unit tests for the code it introduces (table-driven Go tests, fake gateway and mock OIDC instead of real services) and, from phase 1 on, Playwright tests for the pages it touches. A pull request is merged only when all CI jobs pass; no test is skipped or disabled to get a green build. Phase 7 completes the suite (all viewports, visual snapshots, load test) but does not replace the tests of earlier phases.
- **CI as in `phylax-syslog-service`.** The workflows are taken from there and adapted, because they have proven themselves: `test.yml`, `docker-build.yml`, `create-release.yml`, `cleanup-ghcr.yml`.
- **Gateway requirement is explicit.** The viewer needs semantic-knx-gateway `v2026.12.18` or later, and `v2026.12.24` or later for the relations of phase 8e and the Live page (section 5). It does not emulate missing endpoints of older gateways; where one is missing, the affected status shows "Unknown", the relation "Assignment not available" or the Live page "Live updates not available".

## 2. Technology

| Area | Choice | Source |
|---|---|---|
| Language | Go 1.26+, one module, one binary | as `phylax-syslog-viewer` |
| HTML | [templ](https://templ.guide/) components, server-rendered; generated `*_templ.go` committed, CI checks they are current | as `phylax-syslog-viewer` |
| Interaction | HTMX for partial refresh and polling, small `app.js`; no SPA framework, no npm bundling | D1 |
| Charts | Server-side SVG, no chart library, table alternative for every chart | D11 |
| Sign-in | `coreos/go-oidc/v3`, `golang.org/x/oauth2` (Authorization Code with PKCE) | D3 |
| Gateway token | `golang.org/x/oauth2/clientcredentials` | D2 |
| Live updates | `github.com/coder/websocket` (ISC licence, no further dependencies) for the gateway WebSocket; Server-Sent Events to the browser with the standard library | D15 |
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
│   ├── history/       # time ranges, history-events traversal
│   ├── structure/     # cached scans of devices, locations (tree) and functions, relations
│   └── web/           # handlers, templ components, SVG charts, static assets
├── e2e/               # Playwright: fake gateway, mock OIDC, specs, snapshots
├── docs/              # this plan, configuration, deployment, development
├── .github/workflows/ # test, docker build, release, GHCR cleanup
├── Dockerfile
├── docker-compose.yml
└── .env.example
```

## 4. Phases

Each phase has a tracking issue and is delivered as one or more pull requests to `main` (until #66 to `development`); the last pull request of a phase closes its issue. Every phase includes its unit tests and, from phase 1 on, its Playwright tests (section 1). The task lists below are the single source; the issues do not repeat them. A phase is done when its tasks are complete, its tests pass in CI and the listed acceptance criteria are met.

### Phase 0 — Project Setup

Issue: [#1](https://github.com/Noschvie/semantic-knx-viewer/issues/1)

- [x] Create branch `development` and make it the working branch
- [x] Go module `github.com/noschvie/semantic-knx-viewer`, `cmd/` with version flag (`-ldflags -X main.version`)
- [x] SPDX headers (`AGPL-3.0-or-later`, `Noschvie`) in all source files
- [x] Workflow `test.yml` adapted from `phylax-syslog-service` (viewer job): `go mod tidy -diff`, check that generated templ files are current, `gofmt`, `go vet ./...`, `go test -race ./...`, build; plus a Playwright job in the Playwright container, uploading the report as an artifact
- [x] Branch protection for `main` and `development`: ruleset `protect-main-development` (restrict deletions, block force pushes); required pull requests and test checks follow together with a bypass for the release workflow, as in [gateway #104](https://github.com/Noschvie/semantic-knx-gateway/issues/104)
- [x] Workflow `docker-build.yml`: multi-arch build (`linux/amd64`, `linux/arm64`) to `ghcr.io/noschvie/semantic-knx-viewer` for `main`, `development`, `feature/**` and `v*` tags
- [x] Workflows `create-release.yml` and `cleanup-ghcr.yml` taken from `phylax-syslog-service`
- [x] `CHANGELOG.md`, `.env.example`, `docker-compose.yml`, `.gitignore`, `.dockerignore`
- [x] README badges for tests and Docker build

**Done when:** an empty server builds into images for both architectures in CI (K11).

### Phase 1 — Skeleton and App Shell

Issue: [#2](https://github.com/Noschvie/semantic-knx-viewer/issues/2)

- [x] Configuration loader with validation: `HTTP_ADDR` (default `:8091`), `BASE_PATH`, `TZ`, `GATEWAY_URL`, poll interval; unknown `TZ` stops start-up (D6, K14)
- [x] App shell from `phylax-syslog-viewer`: top bar with Overview / Datapoints / Service, user menu, phone header and drawer, status bar, skip link, light/dark/auto theme, design tokens and breakpoints
- [x] Status bar: gateway and database status (placeholders until phase 4), "times in <TZ> (UTC±hh:mm)", version
- [x] `/healthz` at `/` and under `BASE_PATH`; `healthcheck` subcommand for Docker
- [x] Security headers (CSP, `X-Content-Type-Options`, `Referrer-Policy`, frame options)
- [x] Empty pages for Overview, Datapoints and Service with the "Read-only" marker

**Done when:** the shell renders at all breakpoints with both themes, and the base-path and shell tests from the template pass.

### Phase 2 — Sign-in with Keycloak

Issue: [#3](https://github.com/Noschvie/semantic-knx-viewer/issues/3)

The gateway data must not be visible without sign-in, so sign-in comes before any real data.

- [x] Port `internal/auth` from `phylax-syslog-viewer`: Authorization Code with PKCE (`S256`), `state`, `nonce`, issuer/audience/expiry checks, `OIDC_INTERNAL_URL` for container networks
- [x] Realm only through configuration (`OIDC_ISSUER_URL`, e.g. `https://auth.example.com/realms/home`), never hard-coded; confidential client `semantic-knx-viewer` (`OIDC_CLIENT_ID`), required client role `knx-viewer` (`OIDC_REQUIRED_ROLE`), both as overridable defaults; missing role gives "access denied"
- [x] Server-side sessions: random ID, `Secure`, `HttpOnly`, `SameSite`, new ID after sign-in, absolute and idle timeouts
- [x] CSRF protection for state-changing actions, including sign-out; strict redirect targets
- [x] Sign-in, access-denied and session-expired pages
- [x] Mock OIDC provider for Go tests and Playwright (`authtest`, `mock-oidc.js`)
- [x] No-sign-in mode for development: only when `OIDC_ISSUER_URL` is empty, with the "No sign-in" badge as in the template (section 6)
- [x] Sign-out ends the local session and signs out at Keycloak (RP-initiated logout)

**Done when:** K8 is met: no protected URL is reachable without a valid session and the role, invalid OIDC responses are rejected, and neither tokens nor secrets appear in HTML, browser storage or logs.

### Phase 3 — Gateway Client

Issue: [#4](https://github.com/Noschvie/semantic-knx-viewer/issues/4)

- [x] Token source with `client_credentials` and `read` scope at `/oauth/access`; on `401` renew the token once and repeat a safe read request
- [x] HTTP client with timeouts, `Accept: application/vnd.api+json`, bounded retry with backoff for `429` and `5xx`, no rapid endless retries
- [x] JSON:API decoding for collections and single resources, `meta.collection` paging, plain JSON for vendor extensions
- [x] Error mapping to the states of spec 3.7 (401/403/404/429/5xx/timeout/network); gateway details are not passed to the browser
- [x] Fake gateway (`httptest`) with fixtures; scenarios for errors, slow answers and more than 1000 datapoints. The fixtures follow the gateway's source and transform code, not a capture from a real installation; replace them with a capture when one is available.
- [x] Logging without tokens, secrets or authorization codes

**Done when:** every error class of K6 is covered by tests against the fake gateway.

### Phase 4 — Overview and Service

Issue: [#5](https://github.com/Noschvie/semantic-knx-viewer/issues/5)

- [x] Shared statistics cache: one fetch per metric and cache period for all sessions (single-flight), configurable periods (default 60 s and 15 min), timestamp per value (D11, K15)
- [x] Tiles: Gateway status, Datapoints with state / total, Events · 24 h, Database (spec 3.2)
- [x] Events per hour (24 h): SVG bar chart, current hour marked as partial, "Show as table"
- [x] Events per day (31 days): hourly buckets from `stats/events` summed per calendar day in `TZ`, correct across DST changes, "No data" before the oldest event, today marked as partial, "approximate" for non-whole-hour offsets
- [x] Top 5 datapoints (24 h) from `stats/top-active`, linked by the `id` field; entries with `id: null` are shown without a link
- [x] Service page: checks `api`, `database`, `knx`, `semantic`, `last-event` with status text; derivation of Healthy / Degraded / Down / Unknown (spec 3.3)
- [x] Health from `GET /api/v2/health` (spec 4.3); gateway checks shown as delivered, `api` and `last-event` added by the viewer; without the endpoint the overall status is "Unknown", never "Healthy"
- [x] Status bar shows the same overall status as the tile
- [x] Refresh every 30 s only while the page is visible, refresh when the tab becomes visible again (D5, K9)

**Done when:** K12 to K15 are met.

### Phase 5 — Datapoints List and Detail

Issue: [#6](https://github.com/Noschvie/semantic-knx-viewer/issues/6)

- [x] Full scan of `GET /api/v2/datapoints` across all pages (`page[size]` 1000), with progress and a shared short-lived cache
- [x] Case-insensitive substring search over name, group address, DPT and resource ID; paging of 50 after the search; "results may be incomplete" instead of "no matches" after a failed or partial scan (spec 3.4)
- [x] Search and page in the URL, browser back restores them
- [x] Table on large screens, card list or horizontal scrolling on phones without losing information
- [x] Value formatting: DPT table for the agreed common types (`1.001`, `1.002`, `1.003`, `1.009`, `5.001`, `9.001`, `9.004`, `9.007`; other `1.x` subtypes show 0 and 1 as sent), unit only when reliably known, original value otherwise, `null` is not `0`
- [x] Detail page by resource ID: header with value and timestamp, properties, semantic context only where the gateway resolves it reliably (A2; relations are not fetched, so the page says "Assignment not available"), "Not found" with a way back; a datapoint opened by its datapointId or group address moves to its resource ID (K2)
- [x] Breadcrumb `Datapoints / <name>` that restores the list state

**Done when:** K1, K2 and the value cases of K3 for current values are met.

### Phase 6 — History

**6a — History view for the last 24 hours.** Issue: [#7](https://github.com/Noschvie/semantic-knx-viewer/issues/7)

- [x] History source `GET /api/v2/datapoints/{id}/history-events` (spec 4.2): `[start, end)`, all pages via `nextCursor`, `asOf` of the traversal shown to the user
- [x] Default range: last 24 hours; empty result ("no events") and failed or incomplete traversal can be told apart
- [x] Charts by type: numeric step chart with points, binary state chart, table for text, objects, unknown and mixed types
- [x] Event table with timestamp, original value and `dptAtCapture` when delivered; imported events (`meta.imported`) and possible DPT changes marked as uncertain interpretation

**6b — Ranges up to one calendar month.** Issue: [#8](https://github.com/Noschvie/semantic-knx-viewer/issues/8)

- [x] Ranges 24 hours, 7 days, 1 month and custom up to one calendar month; longer ranges rejected with a message
- [x] Time input in `TZ` and conversion to RFC 3339; ambiguous or non-existent local times at DST changes are rejected, not guessed
- [x] Paging through large results (many pages) with progress; restart on `400` for a cursor that no longer matches
- [x] Chart reduction only when visible and with the full table still reachable

**Done when:** 6a meets K3 for history values; 6b meets K4 and K5.

### Phase 7 — Quality, Documentation and Release

Issue: [#9](https://github.com/Noschvie/semantic-knx-viewer/issues/9)

- [x] Playwright projects for desktop, laptop, iPad portrait/landscape (Chromium and WebKit) and phone, as in the template
- [x] Flows: sign-in, overview, service, search, detail, history, errors and recovery, base path
- [x] WCAG 2.2 AA contrast checks on the design tokens; keyboard operation and visible focus (K7)
- [x] Visual snapshots of all pages in both themes (reference images `*-linux.png` from the `Visual baselines` workflow; `test.yml` fails without them)
- [x] Load test with five parallel sessions against the fake gateway: number of gateway requests per cache period (K15) and response times
- [x] Documentation: `docs/configuration.md`, `docs/deployment.md` (including Nginx Proxy Manager and Keycloak client), `docs/development.md`
- [x] First release with images for both architectures: `v0.2.0` (`v0.1.0` was skipped)

**Done when:** all acceptance criteria planned for the release are met and documented.

### Phase 8 — Devices, Locations and Functions

Spec 3.8 to 3.10 and 4.5 (A6), decisions D12 to D14. Only routes of the KNX IoT 3rd Party API are used; no `/semantic/*` and no vendor filters. Every sub-phase adds its unit tests, fake-gateway cases, Playwright tests and visual snapshots (section 1).

**8a — Foundation.**

- [x] New package `internal/structure`: generic cached full scan with single-flight, progress and incompleteness handling, reusing `gateway.EachPage`; one cache period for all three sets (configurable, default 5 minutes)
- [x] Navigation: Devices, Locations and Functions between Datapoints and Service, with interim pages (breadcrumbs come with the detail pages in 8b to 8d)
- [x] Fake gateway in `e2e` extended with devices, a location hierarchy (building, floors, rooms, two rooms with the same name), functions, and the 404 / empty behaviour of the real gateway relation routes (spec 4.5); the function relations (datapoints, `null` location) follow with 8b

**8b — Functions.**

- [x] List: name, datapoint count, internal ID; search and paging of 50 (spec 3.10)
- [x] Detail: properties, datapoints resolved from the datapoint cache and linked to the datapoint detail, unresolved IDs marked
- [x] Fake gateways (`gatewaytest`, `e2e/mock-gateway.js`) serve `/functions/{id}/datapoints` and `/functions/{id}/location` (`null`) as the real gateway does
- [x] Location shown as "Assignment not available" for `null` and `404`

**8c — Locations tree.**

- [x] Tree from `GET /locations` and `childlocations` per node; any depth; roots are nodes that are nobody's child; cycle and duplicate guard; a node with failed children is marked, and nodes without a known parent are then resolved with `parentlocation` instead of becoming roots (spec 3.9)
- [x] Kind from `meta.@type`; rooms with equal names distinguished by their path
- [x] Expand, collapse, expand all, collapse all by mouse and keyboard; state conveyed as text; search keeps ancestors visible
- [x] Detail: breadcrumb path, properties, child locations; the device and function sections show "Assignment not available" until 8e

**8d — Devices.**

- [x] List: name, individual address (fallback `physAddr`), manufacturer, status, medium; sorted by address; search and paging of 50 (spec 3.8)
- [x] Detail: properties with empty strings treated as missing; location and datapoints sections show "Assignment not available" until 8e

**8e — Relations.** Depends on the gateway issues (section 5).

- [x] Location detail: devices and functions
- [x] Device detail: location and datapoints
- [x] Datapoint detail: device and functions in the semantic context (spec 3.5)
- [x] Each relation is switched on when the gateway answers it; a `404` keeps "Assignment not available" so the viewer also works with the current gateway
- [x] Devices of a location: usable as soon as one location returns a device, otherwise "Assignment not available"; no version check and no setting (spec 3.9). The decision is made by a probe once per cache period of the location list, for all sessions; for a project without any device an empty list is correct
- [x] The function detail links the path of its location (8b read it as text)

**Done when:** K16 and K17 are met after 8d, K18 after 8e.

### Phase 9 — Live

Spec 3.11 and 4.6 (A7), decision D15, criteria K19 and K20. A chronological list of value changes that starts empty; the only push feature of the viewer. One read-only WebSocket from the Go service to the gateway for all sessions, Server-Sent Events to the browsers, no polling fallback, no location filter. Every sub-phase adds its unit tests, fake-gateway cases, Playwright tests and visual snapshots (section 1). The new dependency is a Go WebSocket library (proposal: `github.com/coder/websocket`, checked for licence and maintenance before it is added) and `ws` as a dev dependency of the e2e mock.

**9a — Gateway WebSocket client.**

- [x] New package `internal/live`: a client for `/messaging/ws` (subprotocol `gw.knx.org`, bearer token with scope `read`, `wss://` when the gateway URL is `https://`); the WebSocket URL is the gateway URL with its path prefix (`gateway.Client.WebSocketURL`)
- [x] Only the action `subscribe` exists in the code; there is no `write`, and no `read` since no gap is filled
- [x] Parsing of `welcome`, `subscribed`, `update` and `error`; heartbeats and other types are skipped; an event without a value is `HasValue() == false`, never `0`
- [x] Token handling: the REST token (scope `read`) is shared through `gateway.Client.Token` and `RenewToken`; `401` at the upgrade renews once; close code `4401` is `ErrTokenExpired`; `401` after the renewal, `403` and `404` are permanent errors (`Retryable` is false); no message for 90 s is `ErrIdle`
- [x] Fake gateway `gatewaytest`: endpoint with protocol, token and scope checks, `subscribe` as the gateway does it, `Emit`, closing with a code, token expiry, heartbeat, and a gateway before #138 (`WithManageOnlyWebSocket`). The Playwright mock `e2e/mock-gateway.js` and the `ws` dev dependency follow with 9c, where the first page uses them

**9b — Hub.**

- [x] One shared connection for all sessions, opened with the first page and closed 30 s after the last one (reference counting)
- [x] Subscribes to all datapoints of the datapoint set and repeats the subscribe after each refresh of the set (the gateway skips known IDs)
- [x] Reconnect with delays of 1 s doubling up to 30 s; gap marker with the times of the interruption; no value read to fill a gap
- [x] Distribution to subscribers through bounded queues; a slow subscriber gets "n events skipped" and never blocks the others
- [x] State of the connection (connecting, live since, reconnecting, not available with reason) for the page

**9c — Page and event stream.**

- [x] Navigation: "Live" after Overview; check seven entries on small tablets (the top bar shows only the mark between 720 and 991 px)
- [x] SSE endpoint `/live/events` behind the session check (heartbeat event every 15 s with the viewer's time, so the page can tell a dead path and name the begin of a gap, `X-Accel-Buffering: no`, closed when the session ends); works below a base path
- [x] Page: starts empty ("Waiting for events"), newest first, 500 events kept, row with time (ms, `TZ`), name by resource ID, group address, value as in spec 3.4, DPT and link to the detail
- [x] Filters `q` and `dpt` in the URL, applied to the buffer and to new events
- [x] Pause with a count of new events, Resume, Clear; a hidden tab closes the stream and shows the gap marker when visible again
- [x] Connection state as text and dot, only its changes announced; "new" marker without motion for `prefers-reduced-motion`

**9d — Quality, documentation, release.**

- [x] Playwright: first event, filters, pause, reconnect marker, `4401`, rejected upgrade, hidden tab, base path, auth; contrast, keyboard and visual snapshots (light and dark, as for the other pages)
- [x] Load test: five sessions open on the Live page keep one connection to the mock gateway (K20) and the usual per-page request bound is unchanged
- [x] `docs/deployment.md`: no buffering for `/live/events` in the reverse proxy (the heartbeat of 15 s keeps the usual timeout of 60 s sufficient), WebSocket support for the gateway host (for Nginx Proxy Manager "Websockets Support"), the gateway release needed
- [x] README, CHANGELOG
- [x] Release `v0.4.0` (`v0.3.0` was skipped; the release contains phases 8 and 9)

**Done when:** K19 and K20 are met. Phase 9 needs the gateway `v2026.12.24` or later ([gateway #138](https://github.com/Noschvie/semantic-knx-gateway/issues/138)); against an older gateway the page says "Live updates not available".

## 5. Dependencies on the Gateway

All gateway changes needed for phases 0 to 7 are released with [`v2026.12.18`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.18). The changes for phases 8 and 9 are released with [`v2026.12.24`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.24). Phase 8 also works with older versions and shows less where the gateway lacks relations (spec 4.5).

| Gateway change | Needed for | Status |
|---|---|---|
| [gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83) complete history (`history-events`) | Phase 6 (K3–K5) | ✅ released in `v2026.12.18` (spec 4.2) |
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.1 health with individual checks | Phase 4: overall status, `knx` check (K13) | ✅ released in `v2026.12.18` (spec 4.3) |
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.2 errors instead of zeros | Phase 4: reliable figures (K12) | ✅ released in `v2026.12.18` |
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.3 top-active with resource ID | Phase 4: links in the top 5 | ✅ released in `v2026.12.18` |
| [gateway #98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) A5.4 daily buckets (optional) | exact days for non-whole-hour time zones | not implemented; "approximate" marker |
| [gateway #101](https://github.com/Noschvie/semantic-knx-gateway/issues/101) OAuth and health without semantic layer | better diagnosis of a gateway without TTL file | ✅ released in `v2026.12.24`; older gateways without a TTL file show as "Down" |
| [gateway #119](https://github.com/Noschvie/semantic-knx-gateway/issues/119) `/locations/{id}/devices` returns devices (always empty before) | Phase 8e: devices of a location | ✅ released in `v2026.12.24` ([#124](https://github.com/Noschvie/semantic-knx-gateway/pull/124)); with older gateways "Assignment not available" |
| [gateway #120](https://github.com/Noschvie/semantic-knx-gateway/issues/120) missing relation routes `/devices/{id}/location`, `/devices/{id}/datapoints`, `/locations/{id}/functions`, `/datapoints/{id}/device`, `/datapoints/{id}/functions` | Phase 8e: device, location and datapoint context | ✅ released in `v2026.12.24` ([#129](https://github.com/Noschvie/semantic-knx-gateway/pull/129)); with older gateways "Assignment not available" |
| [gateway #122](https://github.com/Noschvie/semantic-knx-gateway/issues/122) `/functions/{id}/location` resolves the location (always `null` before) | Phase 8b: location of a function; also the data source for the functions of a location (#120) | ✅ released in `v2026.12.24` ([#124](https://github.com/Noschvie/semantic-knx-gateway/pull/124)); with older gateways "Assignment not available" |
| [gateway #121](https://github.com/Noschvie/semantic-knx-gateway/issues/121) standard relationship names, `/api/v2` links, OpenAPI base path | none (the viewer builds URLs itself) | ✅ released in `v2026.12.24` ([#129](https://github.com/Noschvie/semantic-knx-gateway/pull/129)) |
| [gateway #123](https://github.com/Noschvie/semantic-knx-gateway/issues/123) `individualAddress` and further device attributes | Phase 8d | ✅ released in `v2026.12.24` ([#128](https://github.com/Noschvie/semantic-knx-gateway/pull/128), [#130](https://github.com/Noschvie/semantic-knx-gateway/pull/130) removes `physAddr`); with older gateways the viewer falls back to `physAddr` |
| [gateway #125](https://github.com/Noschvie/semantic-knx-gateway/issues/125) nested spaces, deleted devices and functions | Phase 8b to 8d: completeness of the tree and the lists | ✅ released in `v2026.12.24` ([#127](https://github.com/Noschvie/semantic-knx-gateway/pull/127)); not detectable by the viewer with older gateways |
| [gateway #131](https://github.com/Noschvie/semantic-knx-gateway/issues/131) callbacks and WebSocket send the public resource ID | Phase 9: resolving an event to the datapoint | ✅ released in `v2026.12.24` |
| [gateway #138](https://github.com/Noschvie/semantic-knx-gateway/issues/138) WebSocket scopes per action (`read` for `subscribe` and `read`), close with `4401` at token expiry ([#140](https://github.com/Noschvie/semantic-knx-gateway/pull/140), with [#139](https://github.com/Noschvie/semantic-knx-gateway/pull/139) scope validation) | Phase 9: read-only live updates (K19, K20) | ✅ released in `v2026.12.24`; with older gateways the upgrade of a `read` client is refused and the page says "Live updates not available" |

None of these block 8a to 8d, but some limit what a phase can show with a gateway before `v2026.12.24`:

- **8b:** the location of a function (#122); functions deleted in ETS can still be listed (#125)
- **8c:** nested spaces and rooms directly below a building with floors are missing in the tree (#125)
- **8d:** the address comes from `physAddr`, further attributes are missing (#123); devices deleted in ETS can still be listed (#125)
- **8e:** the relations themselves (#119, #120): every relation reads "Assignment not available"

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
| DPT and unit matrix | Phase 5 | ✅ the five types of spec 3.6 as a start (`1.x`, `5.001`, `9.001`, `9.004`, `9.007`); later `3.007` and `3.008` in words |
| API contract for history ([gateway #83](https://github.com/Noschvie/semantic-knx-gateway/issues/83)) | Phase 6 | ✅ implemented as `history-events` (spec 4.2; differs from A1.1: frozen upper bound instead of a snapshot, no `410`) |
| Supported browsers and performance targets | Phase 7 | ✅ current Chromium, Firefox, Safari/WebKit; performance targets from real installation size and event rate |
| Reuse of code from `phylax-syslog-viewer` | Phase 1 | ✅ copy and adapt now; extract a shared Go module only when a third project needs it |

## 7. Releases

| Version | Content |
|---|---|
| `v0.1.0` | Phases 0–5, 6a and 7: overview, service, datapoints, history of the last 24 hours (milestone `v0.1.0`: [#1](https://github.com/Noschvie/semantic-knx-viewer/issues/1)–[#7](https://github.com/Noschvie/semantic-knx-viewer/issues/7), [#9](https://github.com/Noschvie/semantic-knx-viewer/issues/9)) |
| `v0.2.0` | Phase 6b: history ranges up to one calendar month (milestone `v0.2.0`: [#8](https://github.com/Noschvie/semantic-knx-viewer/issues/8)) |
| `v0.3.0` | Phase 8: Devices, Locations (tree) and Functions; relations as far as the gateway delivers them. Skipped, released with `v0.4.0` |
| `v0.4.0` | Phases 8 and 9: Devices, Locations, Functions and the Live page (needs the gateway `v2026.12.24` or later for a working page) |
| `v2026.12.30` | Relative dimming (`3.007`) and blinds control (`3.008`) in words; first release named by date and made from `main` ([#65](https://github.com/Noschvie/semantic-knx-viewer/issues/65), [#66](https://github.com/Noschvie/semantic-knx-viewer/issues/66)) |

Since [#65](https://github.com/Noschvie/semantic-knx-viewer/issues/65) releases are named by date as in the gateway: `v2026.12.30`, `v2026.12.30.1` for a further release on the same day.

Since [#66](https://github.com/Noschvie/semantic-knx-viewer/issues/66) `main` is the only long-lived branch: it holds the current state and publishes the image tag `edge`; releases are tagged on `main` and publish `latest`. Before that, work was collected on `development`.

## 8. Risks

| Risk | Effect | Mitigation |
|---|---|---|
| Gateway older than `v2026.12.18` in use | status "Unknown", history unavailable | document the minimum version; show the gateway version on the service page |
| Full scan of the datapoint list is slow for large installations | search and top-5 mapping are slow | shared cache, progress display, measure with real ETS projects (A3) |
| `stats` counts the whole `knx_events` table | load on the gateway database | shared cache (D11), cache period configurable |
| Divergence from the Phylax viewer after copying | two shells drift apart | note the template version in the code; compare at each release |
| Daily aggregation from UTC hourly buckets | inexact days for some time zones | A5.4 or "approximate" marker |
| Location tree needs one `childlocations` call per node (29 in the reference installation) | slow first load for large projects | shared cache with single-flight, partial result with a marked node instead of failing |
| Gateway relation routes missing or wrong | structure pages show less than the standard allows | "Assignment not available" instead of guessed data, relations switched on per route (8e), issues at the gateway |
| Gateway without the WebSocket scope correction (#138) | the Live page cannot connect with a `read` client | no fallback and no wider token: the page says "Live updates not available" with the reason and offers Retry; document the gateway release needed |
| Reverse proxy buffers or cuts off long responses, or blocks WebSocket upgrades to the gateway | Live page stays silent or reconnects often | heartbeats on both legs, `X-Accel-Buffering: no`, notes in `docs/deployment.md` |
| Gateway sends one event per telegram on a busy bus | load on the viewer and the browsers | bounded queues with "n events skipped", 500 rows in the page, one upstream connection |
