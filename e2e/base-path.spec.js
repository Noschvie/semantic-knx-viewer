// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The viewer with BASE_PATH=/knx behind base-path-proxy.js, like a Nginx
// Proxy Manager location on an existing host. Every flow fails when the
// browser requests anything outside /knx/ on the proxy host, or on console
// errors (failed assets included).
const { test, expect } = require('@playwright/test');
const { emit, watchConsole, nav } = require('./helpers');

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

test('with data: overview, list, search, detail and history stay below /knx', async ({ page, request }) => {
  await request.post('http://127.0.0.1:4188/test/reset');
  const problems = watchConsole(page);
  const outside = watchOutside(page);
  await page.goto(`${app}/`);
  await expect(page.locator('.tile').first()).toBeVisible();
  await expect(page.locator('.tile-problem')).toHaveCount(0);

  await nav(page, 'Datapoints').click();
  await expect(page.locator('.dp-table tbody tr')).toHaveCount(50);
  await page.getByRole('searchbox', { name: 'Search datapoints' }).fill('kitchen');
  await Promise.all([
    page.waitForURL((url) => url.searchParams.get('q') === 'kitchen'),
    page.getByRole('button', { name: 'Search' }).click(),
  ]);
  await expect(page).toHaveURL(`${app}/datapoints?q=kitchen`);
  await page.getByRole('link', { name: 'Kitchen temperature' }).click();
  await expect(page).toHaveURL(`${app}/datapoints/dp-120?q=kitchen`);
  await expect(page.locator('.hist-table tbody tr').first()).toBeVisible();

  // the ranges, the custom range form and the live reload below the prefix
  await page.getByRole('navigation', { name: 'Range of the history' }).getByRole('link', { name: '7 days' }).click();
  await expect(page).toHaveURL(`${app}/datapoints/dp-120?q=kitchen&range=7d#history`);
  await expect(page.locator('.hist-table tbody tr').first()).toBeVisible();
  const form = page.getByRole('form', { name: 'Custom range' });
  await expect(form).toHaveAttribute('action', '/knx/datapoints/dp-120#history');
  await page.waitForResponse((r) => new URL(r.url()).pathname === '/knx/fragments/datapoints/dp-120/history', { timeout: 15_000 });

  await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Datapoints' }).click();
  await expect(page).toHaveURL(`${app}/datapoints?q=kitchen`);
  expect(problems).toEqual([]);
  expect(outside).toEqual([]);
});

test('the Live page streams through the proxy, below /knx', async ({ page, request }) => {
  await request.post('http://127.0.0.1:4188/test/reset');
  const problems = watchConsole(page);
  const outside = watchOutside(page);
  await page.goto(`${app}/`);
  await nav(page, 'Live').click();
  await expect(page.locator('[data-live-state]')).toContainText('Live since');
  await emit(request, { id: 'dp-120', value: '21.5' });
  await page.getByRole('link', { name: 'Kitchen temperature' }).click();
  await expect(page).toHaveURL(`${app}/datapoints/dp-120`);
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
