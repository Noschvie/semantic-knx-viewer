// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Browser tests of the Semantic KNX Viewer: the viewer (go run) on a fixed
// local port, a second one with BASE_PATH=/knx behind a small reverse proxy.
// The fake gateway and mock OIDC provider are added with the phases that need
// them. See README.md in this folder.
const { defineConfig } = require('@playwright/test');

// Readiness probes must not go through an inherited HTTP proxy.
for (const name of ['NO_PROXY', 'no_proxy']) {
  process.env[name] = [process.env[name], '127.0.0.1', 'localhost'].filter(Boolean).join(',');
}

const port = 4183;
const basePathPort = 4185;
const proxyPort = 4186;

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
    // Optional: a locally installed Chrome instead of Playwright's Chromium.
    launchOptions: process.env.E2E_CHROMIUM_PATH
      ? { executablePath: process.env.E2E_CHROMIUM_PATH }
      : {},
  },
  projects: [
    { name: 'chromium', testMatch: ['**/smoke.spec.js', '**/shell.spec.js'] },
    // The viewer with BASE_PATH=/knx behind base-path-proxy.js.
    { name: 'base-path', testMatch: '**/base-path.spec.js', use: { baseURL: `http://127.0.0.1:${proxyPort}` } },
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
      env: { HTTP_ADDR: `127.0.0.1:${basePathPort}`, BASE_PATH: '/knx' },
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
  ],
});
