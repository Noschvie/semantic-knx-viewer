// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The viewer with BASE_PATH=/knx behind base-path-proxy.js, like a Nginx
// Proxy Manager location on an existing host. Every flow fails when the
// browser requests anything outside /knx/ on the proxy host, or on console
// errors (failed assets included).
const { test, expect } = require('@playwright/test');
const { watchConsole, nav } = require('./helpers');

const host = 'http://127.0.0.1:4186';
const app = `${host}/knx`;

// Requests of the page to the proxy host that are not below /knx/.
function watchOutside(page) {
  const outside = [];
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin === host && !url.pathname.startsWith('/knx/')) outside.push(request.url());
  });
  return outside;
}

test('pages, navigation and assets stay below /knx', async ({ page }) => {
  const problems = watchConsole(page);
  const outside = watchOutside(page);
  await page.goto(`${app}/`);
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();

  // Stylesheet and fonts come through the proxy.
  const fonts = await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family);
  });
  expect(fonts.join()).toContain('Geist');

  // Boosted navigation keeps the prefix.
  await nav(page, 'Datapoints').click();
  await expect(page).toHaveURL(`${app}/datapoints`);
  await expect(page.getByRole('heading', { name: 'Datapoints' })).toBeVisible();
  await nav(page, 'Service').click();
  await expect(page).toHaveURL(`${app}/service`);
  await page.getByRole('link', { name: 'Semantic KNX Viewer home' }).click();
  await expect(page).toHaveURL(`${app}/`);

  // The theme choice works through the proxy as well.
  await page.locator('summary.um-btn').click();
  await page.getByRole('group', { name: 'Theme' }).first().getByRole('button', { name: 'Dark' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');

  expect(problems).toEqual([]);
  expect(outside).toEqual([]);
});

test('the base path without a trailing slash redirects, other paths are not served', async ({ page, request }) => {
  await page.goto(`${host}/knx`);
  await expect(page).toHaveURL(`${app}/`);
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();

  // The proxy answers outside the prefix, the viewer is not reached.
  const other = await request.get(`${host}/datapoints`);
  expect(other.status()).toBe(404);
  expect(other.headers()['x-served-by']).toBe('base-path-proxy');
});

test('/healthz answers below the base path', async ({ request }) => {
  const response = await request.get(`${app}/healthz`);
  expect(response.status()).toBe(200);
  expect((await response.json()).status).toBe('ok');
});

test('security headers survive the proxy', async ({ request }) => {
  const response = await request.get(`${app}/`);
  const headers = response.headers();
  const csp = Object.fromEntries(
    headers['content-security-policy'].split(';').map((d) => d.trim()).filter(Boolean)
      .map((d) => { const [name, ...values] = d.split(/\s+/); return [name, values]; }),
  );
  expect(csp['default-src']).toEqual(["'self'"]);
  expect(csp['script-src']).toEqual(["'self'"]);
  expect(csp['style-src']).toEqual(["'self'"]);
  expect(csp['frame-ancestors']).toEqual(["'none'"]);
  expect(csp['base-uri']).toEqual(["'none'"]);
  expect(csp['form-action']).toEqual(["'self'"]);
  expect(headers['content-security-policy']).not.toMatch(/unsafe-|\*/);
  expect(headers['x-frame-options']).toBe('DENY');
  expect(headers['x-content-type-options']).toBe('nosniff');
  expect(headers['referrer-policy']).toBe('same-origin');
  expect(headers['cross-origin-opener-policy']).toBe('same-origin');
  expect(headers['permissions-policy']).toBe('camera=(), microphone=(), geolocation=(), payment=(), usb=()');
});
