# Browser tests (Playwright)

Playwright tests of the viewer. `playwright.config.js` starts:

- the viewer with `go run` on `127.0.0.1:4183` (`TZ=Europe/Vienna`), project `chromium`;
- a second viewer with `BASE_PATH=/knx` on `4185`, behind `base-path-proxy.js` on
  `4186` (a reverse proxy that keeps the path and sends misleading
  `X-Forwarded-*` headers), project `base-path`;
- `mock-oidc.js`, a mock OIDC provider that emulates the Keycloak endpoints of a
  realm (not a real Keycloak) on `4184` (users `alice` with the role
  `knx-viewer` and `bob` without it, password `test-password`), and a third
  viewer on `4187` with sign-in enabled against it, project `auth`;
- `mock-gateway.js`, a mock semantic-knx-gateway (token, health, statistics, 130
  datapoints, history events with ranges and paging) on
  `4188` whose events are dated relative to now, and a fourth viewer on `4189`
  in front of it (`POLL_INTERVAL=5s`, `METRICS_CACHE_TTL=5s`), project
  `gateway`. `POST /test/scenario` with `{"fail": ["/api/v2/stats"]}` switches
  endpoints to errors, `POST /test/reset` restores it;
- a fifth viewer on `4190` with sign-in, `SESSION_IDLE_TIMEOUT=1m` and the mock
  gateway, project `auth-idle` (`idle.spec.js`, takes about 100 s): reloads on
  the timer do not keep the session alive, Retry does;
- further projects on the same servers: `contrast` (WCAG 2.2 AA contrast of text,
  control borders and focus rings, both themes, also on the sign-in viewer),
  `load` (five parallel sessions against `gateway`; gateway requests per cache
  period and response times, K15), `webkit-ipad-portrait` and
  `webkit-ipad-landscape` (the overview, datapoints and history flows in WebKit,
  touch), and the `visual-*` projects below. Keyboard operation and visible
  focus are in `keyboard.spec.js` (project `gateway`); the base path with data in
  `base-path.spec.js`.

The projects `chromium` and `base-path` run without sign-in. `chromium` needs no
gateway; `base-path` has one (the viewer on `4185` uses the mock gateway) for the
data flow below the prefix.

## Visual snapshots

`visual.spec.js` compares every page in both themes with reference images
(overview, service, datapoints, detail with history, rejected range, menu, sign-in,
access denied, "not available") at desktop 1920×1080, laptop 1366×768, iPad
landscape 1180×820 and portrait 820×1180 (Chromium and WebKit) and phone 375×812
(projects `visual-*`). `shot()` resizes the viewport to the height of the page, so
the images are as wide as the project and as tall as the page, not as the heights
above (the fixed status bar then sits below the content). Times, the version and
charts, whose content depends on the time of day, are hidden by `visual.css`.

Images differ between operating systems, so they are only taken and compared in
the CI container with `E2E_VISUAL_CONTAINER=1`; without it the tests are skipped.
The images are in `visual.spec.js-snapshots/` (`*-linux.png`). To create or update
them, run the workflow `Visual baselines` (a push to a branch `test/visual-baselines*`
or "Run workflow"); it commits the images, review them in the pull request.
`test.yml` compares them and fails when they are missing. A change to the look
of a page needs new images from the workflow in the same pull request.

```bash
cd e2e
npx playwright install chromium webkit   # once
npx playwright test --project=contrast
npx playwright test --project=load       # about 20 s
```

## Load test

`load.spec.js` opens five sessions (overview, service, list, detail and detail
with 7 days) for 17 s and checks that the gateway gets at most one request per
cache period and path (`/test/requests` of the mock gateway) and that 95 % of
the fragments answer within one second. Two paths are allowed more on purpose:
the single datapoint read of the detail page is not cached (one request per open
page and poll), and the history of the two ranges are two cache entries.

```bash
cd e2e
npm ci
npx playwright install chromium   # once, or set E2E_CHROMIUM_PATH
npm run test:e2e
```

CI runs the tests in the `mcr.microsoft.com/playwright:v1.56.1-noble`
container; keep that tag and the `@playwright/test` version in `package.json`
in step. The report is uploaded as the `viewer-playwright-report` artifact.
