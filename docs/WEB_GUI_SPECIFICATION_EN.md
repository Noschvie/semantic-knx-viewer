# Web GUI Specification: Overview, Datapoints, History and Structure

**Status:** Draft for functional and technical review  
**Version:** 0.5  
**As of:** 2026-12-24  
**Scope:** read-only web GUI (`semantic-knx-viewer`): first version, the structure pages Devices, Locations and Functions, and the Live page  
**Prerequisite:** semantic-knx-gateway from [`v2026.12.18`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.18) onwards; from [`v2026.12.24`](https://github.com/Noschvie/semantic-knx-gateway/releases/tag/v2026.12.24) onwards for the relations (section 4.5) and the Live page (section 4.6)

> This draft contains the feedback received on the review items as well as
> proposals that are still open. There is no overall approval yet.
> Implementation and implementation planning take place only after approval.
> The backend prerequisites A1 (complete history) and A5 (status and
> metrics) are implemented in the gateway and published with `v2026.12.18`.
> The implementation plan is in [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md).

**Changes compared to 0.4:**

- New page **Live** (section 3.11): a chronological list of the value changes
  the gateway reports, starting empty when the page is opened. It is the one
  exception to polling and to the exclusion of WebSocket (sections 1.2, D5):
  the Go service keeps one read-only WebSocket connection to the gateway for
  all sessions (D15) and passes the events to the browsers as Server-Sent
  Events. There is no polling fallback.
- New section 4.6 (A7) with the WebSocket interface of the gateway as
  verified on 2026-12-23 (scopes per action, token expiry, subscription
  rules); navigation (3.1), security and operation (5.2, 5.3) and acceptance
  criteria K19 and K20 extended; review item 10.

**Changes compared to 0.3:**

- New pages **Devices**, **Locations** (as a tree) and **Functions** (sections
  3.8 to 3.10); navigation, terms and goals extended (sections 1.1, 1.3, 3.1).
- Design decisions D12 to D14: only routes of the KNX IoT 3rd Party API,
  shared cached scans, locations as a tree.
- New section 4.5 (A6) with the state of the standard routes on the gateway,
  probed on 2026-12-22 against a real installation: five relation routes
  answer `404`, `/locations/{id}/devices` is empty for every room.
  Section 4.1: the OpenAPI file names `api/v1` as the base path; that is a
  documentation error, the API is `/api/v2`.
- Acceptance criteria K16 to K18; review item 9.

**Changes compared to 0.2:**

- Storage moved from the gateway repository (branch `docs/web-gui-specification`,
  path `docs/specifications/web-gui/`) to `semantic-knx-viewer/docs/`;
  references to gateway files point to the tag `v2026.12.18`.
- A1 and A5 marked as implemented; the contract proposals A1.1 and A5.1–A5.4
  are replaced by the gateway's actual behavior (sections 4.2
  and 4.3), including the deviations from the proposal.
- Interim solutions for missing gateway functions removed (sections 3.2,
  3.3, 3.6).
- Sign-in: decisions from the implementation plan adopted (realm only
  via configuration, client `semantic-knx-viewer`, role `knx-viewer`,
  sign-out also at Keycloak) and exception for a development mode without
  sign-in (sections 3.7, 5.1, K8).
- Operation: image, port and registry defined (section 5.3).

**Changes compared to 0.1:**

- New start page "Overview" (dashboard) modeled on `phylax-syslog-viewer`
  with status and metric tiles, events per hour (24 h), events per day
  (31 days) and the five most active datapoints (section 3.2).
- New "Service" page with health checks of the gateway (section 3.3).
- Navigation and app shell with status bar as in the syslog viewer (section 3.1);
  the datapoint list is no longer the start page (D4, D10).
- Time zone: container time zone instead of browser time zone, displayed in the
  status bar (D6).
- Terms datapoint, state and event defined (section 1.3).
- New backend finding A5 on health, error semantics and top datapoints
  of the statistics endpoints (section 4.3); acceptance criteria K12–K15.

**Language:** The GUI is in English. This English document is the maintained
specification; the German original
([WEB_GUI_SPECIFICATION.md](WEB_GUI_SPECIFICATION.md)) is frozen as of
2026-12-18 and no longer updated. User texts quoted in this document describe
their meaning and are not binding GUI strings.

## 1. Goal and Context

The existing Semantic KNX Gateway provides its semantic building model,
current datapoint values and historical telegrams via a REST API.
A standalone web application implemented in Go is meant to visualize this
information in an understandable way for operators and technically interested
users. The application accesses the gateway exclusively via the API, not
directly via the database, the KNX bus or internal JavaScript components.

The primary workflow is: **find a datapoint → check current state and
properties → examine history for a time range**. The semantic identity of the
datapoint is in the foreground; the KNX group address is a supplementary
technical property, not a unique GUI key.

The entry point is an overview that shows the operating state and activity of
the gateway at a glance; from there, the most active datapoints lead directly
to the detail view.

### 1.1 Goals of the First Version

- Find and distinguish datapoints with known current states and those without
  a current state yet.
- Present the value, timestamp, type and available technical and semantic
  properties of a datapoint in a comprehensible way.
- Show historical values for a selectable time range as a suitable
  visualization and an accessible table, including recognizable limitations.
- Present the operating state of the gateway as well as the activity of the
  last 24 hours and 31 days on an overview page, without feigning health or
  completeness.
- Browse the semantic structure: devices, the location hierarchy (building,
  floor, room) and application functions, each with a way to the datapoints
  that belong to it, wherever the gateway resolves the relation.
- Be usable on desktop, tablet and smartphone.
- Present backend errors, missing data and incomplete results clearly.

### 1.2 Out of Scope

Writing KNX values or controlling devices, user management in the gateway,
alerting, dashboards with freely configurable widgets, exports, imports,
database administration, multi-installation operation and external
integrations are not part of this version. The API partly offers corresponding
functions; their existence does not justify any GUI scope. A real-time
guarantee is likewise not given; the only use of the gateway's WebSocket is
the read-only Live page (D15, section 3.11), and the viewer never sends a
`write` action through it. The fixed overview (section 3.2) is not a
configurable dashboard within the meaning of this exclusion.

### 1.3 Terms

| Term | Meaning | Source |
|---|---|---|
| Datapoint | Mapping of a group address to name, DPT and semantic context; API resource under `/datapoints` with a public resource ID (UUID). | `datapoint_mappings` |
| State | Last known value of a datapoint. A datapoint can exist without a state. | `current_state` |
| Event | A stored value or a stored telegram with a timestamp. The metrics "Events · 24 h" and "Events per day" count events, not datapoints. | `knx_events` |
| Device | A KNX device of the ETS project with individual address, manufacturer and similar properties; API resource under `/devices`. | `semantic_resources` (type `device`) |
| Location | A node of the spatial structure (building, floor, room); API resource under `/locations`. | `semantic_resources` (type `location`) |
| Function | An application function of the ETS project that groups datapoints; API resource under `/functions`. | `semantic_resources` (type `applicationFunction`) |

## 2. Design Decisions for the Review

| ID | Proposal | Rationale and consequence |
|---|---|---|
| D1 | Standalone Go web server as Backend for Frontend (BFF); generate HTML on the server side, targeted browser JavaScript for interaction and charts. | Go implements the application and the API client; the browser still needs HTML/CSS and possibly JavaScript. No Go/WASM and no standalone SPA framework as a prerequisite. Specific libraries remain open. |
| D2 | One configured gateway instance per GUI installation; the GUI uses REST and a dedicated gateway OAuth client with `read` scope only. | The gateway token is requested via `client_credentials` independently of the user login; it is not a user token derived from the Keycloak token. No browser access to gateway credentials, no writing KNX actions. |
| D3 | User login with Keycloak via OIDC Authorization Code + PKCE; the Go service manages the session and checks the GUI access authorization. TLS for browser, Keycloak and gateway. | The gateway sees only the technical client. User-specific authorization in the gateway or a token exchange is not planned for the first version. |
| D4 | Overview as entry point (D10); datapoint list as its own page, detail view with properties and history; show semantic relations only if reliably available. | The main workflow requires neither a separate navigation hierarchy nor assumptions about complete ETS assignments. |
| D5 | Default refresh by REST polling every 30 seconds, only while the page is visible; manual refresh at any time. The Live page is the exception (D15). | Simple model without WebSocket dependency; values are snapshots, not a real-time guarantee. The polling interval is operationally configurable. |
| D6 | English as GUI language; all times in the time zone of the container (environment variable `TZ`, IANA name, default `UTC`), as in `phylax-syslog-viewer`. The status bar names the time zone including the current UTC offset, e.g. "times in Europe/Vienna (UTC+01:00)". | Uniform time basis for all users, for the day boundaries of the overview and for time range inputs; no dependency on browser settings. An unknown `TZ` value prevents startup with an understandable message. Date and number format follow a fixed English format. A language or time zone switch in the GUI is not part of the first version. |
| D7 | The GUI follows the GUI guidelines and established design patterns of `phylax-syslog-viewer` instead of inventing its own design system. | Design, components and interaction patterns are adopted after reviewing the template, as far as they fit the functional scope; deviations must be justified. Accessibility remains a requirement. |
| D8 | History defaults to the last 24 hours; time ranges up to one calendar month including a free time range via `history-events` (A1, section 4.2). | Prevents an empty or truncated response from being presented as complete history: the endpoint filters within the requested time range and pages completely. |
| D9 | Docker container `ghcr.io/noschvie/semantic-knx-viewer`; images for `linux/amd64` and `linux/arm64` via GitHub Actions, workflows modeled on `phylax-syslog-service`. | Operating and publishing model are defined (section 5.3). |
| D10 | The start page is a fixed overview analogous to the Overview of the syslog viewer: four status/metric tiles, events per hour (24 h), events per day (31 days), top 5 datapoints (24 h); plus a "Service" page with health checks. | Same operating logic as in the syslog viewer. The overview shows only aggregates from the statistics endpoints; status display and error semantics are based on A5 (section 4.3). |
| D11 | Metrics are cached in the Go service jointly for all sessions; charts are rendered on the server side as SVG without a chart library, each with a table alternative. | Limits the load of expensive count queries with up to five users and 30 s polling (D5); adopts the chart principle of the syslog viewer. |
| D12 | The structure pages (Devices, Locations, Functions) use only routes defined in the KNX IoT 3rd Party API. No vendor extension (`/api/v2/semantic/*`, the filters `filter[deviceId]` and `filter[locationId]`) and no data derived from names or group addresses. | The viewer does not depend on debug or undocumented interfaces. Where the gateway does not yet provide a standard route (section 4.5), the affected part shows "Assignment not available"; the gateway is corrected, not worked around. |
| D13 | Devices and Functions are searchable lists with a detail page; Locations are a tree (building, floor, room) with a detail page per node. | The location hierarchy is the natural structure of the data; a flat list would hide it and make equal room names ambiguous. |
| D14 | Each of the three sets is read completely and cached in the Go service for all sessions (single-flight), searched and paged in Go, as the datapoint list (D11, A3). | The sets are small (a real installation: 29 locations, 49 devices, 128 functions); no new backend search is needed. |
| D15 | The Live page is fed by one WebSocket connection from the Go service to the gateway (`/messaging/ws`, client token with `read` scope only), shared by all sessions, open only while at least one Live page is open. The browsers receive the events as Server-Sent Events. There is no polling fallback; where the gateway does not allow it, the page says so. | A push of value changes is the only way to see every change; polling would show only the last value of each datapoint. The gateway accepts `read` for `subscribe` and `read` since [#138](https://github.com/Noschvie/semantic-knx-gateway/issues/138) and requires `write` only for the `write` action, so the read-only principle (D2) holds in the gateway as well as in the code. One upstream connection keeps the gateway load independent of the number of users (as D11). The browser cannot send an `Authorization` header on a WebSocket, and SSE needs no new protocol on the proxy side. |

## 3. Information Architecture and Interaction

### 3.1 Navigation and App Shell

The app shell follows `phylax-syslog-viewer` (D7): header bar with brand
(link to the overview), main navigation, user menu and a status bar at the
bottom edge.

| Element | Content |
|---|---|
| Main navigation | **Overview** (start page), **Live**, **Datapoints**, **Devices**, **Locations**, **Functions**, **Service**; the active entry is marked with `aria-current="page"`. On phones, a header with a menu button and a navigation drawer as in the syslog viewer. |
| User menu | Name or initials, role, theme selection (light/dark/automatic), sign out. |
| Breadcrumbs | Only from the third level: `Datapoints / <Name>` on the detail page, likewise `Devices / <Name>` and `Functions / <Name>`; for a location the path of the hierarchy, `Locations / <Building> / <Floor> / <Room>`. The first entry restores the search and page of the list, or the state of the tree. |
| Labeling | "Read-only" note in the page header as in the syslog viewer. |
| Status bar | Gateway status (dot plus text, section 3.3), database status (dot plus text), time zone note according to D6, version of the GUI. Status never by color alone. Details on a status are reachable as visible text, not only via tooltip. |

### 3.2 Overview (Dashboard)

The overview is the start page. Layout like the Overview of the syslog viewer:
a row of status and metric tiles, below it three panels.

**Tiles:**

| Tile | Display | Source |
|---|---|---|
| Gateway | Overall status "Healthy", "Degraded", "Down" or "Unknown" according to section 3.3; link to the "Service" page. | Health endpoint according to A5.1 |
| Datapoints | "with state / total", e.g. "412 / 438", analogous to "Hosts 6 / 6" in the syslog viewer; link to the "Datapoints" page. | `GET /api/v2/stats` → `counts.states` / `counts.datapointMappings` |
| Events · 24 h | Number of stored events in the last 24 hours. | `GET /api/v2/stats/events?hours=24` → `summary.total_events` |
| Database | Database size as delivered by the gateway; additionally the time of the oldest stored event. | `GET /api/v2/stats` → `database.size`, `eventRange.firstEventISO` |

**Panels:**

1. **Last 24 hours — Events per hour:** bar chart over 24 hour buckets,
   including the current partial hour and marked as such. Source
   `stats/events?hours=24` → `hourly[]`. An hour without an entry in the
   result within the covered time range is a true zero.
2. **Last 31 days — Events per day:** bar chart over today and the
   30 preceding calendar days in the container time zone (D6). The
   Go service queries `stats/events` with enough hours to cover the start
   of the oldest day (30 full days, i.e. 720 hours, or
   719 or 721 at a daylight saving time change, plus the elapsed hours of
   the current day), and sums the hour buckets per
   calendar day. Days before the oldest stored event (`eventRange`)
   are shown as "No data", not as 0. Today is marked as
   partial. If the container time zone has an offset that is
   not a multiple of an hour, day boundaries cannot be exact from hour
   buckets; the GUI then marks the chart as "approximate" (A5.4 is
   not implemented in the gateway).
3. **Last 24 hours — Most active datapoints:** the five datapoints with the
   most events, descending. Per row: name (fallback group address),
   group address in monospace, number of events, current value with unit
   only if the unit is reliably known. The row links to the
   detail view via the public resource ID. Source
   `GET /api/v2/stats/top-active?hours=24&limit=5` (field `id`, A5.3). If
   an entry has no resource ID (`id: null`, events without a uniquely
   assignable datapoint), it is shown without a link but not omitted.

Both charts offer "Show as table" with the same values (K7). The
legend distinguishes "Events" and "No data"; a breakdown by
event type is not part of the first version.

**Refresh and cache:** The page refreshes according to D5.
The Go service holds the metrics jointly for all sessions (D11):
tiles, top 5 and the hourly chart at most 60 seconds old,
the daily chart at most 15 minutes. For each tile or panel, the time of the
underlying retrieval is recognizable. Concurrent requests trigger
at most one retrieval per metric at the gateway. The values are
operationally configurable.

**Errors:** Errors affect only the respective tile or panel
(section 3.7). The gateway reports database errors of the statistics endpoints as
`500` with `errors[]` (A5.2); an empty result means "no events".

### 3.3 Service

The "Service" page corresponds to the Service page of the syslog viewer: a
status tile and a "Health checks" panel with one row per check
(status dot, name in monospace, short finding as text).

| Check | Meaning | Source |
|---|---|---|
| `api` | Gateway API reachable from the GUI and token valid. | own retrieval by the Go service |
| `database` | Database of the gateway reachable. | `GET /api/v2/health` → check `database` |
| `knx` | KNXnet/IP connection (tunnel or routing) established; `warn` if `KNX_DISABLED=true`. | `GET /api/v2/health` → check `knx` |
| `semantic` | Semantic layer loaded. | `GET /api/v2/health` → check `semantic` |
| `last-event` | Age of the most recent stored event, warning from a configurable threshold (default 60 minutes, since a quiet bus is plausible at night). | `GET /api/v2/stats` → `eventRange.lastEventISO` |

The checks `database`, `knx` and `semantic` are adopted by the GUI with status
(`ok`, `warn`, `error`) and finding unchanged from the gateway; `api` and
`last-event` it determines itself.

Below that, general information as far as delivered: gateway version (`version` from
`GET /api/v2/health`), time range of the
stored events (oldest and most recent event), number of datapoints,
states and total events.

**Overall status** (tile on Overview and Service, status bar):

| Status | Condition |
|---|---|
| Healthy | All checks OK. |
| Degraded | API reachable, but at least one check other than `api` and `database` not OK, e.g. KNX connection disconnected or last event older than the threshold. |
| Down | API not reachable, authentication at the gateway permanently failed, or database not reachable. |
| Unknown | Status cannot be determined, e.g. because `GET /api/v2/health` responds with an error or an older gateway does not know the endpoint. Never display as "Healthy". |

The basis is `GET /api/v2/health` (A5.1). The lean endpoint `GET /health`
serves only the Docker healthcheck of the gateway and returns `ok` regardless of
the actual state; it is not used for the status. The overall status of the
gateway (`healthy`, `degraded`, `down`) and the status of the GUI
follow the same rules; the GUI supplements it with `api` and `last-event`.

### 3.4 Datapoint Overview

The "Datapoints" page contains a page title, a visible status of the last
successful refresh, a search, a manual refresh and a
list or table of the datapoints. Each row contains, where available:

| Element | Display |
|---|---|
| Name | `attributes.title`; otherwise technical ID as fallback |
| Current value | safely formatted value including unit only if the unit is reliably known |
| Last value update | `attributes.timestamp` with time zone indication; otherwise "No current value" |
| Type | DPT from `meta.dpt`, if present |
| Group address | readable address from `meta.ga`, if present |

A click or keyboard activation opens the detail view via the
API resource ID. The browser back button restores the previous search and
page parameters. On small screens, the table is presented without
loss of information as a card list or horizontally scrollable.

**Search:** Substring, case-insensitive,
across name, `meta.ga`, DPT and resource ID. It applies to the entire
datapoint set, not only the visible page. Since the current API filter
offers no general substring search, the Go service loads all API pages
for this proposal and filters afterwards; it signals loading progress
and, in case of failed or limited retrieval, explicitly shows
"Search results possibly incomplete" instead of "no matches".
Page size in the GUI: 50 by default, with forward/back navigation and
hit count, as long as it can be determined completely. GUI pagination takes place after
the search. With a concurrently changing data basis, a consistent
snapshot is not guaranteed by the API; refresh and possible
incompleteness must be made visible.

### 3.5 Datapoint Detail

A breadcrumb leads back to the datapoint list. The page header shows name, current
value and timestamp as well as the refresh status. Below that:

1. **Properties:** resource ID, internal datapoint ID, group address,
   DPT, `datapointType`, `valueType`, `readable` and `writable`, as far as
   delivered by the API. Missing items are marked as "Not available".
   `writable` is an API property, not a switch and not an assurance
   that a physical write operation is possible.
2. **Semantic context:** existing and reliably resolvable device,
   function and location assignments. For a missing or unresolvable
   relation, show "Assignment not available"; do not invent any assignment from
   group addresses or names. The device comes from
   `GET /datapoints/{id}/device`, the functions from
   `GET /datapoints/{id}/functions`; each links to the detail page of the
   structure page (sections 3.8 and 3.10). The device is the primary device
   (the one with the lowest individual address): a datapoint can be connected
   to more than one device, and the viewer does not claim it is the only one.
   A `404` of the route and `data: null` both show "Assignment not
   available"; a route that fails says so and leaves the rest of the page
   usable.
3. **History:** time range control, chart or type-appropriate substitute
   and event table according to section 3.6.

The detail view can be called directly via URL with the resource ID. A
non-existent datapoint is shown as such and offers a way back
to the datapoint list.

### 3.6 History

The view offers "24 hours", "7 days",
"1 month" and a freely selectable start/end time up to a maximum of one
calendar month. Longer ranges are rejected with an understandable
validation message, not silently shortened. Start and end are to be entered
in the container time zone (D6) and transmitted to the API as unambiguous
RFC 3339 points in time with offset or UTC. The interval is
`[start, end)`; start must be before end. The converted absolute
points in time must be traceable in the display; ambiguous or non-existent
local times at the daylight saving time change must not be silently
interpreted.

The time span alone does not limit the event set: it depends on the
telegram rate, retroactive imports and storage. Example: one
event per minute yields about 43,200 events per datapoint in 30 days,
one event per second about 2,592,000. A reliable upper limit or
performance commitment cannot be derived without information on the event rate.
Even for one month, therefore, complete, bounded pages and a
visible note on partial results are required; the total set
must not be silently truncated.

- **Numeric DPTs:** time axis with values, points and connecting
  step representation; do not output interpolated measured values as
  observations. Axis and tooltip contain the unit only if it is reliably
  known. Numeric conversion only for a known numeric DPT and
  a completely valid, finite value; no reinterpretation of arbitrary strings.
- **Binary DPTs:** temporal state representation or step chart;
  labeling only if the meaning is certain, otherwise original value.
- **Text, objects, unknown or mixed types:** table instead of a
  misleading numeric chart. `valueType: object` can be an array
  or a JSON-encoded string; unparsable values remain visible as
  original text. Null is not a null value and not a "0".
- Table: timestamp and original value, optionally historical DPT information
  if delivered by the API. All values remain usable even without a mouse and without
  a chart. DPT changes must not be silently interpreted with the current DPT;
  if historical type information is missing, the
  interpretation is to be marked as uncertain.
- An empty time range only means "No events for this time range" if
  the query was complete and successful. If completeness is not
  proven or the retrieval was limited, show a clear
  note instead. No invented data, no implicit aggregation.

The GUI may reduce or aggregate values for a chart only if the
method and extent are visible and the complete table remains
reachable. For this version, no server-side aggregation is
assumed. Fully navigable histories even with many events are
provided by `history-events` (section 4.2).

**Common DPTs and units:** The first version is to present frequently used
types and their units in a readable way, as far as the backend delivers value and DPT
reliably. As a starting point for the support matrix still to be confirmed, the following serve: switching/state (`1.x`), scaling (`5.001`,
percent), temperature (`9.001`, °C), illuminance (`9.004`, lx) and
relative humidity (`9.007`, %). Relative control is shown in words: dimming (`3.007`)
as "Brighter", "Darker" or "Stop", blinds (`3.008`) as "Up", "Down" or "Stop"; the
value as sent, with the step code, stays visible on the detail page and in the
history. The list is a proposal, not a
complete assurance for all subtypes or backend decoders. For
unknown or ambiguously assignable DPTs/units, the
original value representation without an invented unit applies; the binding selection and
handling of historical DPT changes are still to be defined.

### 3.7 States and Error Messages

| Situation | Behavior |
|---|---|
| Initial load / refresh | Loading state or refresh indicator; existing data remains visible if clearly marked as older. |
| No datapoints / no search results | Distinct, understandable empty states; no matches only after a complete search. |
| No current state | Mark value and time as not present; do not interpret as offline or defective. |
| History incomplete or not available | Name the affected time range and the limitation; do not claim completeness. |
| No GUI session / session expired | Offer sign-in via Keycloak or restart it; protected content remains inaccessible. |
| GUI authorization missing / Keycloak not available | Deny access or show an understandable sign-in error; no fallback to anonymous access. The only exception is the explicitly configured development mode without sign-in (section 5.1). |
| 401 / 403 from the gateway | On 401, the server renews the token once and repeats safe read requests; on a repeated error or 403, an understandable authorization error. Do not output secrets. |
| 404 | Datapoint not found; way back to the datapoint list. |
| Metric or health not available | The affected tile or panel shows "Not available" with the time of the last successful retrieval; other tiles remain usable. No substitute value 0. |
| 429 / 5xx / network error | Understandable error with manual retry; show the last successful load as a time, no endless rapid retry. |
| Parts of the detail view not available | Limit the error to the affected area; retain other reliable information. |

When the browser tab becomes visible again, a refresh takes place. A missing
refresh is indicated based on the last successful retrieval; the
age of the datapoint value itself is separate from that. Neither an old
timestamp nor a successful API response proves the KNX connection.

### 3.8 Devices

The "Devices" page lists the devices of the ETS project. It has a page title,
a visible status of the last successful refresh, a search, a manual refresh
and a table (card list on phones), sorted by individual address (area, line,
device numerically), devices without an address last, then by name.

| Element | Display |
|---|---|
| Name | `attributes.title`; otherwise the technical ID |
| Individual address | `attributes.individualAddress`; while the gateway delivers only `physAddr` (section 4.5), that value; otherwise "Not available" |
| Manufacturer | `attributes.manufacturer`; empty or missing as "Not available" |
| Status | `attributes.state` or `attributes.core:state`, a vendor attribute, shown as delivered |
| Medium | `attributes.mediaType` or `attributes.core:mediaType`, a vendor attribute, shown as delivered |

**Search:** substring, case-insensitive, over name, individual address,
manufacturer, order number, serial number, internal ID and resource ID, across all
devices; paging of 50 after the search, as in section 3.4. "No matches" only
after a complete read; otherwise "Search results possibly incomplete".

**Detail** by resource ID (direct URL, "Not found" with a way back):

1. **Properties:** resource ID, internal ID (`meta.internalId`), name,
   individual address, manufacturer, order number, serial number, medium,
   status, description, comment, last modified and last downloaded, as far as
   delivered. Missing items are "Not available"; an empty string is a missing
   item, not a value.
2. **Location:** from `GET /devices/{id}/location`, with the path of the
   hierarchy and a link to the location (section 3.9). `data: null` and
   `404` of the relation route both show "Assignment not available". With a
   gateway that does not have the route yet (section 4.5) the page shows
   "Assignment not available" as well.
3. **Datapoints:** from `GET /devices/{id}/datapoints`, all pages: name, group
   address, DPT and current value as in section 3.4, each row linking to the
   datapoint detail. The section is limited to this area: if the route is
   missing or fails, the rest of the page stays usable. A `404` of the route
   shows "Assignment not available".

### 3.9 Locations

The "Locations" page shows the spatial structure as a **tree**: building,
floor, room. The tree is built from `GET /locations` and
`GET /locations/{id}/childlocations`, because the gateway delivers the parent
only through the relation routes (section 4.5). The roots are the locations
that are no one's child, provided the children of every node could be read
(see below for a failed read).

| Element | Display |
|---|---|
| Node | Name (`attributes.title`), the kind (building, floor, room; from `meta.@type` without namespace, otherwise no kind), the number of direct children |
| Expand / collapse | Per node, by mouse and keyboard; "Expand all" and "Collapse all"; the state is shown as text or an attribute, not by an icon alone |
| Search | A search term marks the matching nodes and keeps their ancestors visible and expanded; no match is shown as such, after a complete read |
| Equal names | Rooms with the same name on different floors (for example two rooms "Stairs") are distinguished by their path |

The viewer builds the tree from the data the gateway delivers; it does not
derive a parent from names or IDs. If the children of a node cannot be read,
only that node shows "Children not available"; the rest of the tree stays
usable. After such a failure, a location without a known parent is not
necessarily a root. The viewer then asks `GET /locations/{id}/parentlocation`
for each of these locations: `data: null` makes it a root, a parent places it
below that parent. If this request fails as well, the location is listed under
"Position unknown" below the tree, never as a root; so is a location that is
left over by a cycle. When the parent is known, the location is placed below it
even if that parent's own children could not be read, so the parent shows
"Children not available" together with the children found this way. The tree
carries the incompleteness note, with Retry, as long as a read failed. A
location that appears twice or in a cycle is shown once, at its first position,
and the tree stays finite.

The tree opens with the top level expanded. The URL carries the state worth
sharing: `q` (the search) and `node` (a location the tree opens at: its
ancestors are expanded and it is marked and scrolled into view). The detail
link of a node carries only `q`, and the breadcrumb "Locations" of the detail
page returns to the tree with `q` and `node`. The state of the toggles survives
the reload of the live part. The toggle is a button before the link (not a
`<details>` summary), named "Expand <name>" or "Collapse <name>" and carrying
`aria-expanded`.

**Detail** by resource ID (direct URL; the tree opens with the node
visible; "Not found" with a way back): path as breadcrumb, properties
(resource ID, internal ID, name, kind, description, comment), the child
locations, then:

1. **Devices:** from `GET /locations/{id}/devices`, linked to the device
   detail.
2. **Functions:** from `GET /locations/{id}/functions`, linked to the
   function detail.

A `404` of a relation route shows "Assignment not available" for that
section. An empty list is "No devices" or "No functions" only when the
gateway answered `200` with a correct assignment.

For `/locations/{id}/devices` the answer alone does not show this: gateways
without the correction of #119 answer `200` with an empty list for every
location (section 4.5). The viewer therefore decides by the data, once per
structure cache period and for all sessions:

- It reads the devices of the locations in tree order until one location
  returns a device. From then on the relation counts as usable, and an empty
  list is "No devices".
- If all locations were read and none returned a device, although
  `GET /devices` lists devices, the relation is not usable: every Devices
  section shows "Assignment not available". If `GET /devices` lists no device
  at all, every empty list is correct and counts as usable.
- If a read failed before a device was found, the relation is undecided and
  an empty list also shows "Assignment not available".

A corrected gateway is recognized with the next cache period, without a
setting. The gateway version is not used for this, because images built from a
branch report a name such as `development-3292af2` that cannot be compared.
A project that assigns no device to any location also shows "Assignment not
available"; this is accepted.

### 3.10 Functions

The "Functions" page lists the application functions: name
(`attributes.title`), the number of datapoints (`meta.groupAddressCount`, a
vendor member; without it the cell says "Not available") and the
internal ID. Sorting by name, search over name, internal ID and resource ID,
paging of 50 after the search, as in section 3.8.

**Detail** by resource ID:

1. **Properties:** resource ID, internal ID, name, number of datapoints.
2. **Datapoints:** from `GET /functions/{id}/datapoints`, all pages. The
   gateway delivers only the group address as title; the viewer resolves each
   resource ID in its datapoint set and shows name, group address, DPT and
   current value from there, linked to the datapoint detail. An ID that is not
   in the datapoint set is shown with the delivered title and marked as not
   resolved.
3. **Location:** from `GET /functions/{id}/location`, with the path of the
   hierarchy and a link to the location; `data: null` and `404` show
   "Assignment not available". Gateways without the correction of #122
   answer `null` for every function (section 4.5).

### 3.11 Live

The "Live" page shows the value changes the gateway reports while the page is
open, newest first. It is not a list of current values (that is the Datapoints
page) and not a history (that is section 3.6): it starts **empty** when it is
opened, says so ("Waiting for events"), and shows only what arrives afterwards.
A short note on the page says where the current values are.

**Header:** the state of the connection as text with a status dot, never by
color alone: "Connecting", "Live since 14:03:12" (time in `TZ`),
"Reconnecting" or "Not available" with the reason; the number of events
received since the page was opened; the buttons Pause or Resume, Clear and,
where trying again can help, Retry.

**Filters,** both kept in the URL (`q`, `dpt`) like the other pages:

- a substring search, case-insensitive, over name, group address and resource
  ID of the datapoint;
- a DPT selection (several allowed) listing the DPTs of the datapoint set with
  their number of datapoints.

A filter applies to the events already shown and to those that arrive. The page
keeps the 500 newest events received since it was opened; older ones are
dropped from the list and the page says how many.

**Row:** time with milliseconds in `TZ`, name of the datapoint (resolved by
resource ID in the datapoint set; for an ID that is not in the set the group
address with the note "Not in the datapoint list"), group address, value
formatted as in section 3.4 and the DPT of the event (`meta.dpt`), linked to the
datapoint detail. A value of an unknown DPT or a DPT that differs from the
datapoint's current one is shown as received. A new row is marked for a moment
by more than color (a visible "new" marker) and without animation when the user
prefers reduced motion. Rows are not announced by screen readers one by one;
only changes of the connection state are announced.

**Pause** keeps the list as it is and counts the events that arrive meanwhile
("12 new events"); Resume shows them. **Clear** empties the list.

**Connection behavior:**

- The Go service opens its connection to the gateway when the first Live page
  is opened and closes it 30 seconds after the last one has gone (D15). It
  subscribes to all datapoints of the datapoint set and subscribes again to
  those that are new after each refresh of the set.
- When the connection breaks or the gateway closes it (code `4401`: the access
  token has expired, section 4.6), the service obtains a token, reconnects
  (delays of 1 s doubling up to 30 s) and subscribes again. The list then gets a
  marker row: "Connection interrupted from 14:03:12 to 14:03:15; changes in
  between are not shown." No value is read to fill the gap.
- While the browser tab is hidden the page does not receive events (as D5, K9);
  when it becomes visible again the same marker row shows the gap.
- If the upgrade is rejected (`401` after one renewal of the token, `403`, `404`)
  the page says "Live updates not available" with the reason, for example "The
  gateway does not allow read-only live updates", and offers Retry; it does not
  retry on its own and does not fall back to polling. A gateway older than the
  correction [#138](https://github.com/Noschvie/semantic-knx-gateway/issues/138)
  answers `403` to a read-only client (section 4.6).
- An event for an ID the viewer does not know is shown with the group address
  from `meta.ga`; an event without a usable value is shown as "Not available",
  never as `0`.
- Events pass to each browser through a bounded queue; a browser that cannot
  keep up gets a marker "n events skipped" instead of blocking the others.

The page never sends `write` and offers no control to write values.

## 4. API Contract and Project Findings

### 4.1 Existing Interfaces

The implemented routes under [`src/api`](https://github.com/Noschvie/semantic-knx-gateway/tree/v2026.12.18/src/api) are authoritative for the as-is finding;
the [OpenAPI file of the gateway](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/knxiot_api_openapi.yaml) describes
the standard and the vendor extensions relevant to the GUI (including
`history-events`). In particular,
it names `api/v1` as the standard base path; that is a documentation error
(to be corrected in the gateway, section 4.5), the API is `/api/v2`. API base and OAuth origin are configurable;
currently the token endpoint is `/oauth/access`.

| GUI need | Current endpoint | Finding |
|---|---|---|
| List and current state | `GET /api/v2/datapoints` | JSON:API `data` and `meta.collection`; `page[number]` zero-based, `page[size]` max. 1000. Includes mappings without a current state. Exact filters for GA, location and device, among others; no general full-text search. |
| Detail | `GET /api/v2/datapoints/{id}` | Use the `id` from the list. Value and metadata under `attributes` or `meta`; `meta.hasCurrentState` distinguishes a missing state. |
| History | `GET /api/v2/datapoints/{id}/history-events` | Vendor extension for the GUI (A1, section 4.2): `[start, end)`, ascending, cursor paging. |
| History (standard) | `GET /api/v2/datapoints/{id}/timeseries` | JSON:API; filters `filter[timestamp][ge/le/gt/lt]` and, since [#88](https://github.com/Noschvie/semantic-knx-gateway/issues/88), paginates in SQL instead of in a fixed 24-hour window. Not used for the GUI, as it has no stable continuation when events arrive concurrently. |
| Alternative history | `GET /api/v2/datapoints/{id}/history` | Vendor extension with `startTime`, `endTime`, `limit`; retrieves the data directly with the passed internal datapoint ID and does not resolve the resource UUID as `timeseries` does. No substitute without a verified contract on identity and completeness. |
| Relations | `GET /api/v2/locations`, `/devices`, `/functions` and implemented sub-routes | Semantic relations are not completely resolved. The implementation partly returns links with `/api/v1`; do not blindly adopt them as reliable `/api/v2` URLs. Section 4.5 lists which of these routes work. |
| Token | `POST /oauth/access` | `client_credentials`; token and secret remain exclusively in the Go service. |
| Gateway status | `GET /api/v2/health` | Vendor extension, `read` (A5.1, section 4.3). `GET /health` remains the lean Docker healthcheck without checks. |
| Database status | `GET /api/v2/database/health` | Without authentication; 200 or 503 depending on database reachability. |
| Overall metrics | `GET /api/v2/stats` | Vendor extension, `read`. `counts` (events, states, datapoint mappings, semantic resources), `eventRange`, `topGroupAddresses` (24 h), `database.size` as formatted text. Counts `knx_events` completely; query only with cache (D11). |
| Events per time range | `GET /api/v2/stats/events?hours=n` | Vendor extension, `read`; `hours` 1–8760. `summary.total_events` and `hourly[]` as UTC hour buckets, descending, only hours with events. Database errors as `500` (A5.2). |
| Most active datapoints | `GET /api/v2/stats/top-active?hours=n&limit=m` | Vendor extension, `read`. Returns `id` (public resource ID or `null`), `ga`, internal `datapointId`, `eventCount`, `currentValue`, `datapointName`, `dpt` (A5.3). |

For normal API calls, use `Accept: application/vnd.api+json`.
Vendor extensions can have other response structures; despite the content type,
not all responses are JSON:API objects. Errors can be delivered as
`errors[]` or structured differently for extensions. Prefer ISO timestamps
for processing; generate local display independently of any formatted
time text the backend may deliver.

**Value model:** Even numeric and boolean values are frequently output by the gateway
as strings with `valueType: string`. Units are generally not guaranteed as a field in the
datapoint response. `readable` and
`writable` can be default values in the transformation code. A
`knx:dptAtCapture` is delivered only optionally; its absence does not prove
that the DPT never changed.

### 4.2 A1: History and Completeness — Implemented

Implemented in the gateway with [#83](https://github.com/Noschvie/semantic-knx-gateway/issues/83) via
[#88](https://github.com/Noschvie/semantic-knx-gateway/issues/88) (`timeseries` filters and paginates in SQL),
[#89](https://github.com/Noschvie/semantic-knx-gateway/pull/89) (new endpoint `history-events`),
[#90](https://github.com/Noschvie/semantic-knx-gateway/issues/90) / [#94](https://github.com/Noschvie/semantic-knx-gateway/pull/94) (duplicate key of
timestamp and group address is skipped on storage instead of being treated as an
error) and [#93](https://github.com/Noschvie/semantic-knx-gateway/pull/93) (OpenAPI documentation);
published with `v2026.12.18`. The authoritative source is the gateway's
[OpenAPI file](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/knxiot_api_openapi.yaml); this
section summarizes the behavior relevant to the GUI.

```http
GET /api/v2/datapoints/{id}/history-events?start=2026-12-01T00%3A00%3A00Z&end=2026-12-02T00%3A00%3A00Z&limit=500
Accept: application/vnd.api+json
Authorization: Bearer <read-token>
```

| Parameter | Behavior |
|---|---|
| `{id}` | Public resource ID from `GET /datapoints`. Events stored under the synthetic runtime ID of the group address (before the mapping was loaded) are included. The history does not depend on the current state. |
| `start`, `end` | Required, RFC 3339 with time zone offset, `start < end`; half-open interval `[start, end)`. Filtering takes place before the limit. |
| `limit` | Events per page, default 500, permitted 1–1000; outside the range `400`. No upper limit for the total number. |
| `cursor` | Opaque value from `meta.page.nextCursor`. Bound to ID, `start`, `end` and `limit`; differing or invalid cursors result in `400`. |

**Response:** `meta.query` with `datapointId`, `start`, `end` and `asOf`;
`meta.page` with `limit`, `returned` and `nextCursor` (`null` on the last
page). `data` contains resources of type `history-event` with stable `id`,
`attributes.timestamp`, `value`, `valueType` (`boolean`, `number`, `string`
or `null`) and `dptAtCapture`, as well as `meta.ga` and `meta.imported`.
Order: timestamp ascending, on a tie by group address.

**Semantics for the GUI:**

- `data` contains only stored events, without interpolation, aggregation or
  reinterpretation into the current DPT. An empty time range results in `data: []` and
  `nextCursor: null`; only then does "No events for this time range" apply.
- For events imported from knx-lens, `dptAtCapture` is `null` and
  `meta.imported` is `true`, because the DPT stored during import need not be the one
  from the recording. The GUI marks their interpretation as
  uncertain (section 3.6).
- Errors: `400` (parameters, cursor), `401`/`403`, `404` (unknown ID), `500`.
- Known storage limitation: Two telegrams of the same
  group address in the same millisecond result in only one stored event
  (the first); the gateway logs this as a warning. The current state
  is not affected by this.

**Deviations from proposal A1.1 (version 0.2):**

- Instead of a complete snapshot, the first request freezes only the upper
  bound: `asOf = min(end, time of the first request)`. Telegrams arriving
  later therefore do not shift, duplicate or skip any pages. Backdated imports and deletions within the time range
  while paging can, however, still change the result.
- Cursors do not expire; there is no `410 Gone`.
- When paging through several pages, the GUI displays the point in time `asOf`
  and does not claim completeness with respect to concurrent imports or
  deletions. If needed, the user restarts the run.

### 4.3 A5: Status and Metrics — Implemented

Implemented in the gateway with [#98](https://github.com/Noschvie/semantic-knx-gateway/issues/98) via [#99](https://github.com/Noschvie/semantic-knx-gateway/pull/99);
published with `v2026.12.18`.

**A5.1 — Health with individual checks:** `GET /api/v2/health` (vendor extension,
`read`) always responds with `200`, even if a check fails:

```json
{
  "status": "degraded",
  "timestamp": "2026-12-18T07:30:00.000Z",
  "version": "2026.12.18",
  "checks": [
    { "name": "database", "status": "ok",    "detail": "connected" },
    { "name": "knx",      "status": "error", "detail": "tunnel disconnected since 2026-12-18T07:12:04.000Z" },
    { "name": "semantic", "status": "ok",    "detail": "loaded" }
  ]
}
```

- Check status `ok`, `warn` or `error`. Overall status `down` if the
  database is not reachable, otherwise `healthy` if all checks are `ok`,
  otherwise `degraded`.
- The database check aborts after 3 seconds; as long as a check is still
  running, no further one starts, and the finding is then `unresponsive`.
- `detail` is a fixed text without error messages, hosts or credentials.
- `version` comes from the `package.json` of the gateway.

**A5.2 — Errors instead of null values:** `GET /api/v2/stats`, `/stats/events`,
`/stats/states` and `/stats/top-active` respond to database errors with
`500` and `errors[]`; an empty result means exclusively "no
events".

**A5.3 — Top datapoints with public ID:** `stats/top-active` counts per
datapoint. Events are assigned to a datapoint first via their datapoint ID, otherwise via the
group address, the latter only if exactly one
mapping has this address. Each entry contains `id` (public
resource ID) or `null` if the events cannot be assigned to any datapoint of the
REST API.

**A5.4 — Day buckets in a time zone:** not implemented (optional). The GUI
sums the UTC hour buckets itself (section 3.2).

**Known limitation before `v2026.12.24`:** Without a TTL file, the gateway responds
to all requests including `/oauth/access` and `/api/v2/health` with `503`; the
GUI then shows "Down". Corrected with [#101](https://github.com/Noschvie/semantic-knx-gateway/issues/101):
sign-in and health work without a TTL file, and the check `semantic` reads
"not loaded".

### 4.4 Further Integration Risks

- **A2 — Relations:** The transformed datapoint links and parts of the
  function/device links deviate from the actual mount path; some relations
  described in the OpenAPI are not implemented as corresponding routes.
  In this version the GUI restricts itself to assignments demonstrably
  resolvable by the backend; a backend extension for
  semantic relations is not a prerequisite for the first version. The
  structure pages (section 4.5) use the standard routes only; the missing
  ones are requested from the gateway.
- **A3 — Search and load:** The backend already builds the datapoint set before
  its pagination. Loading all pages for a complete substring search
  can become expensive for large installations and multiple clients.
  Substring search without new backend support is accepted; the design
  targets up to five concurrent users. Caching and resource requirements
  are still to be clarified; an aborted scan must not appear as a complete
  result.
- **A4 — Deployment specification:** The OpenAPI source in the repository is located
  under `docs`, while the code loads a path next to `rest-api.js`. The
  availability of the delivered OpenAPI documentation is to be checked before
  automatic client generation; the GUI contract is not based on the
  assumption that `/api/v2/openapi.json` is available in every deployment.

### 4.5 A6: Devices, Locations and Functions

Probed on 2026-12-22 with read-only requests against a real installation
with a gateway before `v2026.12.24`
(1 building, 3 floors, 25 rooms, 49 devices, 128 functions, 574 datapoints).
The routes are those of the KNX IoT 3rd Party API as described in the
gateway's OpenAPI file; the base path in that file (`api/v1`) is wrong, the
API is `/api/v2`.

| Route | State | Use in the GUI |
|---|---|---|
| `GET /devices`, `/devices/{id}` | works; attributes `title`, `manufacturer`, `serialNumber` (empty string if unknown), `physAddr`, `mediaType`, `state`; no `individualAddress`, `orderNumber`, `description`, `lastModified` or `lastDownloaded` | Devices list and detail (3.8). The address is read from `individualAddress`, falling back to `physAddr`. |
| `GET /locations`, `/locations/{id}` | works; `attributes.title`, `attributes.subtype` (vendor), `meta.@type` as `knx:building`, `knx:floor`, `knx:room`; no parent in the resource | Locations tree (3.9). The kind is read from `meta.@type`. |
| `GET /locations/{id}/childlocations`, `/parentlocation` | works | The tree and the path (3.9). |
| `GET /locations/{id}/devices` | answers `200`, but is empty for every room (0 of 25). The code compares the room name with the location ID. Corrected with #119/#124 (released in `v2026.12.24`). | Detail of a location (3.9); whether the relation is usable is decided by the data, not by the version. |
| `GET /locations/{id}/functions` | `404`; added with #120/#129 (released in `v2026.12.24`) | Detail of a location (3.9). |
| `GET /devices/{id}/location`, `/devices/{id}/datapoints` | `404`; added with #120/#129 (released in `v2026.12.24`) | Detail of a device (3.8). |
| `GET /datapoints/{id}/device`, `/datapoints/{id}/functions` | `404`; added with #120/#129 (released in `v2026.12.24`); `device` is the primary device (lowest individual address) | Semantic context of a datapoint (3.5). |
| `GET /functions`, `/functions/{id}` | works; `attributes.title`, `meta.groupAddressCount` | Functions list and detail (3.10). |
| `GET /functions/{id}/datapoints` | works; the IDs resolve in `GET /datapoints/{id}`; the title is only the group address | Functions detail (3.10). |
| `GET /functions/{id}/location` | answers `200` with `data: null` for every function; resolved with #122/#124 (released in `v2026.12.24`) | Functions detail (3.10), shown as "Assignment not available" for `null`. |

The relationship names in the resources deviate from the standard (`location`
and `datapoints` instead of `deviceLocation` and `deviceDatapoints`;
`locationFunctions` is missing) and the links point to `/api/v1/...`; the
viewer builds the URLs itself. These findings are reported to the gateway
as issues; the viewer does not wait for them to deliver the first part of the
structure pages (plan, phase 8). No vendor extension replaces a missing route
(D12).

Gateway issues (status of 2026-12-24). The corrections of all of them are
released in `v2026.12.24`; the table above describes the state before that release:

| Issue | Subject | Consequence for the viewer |
|---|---|---|
| [#119](https://github.com/Noschvie/semantic-knx-gateway/issues/119) | `/locations/{id}/devices` is empty; rooms with the same name on the same floor share one ID. Corrected with [#124](https://github.com/Noschvie/semantic-knx-gateway/pull/124), including devices assigned directly to a floor or building | The viewer recognizes the correction by the data (3.9) and never merges nodes by name. With an older gateway, rooms that share an ID appear once. The resource IDs of practically all locations change once with the first import after the update; an old direct URL then shows "Not found". |
| [#120](https://github.com/Noschvie/semantic-knx-gateway/issues/120) | the five missing relation routes. Corrected with [#129](https://github.com/Noschvie/semantic-knx-gateway/pull/129); if a group address has several devices, `/datapoints/{id}/device` returns the one with the lowest individual address | The viewer shows what the route returns and does not claim it is the only device. |
| [#121](https://github.com/Noschvie/semantic-knx-gateway/issues/121) | relationship names, `/api/v1` links, OpenAPI base path | The viewer builds URLs itself and ignores `links`. |
| [#122](https://github.com/Noschvie/semantic-knx-gateway/issues/122) | `/functions/{id}/location`: the ETS export links functions to spaces (`loc:hasApplicationFunction`), so the assignment can be resolved. Corrected with [#124](https://github.com/Noschvie/semantic-knx-gateway/pull/124); the same data can feed `/locations/{id}/functions` (#120) | "Assignment not available" for `null`, otherwise the location. |
| [#123](https://github.com/Noschvie/semantic-knx-gateway/issues/123) | `individualAddress` and further device attributes. Corrected with [#128](https://github.com/Noschvie/semantic-knx-gateway/pull/128) and [#130](https://github.com/Noschvie/semantic-knx-gateway/pull/130): `individualAddress` replaces `physAddr`, `core:mediaType` and `core:state` replace `mediaType` and `state`, and empty members are omitted | The viewer reads `individualAddress`, then `physAddr`; `mediaType` and `state` with or without the `core:` prefix. |
| [#125](https://github.com/Noschvie/semantic-knx-gateway/issues/125) | nested spaces (a space in a room, rooms directly below a building with floors) are not read; devices and functions deleted in ETS remain. Corrected with [#127](https://github.com/Noschvie/semantic-knx-gateway/pull/127) | With an older gateway such locations are missing in the tree and their devices have no location; the viewer cannot detect this. With the correction, a room can contain rooms; the tree is not limited to three levels. |

### 4.6 A7: WebSocket Subscription

Verified on 2026-12-23 in the gateway's `development` branch (source and
`SUBSCRIPTION-EXAMPLES.md`), released in `v2026.12.24`. The KNX IoT 3rd Party API names the endpoint
`/messaging/ws` and the capability (subscribe to changes of value, read and
write values) but does not define the message format; the OpenAPI file lists the
scope `manage` for it. The gateway's behavior is a vendor definition.

| Aspect | Behavior |
|---|---|
| Endpoint | `GET /messaging/ws` on the gateway host, **not** below `/api/v2`; `Sec-WebSocket-Protocol: gw.knx.org` is mandatory (`400` otherwise); `Authorization: Bearer` with a token of one of the scopes `read`, `write`, `manage` (`401` without a valid token, `403` otherwise). |
| Scopes per action | `subscribe` and `read`: `read` (or `manage`); `write`: `write`. No scope includes another; a missing scope gives an `error` message with status `403` and the connection stays open. Corrected with [#138](https://github.com/Noschvie/semantic-knx-gateway/issues/138) ([#140](https://github.com/Noschvie/semantic-knx-gateway/pull/140)); before it, the upgrade needed `manage`. |
| Subscribe | `{"action":"subscribe","items":[{"id":"<resource ID>","type":"datapoint"}]}`; answer `subscribed` with the newly subscribed IDs only; unknown and already subscribed IDs are skipped without a message, so the full list can be sent again. Only datapoints (no location, installation or node). There is no `unsubscribe`. |
| Update | `{"type":"update","data":[{"id":"<resource ID>","type":"datapoint","attributes":{"value":…,"valueType":…,"timestamp":…},"meta":{"datapointId":…,"ga":…,"dpt":…}}]}`; the ID is the public resource ID of `GET /datapoints`. |
| Heartbeat | a JSON message `{"type":"ping"}` every 30 seconds, no answer required. |
| Token expiry | the server closes the connection with code `4401` ("Access token expired"); the client gets a new token, reconnects and subscribes again; values changed in between are available through `read` only. The access token lives 24 minutes by default (`OAUTH_ACCESS_TTL`). |
| Lifetime | a subscription lasts as long as the connection and is not stored; it does not appear under `/subscriptions`. |

The corrections are released in `v2026.12.24`. With an older gateway the upgrade of
a `read`-only client answers `403`, and the Live page says it is not available
(3.11). No version check is made; the answer decides.

## 5. Architecture, Security and Operation

```text
Browser ── HTTPS ──► Keycloak (OIDC login)
   │                     ▲
   │ HTTPS               │ HTTPS; code exchange / OIDC
   ▼                     │
Go web GUI (session / authorization / API client)
   │ HTTPS; own gateway token via client_credentials, read
   ▼
Semantic KNX Gateway REST API
```

### 5.1 Sign-in and Backend Access

The sign-in is adopted from `phylax-syslog-viewer` and adapted
(implementation plan, phase 2). The following is defined:

- **Realm** only via configuration (`OIDC_ISSUER_URL`), never in code;
  examples use the neutral realm `home`
  (`https://auth.example.com/realms/home`).
- **Client** `semantic-knx-viewer` (confidential) and **client role**
  `knx-viewer` as default values, overridable with `OIDC_CLIENT_ID` and
  `OIDC_REQUIRED_ROLE`.
- **Sign-out** ends the local session and also signs out at Keycloak
  (RP-initiated logout).
- **Development mode without sign-in:** only if `OIDC_ISSUER_URL` is empty, with
  the visible note "No sign-in" as in the template. Not for
  production operation; a set `OIDC_ISSUER_URL` disables it, and a
  Keycloak outage never leads there.

Flow:

1. A user who is not signed in is redirected to Keycloak for sign-in.
   The Go service is a server-side OIDC client and uses
   Authorization Code Flow with PKCE (`S256`).
2. After the callback, the Go service verifies the OIDC response including
   signature, trusted issuer, audience, expiry, `state`,
   `nonce` and PKCE binding. Only after successful authentication and
   verification of the configured Keycloak role or group does the user receive
   a GUI session. Unknown or missing authorizations deny access.
3. The Go service checks the valid session and GUI authorization on every
   protected request, including direct detail URLs and
   data queries. A logout ends the local session and also signs out at
   Keycloak (RP-initiated logout, see above); renewed access requires a
   valid sign-in.
4. For gateway calls, the Go service requests its own token at `/oauth/access` with
   `client_credentials` and `read`, independently of the
   user sign-in. It may be used for protected content only after successful
   GUI authorization.

The gateway currently validates its own opaque tokens and, via this
procedure, receives neither the Keycloak user identity nor its roles. The
GUI access right is enforced exclusively in the Go service; a direct
gateway client is subject only to the gateway's own authentication and
authorization. Individual datapoint rights and user-specific
gateway auditing are not part of this proposal. If they are needed later,
separate backend changes are required for accepting
suitable Keycloak access tokens or a real token exchange including a
trust and rights concept.

### 5.2 Security and Operating Requirements

- Gateway URL and credentials are exclusively server-side
  operating configuration; the same applies to Keycloak client credentials.
  Keycloak and gateway tokens remain on the server side. Secrets, tokens and
  internal gateway response details must not appear in HTML, browser storage or
  logs. The short-lived OIDC authorization code in the callback is
  exempt due to the protocol and must not be logged.
- The session uses a random session cookie assigned exclusively on the server side,
  with `Secure`, `HttpOnly` and an appropriate `SameSite` attribute;
  renew the session ID after successful sign-in. Sessions have absolute
  and inactivity expiry times. Server-side token and session data are
  protected against unauthorized access and are deleted on logout.
- `state` protects the sign-in flow against CSRF; state-changing GUI actions
  including logout require suitable CSRF protection. Redirect URIs
  and return targets are strictly restricted to trusted destinations.
- Expiry and revocation of user access must not be outlasted indefinitely by a
  local session: session duration and renewal or
  re-authorization check are to be configured explicitly. If a check is
  not possible after the permitted check interval has elapsed, no access.
- Direct access to the Go service must not bypass authentication;
  upstream proxies are optional for TLS termination and must not
  dictate user identity or permissions via headers without verification.
- TLS certificates of the counterparts are verified. Development exceptions
  must be configured explicitly and must not be the production default.
  Credentials are provided externally and not included in the repository.
- Server-side handling and output of API data must protect against
  HTML/JavaScript injection. No uncontrolled external requests are made from gateway links; only configured gateway origins
  may be contacted.
- Token expiry is handled on the server side; client credentials produce a
  new token and no presupposed refresh token. Bounded timeouts
  and controlled retries prevent blocked requests.
- A configuration error, unreachable gateway or missing
  authorization leads to a visible error, not to an empty
  success state. Operating logs contain diagnostic information without
  credentials, tokens and unnecessary datapoint values.
- The WebSocket connection to the gateway (D15) exists only on the server side
  and uses the technical client with `read` scope; the code offers only the
  action `subscribe` and has no way to send `write` or `read`. The event
  stream to the browser (`text/event-stream`) is behind the same session check
  as every other page, is closed when the session ends and carries no token
  and no gateway detail. Datapoint values on the Live page are not written to
  the logs.

Keycloak realm and client, authorized roles or groups, session and
check intervals, optional reverse proxy, secret management and
resource budgets are to be determined in the review; until then the application is
not intended for unprotected publication.

### 5.3 Deployment

The GUI is provided as the Docker container `ghcr.io/noschvie/semantic-knx-viewer`
(port `8091`). GitHub workflows modeled on
`phylax-syslog-service` build images for `linux/amd64` and `linux/arm64`
for `main`, `development`, feature branches and release tags. Operating configuration in addition to gateway and Keycloak: `TZ`
(D6), cache duration of the metrics (D11) and threshold for
`last-event` (section 3.3). The Live page (3.11) needs a reverse proxy that does
not buffer or cut off a long response (`text/event-stream` with a heartbeat); a
proxy in front of the gateway must allow WebSocket upgrades on `/messaging/ws`.

## 6. Quality Requirements and Acceptance Criteria

The following criteria define the proposed acceptance scope; they are
not yet a statement about the implementation status.

| ID | Test criterion |
|---|---|
| K1 | An installation with at least 101 datapoints, including one mapping without a current state, shows all entries; a search also finds a match outside the first API page. Missing pages produce an incompleteness note. |
| K2 | List and detail use the same public resource ID; direct detail URL and browser back navigation work. Missing values are not presented as `0`, "offline" or error. |
| K3 | Number, binary, text, object and null values are handled as in section 3.3; unparsable values remain visible. A DPT change is not unnoticedly interpreted as today's type. |
| K4 | Via `history-events` (section 4.2), the predefined and permitted free time ranges up to one month deliver correctly navigable results, including for events older than 24 hours and for more than 100,000 hits. An empty time range is distinguishable from an incomplete result; overly long ranges are rejected. |
| K5 | Time range boundaries and display are unambiguous when switching between daylight saving and standard time and for two differently configured container time zones; invalid or ambiguous local inputs are not silently accepted. |
| K6 | Token expiry, 401, 403, 404, 429, 5xx, timeout and partial errors produce the intended states; after recovery, a renewed query is possible. |
| K7 | The GUI texts are English. The main workflows are usable at 320 CSS pixels width and on desktop; controls are reachable by keyboard, focus is visible, chart data is accessible in tabular form and status is not color-coded alone. The target is WCAG 2.2 AA for the GUI. |
| K8 | Sign-in via Keycloak grants access only to users with the configured GUI authorization; without a valid session, after logout and with a missing role, direct URLs remain protected. Invalid OIDC responses are rejected, failure or expiry of the required authorization check does not lead to anonymous access; without sign-in the GUI is reachable only in development mode (empty `OIDC_ISSUER_URL`, visible "No sign-in"). Browser and logs contain neither client secrets nor tokens. Gateway calls are made exclusively with the technical `read` client. |
| K9 | While the page is visible, it refreshes at the default interval, not continuously in the background; resumption and manual refresh show the time of the last successful retrieval. |
| K10 | The GUI supports up to five concurrent users; the substring search requires no new backend search function. Concrete load and response time targets are still to be defined. |
| K11 | GitHub workflows build and publish executable Docker images for `linux/amd64` and `linux/arm64`. |
| K12 | The overview shows the four tiles, events per hour (24 h), events per day (31 days) and the top 5 datapoints (24 h); both charts are accessible as a table. Days before the oldest event appear as "No data", not as 0. A top-5 entry opens the detail view of the correct datapoint. An error of one metric leaves the remaining tiles and panels usable and produces no value 0. |
| K13 | The "Service" page shows each check with status as text. A disconnected KNX connection results in "Degraded", an unreachable database or API in "Down", missing health information in "Unknown"; none of these cases appears as "Healthy". Overall status in tile and status bar match. |
| K14 | With `TZ=Europe/Vienna`, the day bars begin at 00:00 local time, even across a daylight saving time change; the status bar shows the time zone and current UTC offset. An unknown `TZ` value prevents startup with an understandable message. |
| K15 | With five concurrently signed-in users with the overview open, the Go service queries each metric at the gateway at most once per cache duration. |
| K16 | Devices, Locations and Functions show all entries of the gateway (in the reference installation 49 devices, 29 locations, 128 functions); a search finds a match on every page; a failed or partial read produces the incompleteness note, not "no matches". A relation that the gateway does not deliver shows "Assignment not available", never a guessed assignment, and leaves the rest of the page usable. |
| K17 | The location tree shows building, floor and room as delivered by `childlocations`; two rooms with the same name on different floors are distinguishable; expanding, collapsing and the detail links work by keyboard with visible focus; the state of a node is not conveyed by an icon or color alone. A node whose children could not be read is marked, and none of its children appears as a root; a location that appears twice or in a cycle does not make the tree infinite. |
| K18 | A function's datapoints, a device's datapoints and a datapoint's device and functions open the same resource ID on both sides; a function datapoint that is not in the datapoint set is marked as not resolved. With five concurrent sessions, the Go service reads each of the three sets at most once per cache duration. |
| K19 | The Live page starts empty and shows a value change within a few seconds of its arrival at the gateway, newest first, with time, name, group address, value and DPT; the search and the DPT selection filter the shown and the arriving events and survive a reload through the URL. Pause, Resume and Clear work by keyboard with visible focus; the connection state is text, and only its changes are announced. A broken connection, a token expiry, a hidden tab and a skipped event each produce a marker row and no invented value; a gateway that rejects the read-only client produces "Live updates not available" with Retry, not polling and not an empty success state. |
| K20 | With five sessions on the Live page the Go service holds one WebSocket connection to the gateway and subscribes each datapoint once; the connection closes after the last page has gone; the viewer sends no `write` action, and the gateway client token has the scope `read` only. |

Performance targets for typical and large ETS projects, event rates and
concretely supported browsers are to be defined before implementation planning
based on real operating data.

## 7. Review Results and Open Decisions

1. **Scope and interaction concept:** 30-second polling is accepted. For
   design and interaction, the GUI guidelines of
   `phylax-syslog-viewer` apply as a template; their concrete contents and necessary
   deviations are still to be reviewed.
2. **History / A1:** Time ranges up to one calendar month are accepted.
   The API contract is implemented as the vendor extension `history-events`
   ([#83](https://github.com/Noschvie/semantic-knx-gateway/issues/83), section 4.2). The exact calculation of the
   month boundary at month ends and daylight saving time changes:
   Decided in phase 6b: "7 days" and "1 month" count calendar days and
   months in the container time zone back from the end (the end 31 Mar
   gives 28 Feb as the earliest start, 29 Feb in leap years, clamped to the
   last day of a shorter month; a custom range may start at that moment at
   the earliest); "24 hours" is an absolute 24 hours. A non-existent or
   ambiguous local time is rejected, and so is a year before 1970 or after
   2200. The viewer reads at most 1,000,000 events per range and runs at
   most 2 reads at a time (further ones wait); the cache keeps at most 8
   histories and drops the least recently used finished ones while more
   than 2,000,000 events are held, the reads in progress included. The chart draws up to 500 time slices above 2,000 events, the
   table stays complete.
   The number of events does not result from the time range alone.
3. **Semantics / A2:** Only the assignments made possible by the existing backend
   are taken into account.
4. **Access / D3:** Decided (2026-12-18): realm only via configuration,
   client `semantic-knx-viewer`, role `knx-viewer`, sign-out also at
   Keycloak, development mode without sign-in only with empty `OIDC_ISSUER_URL`
   (section 5.1). Still open are operational responsibility and session durations.
5. **Load / A3:** Up to five concurrent users; substring search without new
   backend support is accepted. Installation size, event rate and
   concrete performance targets remain open.
6. **Time and units:** Decided (2026-12-18): container time zone as
   in the syslog viewer, displayed in the status bar (D6); replaces the previously
   accepted browser settings. Common DPTs and units are to be
   supported. The exact DPT/unit matrix
   and the handling of ambiguously delivered values are still to be agreed.
7. **Operating model:** Decided (2026-12-18): image
   `ghcr.io/noschvie/semantic-knx-viewer`, port `8091`, workflows modeled on
   `phylax-syslog-service`; supported browsers: current Chromium, Firefox
   and Safari/WebKit versions. Target environment and TLS/credential infrastructure
   remain open.
8. **Overview and Service / D10, A5:** Overview as start page and
   Service page modeled on the syslog viewer are decided; A5 is implemented in the
   gateway ([#98](https://github.com/Noschvie/semantic-knx-gateway/issues/98), section 4.3).
   Cache durations of 60 s / 15 min and the `last-event` threshold of 60 min
   are decided as configurable default values. The gateway has no
   automatic retention; events are deleted only by purge or during the knx-lens import
   with `deleteExistingForDay`. Before acceptance, it must be verified on the productive
   gateway that no purge shorter than 31 days is used.
9. **Structure pages / A6:** Decided (2026-12-22): Devices, Locations and
   Functions are added; only routes of the KNX IoT 3rd Party API are used (D12),
   no vendor extension; the gateway is asked for the missing routes and the
   correction of `/locations/{id}/devices` first; locations are shown as a
   tree (D13). The viewer starts with what the gateway delivers today
   (functions, location tree, device list) and adds the relations when they
   are available.
10. **Live page / A7:** Decided (2026-12-23): a Live page with the gateway's
    WebSocket (D15), after the gateway accepted `read` for `subscribe` and
    `read` ([#138](https://github.com/Noschvie/semantic-knx-gateway/issues/138)).
    The page starts empty and shows changes only; there is no polling
    fallback; no filter by location (the gateway cannot subscribe to a
    location). A new gateway release is the prerequisite.

## 8. References

- [Project overview](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/Readme.md) and
  [Architecture and resource model](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/ARCHITECTURE.md).
- [KNX IoT OpenAPI](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/knxiot_api_openapi.yaml) and
  [API examples](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/API-TESTING.md).
- [Current OAuth model](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/oauth/current-api-auth.md) and
  [Timestamp convention](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/API_TIMESTAMP_CONVENTION.md).
- Implementation: [API mount and middleware](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/rest-api.js),
  [datapoint routes](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/datapoints.js),
  [device routes](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/devices.js),
  [location routes](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/locations.js),
  [function routes](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/functions.js),
  [transformation](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/helpers/knx-iot-transform.js),
  [event store](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/storage/event-store.js) and
  [pagination](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/helpers/knx-iot-uuid.js).
- Health and history: [health route](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/health.js),
  [history-events](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/helpers/history-events.js).
- Statistics: [statistics routes](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/statistics.js),
  [statistics store](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/storage/statistics-store.js),
  [database routes](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/api/routes/database.js) and
  [tunnel manager](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/src/knx/tunnel-manager.js).
- [Implementation plan](IMPLEMENTATION_PLAN.md) of this repository.
- Template `phylax-syslog-viewer` in the repository `Noschvie/phylax-syslog-service`:
  `docs/design/viewer-design-v0.2.md` (Overview, §5.1) and
  `docs/requirements/responsive-web-gui-v0.6.md` (app shell, status bar).
- [Analytics extensions](https://github.com/Noschvie/semantic-knx-gateway/blob/v2026.12.18/docs/specifications/REST_API_ANALYTICS_EXTENSIONS.md) are a
  separate draft and not a basis for committed GUI functions.

