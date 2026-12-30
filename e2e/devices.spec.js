// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Device list and detail against the mock gateway (mock-gateway.js): 49
// devices in one page. Device 01 has 1.1.60 (so by address it is not first);
// Device 03 has an order and a serial number; Device 05 has a hostile name
// and no manufacturer; Device 07 has no address and no status; Device 08 has
// individualAddress and the vendor attributes core:state and core:mediaType.
// The relations of a device (location, datapoints) are served as the
// corrected gateway does: Device 03 sits in "Bathroom" (House / Basement) and
// has dp-3, dp-52 and dp-101; Device 07 has no location (null).
const { test, expect } = require('@playwright/test');
const { watchConsole, nav, failing } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

const deviceId = (n) => `d0000000-${String(n).padStart(4, '0')}-4000-8000-${String(n).padStart(12, '0')}`;
const rows = (page) => page.locator('.dp-table tbody tr');
const search = async (page, text) => {
  await page.getByRole('searchbox', { name: 'Search devices' }).fill(text);
  await Promise.all([
    page.waitForURL((url) => url.searchParams.get('q') === text),
    page.getByRole('button', { name: 'Search' }).click(),
  ]);
};
const fact = (page, label) => page.locator('.fact', { has: page.locator('dt', { hasText: new RegExp(`^${label}$`) }) }).locator('dd');

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
  // The viewer may hold a failed datapoint list from an earlier test; the
  // detail page resolves the datapoints of the device in it.
  await expect
    .poll(async () => {
      const html = await (await request.get('/fragments/datapoints?force=1')).text();
      return /dp-count/.test(html) && !/could not be refreshed|Not available/.test(html);
    }, { timeout: 30_000, intervals: [1000] })
    .toBe(true);
});

test('the list is sorted by individual address, devices without one come last', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await nav(page, 'Devices').click();
  await expect(page).toHaveURL('/devices');
  await expect(page.getByRole('heading', { level: 1, name: 'Devices' })).toBeVisible();
  await expect(page.locator('.dp-count')).toHaveText('Showing 1–49 of 49 devices');
  await expect(rows(page)).toHaveCount(49);
  await expect(page.locator('.dp-table thead th')).toHaveText(['Name', 'Individual address', 'Manufacturer', 'Status', 'Medium']);

  // numerically: 1.1.2 before 1.1.10, which text order would not do
  await expect(rows(page).nth(0)).toContainText('Device 02');
  await expect(rows(page).nth(0)).toContainText('1.1.2');
  await expect(rows(page).nth(6)).toContainText('Device 10');
  await expect(rows(page).nth(6)).toContainText('1.1.10');
  // 1.1.60, then 2.3.4 (individualAddress and the vendor attributes), then no address
  await expect(rows(page).nth(46)).toContainText('Device 01');
  await expect(rows(page).nth(47)).toContainText('Device 08');
  await expect(rows(page).nth(47)).toContainText('2.3.4');
  await expect(rows(page).nth(47)).toContainText('Loaded');
  await expect(rows(page).nth(47)).toContainText('IP');
  await expect(rows(page).nth(48)).toContainText('Device 07');
  await expect(rows(page).nth(48).locator('.dp-none')).toHaveCount(2);
  expect(problems).toEqual([]);
});

test('gateway text is shown as text and a missing manufacturer is not available', async ({ page }) => {
  await page.goto('/devices?q=hostile');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first().locator('th a')).toHaveText('<b>Hostile</b> device');
  await expect(rows(page).first().locator('td[data-label="Manufacturer"] .dp-none')).toHaveText('Not available');
});

test('the search finds by name, address, manufacturer, serial number and internal ID', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/devices');
  await search(page, 'device 1');
  await expect(page.locator('.dp-count')).toHaveText('Showing 1–10 of 10 matches');
  await search(page, '2.3.4');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText('Device 08');
  await search(page, '0004ab12');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText('Device 03');
  await search(page, 'DI-49');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText('Device 49');
  await search(page, 'mdt');
  await expect(page.locator('.dp-count')).toHaveText('Showing 1–48 of 48 matches');
  await search(page, 'zzz-nothing');
  await expect(page.getByText('No devices match “zzz-nothing”.')).toBeVisible();
  expect(problems).toEqual([]);
});

test('the detail page shows the properties, the location and the datapoints', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/devices?q=device+03');
  await rows(page).first().locator('th a').click();
  await expect(page).toHaveURL(`/devices/${deviceId(3)}?q=device+03`);
  await expect(page.getByRole('heading', { level: 1, name: 'Device 03' })).toBeVisible();
  await expect(page).toHaveTitle('Device 03 · Semantic KNX Viewer');
  await expect(page.getByText('Device 1.1.3', { exact: true })).toBeVisible();

  await expect(fact(page, 'Individual address')).toHaveText('1.1.3');
  await expect(fact(page, 'Manufacturer')).toHaveText('MDT');
  await expect(fact(page, 'Order number')).toHaveText('AKD-0424.02');
  await expect(fact(page, 'Serial number')).toHaveText('0004AB12');
  await expect(fact(page, 'Medium')).toHaveText('Twisted Pair');
  await expect(fact(page, 'Status')).toHaveText('Tested');
  await expect(fact(page, 'Internal ID')).toHaveText('DI-3');
  await expect(fact(page, 'Resource ID')).toHaveText(deviceId(3));
  await expect(fact(page, 'Last modified')).toHaveText('4 Mar 2026, 11:20');
  await expect(fact(page, 'Last downloaded')).toHaveText('Not available');
  await expect(page.locator('.loc-path a')).toHaveText(['House', 'Basement', 'Bathroom']);
  await expect(page.getByText('3 datapoints listed by the gateway.')).toBeVisible();
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).first().locator('th a')).toHaveAttribute('href', '/datapoints/dp-3');
  await expect(page.getByText('Assignment not available')).toHaveCount(0);
  await page.locator('.loc-path a').last().click();
  await expect(page).toHaveURL('/locations/10c00000-0007-4000-8000-000000000007');
  await expect(page.getByRole('heading', { level: 1, name: 'Bathroom' })).toBeVisible();
  await page.goBack();

  const crumbs = page.getByRole('navigation', { name: 'Breadcrumb' });
  await expect(crumbs).toContainText('Device 03');
  await crumbs.getByRole('link', { name: 'Devices' }).click();
  await expect(page).toHaveURL('/devices?q=device+03');
  await expect(page.getByRole('searchbox', { name: 'Search devices' })).toHaveValue('device 03');
  expect(problems).toEqual([]);
});

test('a device without an address or status shows what is missing, the vendor attributes are used', async ({ page }) => {
  await page.goto(`/devices/${deviceId(7)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Device 07' })).toBeVisible();
  await expect(fact(page, 'Individual address')).toHaveText('Not available');
  await expect(fact(page, 'Status')).toHaveText('Not available');

  await page.goto(`/devices/${deviceId(8)}`);
  await expect(fact(page, 'Individual address')).toHaveText('2.3.4');
  await expect(fact(page, 'Status')).toHaveText('Loaded');
  await expect(fact(page, 'Medium')).toHaveText('IP');
});

test('an unknown device is a 404 with a way back', async ({ page }) => {
  const response = await page.goto('/devices/does-not-exist?q=device');
  expect(response.status()).toBe(404);
  await expect(page.getByRole('heading', { level: 1, name: 'Device not found' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to the devices' }).click();
  await expect(page).toHaveURL(/\/devices\?q=device$/);
});

test('a device without a location says so, the datapoints stay', async ({ page }) => {
  await page.goto(`/devices/${deviceId(7)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Device 07' })).toBeVisible();
  await expect(page.getByText('Assignment not available')).toHaveCount(1);
  await expect(page.locator('.loc-path')).toHaveCount(0);
  await expect(rows(page)).toHaveCount(2);
});

test('the relations of a device are read, and only the standard routes', async ({ page, request }) => {
  await page.goto(`/devices/${deviceId(1)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Device 01' })).toBeVisible();
  await expect(rows(page)).toHaveCount(2);
  const counts = await (await request.get(`${gateway}/test/requests`)).json();
  const id = deviceId(1);
  const wanted = ['/api/v2/devices', `/api/v2/devices/${id}`, `/api/v2/devices/${id}/location`, `/api/v2/devices/${id}/datapoints`];
  for (const path of Object.keys(counts).filter((p) => p.startsWith('/api/v2/devices'))) expect(wanted).toContain(path);
  expect(counts[`/api/v2/devices/${id}`]).toBeGreaterThanOrEqual(1);
  expect(counts[`/api/v2/devices/${id}/location`]).toBeGreaterThanOrEqual(1);
  expect(counts[`/api/v2/devices/${id}/datapoints`]).toBeGreaterThanOrEqual(1);
});

test('the datapoints of a device that could not be read are retried without losing the rest', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set([`/api/v2/devices/${deviceId(3)}/datapoints`]);
  await page.goto(`/devices/${deviceId(3)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Device 03' })).toBeVisible();
  await expect(page.locator('.loc-path a')).toHaveText(['House', 'Basement', 'Bathroom']);
  await expect(page.getByText('Not available').first()).toBeVisible();
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();

  await set([]);
  await retry.click();
  await expect(rows(page)).toHaveCount(3);
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});

test('a device that could not be read is retried', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set([`/api/v2/devices/${deviceId(1)}`]);
  await page.goto(`/devices/${deviceId(1)}`);
  await expect(page.getByText('Not available').first()).toBeVisible();
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();

  await set([]);
  await retry.click();
  await expect(page.getByRole('heading', { level: 1, name: 'Device 01' })).toBeVisible();
  await expect(page).toHaveTitle('Device 01 · Semantic KNX Viewer');
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});

test('a failed list says so and Retry reads it again', async ({ page, request }) => {
  // "Not available" is no sign of a failure here, rows of a good list have it too.
  await failing(request, ['/api/v2/devices'], ['/fragments/devices']);
  await page.goto('/devices');
  await expect(page.getByRole('button', { name: 'Retry' })).toBeVisible();

  await request.post(`${gateway}/test/reset`);
  await page.waitForTimeout(2500); // a failed read may be repeated after 2 s
  // the page may have reloaded the list by itself in the meantime
  await page.getByRole('button', { name: 'Retry' }).click({ timeout: 3000 }).catch(() => {});
  await expect(rows(page)).toHaveCount(49);
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});

for (const width of [320, 375, 820]) {
  test(`${width} px wide: the list and the detail page do not scroll sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const overflow = () =>
      page.evaluate(() => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)));

    await page.goto('/devices');
    await expect(rows(page)).toHaveCount(49);
    expect(await overflow()).toBeLessThanOrEqual(0);

    await page.goto(`/devices/${deviceId(3)}`);
    await expect(page.getByRole('heading', { level: 1, name: 'Device 03' })).toBeVisible();
    expect(await overflow()).toBeLessThanOrEqual(0);
  });
}
