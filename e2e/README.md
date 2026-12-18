# Browser tests (Playwright)

Playwright tests of the viewer. `playwright.config.js` starts:

- the viewer with `go run` on `127.0.0.1:4183` (`TZ=Europe/Vienna`), project `chromium`;
- a second viewer with `BASE_PATH=/knx` on `4185`, behind `base-path-proxy.js` on
  `4186` (a reverse proxy that keeps the path and sends misleading
  `X-Forwarded-*` headers), project `base-path`.

Later phases add a fake gateway and a mock OIDC provider here.

```bash
cd e2e
npm ci
npx playwright install chromium   # once, or set E2E_CHROMIUM_PATH
npm run test:e2e
```

CI runs the tests in the `mcr.microsoft.com/playwright:v1.56.1-noble`
container; keep that tag and the `@playwright/test` version in `package.json`
in step. The report is uploaded as the `viewer-playwright-report` artifact.
