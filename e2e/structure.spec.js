// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Devices, Locations and Functions against the mock gateway (mock-gateway.js):
// the reference installation with 49 devices, 29 locations and 128 functions.
// The lists and details have their own specs; this one checks what the three
// areas share: the top bar, the standard routes and independent failures.
const { test, expect } = require('@playwright/test');
const { watchConsole, nav } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

const areas = [
  { name: 'Devices', path: '/devices', collection: '/api/v2/devices', count: 'Showing 1–49 of 49 devices' },
  { name: 'Locations', path: '/locations', collection: '/api/v2/locations', count: '29 locations' },
  { name: 'Functions', path: '/functions', collection: '/api/v2/functions', count: 'Showing 1–50 of 128 functions' },
];

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

test('the top bar leads to the three areas, each shows what was read', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  for (const area of areas) {
    await nav(page, area.name).click();
    await expect(page).toHaveURL(area.path);
    await expect(page.getByRole('heading', { level: 1, name: area.name })).toBeVisible();
    await expect(page.locator('.dp-count')).toHaveText(area.count);
    await expect(nav(page, area.name)).toHaveAttribute('aria-current', 'page');
    await expect(page).toHaveTitle(`${area.name} · Semantic KNX Viewer`);
  }
  expect(problems).toEqual([]);
});

test('only the standard collection routes are read', async ({ page, request }) => {
  for (const area of areas) await page.goto(area.path);
  const counts = await (await request.get(`${gateway}/test/requests`)).json();
  // The viewer's cache may answer from an earlier read, so a route can be missing, never an extra one.
  // The locations tree reads the standard relations childlocations and parentlocation; a device is read by its ID.
  const structural = Object.keys(counts).filter((path) => /^\/api\/v2\/(devices|locations|functions)/.test(path));
  const relation = /^\/api\/v2\/locations\/[^/]+\/(childlocations|parentlocation)$/;
  for (const path of structural) {
    if (!relation.test(path)) expect(areas.map((area) => area.collection)).toContain(path);
  }
});

test('a failed read says so and Retry reads again; the areas are independent', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set(['/api/v2/devices']);
  // The viewer may hold a good set from the tests before: force new reads
  // until the failure has arrived.
  await expect
    .poll(async () => {
      const html = await (await request.get('/fragments/devices?force=1')).text();
      return /could not be refreshed|Not available/.test(html);
    }, { timeout: 20_000, intervals: [1000] })
    .toBe(true);

  await page.goto('/devices');
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();
  await expect(page.getByText(/could not be refreshed|Not available/).first()).toBeVisible();

  await page.goto('/functions');
  await expect(page.locator('.dp-count')).toHaveText(areas[2].count);

  await set([]);
  await page.goto('/devices');
  await page.waitForTimeout(2500); // a failed read may be repeated after 2 s
  await page.getByRole('button', { name: 'Retry' }).click();
  await expect(page.locator('.dp-count')).toHaveText(areas[0].count);
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});
