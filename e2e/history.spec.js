// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The history of a datapoint (last 24 hours) against the mock gateway
// (mock-gateway.js): dp-120 a temperature, dp-1 a switch, dp-5 a text, dp-6
// captured under another DPT, dp-4 without events, dp-130 with 1150 events
// (two requests, 12 pages of the table), dp-129 failing on the second request
// and dp-128 failing as a whole.
const { test, expect } = require('@playwright/test');
const { watchConsole } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

const panel = (page) => page.locator('#history');
const rows = (page) => panel(page).locator('.hist-table tbody tr');
const count = (page) => panel(page).locator('.dp-count');

test('a temperature is drawn as a step chart and listed newest first', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/datapoints/dp-120');
  await expect(panel(page).getByRole('heading', { level: 2, name: 'History' })).toBeVisible();
  await expect(count(page)).toHaveText('Showing 1–12 of 12 events, newest first');
  await expect(rows(page)).toHaveCount(12);
  await expect(rows(page).first()).toContainText(/21\.4\s°C/);
  await expect(rows(page).first()).toContainText('2/0/1');
  await expect(rows(page).first()).toContainText('9.001');
  await expect(rows(page).nth(1)).toContainText(/22\s°C/);

  const chart = panel(page).locator('.hist-chart');
  await expect(chart).toBeVisible();
  await expect(chart.locator('svg')).toHaveAttribute('aria-label', /Chart of 12 events over the last 24 hours, values from 19\.5 °C to 23\.1 °C/);
  await expect(chart.locator('.hist-line')).toHaveAttribute('d', /^M[\d.]+ [\d.]+H/);
  expect((await chart.locator('.hist-dots').boundingBox()).height).toBeGreaterThan(20);
  await expect(chart.locator('.chart-y')).toContainText('23.1 °C');
  await expect(chart.locator('.chart-y')).toContainText('19.5 °C');
  await expect(chart.locator('.chart-x-3 span').first()).toHaveText(/^\d\d:\d\d$/);
  await expect(panel(page)).toContainText('The line holds a value until the next event');
  await expect(panel(page)).toContainText(/Events as of/);
  await expect(panel(page).getByRole('button', { name: 'Refresh' })).toBeVisible();
  expect(problems).toEqual([]);
});

test('a switch is drawn between Off and On', async ({ page }) => {
  await page.goto('/datapoints/dp-1');
  const chart = panel(page).locator('.hist-chart');
  await expect(chart.locator('.chart-y')).toHaveText(/On\s*Off/);
  await expect(chart.locator('svg')).toHaveAttribute('aria-label', /switching between Off and On/);
  await expect(count(page)).toHaveText('Showing 1–6 of 6 events, newest first');
  await expect(rows(page).first()).toContainText('On');
  await expect(rows(page).first()).toContainText('as sent: true');
});

test('a text has a table and says why there is no chart', async ({ page }) => {
  await page.goto('/datapoints/dp-5');
  await expect(panel(page).locator('.chart-note').first()).toHaveText(/No chart: This type of value has no chart\./);
  await expect(panel(page).locator('.hist-chart')).toHaveCount(0);
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).first()).toContainText('Ventilation-stage-three');
});

test('events under another DPT are shown as received and not drawn', async ({ page }) => {
  await page.goto('/datapoints/dp-6');
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).first().locator('.dp-flag')).toHaveText('DPT changed');
  await expect(rows(page).first()).toContainText('1.018');
  await expect(rows(page).first()).not.toContainText(/\b(On|Off|Closed|Open)\b/);
  await expect(panel(page)).toContainText('3 events were captured under another DPT than the current one (1.001)');
  await expect(panel(page)).toContainText('No chart: The DPT of the datapoint changed within this range');
  await expect(panel(page).locator('.hist-chart')).toHaveCount(0);
});

test('no events is said only after a complete read', async ({ page }) => {
  await page.goto('/datapoints/dp-4');
  await expect(panel(page).getByText('No events in this time range.')).toBeVisible();
  await expect(panel(page).locator('.hist-chart, .hist-table')).toHaveCount(0);
});

test('the table pages through 1150 events and a reload stays on the page', async ({ page }) => {
  await page.goto('/datapoints/dp-130');
  await expect(count(page)).toHaveText('Showing 1–100 of 1,150 events, newest first');
  await expect(panel(page).getByText('Page 1 of 12')).toBeVisible();
  await expect(rows(page)).toHaveCount(100);
  await expect(panel(page).locator('.hist-chart')).toBeVisible();
  await expect(panel(page).getByText('Newer', { exact: true })).toHaveAttribute('aria-disabled', 'true');

  await panel(page).getByRole('link', { name: 'Older' }).click();
  await expect(page).toHaveURL(/\/datapoints\/dp-130\?hp=2#history$/);
  await expect(count(page)).toHaveText('Showing 101–200 of 1,150 events, newest first');
  await expect(page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Datapoints' })).toHaveAttribute('href', '/datapoints');

  // The live part reloads every 5 s; it keeps the page.
  await page.waitForTimeout(7000);
  await expect(count(page)).toHaveText('Showing 101–200 of 1,150 events, newest first');
  await page.reload();
  await expect(count(page)).toHaveText('Showing 101–200 of 1,150 events, newest first');
});

test('a failed history stays inside its panel and Retry reads it again', async ({ page, request }) => {
  await request.post(`${gateway}/test/scenario`, { data: { fail: ['/api/v2/datapoints/dp-128/history-events'] } });
  await page.goto('/datapoints/dp-128');
  await expect(page.locator('.dp-big')).toBeVisible();
  await expect(panel(page).getByText('Not available')).toBeVisible();
  await expect(panel(page).getByText('No events')).toHaveCount(0);
  const retry = panel(page).getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();

  await request.post(`${gateway}/test/scenario`, { data: { fail: [] } });
  await page.waitForTimeout(2500); // a failed read may be repeated after 2 s
  await retry.click();
  await expect(count(page)).toHaveText('Showing 1–3 of 3 events, newest first');
  await expect(panel(page).locator('.hist-chart')).toBeVisible();
});

test('a history that fails after the first request says it is incomplete', async ({ page, request }) => {
  await request.post(`${gateway}/test/scenario`, { data: { fail: [], failCursor: true } });
  await page.goto('/datapoints/dp-129');
  const note = panel(page).locator('.dp-note');
  await expect(note).toContainText('The history is possibly incomplete');
  await expect(note).toContainText('Only 1,000 events could be read.');
  await expect(count(page)).toHaveText('Showing 1–100 of 1,000 events, newest first read so far');
  await expect(panel(page).getByText('No events')).toHaveCount(0);

  await request.post(`${gateway}/test/scenario`, { data: { fail: [] } });
  await page.waitForTimeout(2500);
  await note.getByRole('button', { name: 'Retry' }).click();
  await expect(count(page)).toHaveText('Showing 1–100 of 1,150 events, newest first');
  await expect(panel(page).locator('.dp-note')).toHaveCount(0);
});

for (const width of [320, 375, 820]) {
  test(`${width} px wide: the history does not scroll sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const overflow = () =>
      page.evaluate(() => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth);

    for (const id of ['dp-120', 'dp-5', 'dp-6']) {
      await page.goto(`/datapoints/${id}`);
      await expect(rows(page).first()).toBeVisible();
      expect(await overflow(), id).toBeLessThanOrEqual(0);
    }
    await page.goto('/datapoints/dp-120');
    const box = await panel(page).locator('.chart-plot').boundingBox();
    expect(box.width).toBeGreaterThan(150);
  });
}
