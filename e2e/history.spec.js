// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The history of a datapoint against the mock gateway (mock-gateway.js): dp-120
// a temperature (12 events in the last 24 hours and older ones 3, 12 and 45
// days ago), dp-1 a switch, dp-5 a text, dp-6 captured under another DPT, dp-4
// without events, dp-130 with 1150 events (two requests, 12 pages of the
// table), dp-129 failing on the second request, dp-128 failing as a whole and
// dp-127 with 2600 events (a chart that is reduced). The viewer runs in
// Europe/Vienna, the browser in UTC.
const { test, expect } = require('@playwright/test');
const { watchConsole } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

const panel = (page) => page.locator('#history');
const rows = (page) => panel(page).locator('.hist-table tbody tr');
const count = (page) => panel(page).locator('.dp-count');
const ranges = (page) => panel(page).getByRole('navigation', { name: 'Range of the history' });

// A moment as the wall clock of Europe/Vienna shows it, as a datetime-local
// input takes it.
const wall = (ms) =>
  new Intl.DateTimeFormat('sv-SE', {
    timeZone: 'Europe/Vienna',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  })
    .format(ms)
    .replace(' ', 'T');

async function historyReads(request, id) {
  const requests = await (await request.get(`${gateway}/test/requests`)).json();
  return requests[`/api/v2/datapoints/${id}/history-events`] ?? 0;
}

async function showRange(page, from, to) {
  await panel(page).locator('#hist-from').fill(from);
  await panel(page).locator('#hist-to').fill(to);
  await panel(page).getByRole('button', { name: 'Show range' }).click();
}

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
  await expect(panel(page)).toContainText('Times are in Europe/Vienna (UTC+01:00). A range may be one calendar month at most.');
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

test('relative dimming is shown in words, older raw numbers as sent', async ({ page }) => {
  await page.goto('/datapoints/dp-70');
  await expect(page.locator('.dp-big')).toHaveText('Brighter');
  await expect(page.locator('.dp-original').first()).toContainText('{"increase":true,"stepCode":1}');
  await expect(rows(page).locator('.dp-value')).toHaveText(['Brighter', 'Stop', 'Darker', '9']);
  await expect(rows(page).nth(2)).toContainText('as sent: {"increase":false,"stepCode":3}');
  await expect(panel(page).locator('.chart-note').first()).toHaveText(/No chart: This type of value has no chart\./);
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

test('a cursor the gateway rejects restarts the read instead of failing it', async ({ page, request }) => {
  await request.post(`${gateway}/test/scenario`, { data: { fail: [], badCursorOnce: true } });
  await page.goto('/datapoints/dp-130?range=7d');
  await expect(count(page)).toHaveText('Showing 1–100 of 1,150 events, newest first');
  await expect(panel(page).locator('.dp-note')).toHaveCount(0);
  expect(await historyReads(request, 'dp-130')).toBeGreaterThanOrEqual(3);
});

test('the ranges of 24 hours, 7 days and a month show older events', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/datapoints/dp-120');
  await expect(ranges(page).getByRole('link', { name: '24 hours' })).toHaveAttribute('aria-current', 'true');
  await expect(ranges(page).locator('[aria-current]')).toHaveCount(1);

  await ranges(page).getByRole('link', { name: '7 days' }).click();
  await expect(page).toHaveURL(/\/datapoints\/dp-120\?range=7d#history$/);
  await expect(count(page)).toHaveText('Showing 1–13 of 13 events, newest first');
  await expect(ranges(page).getByRole('link', { name: '7 days' })).toHaveAttribute('aria-current', 'true');
  await expect(ranges(page).locator('[aria-current]')).toHaveCount(1);
  await expect(panel(page).locator('.hist-chart svg')).toHaveAttribute('aria-label', /Chart of 13 events over the last 7 days/);
  await expect(panel(page).locator('.chart-x-3 span').first()).toHaveText(/^\d{1,2} [A-Z][a-z]{2}\s*\d\d:\d\d$/);
  await expect(panel(page).locator('.hist-table caption')).toHaveText('Events of the last 7 days, newest first');
  await expect(panel(page).locator('.hist-range')).toContainText('(UTC)');

  await ranges(page).getByRole('link', { name: '1 month' }).click();
  await expect(page).toHaveURL(/\/datapoints\/dp-120\?range=1m#history$/);
  await expect(count(page)).toHaveText('Showing 1–14 of 14 events, newest first');
  await expect(panel(page).getByText('Last month', { exact: true })).toBeVisible();
  await expect(rows(page).last()).toContainText(/17\.5\s°C/);

  await ranges(page).getByRole('link', { name: '24 hours' }).click();
  await expect(count(page)).toHaveText('Showing 1–12 of 12 events, newest first');
  expect(problems).toEqual([]);
});

test('a custom range is read in the time zone of the viewer and survives a reload', async ({ page, request }) => {
  const problems = watchConsole(page);
  await page.goto('/datapoints/dp-120');
  const now = Date.now();
  const from = wall(now - 5 * 24 * 3600_000);
  const to = wall(now);
  await showRange(page, from, to);

  await expect(page).toHaveURL(/range=custom/);
  await expect(page).toHaveURL(/#history$/);
  await expect(count(page)).toHaveText('Showing 1–13 of 13 events, newest first');
  await expect(panel(page).getByText('Custom range', { exact: true })).toBeVisible();
  await expect(panel(page).locator('#hist-from')).toHaveValue(from);
  await expect(panel(page).locator('#hist-to')).toHaveValue(to);
  await expect(ranges(page).locator('[aria-current]')).toHaveCount(0);
  await expect(panel(page).locator('.hist-table caption')).toHaveText('Events of the chosen range, newest first');

  // Typing is not interrupted by the reload of the events.
  await panel(page).locator('#hist-from').fill(wall(now - 6 * 24 * 3600_000));
  await page.waitForTimeout(7000);
  await expect(panel(page).locator('#hist-from')).toHaveValue(wall(now - 6 * 24 * 3600_000));
  await expect(count(page)).toHaveText('Showing 1–13 of 13 events, newest first');

  await page.reload();
  await expect(count(page)).toHaveText('Showing 1–13 of 13 events, newest first');
  expect(problems).toEqual([]);

  // A range that ended before the newest events.
  await showRange(page, wall(now - 5 * 24 * 3600_000), wall(now - 2 * 24 * 3600_000));
  await expect(count(page)).toHaveText('Showing 1–1 of 1 event, newest first');
  expect(await historyReads(request, 'dp-120')).toBeGreaterThanOrEqual(2);
});

const rejected = [
  ['the end before the start', '2026-06-02T10:00', '2026-06-01T10:00', /The start must be before the end\./],
  ['more than a month', '2026-01-01T00:00', '2026-03-01T00:00', /longer than one calendar month/],
  ['a time that does not exist at the start of daylight saving time', '2026-03-29T02:30', '2026-03-30T10:00', /Start: 29 Mar 2026, 02:30 does not exist in Europe\/Vienna/],
  ['a time that happens twice at the end of daylight saving time', '2026-10-24T10:00', '2026-10-25T02:30', /End: 25 Oct 2026, 02:30 happens twice in Europe\/Vienna/],
];

for (const [name, from, to, message] of rejected) {
  test(`a custom range with ${name} is rejected and not asked of the gateway`, async ({ page, request }) => {
    await page.goto('/datapoints/dp-120');
    const before = await historyReads(request, 'dp-120');
    await showRange(page, from, to);

    const alert = panel(page).getByRole('alert');
    await expect(alert).toContainText('This range cannot be shown');
    await expect(alert).toContainText(message);
    await expect(panel(page).locator('#hist-from')).toHaveValue(from);
    await expect(panel(page).locator('#hist-to')).toHaveValue(to);
    await expect(panel(page).locator('.hist-table, .hist-chart')).toHaveCount(0);
    await expect(ranges(page).locator('[aria-current]')).toHaveCount(0);
    expect(await historyReads(request, 'dp-120')).toBe(before);

    // The way out is a preset.
    await ranges(page).getByRole('link', { name: '24 hours' }).click();
    await expect(count(page)).toHaveText('Showing 1–12 of 12 events, newest first');
  });
}

test('the chart of many events is reduced, the table is complete', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/datapoints/dp-127');
  // 3 minutes apart: the oldest of 480 falls out of the 24 hours as time passes.
  await expect(count(page)).toHaveText(/^Showing 1–100 of [34]\d\d events, newest first$/);
  await expect(panel(page).locator('[data-chart-reduced]')).toHaveCount(0);

  await ranges(page).getByRole('link', { name: '7 days' }).click();
  await expect(count(page)).toHaveText('Showing 1–100 of 2,600 events, newest first');
  await expect(panel(page).getByText('Page 1 of 26')).toBeVisible();
  const note = panel(page).locator('[data-chart-reduced]');
  await expect(note).toContainText('Reduced: the 2,600 events are drawn as up to 500 time slices.');
  await expect(note).toContainText('The table lists every event.');
  await expect(panel(page).locator('.hist-chart .hist-bars')).toHaveAttribute('d', /^M[\d.]+ [\d.]+V/);
  await expect(panel(page).locator('.hist-chart svg')).toHaveAttribute('aria-label', /Chart of 2,600 events over the last 7 days.*Reduced/);
  await expect(rows(page)).toHaveCount(100);

  await panel(page).getByRole('link', { name: 'Older' }).click();
  await expect(page).toHaveURL(/range=7d/);
  await expect(page).toHaveURL(/hp=2/);
  await expect(page).toHaveURL(/#history$/);
  await expect(count(page)).toHaveText('Showing 101–200 of 2,600 events, newest first');
  await expect(note).toBeVisible();

  await ranges(page).getByRole('link', { name: '24 hours' }).click();
  await expect(count(page)).toHaveText(/^Showing 1–100 of [34]\d\d events, newest first$/);
  expect(problems).toEqual([]);
});

for (const width of [320, 375, 820]) {
  test(`${width} px wide: the history does not scroll sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const overflow = () =>
      page.evaluate(() => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)));

    for (const path of ['dp-120', 'dp-5', 'dp-6', 'dp-120?range=7d', 'dp-127?range=1m', 'dp-120?range=custom&from=2026-01-01T00:00&to=2026-03-01T00:00']) {
      await page.goto(`/datapoints/${path}`);
      await expect(panel(page).locator('.hist-table tbody tr, [role="alert"]').first()).toBeVisible();
      expect(await overflow(), path).toBeLessThanOrEqual(0);
    }
    await page.goto('/datapoints/dp-120?range=7d');
    const box = await panel(page).locator('.chart-plot').boundingBox();
    expect(box.width).toBeGreaterThan(150);
    for (const input of await panel(page).locator('.hist-input').all()) {
      const field = await input.boundingBox();
      expect(field.x + field.width).toBeLessThanOrEqual(width);
    }
  });
}
