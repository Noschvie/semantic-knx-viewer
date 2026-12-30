# Semantic KNX Viewer

[![Test](https://github.com/Noschvie/semantic-knx-viewer/actions/workflows/test.yml/badge.svg)](https://github.com/Noschvie/semantic-knx-viewer/actions/workflows/test.yml)
[![Docker Build](https://github.com/Noschvie/semantic-knx-viewer/actions/workflows/docker-build.yml/badge.svg)](https://github.com/Noschvie/semantic-knx-viewer/actions/workflows/docker-build.yml)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue)](LICENSE)

Read-only web GUI for [semantic-knx-gateway](https://github.com/Noschvie/semantic-knx-gateway). It shows the gateway's health, event statistics and datapoints in a browser: a dashboard for the state of the installation, a datapoint browser with current values, and the history of each datapoint.

The viewer talks to the gateway only through its REST API (KNX IoT 3rd Party API plus vendor extensions). It never accesses the database, the KNX bus or gateway internals directly, and it never writes values to the bus.

> **Status:** `v2026.12.30` is released: sign-in with Keycloak, Overview, Live, Datapoints with the history of up to one calendar month, Devices, Locations, Functions and Service (see [IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md) and the [CHANGELOG](CHANGELOG.md)). Installation and configuration: see [Documentation](#documentation).

## Features

Implemented:

- **Overview (dashboard)**, modelled on the Phylax Syslog Viewer:
  - Status tiles for gateway health, events in the last 24 hours, datapoints with state / total, and database size
  - Events per hour (last 24 hours) and events per day (last 31 days) as server-rendered SVG charts, each also available as a table
  - The five most active datapoints of the last 24 hours, linked to their detail page
- **Service page** with the gateway's individual health checks (API, database, KNX connection, semantic layer, age of the last event)
- **Live**: the value changes since the page was opened, newest first, with search, DPT selection and pause; pushed by the gateway over one read-only connection for all sessions (needs the gateway `v2026.12.24` or later)
- **Datapoints**: list with search across name, group address, DPT and ID, and a detail page with the current value and properties
- **History** on the detail page for 24 hours, 7 days, 1 month or a custom range up to one calendar month (entered in `TZ`; ambiguous or non-existent local times at daylight saving changes are rejected): a step chart where the type allows it (reduced to time slices for very many events, the table stays complete) and an event table, newest first, with imported events and DPT changes marked
- **Devices**, **Locations** (as a tree) and **Functions**: lists with search and detail pages that link devices, rooms, functions and datapoints with each other (the links need the gateway `v2026.12.24` or later)
- **Sign-in with Keycloak** (OIDC Authorization Code with PKCE, client role check, session timeouts, Keycloak sign-out); the gateway is accessed with a dedicated client that has `read` scope only
- **Container time zone** (`TZ`) for all times, shown in the status bar
- Light and dark theme, usable on desktop, tablet and phone
- WCAG 2.2 AA as the target: contrast of text, control borders and focus rings, keyboard operation and visible focus are checked by the browser tests

## Architecture

```text
Browser ── HTTPS ──► Keycloak (OIDC sign-in)
   │
   │ HTTPS
   ▼
semantic-knx-viewer (Go: session, authorization, API client, cache)
   │ HTTPS, own gateway token (client_credentials, read)
   ▼
semantic-knx-gateway REST API (/api/v2)
```

- Go web server as Backend for Frontend; HTML rendered on the server, small amounts of browser JavaScript for interaction
- Look and feel follow the Phylax Syslog Viewer and TasmoFleet
- Statistics are cached in the viewer and shared by all sessions, so the gateway is queried at most once per cache period
- Distributed as a Docker image for `linux/amd64` and `linux/arm64`

## Documentation

- [configuration.md](docs/configuration.md): all environment variables with defaults and rules
- [deployment.md](docs/deployment.md): installation with Docker Compose, Keycloak client, gateway client, Nginx Proxy Manager, troubleshooting
- [development.md](docs/development.md): build, run, tests, conventions and releases
- [WEB_GUI_SPECIFICATION_EN.md](docs/WEB_GUI_SPECIFICATION_EN.md): functional and technical specification (the German original [WEB_GUI_SPECIFICATION.md](docs/WEB_GUI_SPECIFICATION.md) is frozen and no longer updated)
- [IMPLEMENTATION_PLAN.md](docs/IMPLEMENTATION_PLAN.md): phases, decisions and releases

**Recommended is semantic-knx-gateway [`v2026.12.24`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.24) or later.** The Live page and the relations between devices, locations, functions and datapoints need it, and it closes a security gap in the scope check of the gateway. Read its release notes before the update, they list breaking changes.

The minimum is [`v2026.12.18`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.18), which provides the complete datapoint history ([#83](https://github.com/Noschvie/semantic-knx-gateway/issues/83)) and the health and statistics endpoints ([#98](https://github.com/Noschvie/semantic-knx-gateway/issues/98)). With it the Live page says "Live updates not available" and the relations read "Assignment not available"; everything else works.

### Gateway access

The viewer signs in to the gateway with its own OAuth client (`client_credentials`, scope `read`). Define it in the gateway's `OAUTH_CLIENTS` and give the same values to the viewer:

```text
# gateway .env
OAUTH_CLIENTS={"semantic-knx-viewer":{"secret":"<secret>","allowedGrantTypes":["client_credentials"],"allowedScopes":["read"]}}

# viewer .env
GATEWAY_URL=https://gateway.example.com
GATEWAY_CLIENT_ID=semantic-knx-viewer
GATEWAY_CLIENT_SECRET=<secret>
```

`GATEWAY_CLIENT_SECRET` is required when `GATEWAY_URL` is set. The token is kept in memory only and renewed automatically, for example after a gateway restart. Each attempt times out after `GATEWAY_TIMEOUT` (default `10s`); temporary failures are retried a few times. Error details from the gateway are never shown in the browser or the logs.

### Overview and Service

Without `GATEWAY_URL` every figure reads "Not available" and the status is "Unknown". With a gateway, the visible pages reload their live parts every `POLL_INTERVAL` (default `30s`); hidden tabs do not poll. The statistics are cached in the viewer and shared by all sessions: `METRICS_CACHE_TTL` (default `60s`) for the tiles, the hourly chart and the top list, `METRICS_CACHE_TTL_DAILY` (default `15m`) for the 31-day chart. The automatic reload repeats a failed retrieval after 10 seconds at the earliest (1 minute for the 31-day chart), so a gateway that is down is not asked on every page view; the Retry button may ask again after 2 seconds. `LAST_EVENT_WARN_AFTER` (default `60m`) sets when the `last-event` check turns to a warning. The day chart shows days before the oldest stored event as "No data" instead of 0, so a gateway that keeps fewer than 31 days of events is visible in the chart.

## Related Projects

- [semantic-knx-gateway](https://github.com/Noschvie/semantic-knx-gateway): KNX backend implementing the KNX IoT 3rd Party API with a semantic layer
- [phylax-syslog-service](https://github.com/Noschvie/phylax-syslog-service): syslog service whose viewer is the design template for this project

## License

Copyright (C) 2026 Noschvie

This program is free software: you can redistribute it and/or modify it under the terms of the GNU Affero General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the [GNU Affero General Public License](LICENSE) for more details.

SPDX-License-Identifier: `AGPL-3.0-or-later`

Commercial licenses are available on request, as for semantic-knx-gateway. See [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md).

> KNX is a trademark of the KNX Association. This project is independent and not affiliated with or endorsed by the KNX Association.
