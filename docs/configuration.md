# Configuration

The viewer is configured only through environment variables. With `docker compose` they come from a `.env` file next to `docker-compose.yml` (start from [`.env.example`](../.env.example)); the compose file passes them on to the container.

An optional variable that is unset or empty has its default. A value of only spaces stops the start with a message that names the variable: it is not taken as empty, so `OIDC_ISSUER_URL=" "` cannot start the viewer without sign-in behind the guard of `docker-compose.yml`. Spaces around a value are ignored; a variable that another one requires (for example `OIDC_CLIENT_SECRET` with `OIDC_ISSUER_URL`) stops the start when it is missing. A value used by the current mode that is not valid stops the start with a message that names the variable; unused OIDC settings are ignored until sign-in is enabled. Durations use the Go syntax (`30s`, `5m`, `8h`, `24h`; `d` is not accepted, write `720h` for 30 days).

For setting up Keycloak, the gateway client and a reverse proxy see [deployment.md](deployment.md).

## Overview

| Variable | Default | Required | Purpose |
|---|---|---|---|
| `TZ` | `UTC` | no | Time zone of all displayed times |
| `BASE_PATH` | empty | no | Path prefix below which a reverse proxy publishes the viewer |
| `HTTP_ADDR` | `:8091` | no | Listen address (not passed through by `docker-compose.yml`) |
| `OIDC_ISSUER_URL` | empty | yes with `docker-compose.yml` | Keycloak realm URL; switches sign-in on |
| `OIDC_CLIENT_SECRET` | empty | yes with `OIDC_ISSUER_URL` | Secret of the Keycloak client |
| `OIDC_CALLBACK_URL` | empty | yes with `OIDC_ISSUER_URL` | Public address of the sign-in callback |
| `OIDC_CLIENT_ID` | `semantic-knx-viewer` | no | Keycloak client ID |
| `OIDC_REQUIRED_ROLE` | `knx-viewer` | no | Client role that grants access |
| `OIDC_COOKIE_SECURE` | `true` | no | `Secure` attribute of the cookies |
| `OIDC_INTERNAL_URL` | empty | no | Address of Keycloak inside the container network |
| `SESSION_MAX_AGE` | `8h` | no | Absolute session lifetime |
| `SESSION_IDLE_TIMEOUT` | `1h` | no | Session lifetime without user activity (automatic reloads do not count) |
| `GATEWAY_URL` | empty | for data | Base URL of semantic-knx-gateway |
| `GATEWAY_CLIENT_SECRET` | empty | yes with `GATEWAY_URL` | Secret of the gateway OAuth client |
| `GATEWAY_CLIENT_ID` | `semantic-knx-viewer` | no | ID of the gateway OAuth client |
| `GATEWAY_TIMEOUT` | `10s` | no | Timeout per gateway request |
| `POLL_INTERVAL` | `30s` | no | Reload interval of the live parts of a page |
| `METRICS_CACHE_TTL` | `60s` | no | Cache period of statistics, datapoint list and history |
| `METRICS_CACHE_TTL_DAILY` | `15m` | no | Cache period of the events per day |
| `STRUCTURE_CACHE_TTL` | `5m` | no | Cache period of the devices, locations and functions |
| `LAST_EVENT_WARN_AFTER` | `60m` | no | Age of the newest event that turns the `last-event` check to a warning |

Only used by `docker-compose.yml`, not by the viewer: `IMAGE_TAG` (default `latest`) and `VIEWER_PORT` (default `8091`, the port published on the host). `docker-compose.yml` also sets `GOMEMLIMIT=300MiB` for the Go runtime (see [deployment.md](deployment.md#install)).

## General

### `TZ`

IANA name of the time zone, for example `Europe/Vienna`. It applies to everyone who uses the viewer: all times, the day boundaries of the 31-day chart and the times typed into a custom history range. The status bar shows the zone with its current UTC offset. The binary contains the time zone database, so every name works in the container. An unknown name and `Local` stop the start.

### `BASE_PATH`

Set it when a reverse proxy publishes the viewer below a path, for example `BASE_PATH=/knx` for `https://home.example.com/knx/`. Leave it empty when the viewer has its own host name.

- Letters, digits and `- _ . ~` in single path segments; a leading slash is added and a trailing one removed. `/` means the root. The first segment must not be `healthz`.
- The proxy must **keep** the prefix when it forwards a request: the viewer expects `/knx/datapoints`, not `/datapoints`.
- The prefix comes from this setting only. `X-Forwarded-*` headers are ignored.
- `/healthz` is always served at the root as well, for the Docker health check.
- `OIDC_CALLBACK_URL` must end with `BASE_PATH` plus `/auth/callback`.

### `HTTP_ADDR`

Listen address of the server, `host:port`. The default `:8091` listens on all interfaces. The Docker image listens on `8091`; `docker-compose.yml` does not pass `HTTP_ADDR` on, so change the published port with `VIEWER_PORT` instead. Direct runs may bind to the loopback address, for example `127.0.0.1:8091`. The health check follows this setting.

## Sign-in

The viewer signs users in with Keycloak (OIDC Authorization Code with PKCE) and lets in only users with the client role `OIDC_REQUIRED_ROLE`. The setup in Keycloak is described in [deployment.md](deployment.md#keycloak-client).

| Variable | Rules |
|---|---|
| `OIDC_ISSUER_URL` | URL of the realm, for example `https://auth.example.com/realms/home`, without credentials, query or fragment. It must be the **issuer** that Keycloak writes into its tokens, so use the public address. The realm is configured here only, never in code. |
| `OIDC_CLIENT_ID` | Client ID of the confidential client. The access token must have been issued to this client. |
| `OIDC_CLIENT_SECRET` | Required with `OIDC_ISSUER_URL`; an error without it. Setting it without `OIDC_ISSUER_URL` is an error as well. |
| `OIDC_CALLBACK_URL` | Address the **browser** reaches the callback at: `https://knx.example.com/auth/callback`, or with a base path `https://home.example.com/knx/auth/callback`. The path must be exactly `BASE_PATH` + `/auth/callback`; no credentials, query or fragment. The post-logout address, where Keycloak sends the browser after sign-out, is derived from it: the viewer root (`https://knx.example.com/`). |
| `OIDC_REQUIRED_ROLE` | Name of a **client role** of `OIDC_CLIENT_ID`. It is read from `resource_access.<client id>.roles` of the access token. A realm role does not count. |
| `OIDC_COOKIE_SECURE` | `true` (default) sets the `Secure` attribute on the session cookies. Use `false` only for local tests with a plain `http://` callback, because browsers drop `Secure` cookies on `http://`. |
| `OIDC_INTERNAL_URL` | Optional address of Keycloak inside the container network, for example `http://keycloak:8080/realms/home`, without credentials, query or fragment. The viewer then fetches the discovery document, keys and tokens from there, while the issuer and the browser redirects stay on the public URL. |
| `SESSION_MAX_AGE`, `SESSION_IDLE_TIMEOUT` | 1 minute to 30 days (`720h`). `SESSION_IDLE_TIMEOUT` must not exceed `SESSION_MAX_AGE`. Only the user's own requests renew the idle timeout (opening a page, a link, the search, a range, Retry). The automatic reloads of a visible page (`POLL_INTERVAL`) and the reload when a tab becomes visible again do not: they carry the header `X-Viewer-Poll: 1` and still need an active session. A tab that stays open and unattended therefore ends the session after `SESSION_IDLE_TIMEOUT`, and its next reload shows the sign-in page; the session ends at `SESSION_MAX_AGE` at the latest, whatever the user does. A reverse proxy must pass the header on (it does by default). |

Sessions are kept in the memory of the viewer. A restart of the container signs everyone out, and the viewer cannot be run as several instances behind a load balancer.

### Without sign-in (development only)

Without `OIDC_ISSUER_URL` the viewer runs without sign-in. The top bar shows a "No sign-in" badge and everyone who reaches the port can read the KNX data. `docker-compose.yml` refuses to start without `OIDC_ISSUER_URL` and `OIDC_CALLBACK_URL`; run the binary directly for development (see [development.md](development.md)). A Keycloak outage never leads to this mode: with `OIDC_ISSUER_URL` set, nobody gets in without a valid sign-in.

## Gateway

The viewer reads from [semantic-knx-gateway](https://github.com/Noschvie/semantic-knx-gateway) (recommended `v2026.12.24` or later, at least `v2026.12.18`) through its REST API, with its own OAuth client (`client_credentials`, scope `read`). The user's Keycloak sign-in is independent of it.

| Variable | Rules |
|---|---|
| `GATEWAY_URL` | `http` or `https` URL of the gateway without credentials, query or fragment; a trailing slash is removed. Empty means no gateway: every figure reads "Not available" and the status is "Unknown". Use `https` and a certificate that the container trusts; certificates are always verified. |
| `GATEWAY_CLIENT_ID` | ID of the client defined in the gateway's `OAUTH_CLIENTS`. |
| `GATEWAY_CLIENT_SECRET` | Required with `GATEWAY_URL`; setting it without `GATEWAY_URL` is an error. |
| `GATEWAY_TIMEOUT` | 1 second to 2 minutes. Applies to each attempt; temporary failures are retried a few times. The request of the 31-day chart, which makes the gateway count a month of events, gets at least 30 seconds for its first attempt; the whole retrieval, including the token and any retry, ends 45 seconds after that. Every other figure is retrieved within 45 seconds in all. |

Define the client in the gateway and give the same values to the viewer:

```text
# gateway .env
OAUTH_CLIENTS={"semantic-knx-viewer":{"secret":"<secret>","allowedGrantTypes":["client_credentials"],"allowedScopes":["read"]}}
```

The token stays in memory and is renewed automatically, for example after a gateway restart. Error details of the gateway are never shown in the browser or written to the log.

## Polling and caches

| Variable | Range | Effect |
|---|---|---|
| `POLL_INTERVAL` | 5s to 10m | Visible pages reload their live parts (tiles, charts, lists, history) at this interval. Hidden tabs do not poll and reload at once when they become visible again. |
| `METRICS_CACHE_TTL` | 5s to 1h | Statistics for the tiles, the hourly chart and the top list, the datapoint list and the history of a datapoint are fetched at most once per period for all sessions. |
| `METRICS_CACHE_TTL_DAILY` | 1m to 24h | The same for the events per day (31 days). |
| `STRUCTURE_CACHE_TTL` | 5s to 1h | The devices, locations and functions are read completely at most once per period for all sessions. The structure of a building changes rarely, so the default is longer than for the statistics. |
| `LAST_EVENT_WARN_AFTER` | 1m to 30d (`720h`) | The `last-event` check turns to a warning when the newest event is older. |

The caches are shared by all sessions, so the load on the gateway does not grow with the number of users. From 80 % of its cache period on, a figure is refreshed in the background: pages keep showing the cached value without waiting, and the new one is usually there before the old one expires. If that early refresh fails, the cached value stays until its cache period ends. After a start the viewer reads all figures once in the background, so the first Overview usually finds them; a figure still being read is waited for briefly and otherwise shown as loading. A failed retrieval is repeated after 10 seconds at the earliest (1 minute for the 31-day chart), so a gateway that is down is not asked on every page view. The Retry button may ask again after 2 seconds.

The devices, locations and functions (`STRUCTURE_CACHE_TTL`) are not read in the background: each is read when its page is first opened and again by the first page view after its cache period. A failed read is repeated after 10 seconds at the earliest. The Retry button may ask again 2 seconds after a failure, the Refresh button 5 seconds after a successful read.

Choose `POLL_INTERVAL` and `METRICS_CACHE_TTL` together: reloading more often than the cache expires shows no newer data. A long cache period saves gateway requests and shows older values.

## Limits that are not configurable

- A history range is at most one calendar month; a read is capped at 1,000,000 events per range. At most 8 histories and 2,000,000 events in total are cached, and at most 2 histories are read at a time. While cached histories are refreshed, their old versions are kept until the new ones are read, so up to 4,000,000 events can be in memory (see [deployment.md](deployment.md#install) for the memory limit).
- The server answers within 30 seconds, waits 5 seconds for request headers and shuts down within 10 seconds after `SIGTERM`.

## Logs

The viewer writes JSON lines to standard output: start-up, warnings (no sign-in, no gateway) and errors. They contain no secrets, tokens or gateway error details; a URL in an error message about a setting is shown without credentials, query and fragment. `docker-compose.yml` rotates them (3 files of 10 MB).
