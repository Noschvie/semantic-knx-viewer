# Development

How to build, run and test the viewer, and the rules the code follows. The plan and the decisions are in [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md), the functional specification in [WEB_GUI_SPECIFICATION_EN.md](WEB_GUI_SPECIFICATION_EN.md).

## Requirements

- Go 1.26 or later (`go.mod`; the Docker image builds with the version in the `Dockerfile`).
- Node.js and npm, only for the browser tests in `e2e/` (CI uses Node.js 26 and Playwright 1.66.1).
- Docker, only to build the image.

No other tools need installing: templ is run with `go run` at a pinned version.

## Layout

```text
cmd/semantic-knx-viewer/   start-up, healthcheck subcommand
internal/config/           environment, validation, TZ, BASE_PATH
internal/auth/             OIDC sign-in, sessions, role check, CSRF (authtest: mock provider)
internal/gateway/          API client, token source, JSON:API decoding (gatewaytest: fake gateway)
internal/dashboard/        shared statistics cache, daily aggregation, health derivation
internal/datapoints/       full scan, search, paging, value formatting
internal/history/          time ranges, history traversal, per-range cache
internal/live/             WebSocket client of the gateway and the hub all Live pages share
internal/structure/        cached lists of devices, locations and functions
internal/web/              handlers, templ components, SVG charts, static files
e2e/                       Playwright tests with mock gateway and mock OIDC provider
docs/                      plan, specification, configuration, deployment, development
```

## Run

The examples use bash (Linux, macOS, Git Bash, WSL); the PowerShell form follows where setting environment variables differs. Commands without variables are the same in both shells.

Without sign-in and without a gateway (empty pages, "No sign-in" badge):

```bash
go run ./cmd/semantic-knx-viewer
```

The viewer listens on `:8091`. Settings are environment variables ([configuration.md](configuration.md)); `.env` is **not** read by the binary, so set them in the shell:

```bash
TZ=Europe/Vienna POLL_INTERVAL=5s go run ./cmd/semantic-knx-viewer
```

```powershell
$env:TZ = 'Europe/Vienna'; $env:POLL_INTERVAL = '5s'
go run ./cmd/semantic-knx-viewer
```

With data, use the mock gateway of the browser tests, a small stand-in for semantic-knx-gateway with 130 datapoints and events dated relative to now. It runs in the foreground, so start it in the background (or in a second terminal):

```bash
node e2e/mock-gateway.js &     # listens on 127.0.0.1:4188

GATEWAY_URL=http://127.0.0.1:4188 \
GATEWAY_CLIENT_SECRET=e2e-gateway-secret \
TZ=Europe/Vienna \
go run ./cmd/semantic-knx-viewer

kill %1                        # stop the mock gateway afterwards
```

```powershell
Start-Process node -ArgumentList 'e2e/mock-gateway.js'  # listens on 127.0.0.1:4188

$env:GATEWAY_URL = 'http://127.0.0.1:4188'
$env:GATEWAY_CLIENT_SECRET = 'e2e-gateway-secret'
$env:TZ = 'Europe/Vienna'
go run ./cmd/semantic-knx-viewer
```

Sign-in can be tried against the mock OIDC provider `e2e/mock-oidc.js` (port `4184`, realm `test`, users `alice` with the role `knx-viewer` and `bob` without it, password `test-password`). Start it first, in the background or in a second terminal. It accepts only the callback of the `auth` viewer, so run the viewer on that port and open `http://127.0.0.1:4187/`:

```bash
node e2e/mock-oidc.js &        # listens on 127.0.0.1:4184

HTTP_ADDR=127.0.0.1:4187 \
OIDC_ISSUER_URL=http://127.0.0.1:4184/realms/test \
OIDC_CLIENT_SECRET=e2e-secret \
OIDC_CALLBACK_URL=http://127.0.0.1:4187/auth/callback \
OIDC_COOKIE_SECURE=false \
go run ./cmd/semantic-knx-viewer
```

```powershell
Start-Process node -ArgumentList 'e2e/mock-oidc.js'     # listens on 127.0.0.1:4184

$env:HTTP_ADDR = '127.0.0.1:4187'
$env:OIDC_ISSUER_URL = 'http://127.0.0.1:4184/realms/test'
$env:OIDC_CLIENT_SECRET = 'e2e-secret'
$env:OIDC_CALLBACK_URL = 'http://127.0.0.1:4187/auth/callback'
$env:OIDC_COOKIE_SECURE = 'false'
go run ./cmd/semantic-knx-viewer
```

For a real gateway and Keycloak, set the variables as for a deployment ([deployment.md](deployment.md)).

## Templates

HTML is rendered with [templ](https://templ.guide/). The `*.templ` files in `internal/web` are the source; the generated `*_templ.go` files are committed. After changing a `.templ` file:

```bash
go generate ./...
```

CI fails when the generated files are out of date. Do not edit `*_templ.go` by hand.

## Tests

```bash
gofmt -l .            # prints nothing when formatted
go vet ./...
go test ./...
```

CI also runs `go mod tidy -diff` and `go test -race ./...`. The race detector needs cgo, which is not available on every development machine; CI covers it.

Go tests use `internal/gateway/gatewaytest` (a fake gateway with `httptest`) and `internal/auth/authtest` (a mock OIDC provider), never a real service. Tests are table-driven where they check many inputs, and they run without network access.

### Browser tests

```bash
cd e2e
npm ci
npx playwright install chromium     # once, or set E2E_CHROMIUM_PATH
npx playwright test                 # all projects
npx playwright test --project=gateway history.spec.js
```

`playwright.config.js` starts the viewers and mocks it needs and stops them afterwards; see [e2e/README.md](../e2e/README.md) for the projects (`chromium`, `base-path`, `auth`, `auth-idle`, `gateway`, `contrast`, `load`, `webkit-ipad-*`, `visual-*`), ports and the mock gateway's test endpoints. A spec file must match the `testMatch` of a project, otherwise Playwright finds no tests. The browser time zone is UTC while the viewers use `Europe/Vienna`, so a test notices a time that is cut at the wrong zone.

WebKit needs `npx playwright install webkit`. The visual snapshots (`visual-*`) are skipped unless `E2E_VISUAL_CONTAINER=1`, because images differ between operating systems; the workflow `Visual baselines` creates them in the CI container, see the e2e README.

On failure the HTML report is in `e2e/playwright-report`, traces in `e2e/test-results`.

### Continuous integration

| Workflow | Runs on | What it does |
|---|---|---|
| `test.yml` | push and pull request to `main` | job `viewer`: tidy check, generated templates current, `gofmt`, `go vet`, `go test -race`, build; job `viewer-e2e`: Playwright in the `mcr.microsoft.com/playwright:v1.66.1-noble` container |
| `docker-build.yml` | `main`, `feature/**`, `v*` tags, manual | multi-arch image (`linux/amd64`, `linux/arm64`) to `ghcr.io/noschvie/semantic-knx-viewer`; pull requests build without pushing |
| `create-release.yml` | manual | release, see below |
| `cleanup-ghcr.yml` | manual | deletes images that only carry `sha-*` tags and unreferenced untagged versions |

Keep the Playwright container tag and the `@playwright/test` version in `e2e/package.json` in step. A pull request is merged only when all jobs pass; tests are not skipped to get a green build.

## Conventions

- **Language:** all UI text, comments, commit messages and documentation are in English. The German specification `WEB_GUI_SPECIFICATION.md` is frozen; change `WEB_GUI_SPECIFICATION_EN.md`.
- **License header:** every project-owned source file contains `SPDX-FileCopyrightText: 2026 Noschvie` and `SPDX-License-Identifier: AGPL-3.0-or-later` in a comment; generated files and third-party assets retain their generator or upstream headers.
- **Read-only:** the viewer never writes to KNX and the gateway client has `read` scope only. No page, handler or test adds a way to change a value.
- **No invented data:** an error, a missing value or an incomplete result stays visible as such; `0` is never a fallback. See spec sections 3.2, 3.6 and 3.7.
- **Secrets:** no secrets, tokens or gateway error details in HTML, in browser storage or in logs. Gateway text is always escaped by templ.
- **Content-Security-Policy:** `script-src 'self'; style-src 'self'`: no inline scripts, no inline `style` attributes, no external hosts. Put styles into `internal/web/static/app.css` and behaviour into `app.js`. htmx is part of the repository; there is no npm bundling for the viewer.
- **CSS:** font sizes come from the `--fs-*` variables, colours from the design tokens (light and dark theme), weights 400, 500 and 600; tests check this and the allowed `@media` widths.
- **Base path:** build every URL with `appURL` or `assetURL` in templates, never as a literal `/...`, so `BASE_PATH` keeps working. Routes are written without the prefix.
- **Time:** times are shown and entered in `TZ` (`cfg.Location`); wire times to the gateway are RFC 3339 in UTC. Do not use the machine's local zone.
- **Gateway load:** data that every session shows comes from a shared cache with single-flight, so the number of gateway requests does not grow with the number of users.
- **Dependencies:** keep them few; `go mod tidy` must leave no diff.
- **Tests with every change:** a Go test for new logic and, where a page changes, a Playwright test. A bug fix gets a test that fails without it.

## Dependency updates

Dependabot (`.github/dependabot.yml`) opens weekly pull requests for the Go modules (minor and patch updates grouped), the base images of `Dockerfile` and `e2e/Dockerfile`, and GitHub Actions. They run through the same CI as any other pull request.

Two dependencies are left out, because several places have to change together:

- **Playwright:** `@playwright/test` in `e2e/package.json` and the lock file, the container image in `test.yml` and `visual-baselines.yml`, `e2e/Dockerfile`, and the versions named in the documentation. Then run the workflow `Visual baselines`.
- **templ:** `go.mod` and the version in the `go:generate` line of `internal/web/web.go`. Then run `go generate ./...` and commit the generated files.

## Build the image

```bash
docker build -t semantic-knx-viewer .
docker build --build-arg VERSION=dev -t semantic-knx-viewer .
```

The Dockerfile cross-compiles on the build platform, so a multi-arch build needs no emulation. The result is a static binary in `gcr.io/distroless/static-debian13:nonroot` with a `HEALTHCHECK` that runs `semantic-knx-viewer healthcheck`. `-ldflags "-X main.version=..."` sets the version shown in the status bar and by `semantic-knx-viewer -version`; it also versions the static asset URLs.

## Branches, pull requests, releases

- `main` is the only long-lived branch. Work happens on `feature/...` branches from `main`; a pull request goes to `main` and is merged when the tests pass, so `main` can be released at any time. The phases of [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md) have a tracking issue each; tick the finished tasks there in the same pull request.
- Describe a change for users in the `Unreleased` section of [CHANGELOG.md](../CHANGELOG.md) (Added, Changed, Fixed). Update the README status and the documents here when behaviour or settings change.
- **Release:** run the workflow *Create Release* (Actions, Run workflow on `main`) with the version `vYYYY.MM.DD`, for example `v2026.12.30`, or `vYYYY.MM.DD.N` for a further release on the same day (as in the gateway; up to `v0.4.0` the versions followed Semantic Versioning). It turns `Unreleased` into a section with the date (`scripts/update-changelog-for-release.mjs`), commits it to `main`, tags it, creates the GitHub release with the section of the version as notes (`scripts/extract-release-notes.mjs`) and starts the Docker builds for the tag and `main`. A release contains everything merged since the last one. Name changed settings in the changelog, because the version does not show them.
- Image tags: a release tag gives `2026.12.30`; `latest` is the newest release; `edge` is the current state of `main`; feature branches have their own tag, and every build has a `sha-` tag.
