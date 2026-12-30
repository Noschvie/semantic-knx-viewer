// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Function list and detail against the mock gateway (mock-gateway.js): 128
// functions, so the list has three pages. Function 001 has dp-1, dp-2 (a
// hostile name) and dp-999, which the datapoint list does not have; Function
// 006 has no datapoints. Function 001 has no location (null, as at the
// gateway); Function 002 sits in the first "Pantry".
const { test, expect } = require('@playwright/test');
const { watchConsole, nav } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

const functionId = (n) => `f0000000-${String(n).padStart(4, '0')}-4000-8000-${String(n).padStart(12, '0')}`;
const rows = (page) => page.locator('.dp-table tbody tr');
const search = async (page, text) => {
  await page.getByRole('searchbox', { name: 'Search functions' }).fill(text);
  await Promise.all([
    page.waitForURL((url) => url.searchParams.get('q') === text),
    page.getByRole('button', { name: 'Search' }).click(),
  ]);
};

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
  // The viewer may hold a failed datapoint list from an earlier test; the
  // detail page resolves its datapoints in it.
  await expect
    .poll(async () => {
      const html = await (await request.get('/fragments/datapoints?force=1')).text();
      return /dp-count/.test(html) && !/could not be refreshed|Not available/.test(html);
    }, { timeout: 30_000, intervals: [1000] })
    .toBe(true);
});

test('the list pages through all functions and the search finds by name and internal ID', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await nav(page, 'Functions').click();
  await expect(page).toHaveURL('/functions');
  await expect(page.getByRole('heading', { level: 1, name: 'Functions' })).toBeVisible();
  await expect(rows(page)).toHaveCount(50);
  await expect(page.locator('.dp-count')).toHaveText('Showing 1–50 of 128 functions');
  await expect(page.getByText('Page 1 of 3')).toBeVisible();
  await expect(rows(page).first()).toContainText('Function 001');
  await expect(rows(page).first()).toContainText('F-100');
  await expect(rows(page).first().locator('td').first()).toHaveText('3');

  await page.getByRole('link', { name: 'Next' }).click();
  await expect(page).toHaveURL(/\/functions\?page=2$/);
  await expect(page.locator('.dp-count')).toHaveText('Showing 51–100 of 128 functions');
  await page.goto('/functions?page=3');
  await expect(rows(page)).toHaveCount(28);

  await search(page, 'function 07');
  await expect(page.locator('.dp-count')).toHaveText('Showing 1–10 of 10 matches');
  await search(page, 'F-227');
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText('Function 128');
  await search(page, 'zzz-nothing');
  await expect(page.getByText('No functions match “zzz-nothing”.')).toBeVisible();
  expect(problems).toEqual([]);
});

test('the detail page shows properties, the resolved datapoints and the missing location', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/functions?q=function+001');
  await rows(page).first().locator('th a').click();
  await expect(page).toHaveURL(`/functions/${functionId(1)}?q=function+001`);
  await expect(page.getByRole('heading', { level: 1, name: 'Function 001' })).toBeVisible();
  await expect(page).toHaveTitle('Function 001 · Semantic KNX Viewer');

  const facts = page.locator('.facts');
  await expect(facts).toContainText(functionId(1));
  await expect(facts).toContainText('F-100');

  await expect(page.getByText('3 datapoints listed by the gateway.')).toBeVisible();
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).nth(0)).toContainText('Living room light');
  await expect(rows(page).nth(0)).toContainText('1/1/1');
  await expect(rows(page).nth(0)).toContainText('1.001');
  // gateway text is shown as text
  await expect(rows(page).nth(1).locator('th a')).toHaveText('<b>Hostile</b> name');
  // not in the datapoint list: the delivered title, no link
  await expect(rows(page).nth(2)).toContainText('Not in the datapoint list');
  await expect(rows(page).nth(2)).toContainText('GA-999');
  await expect(rows(page).nth(2).locator('a')).toHaveCount(0);
  await expect(page.getByText('Assignment not available')).toBeVisible();

  const crumbs = page.getByRole('navigation', { name: 'Breadcrumb' });
  await expect(crumbs).toContainText('Function 001');
  await expect(crumbs.getByRole('link', { name: 'Functions' })).toHaveAttribute('href', '/functions?q=function+001');

  await rows(page).first().locator('th a').click();
  await expect(page).toHaveURL('/datapoints/dp-1');
  await page.goBack();
  await crumbs.getByRole('link', { name: 'Functions' }).click();
  await expect(page).toHaveURL('/functions?q=function+001');
  await expect(page.getByRole('searchbox', { name: 'Search functions' })).toHaveValue('function 001');
  expect(problems).toEqual([]);
});

test('a function without datapoints says so', async ({ page }) => {
  await page.goto(`/functions/${functionId(6)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Function 006' })).toBeVisible();
  await expect(page.getByText('The gateway lists no datapoints for this function.')).toBeVisible();
});

test('a function with a location links its path', async ({ page }) => {
  await page.goto(`/functions/${functionId(2)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Function 002' })).toBeVisible();
  await expect(page.locator('.loc-path a')).toHaveText(['House', 'Ground floor', 'Pantry']);
  await expect(page.getByText('Assignment not available')).toHaveCount(0);
  await page.locator('.loc-path a').last().click();
  await expect(page).toHaveURL('/locations/10c00000-0005-4000-8000-000000000005');
});

test('an unknown function is a 404 with a way back', async ({ page }) => {
  const response = await page.goto('/functions/does-not-exist?q=function');
  expect(response.status()).toBe(404);
  await expect(page.getByRole('heading', { level: 1, name: 'Function not found' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to the functions' }).click();
  await expect(page).toHaveURL(/\/functions\?q=function$/);
});

test('only the standard routes of a function are read', async ({ page, request }) => {
  await page.goto(`/functions/${functionId(1)}`);
  await expect(rows(page)).toHaveCount(3);
  const counts = await (await request.get(`${gateway}/test/requests`)).json();
  const id = functionId(1);
  const wanted = [`/api/v2/functions/${id}`, `/api/v2/functions/${id}/datapoints`, `/api/v2/functions/${id}/location`];
  for (const path of Object.keys(counts).filter((p) => p.startsWith('/api/v2/functions/'))) expect(wanted).toContain(path);
  expect(counts[`/api/v2/functions/${id}/datapoints`]).toBeGreaterThanOrEqual(1);
});

test('the datapoints of a function that could not be read are retried without losing the rest', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set([`/api/v2/functions/${functionId(1)}/datapoints`]);
  await page.goto(`/functions/${functionId(1)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Function 001' })).toBeVisible();
  await expect(page.getByText('Not available').first()).toBeVisible();
  await expect(page.getByText('Assignment not available')).toBeVisible();
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();

  await set([]);
  await retry.click();
  await expect(rows(page)).toHaveCount(3);
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});

test('a failed list says so and Retry reads it again', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set(['/api/v2/functions']);
  await expect
    .poll(async () => {
      const html = await (await request.get('/fragments/functions?force=1')).text();
      return /could not be refreshed|Not available/.test(html);
    }, { timeout: 20_000, intervals: [1000] })
    .toBe(true);
  await page.goto('/functions');
  await expect(page.getByText(/could not be refreshed|Not available/)).toBeVisible();

  await set([]);
  await page.waitForTimeout(2500); // a failed read may be repeated after 2 s
  await page.getByRole('button', { name: 'Retry' }).click();
  await expect(rows(page)).toHaveCount(50);
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});

for (const width of [320, 375, 820]) {
  test(`${width} px wide: the list and the detail page do not scroll sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const overflow = () =>
      page.evaluate(() => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)));

    await page.goto('/functions');
    await expect(rows(page)).toHaveCount(50);
    expect(await overflow()).toBeLessThanOrEqual(0);

    await page.goto(`/functions/${functionId(1)}`);
    await expect(rows(page)).toHaveCount(3);
    expect(await overflow()).toBeLessThanOrEqual(0);
  });
}
