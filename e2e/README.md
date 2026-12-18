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
  the timer do not keep the session alive, Retry does.

The projects `chromium` and `base-path` run without sign-in and without a gateway.

```bash
cd e2e
npm ci
npx playwright install chromium   # once, or set E2E_CHROMIUM_PATH
npm run test:e2e
```

CI runs the tests in the `mcr.microsoft.com/playwright:v1.56.1-noble`
container; keep that tag and the `@playwright/test` version in `package.json`
in step. The report is uploaded as the `viewer-playwright-report` artifact.
