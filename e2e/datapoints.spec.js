// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Datapoint list and detail against the mock gateway (mock-gateway.js): 130
// datapoints, so the list has three pages. dp-3 has no state, dp-6 was
// captured under another DPT, dp-120 is found only beyond the first page.
const { test, expect } = require('@playwright/test');
const { watchConsole } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

const rows = (page) => page.locator('.dp-table tbody tr');
// Waits until the result page of this search has loaded: the page before
// may already meet the next assertion (one row after "kitchen" and after
// "2/0/1"), and typing into a page that is being replaced loses the text.
const search = async (page, text) => {
  await page.getByRole('searchbox', { name: 'Search datapoints' }).fill(text);
  await Promise.all([
    page.waitForURL((url) => url.searchParams.get('q') === text),
    page.getByRole('button', { name: 'Search' }).click(),
  ]);
};

test('the list pages through all datapoints and the search finds one beyond the first page', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/datapoints');
  await expect(page.getByRole('heading', { level: 1, name: 'Datapoints' })).toBeVisible();
  await expect(rows(page)).toHaveCount(50);
  await expect(page.locator('.dp-count')).toHaveText('Showing 1–50 of 130 datapoints');
  await expect(page.getByText('Page 1 of 3')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Kitchen temperature' })).toHaveCount(0);

  await page.getByRole('link', { name: 'Next' }).click();
  await expect(page).toHaveURL(/\/datapoints\?page=2$/);
  await expect(page.locator('.dp-count')).toHaveText('Showing 51–100 of 130 datapoints');

  await search(page, 'kitchen');
  await expect(page).toHaveURL(/\/datapoints\?q=kitchen$/);
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText('Kitchen temperature');
  await expect(rows(page).first()).toContainText(/21\.4\s°C/);
  await expect(rows(page).first()).toContainText('2/0/1');
  await expect(rows(page).first()).toContainText('9.001');

  // case-insensitive, also over the group address
  await search(page, '2/0/1');
  await expect(rows(page)).toHaveCount(1);
  await search(page, 'zzz-nothing');
  await expect(page.getByText('No datapoints match “zzz-nothing”.')).toBeVisible();
  expect(problems).toEqual([]);
});

test('the detail page leads back to the list as the user left it', async ({ page }) => {
  await page.goto('/datapoints?page=2');
  const first = rows(page).first().locator('th a');
  const name = (await first.textContent()).trim();
  await first.click();
  await expect(page).toHaveURL(/\/datapoints\/dp-\d+\?page=2$/);
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();

  await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Datapoints' }).click();
  await expect(page).toHaveURL(/\/datapoints\?page=2$/);
  await expect(page.locator('.dp-count')).toHaveText('Showing 51–100 of 130 datapoints');

  // the back button does the same
  await rows(page).first().locator('th a').click();
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(/\/datapoints\?page=2$/);
  await expect(page.locator('.dp-count')).toHaveText('Showing 51–100 of 130 datapoints');
});

test('the detail page shows value, properties and the semantic context', async ({ page }) => {
  await page.goto('/datapoints/dp-120');
  await expect(page.getByRole('heading', { level: 1, name: 'Kitchen temperature' })).toBeVisible();
  await expect(page.locator('.dp-big')).toHaveText(/21\.4\s°C/);
  await expect(page.getByText('Value as sent by the gateway:')).toBeVisible();
  const facts = page.locator('.facts').first();
  await expect(facts).toContainText('dp-120');
  await expect(facts).toContainText('GA-120');
  await expect(facts).toContainText('2/0/1');
  // dp-120 has no device (null at the gateway), but functions
  await expect(page.getByText('Assignment not available')).toHaveCount(1);
  await expect(page.locator('.loc-list a[href^="/functions/"]').first()).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText('Datapoints');
  await expect(page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Datapoints' })).toHaveAttribute('href', '/datapoints');
});

test('the semantic context links the device and the functions of a datapoint', async ({ page, request }) => {
  await page.goto('/datapoints/dp-1');
  const device = page.locator('.loc-list a[href^="/devices/"]');
  await expect(device).toHaveText('Device 01');
  await expect(page.locator('.loc-list a[href^="/functions/"]').first()).toBeVisible();
  await expect(page.getByText('the one with the lowest individual address')).toBeVisible();
  await expect(page.getByText('Assignment not available')).toHaveCount(0);
  const counts = await (await request.get(`${gateway}/test/requests`)).json();
  expect(counts['/api/v2/datapoints/dp-1/device']).toBeGreaterThanOrEqual(1);
  expect(counts['/api/v2/datapoints/dp-1/functions']).toBeGreaterThanOrEqual(1);

  await device.click();
  await expect(page.getByRole('heading', { level: 1, name: 'Device 01' })).toBeVisible();
});

test('a relation that fails leaves the rest of the datapoint page usable', async ({ page, request }) => {
  await request.post(`${gateway}/test/scenario`, { data: { fail: ['/api/v2/datapoints/dp-1/device'] } });
  await page.goto('/datapoints/dp-1');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(page.getByText('The device could not be read.')).toBeVisible();
  await expect(page.locator('.loc-list a[href^="/functions/"]').first()).toBeVisible();
});

test('a datapoint without state has no value, not 0 and not offline', async ({ page }) => {
  await page.goto('/datapoints/dp-3');
  await expect(page.locator('.dp-big')).toHaveText('No current value');
  await expect(page.getByText('The gateway has no state for this datapoint yet.')).toBeVisible();
  await expect(page.locator('.dp-big')).not.toContainText('0');

  await page.goto('/datapoints?q=No+state');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText('No current value');
});

test('relative dimming is shown in words', async ({ page }) => {
  await page.goto('/datapoints?q=Bedroom+dimming');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first().locator('.dp-value')).toHaveText('Brighter');
});

test('a value captured under another DPT is shown as received with a note', async ({ page }) => {
  await page.goto('/datapoints/dp-6');
  await expect(page.locator('.dp-big')).toHaveText('1');
  await expect(page.getByText(/captured as DPT 1\.018/)).toBeVisible();
  await page.goto('/datapoints?q=hallway+motion');
  await expect(rows(page).first()).toContainText('DPT changed');
});

test('gateway text is shown as text', async ({ page }) => {
  await page.goto('/datapoints?q=hostile');
  await expect(rows(page).first().locator('th a')).toHaveText('<b>Hostile</b> name');
  await rows(page).first().locator('th a').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('<b>Hostile</b> name');
});

test('an unknown datapoint is a 404 with a way back', async ({ page }) => {
  const response = await page.goto('/datapoints/does-not-exist?q=hall');
  expect(response.status()).toBe(404);
  await expect(page.getByRole('heading', { level: 1, name: 'Datapoint not found' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to the datapoints' }).click();
  await expect(page).toHaveURL(/\/datapoints\?q=hall$/);
});

test('a detail page that opened with a failed read is named once the read succeeds', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set(['/api/v2/datapoints/dp-120']);
  await page.goto('/datapoints/dp-120');
  await expect(page.getByRole('heading', { level: 1, name: 'Datapoint' })).toBeVisible();

  await set([]);
  // The next reload (POLL_INTERVAL 5s) brings the name into heading,
  // breadcrumb and document title.
  await expect(page.getByRole('heading', { level: 1, name: 'Kitchen temperature' })).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toContainText('Kitchen temperature');
  await expect(page).toHaveTitle('Kitchen temperature · Semantic KNX Viewer');
  await expect(page.locator('#dp-heading')).toHaveCount(1);
});

test('a datapoint opened by group address moves to its resource ID', async ({ page }) => {
  await page.goto('/datapoints/' + encodeURIComponent('2/0/1') + '?q=kitchen');
  await expect(page).toHaveURL(/\/datapoints\/dp-120\?q=kitchen$/);
  await expect(page.getByRole('heading', { level: 1, name: 'Kitchen temperature' })).toBeVisible();
});

test('a failed list says so and Retry reads it again', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set(['/api/v2/datapoints']);
  // The viewer may hold a good list from the tests before: force a new read
  // until the failure has arrived.
  await expect
    .poll(async () => {
      const html = await (await request.get('/fragments/datapoints?force=1')).text();
      return /could not be refreshed|Not available/.test(html);
    }, { timeout: 20_000, intervals: [1000] })
    .toBe(true);
  await page.goto('/datapoints');
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();
  await expect(page.getByText(/could not be refreshed|Not available/)).toBeVisible();

  await set([]);
  await page.waitForTimeout(2500); // a failed read may be repeated after 2 s
  await retry.click();
  await expect(rows(page)).toHaveCount(50);
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});

for (const width of [320, 375, 820]) {
  test(`${width} px wide: the list and the detail page do not scroll sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const overflow = () =>
      page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);

    await page.goto('/datapoints?q=cellar');
    await expect(rows(page)).toHaveCount(1);
    await expect(rows(page).first()).toContainText('Ventilation-stage-three');
    expect(await overflow()).toBeLessThanOrEqual(0);

    await page.goto('/datapoints/dp-5');
    await expect(page.locator('.dp-big')).toContainText('Ventilation-stage-three');
    expect(await overflow()).toBeLessThanOrEqual(0);
  });
}
