// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Browser tests of the Semantic KNX Viewer: the viewer (go run) on a fixed
// local port, a second one with BASE_PATH=/knx behind a small reverse proxy,
// and a third one with Keycloak sign-in against a mock OIDC provider
// (mock-oidc.js), a fourth one in front of a mock gateway (mock-gateway.js).
// See README.md in this folder.
const { defineConfig } = require('@playwright/test');

// Readiness probes must not go through an inherited HTTP proxy.
for (const name of ['NO_PROXY', 'no_proxy']) {
  process.env[name] = [process.env[name], '127.0.0.1', 'localhost'].filter(Boolean).join(',');
}

const port = 4183;
const basePathPort = 4185;
const proxyPort = 4186;
const oidcPort = 4184;
const authPort = 4187;
const gatewayPort = 4188;
const livePort = 4189;

// Optional: a locally installed Chrome instead of Playwright's Chromium (not for WebKit).
const chromiumLaunchOptions = process.env.E2E_CHROMIUM_PATH
  ? { executablePath: process.env.E2E_CHROMIUM_PATH }
  : {};

const authIdlePort = 4190;

// In CI, page.goto has hung in WebKit until the test timed out (seen twice with
// Playwright 1.56.1, both times on /service in visual-ipad-portrait-webkit). The
// trace of 2026-12-24 shows the request of the page without any response, while
// the viewer had answered requests of the same test 0.2 s earlier within 3 ms.
// One retry after a test timeout keeps such a hang from failing the run; the test
// is then reported as "flaky" and the trace of the failed attempt is kept. Other
// failures and Chromium get no retry.
const webkitRetries = process.env.CI ? [{ count: 1, condition: /Test timeout of \d+ms exceeded/ }] : 0;

module.exports = defineConfig({
  testDir: '.',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    browserName: 'chromium',
    viewport: { width: 1440, height: 900 },
    locale: 'en-US',
    timezoneId: 'UTC',
    trace: 'retain-on-failure',
    launchOptions: chromiumLaunchOptions,
  },
  projects: [
    { name: 'chromium', testMatch: ['**/smoke.spec.js', '**/shell.spec.js'] },
    // The viewer with BASE_PATH=/knx behind base-path-proxy.js.
    { name: 'base-path', testMatch: '**/base-path.spec.js', use: { baseURL: `http://127.0.0.1:${proxyPort}` } },
    // The viewer with Keycloak sign-in (mock-oidc.js).
    { name: 'auth', testMatch: '**/auth.spec.js', use: { baseURL: `http://127.0.0.1:${authPort}` } },
    // The viewer with a gateway (mock-gateway.js): Overview, Service, Live, Datapoints, Devices, Locations and Functions.
    { name: 'gateway', testMatch: ['**/overview.spec.js', '**/datapoints.spec.js', '**/history.spec.js', '**/structure.spec.js', '**/functions.spec.js', '**/locations.spec.js', '**/devices.spec.js', '**/keyboard.spec.js', '**/live.spec.js'], use: { baseURL: `http://127.0.0.1:${livePort}` } },
    // Sign-in with a short idle timeout in front of the mock gateway (about 100 s).
    { name: 'auth-idle', testMatch: '**/idle.spec.js', use: { baseURL: `http://127.0.0.1:${authIdlePort}` } },
    // WCAG contrast and focus rings of every page (also uses the sign-in viewer on 4187).
    { name: 'contrast', testMatch: '**/contrast.spec.js', use: { baseURL: `http://127.0.0.1:${livePort}` } },
    // Five parallel sessions against the gateway viewer: gateway requests per cache period (K15).
    { name: 'load', testMatch: '**/load.spec.js', use: { baseURL: `http://127.0.0.1:${livePort}` } },
    // The flows again in WebKit at the iPad sizes (touch, no mobile emulation).
    // Without keyboard.spec.js: WebKit's Tab skips links by default (a Safari setting).
    ...['portrait', 'landscape'].map((orientation) => ({
      name: `webkit-ipad-${orientation}`,
      testMatch: ['**/overview.spec.js', '**/datapoints.spec.js', '**/history.spec.js', '**/live.spec.js'],
      retries: webkitRetries,
      use: {
        baseURL: `http://127.0.0.1:${livePort}`,
        browserName: 'webkit',
        launchOptions: {}, // E2E_CHROMIUM_PATH is for Chromium only
        viewport: orientation === 'portrait' ? { width: 820, height: 1180 } : { width: 1180, height: 820 },
        hasTouch: true,
        isMobile: false,
      },
    })),
    // Visual snapshots (visual.spec.js) at the reference sizes; WebKit at the iPad sizes.
    ...[
      ['desktop', 1920, 1080],
      ['laptop', 1366, 768],
      ['ipad-landscape', 1180, 820],
      ['ipad-portrait', 820, 1180],
      ['phone', 375, 812],
      ['ipad-landscape-webkit', 1180, 820],
      ['ipad-portrait-webkit', 820, 1180],
    ].map(([name, width, height]) => ({
      name: `visual-${name}`,
      testMatch: '**/visual.spec.js',
      retries: name.endsWith('-webkit') ? webkitRetries : 0,
      use: {
        baseURL: `http://127.0.0.1:${livePort}`,
        browserName: name.endsWith('-webkit') ? 'webkit' : 'chromium',
        launchOptions: name.endsWith('-webkit') ? {} : chromiumLaunchOptions,
        viewport: { width, height },
        hasTouch: name.endsWith('-webkit'),
        isMobile: false,
        deviceScaleFactor: 1,
        reducedMotion: 'reduce',
      },
    })),
  ],
  webServer: [
    {
      command: 'go run ../cmd/semantic-knx-viewer',
      env: { HTTP_ADDR: `127.0.0.1:${port}`, TZ: 'Europe/Vienna' },
      url: `http://127.0.0.1:${port}/healthz`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: 'go run ../cmd/semantic-knx-viewer',
      env: {
        HTTP_ADDR: `127.0.0.1:${basePathPort}`,
        BASE_PATH: '/knx',
        GATEWAY_URL: `http://127.0.0.1:${gatewayPort}`,
        GATEWAY_CLIENT_SECRET: 'e2e-gateway-secret',
        POLL_INTERVAL: '5s',
        METRICS_CACHE_TTL: '5s',
      },
      url: `http://127.0.0.1:${basePathPort}/healthz`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      // Ready once the second viewer answers through the proxy.
      command: 'node base-path-proxy.js',
      url: `http://127.0.0.1:${proxyPort}/knx/healthz`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: 'node mock-oidc.js',
      url: `http://127.0.0.1:${oidcPort}/test/health`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: 'go run ../cmd/semantic-knx-viewer',
      env: {
        HTTP_ADDR: `127.0.0.1:${authPort}`,
        OIDC_ISSUER_URL: `http://127.0.0.1:${oidcPort}/realms/test`,
        OIDC_CLIENT_SECRET: 'e2e-secret',
        OIDC_CALLBACK_URL: `http://127.0.0.1:${authPort}/auth/callback`,
        OIDC_COOKIE_SECURE: 'false',
      },
      url: `http://127.0.0.1:${authPort}/healthz`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: 'node mock-gateway.js',
      url: `http://127.0.0.1:${gatewayPort}/test/health`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: 'go run ../cmd/semantic-knx-viewer',
      env: {
        HTTP_ADDR: `127.0.0.1:${livePort}`,
        TZ: 'Europe/Vienna',
        GATEWAY_URL: `http://127.0.0.1:${gatewayPort}`,
        GATEWAY_CLIENT_SECRET: 'e2e-gateway-secret',
        // The smallest values the viewer accepts, so the tests need not wait.
        POLL_INTERVAL: '5s',
        METRICS_CACHE_TTL: '5s',
        STRUCTURE_CACHE_TTL: '5s',
      },
      url: `http://127.0.0.1:${livePort}/healthz`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      // Sign-in with the shortest idle timeout and a gateway, for idle.spec.js.
      command: 'go run ../cmd/semantic-knx-viewer',
      env: {
        HTTP_ADDR: `127.0.0.1:${authIdlePort}`,
        OIDC_ISSUER_URL: `http://127.0.0.1:${oidcPort}/realms/test`,
        OIDC_CLIENT_SECRET: 'e2e-secret',
        OIDC_CALLBACK_URL: `http://127.0.0.1:${authIdlePort}/auth/callback`,
        OIDC_COOKIE_SECURE: 'false',
        SESSION_IDLE_TIMEOUT: '1m',
        GATEWAY_URL: `http://127.0.0.1:${gatewayPort}`,
        GATEWAY_CLIENT_SECRET: 'e2e-gateway-secret',
        POLL_INTERVAL: '5s',
        METRICS_CACHE_TTL: '5s',
      },
      url: `http://127.0.0.1:${authIdlePort}/healthz`,
      reuseExistingServer: false,
      timeout: 180_000,
    },
  ],
});
