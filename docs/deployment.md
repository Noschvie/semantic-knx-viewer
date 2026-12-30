# Deployment

The viewer runs as the Docker image `ghcr.io/noschvie/semantic-knx-viewer` for `linux/amd64` and `linux/arm64`. This page covers installation with Docker Compose, the Keycloak client, the gateway client, publishing through Nginx Proxy Manager, updates and troubleshooting. All settings are described in [configuration.md](configuration.md).

## Requirements

- Docker with the Compose plugin.
- [semantic-knx-gateway](https://github.com/Noschvie/semantic-knx-gateway) `v2026.12.24` or later is recommended, `v2026.12.18` is the minimum; it must be reachable from the container. Before `v2026.12.24` the Live page says "Live updates not available" and the relations between devices, locations, functions and datapoints read "Assignment not available"; the rest of the viewer works.
- A Keycloak realm. The viewer is not meant to be published without sign-in.
- Optional, for access from the internet or with a host name: a reverse proxy with TLS, for example Nginx Proxy Manager. Keycloak requires `https` for real installations, and the session cookies are `Secure`.

## Install

1. Get `docker-compose.yml` and `.env.example` from the repository and save the latter as `.env`.
2. Fill in `.env`: at least `OIDC_ISSUER_URL`, `OIDC_CLIENT_SECRET`, `OIDC_CALLBACK_URL`, `GATEWAY_URL`, `GATEWAY_CLIENT_SECRET` and `TZ`. Set up [Keycloak](#keycloak-client) and the [gateway client](#gateway-client) first; they provide the two secrets.
3. Pin a release: `IMAGE_TAG=2026.12.30` (recommended for production). `latest` is the newest release, `edge` the current state of the `main` branch between releases.
4. Start it:

```bash
docker compose up -d
docker compose logs -f semantic-knx-viewer
```

The log shows `viewer started` with the version. The container is healthy when `docker compose ps` says `healthy`; the check calls `/healthz` through the binary itself (`semantic-knx-viewer healthcheck`), because the image has no shell or curl.

The container runs as a non-root user, needs no volume and stores nothing. Compose limits it to 0.5 CPU and 384 MB of memory and sets `GOMEMLIMIT=300MiB`, so the Go runtime frees memory before it reaches the limit. Most of the memory is the history cache. It holds up to 2,000,000 events; while cached histories are refreshed, their old versions stay until the new ones are read, so in the worst case 4,000,000 events are held: about 110 MB of heap, up to 175 MB at the peak of the reads, and about 260 MB taken from the system. A smaller limit is enough when nobody opens long ranges of busy datapoints, but then the container can be killed for lack of memory; keep `GOMEMLIMIT` about 80 MB below the limit.

> **Keep `.env` private.** It holds the Keycloak and gateway secrets. It is listed in `.gitignore`; never commit it.

### Update

```bash
docker compose pull
docker compose up -d
```

With a pinned `IMAGE_TAG`, change the tag first. All sessions end with the restart, so users sign in again (see [configuration.md](configuration.md#sign-in)). Read the [CHANGELOG](../CHANGELOG.md) before an update: the version is a date and does not say whether settings changed. The same date does not mean that viewer and gateway fit together; the [requirements](#requirements) name the gateway versions.

## Keycloak client

The viewer is a server-side client ("confidential"); the realm is entered only in `OIDC_ISSUER_URL`. The examples use the realm `home` at `https://auth.example.com` and the viewer at `https://knx.example.com`.

1. **Create the client** in the realm (Clients, Create client):
   - Client type `OpenID Connect`, Client ID `semantic-knx-viewer` (or your `OIDC_CLIENT_ID`).
   - Client authentication **On** (confidential), Authentication flow: only **Standard flow**. Direct access grants, implicit flow and service accounts can be off.
2. **Access settings:**
   - Valid redirect URIs: the value of `OIDC_CALLBACK_URL`, for example `https://knx.example.com/auth/callback` (with a base path `https://home.example.com/knx/auth/callback`). Exact address, no wildcard.
   - Valid post logout redirect URIs: the viewer root, the callback without `/auth/callback`: `https://knx.example.com/` (with a base path `https://home.example.com/knx/`).
   - Web origins and Root URL are not needed.
3. **Advanced settings:** Proof Key for Code Exchange Code Challenge Method **S256**. The viewer always sends it; setting it here makes Keycloak insist on it.
4. **Credentials:** copy the Client secret into `OIDC_CLIENT_SECRET`.
5. **Client role:** on the client, Roles, Create role `knx-viewer` (or your `OIDC_REQUIRED_ROLE`). It must be a *client* role of this client, not a realm role.
6. **Grant access:** assign the client role to users, or to a group whose members should see the data (Users or Groups, Role mapping, Assign role, filter by clients). Users without the role sign in at Keycloak but get an "Access denied" page from the viewer.
7. **Role in the access token:** the viewer reads `resource_access.<client id>.roles` of the access token. Keycloak puts client roles there through the default client scope `roles`. If you turned off "Full scope allowed" for the client, add the role under the client's Client scopes, `<client id>-dedicated`, Scope. Check with Client scopes, Evaluate, a user and "Generated access token".

The issuer must equal the public address Keycloak announces, `https://auth.example.com/realms/home` (Keycloak 17 and later without `/auth`). The viewer compares it with the `iss` claim of the tokens.

**Keycloak in the same Docker network.** If the container should not reach Keycloak through the public address (hairpin routing, DNS), set `OIDC_INTERNAL_URL=http://keycloak:8080/realms/home`. The viewer then fetches metadata, keys and tokens from there. Keycloak must still announce the public issuer in that case: set its hostname (`KC_HOSTNAME=https://auth.example.com`), otherwise it announces the internal address and the issuer check fails.

Sign-out ends the viewer's session and then signs out at Keycloak (RP-initiated logout), after which Keycloak sends the browser to the viewer root.

## Gateway client

Define a client for the viewer in the gateway with `read` scope and the `client_credentials` grant only, in the gateway's `.env`, and restart the gateway:

```text
OAUTH_CLIENTS={"semantic-knx-viewer":{"secret":"<secret>","allowedGrantTypes":["client_credentials"],"allowedScopes":["read"]}}
```

From gateway `v2026.12.24` on, a client in `OAUTH_CLIENTS` disables the built-in client `knx-default-client`. If scripts or other applications still use it, define it in `OAUTH_CLIENTS` as well, with its own secret.

Put the same ID and secret into the viewer's `.env`:

```text
GATEWAY_URL=https://gateway.example.com
GATEWAY_CLIENT_ID=semantic-knx-viewer
GATEWAY_CLIENT_SECRET=<secret>
```

Use a long random secret, for example `openssl rand -hex 32`. The container must reach `GATEWAY_URL`: with both in one Compose network use the service name, otherwise the host name or address of the gateway. Certificates are verified, so a gateway with a private CA needs `https` with a certificate the container trusts, or plain `http` inside a trusted network.

The viewer never writes to KNX: the client has read access only and the viewer has no function that changes anything in the gateway.

## Nginx Proxy Manager

The viewer speaks plain HTTP on port `8091`; TLS ends at the proxy. Two ways to publish it: at its own host name (simplest) or below a path of an existing host name.

### Own host name

Example: `https://knx.example.com`.

1. **Proxy Hosts, Add Proxy Host.**
   - Domain Names: `knx.example.com`.
   - Scheme `http`, Forward Hostname / IP: the Docker host, or the container name when Nginx Proxy Manager shares a Docker network with the viewer, Forward Port `8091`.
   - Block Common Exploits: on. Websockets Support: not needed (the browser receives the Live page as Server-Sent Events over plain HTTP).
2. **SSL:** request or select a certificate, switch on Force SSL and HTTP/2. HSTS is optional.
3. Leave `BASE_PATH` empty and set `OIDC_CALLBACK_URL=https://knx.example.com/auth/callback`.
4. Add `https://knx.example.com/auth/callback` and `https://knx.example.com/` to the Keycloak client as above.

### Below a path

Example: `https://home.example.com/knx/`, where `home.example.com` already serves something else.

1. Set `BASE_PATH=/knx` and `OIDC_CALLBACK_URL=https://home.example.com/knx/auth/callback`; add `https://home.example.com/knx/auth/callback` and `https://home.example.com/knx/` to the Keycloak client.
2. In the Proxy Host of `home.example.com`, open **Custom locations**, Add location:
   - Define location: `/knx`.
   - Scheme `http`, Forward Hostname / IP and Port `8091` as above.
   - **Leave the forward path empty.** The viewer expects the full path `/knx/...`; with a forward path or a trailing slash that rewrites the URL, links and redirects break.
3. Reach it at `https://home.example.com/knx/`; `https://home.example.com/knx` redirects there.

### Notes for any proxy

- The viewer ignores `X-Forwarded-*` headers and never takes user identity or permissions from headers. Access is decided only by the sign-in, so a proxy cannot bypass it, but also cannot add to it. Do not publish port `8091` directly; if the proxy runs on the same host, change the `ports` entry of `docker-compose.yml` to `"127.0.0.1:${VIEWER_PORT:-8091}:8091"` so only the host can reach it (the default publishes on all interfaces).
- The viewer sets its own security headers (Content-Security-Policy, `X-Frame-Options: DENY` and others). Do not add conflicting ones.
- Pages answer with `Cache-Control: no-store`; static files are cached by the browser, and their URLs change with every release. Do not add a proxy cache for the viewer.
- Pages reload parts of themselves every `POLL_INTERVAL`; a proxy timeout of the usual 60 seconds is enough. The Live page keeps one response open (`/live/events`); it sends a heartbeat every 15 seconds, so the same timeout is enough, and `X-Accel-Buffering: no`, so Nginx passes events on at once. A proxy that ignores this header must not buffer that path.
- The viewer itself opens a WebSocket to the gateway (`GATEWAY_URL`, path `/messaging/ws`) while a Live page is open. If a proxy stands between them, it must support WebSockets for the gateway host (Nginx Proxy Manager: switch on **Websockets Support** in the Proxy Host of the gateway) and keep the connection open for more than 30 seconds without traffic; the gateway sends a heartbeat every 30 seconds.
- The health check always uses `http://<HTTP_ADDR>/healthz` inside the container, also with a base path.

## Operation

- **Logs:** `docker compose logs -f semantic-knx-viewer`. JSON lines, no secrets or tokens. Warnings at start-up say when sign-in is off or the gateway is not set.
- **Status:** the Service page shows the gateway's health checks; the status bar and the Overview tile show the same status. "Unknown" means the viewer could not read the health, which is not the same as "Healthy".
- **Back up:** nothing to back up. The viewer has no database; keep `.env` and the Keycloak configuration.
- **Several users:** the caches are shared, so five or ten users cause the same load on the gateway as one.

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| The container stops at once, the log says `... must be ...` | A setting is invalid; the message names the variable. See [configuration.md](configuration.md). |
| `docker compose up` says `set OIDC_ISSUER_URL in .env` | Compose requires sign-in. Fill `OIDC_ISSUER_URL` and `OIDC_CALLBACK_URL`. |
| "Invalid redirect URI" from Keycloak | `OIDC_CALLBACK_URL` is not in the client's Valid redirect URIs, or it differs by scheme, host or path. |
| After the Keycloak sign-in the viewer shows an error or the sign-in page again | The session cookie was dropped: `OIDC_COOKIE_SECURE=true` on a plain `http://` address. Use `https`, or `OIDC_COOKIE_SECURE=false` for a local test only. Also check that the proxy keeps the `Cookie` and `Set-Cookie` headers and that the callback URL uses the public host name. |
| Sign-in works but "Access denied" appears | The user lacks the client role, or the role is a realm role, or `OIDC_REQUIRED_ROLE` differs in name or case, or the role is not in the access token (see Keycloak client, step 7). |
| The sign-in page says "Keycloak is not reachable" or "Sign-in failed" | The container cannot reach `OIDC_ISSUER_URL`, or `iss` differs from it (internal address, `/auth` prefix, trailing differences). Set `OIDC_INTERNAL_URL` and Keycloak's `KC_HOSTNAME` as described above. |
| Everyone is signed out suddenly | The container was restarted or updated; sessions are in memory. |
| The container restarts while long histories are open, `docker inspect` shows `OOMKilled` | The memory limit is too small for the history cache. Keep the 384 MB of `docker-compose.yml`, with `GOMEMLIMIT` about 80 MB below it. |
| Everything reads "Not available", the status is "Unknown" | `GATEWAY_URL` is empty, or the gateway is unreachable, or `GATEWAY_CLIENT_ID` / `GATEWAY_CLIENT_SECRET` do not match the gateway's `OAUTH_CLIENTS`. The reason is shown with each figure and in the log (without secrets). |
| Links or the style sheet fail below a path (404) | `BASE_PATH` and the proxy disagree: the proxy strips the prefix, or `BASE_PATH` is missing. The proxy must keep `/knx`. |
| The Live page says "Live updates not available" | The gateway refused the WebSocket. "does not allow read-only live updates": it is older than `v2026.12.24`, or the client in `OAUTH_CLIENTS` lacks the scope `read`. "does not offer live updates": `/messaging/ws` is not reachable at `GATEWAY_URL`, for example because a proxy passes only `/api` and `/oauth`. Another reason: a proxy between viewer and gateway does not support WebSockets. Press Retry after the change. |
| The Live page stays on "Reconnecting", the rest works | The WebSocket to the gateway cannot be opened or breaks again and again: a proxy in between answers with an error or closes the connection. The log of the viewer says which (`live connection failed` or `live connection lost`). Point `GATEWAY_URL` at the gateway directly to rule the proxy out. |
| The Live page stays on "Connecting" | The reason next to it says what is missing. "No answer from the viewer yet": a proxy in front of the viewer buffers `/live/events`. "Waiting for the gateway to confirm the subscription": see the log of the gateway. Without any reason: the tab is older than an update of the viewer; reload it once. |
| The Live page is "Live" but events arrive late, in batches | A proxy in front of the viewer buffers `/live/events`. Switch off buffering for that path. |
| Times are one or two hours off | `TZ` is not set; the default is `UTC`. |
| The history is cut off or says it may be incomplete | The gateway answered with errors part way, or the range holds more than 1,000,000 events. The table shows what was read. |
| "Not available" for the 31-day chart only | The gateway failed on that request, or took longer than 30 seconds (or `GATEWAY_TIMEOUT`, if longer) to count the events of the month; it is retried after one minute at the earliest. With a gateway before `v2026.12.18.1` the request also runs the expensive summary queries; update the gateway. |
| The container is `unhealthy` | Inspect `docker inspect`'s health log for the check error. The check connects to `HTTP_ADDR` inside the container; map the published host port to that container port separately if the viewer must be reachable externally. |
