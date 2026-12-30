// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Overview and Service against the mock gateway (mock-gateway.js).
const { test, expect } = require('@playwright/test');
const { watchConsole } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

async function scenario(request, body = {}) {
  const response = await request.post(`${gateway}/test/scenario`, { data: body });
  expect(response.ok()).toBeTruthy();
}

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

// The day of the viewer's time zone as the day table writes it ("Mon 2 Jan 2026").
function viennaDay(offsetDays) {
  const date = new Date(Date.now() + offsetDays * 86_400_000);
  const parts = Object.fromEntries(
    new Intl.DateTimeFormat('en-GB', {
      timeZone: 'Europe/Vienna', weekday: 'short', day: 'numeric', month: 'short', year: 'numeric',
    }).formatToParts(date).map((p) => [p.type, p.value]),
  );
  return `${parts.weekday} ${parts.day} ${parts.month} ${parts.year}`;
}

test('Overview shows tiles, both charts as SVG with a table, and the top five', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible();

  const tiles = page.locator('.tiles .tile');
  await expect(tiles.filter({ hasText: 'Gateway' })).toContainText('Degraded');
  await expect(tiles.filter({ hasText: 'Datapoints' })).toContainText('437 / 438');
  await expect(tiles.filter({ hasText: 'Database' })).toContainText('128 MB');
  await expect(tiles.filter({ hasText: 'Events · 24 h' })).toContainText(/\d/);
  await expect(tiles.locator('.tile-label')).toHaveText(['Gateway', 'Datapoints', 'Events · 24 h', 'Database']);

  // the status bar says the same as the Gateway tile
  const bar = page.getByRole('contentinfo', { name: 'Status' });
  await expect(bar).toContainText('Gateway');
  await expect(bar.locator('.status-gateway .status-detail')).toHaveText('Degraded');
  await expect(bar.locator('.status-db .status-detail')).toHaveText('OK');

  await expect(page.locator('#hourly-heading')).toHaveText('Events per hour');
  await expect(page.getByRole('img', { name: /Events per hour over the last 24 hours/ })).toBeVisible();
  await expect(page.getByRole('img', { name: /Events per day over the last 31 days/ })).toBeVisible();
  await expect(page.locator('.chart-svg rect.bar.partial')).toHaveCount(2);

  // the table opens and has one row per bar
  const table = page.locator('#hourly-table');
  await expect(table.locator('tbody tr')).toHaveCount(24);
  await expect(table.locator('table')).toBeHidden();
  await table.locator('summary').click();
  await expect(table.locator('table')).toBeVisible();

  const rows = page.locator('.top-row');
  await expect(rows).toHaveCount(5);
  await expect(rows.nth(0).getByRole('link', { name: 'Living room light' })).toHaveAttribute('href', '/datapoints/dp-1');
  // gateway text is text, not markup; a datapoint without id has no link
  await expect(rows.nth(1)).toContainText('<b>Hostile</b> name');
  await expect(rows.nth(2).getByRole('link')).toHaveCount(0);
  await expect(rows.nth(2)).toContainText('no value');
  expect(problems).toEqual([]);
});

// Days are cut at midnight of the viewer's time zone, not at UTC: the mock puts
// one burst in the first local hour of every day.
test('the day chart counts local days', async ({ page }) => {
  await page.goto('/');
  const days = page.locator('#daily-table tbody tr');
  await expect(days).toHaveCount(31);
  const yesterday = days.filter({ hasText: viennaDay(-1) });
  await expect(yesterday).toHaveCount(1);
  await expect(yesterday.locator('td.num')).toHaveText('7');
  const today = days.last();
  await expect(today).toContainText(viennaDay(0));
  await expect(today).toContainText('partial');
  // the mock's oldest event is 40 days old: all 31 days have data
  await expect(days.filter({ hasText: 'no data' })).toHaveCount(0);
});

test('a failed figure stands alone and Retry fetches it again', async ({ page, request }) => {
  await scenario(request, { fail: ['/api/v2/stats/top-active', '/api/v2/stats'] });
  // The viewer may still hold good values from the tests before: ask it to
  // retrieve again until the failure has arrived (at most one cache period).
  await expect
    .poll(async () => {
      const html = await (await request.get('/fragments/overview?force=1')).text();
      return html.includes('top-panel') && (html.match(/Not available/g) ?? []).length;
    }, { timeout: 20_000, intervals: [1000] })
    .toBeGreaterThanOrEqual(2);
  await page.goto('/');

  const top = page.locator('.top-panel');
  await expect(top).toContainText('Not available');
  await expect(top.getByRole('button', { name: 'Retry' })).toBeVisible();
  await expect(page.locator('.tile', { hasText: 'Database' })).toContainText('Not available');
  // the other figures keep their values; nothing shows a made-up 0
  await expect(page.locator('.tile', { hasText: 'Events · 24 h' })).toContainText(/\d/);
  await expect(page.locator('.tile', { hasText: 'Events · 24 h' })).not.toContainText('Not available');
  await expect(page.locator('#hourly-heading')).toBeVisible();
  await expect(page.locator('.tile-value', { hasText: /^0$/ })).toHaveCount(0);

  await scenario(request);
  await page.waitForTimeout(2500); // a failed retrieval may be repeated after 2 s
  await top.getByRole('button', { name: 'Retry' }).click();
  await expect(page.locator('.top-row')).toHaveCount(5);
  await expect(page.locator('.tile', { hasText: 'Database' })).toContainText('128 MB');
  await expect(page.getByText('Not available')).toHaveCount(0);
});

// A Retry pressed while a reload on the timer is still running aborts that
// reload and is sent at once (it renews the idle timeout of the session), and
// the keyboard focus stays on Retry. A second Retry while the first is still
// in flight sends nothing more.
test('Retry during a slow reload is sent at once and keeps the focus', async ({ page, request }) => {
  await scenario(request, { fail: ['/api/v2/stats/top-active'] });
  await expect
    .poll(async () => (await (await request.get('/fragments/overview?force=1')).text()).includes('Not available'),
      { timeout: 20_000, intervals: [1000] })
    .toBe(true);

  // Hold every reload on the timer for 8 s, longer than the test waits, and
  // every Retry for 1.5 s, so a second press finds the first in flight.
  let held = 0;
  const aborted = [];
  await page.route('**/fragments/overview*', async (route) => {
    if (route.request().headers()['x-viewer-poll'] !== '1') {
      await new Promise((resolve) => setTimeout(resolve, 1500));
      return route.continue();
    }
    held++;
    await new Promise((resolve) => setTimeout(resolve, 8000));
    await route.continue().catch(() => {}); // the page may have aborted it
  });
  page.on('requestfailed', (r) => {
    if (r.url().includes('/fragments/overview')) aborted.push(r.url());
  });
  const retries = [];
  page.on('request', (r) => {
    if (r.url().includes('/fragments/overview?force=1')) retries.push(Date.now());
  });

  await page.goto('/');
  const retry = page.locator('.top-panel').getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();
  await expect.poll(() => held, { timeout: 15_000 }).toBe(1); // a reload is in flight

  await retry.focus();
  const pressed = Date.now();
  await page.keyboard.press('Enter');
  await expect.poll(() => retries.length, { timeout: 2_000 }).toBe(1);
  expect(retries[0] - pressed).toBeLessThan(1_000);
  await expect.poll(() => aborted.length).toBe(1);
  await page.keyboard.press('Enter'); // the first Retry is still held
  await page.waitForTimeout(2500); // the first Retry has been answered
  expect(retries).toHaveLength(1);
  expect(aborted).toHaveLength(1);
  await expect(page.locator('.top-panel')).toContainText('Not available');
  await expect(page.locator('.top-panel').getByRole('button', { name: 'Retry' })).toBeFocused();
});

test('the page reloads itself while visible, keeps an open table and stops while hidden', async ({ page }) => {
  const fragments = [];
  page.on('request', (r) => {
    if (r.url().includes('/fragments/overview')) fragments.push(r.url());
  });
  await page.goto('/');
  const table = page.locator('#daily-table');
  await table.locator('summary').click();
  await table.locator('summary').focus();
  await expect(table).toHaveAttribute('open', '');

  await expect.poll(() => fragments.length, { timeout: 15_000 }).toBeGreaterThan(0);
  await expect(table).toHaveAttribute('open', '');
  await expect(table.locator('summary')).toBeFocused();

  const hide = (hidden) =>
    page.evaluate((value) => {
      Object.defineProperty(document, 'hidden', { configurable: true, get: () => value });
      document.dispatchEvent(new Event('visibilitychange'));
    }, hidden);
  await hide(true);
  await page.waitForTimeout(500);
  const before = fragments.length;
  await page.waitForTimeout(7000); // longer than the 5 s poll interval
  expect(fragments.length).toBe(before);
  await hide(false);
  await expect.poll(() => fragments.length).toBeGreaterThan(before);
});

test('Service lists the checks and the facts', async ({ page }) => {
  await page.goto('/service');
  await expect(page.getByRole('heading', { level: 1, name: 'Service' })).toBeVisible();
  const checks = page.locator('.check');
  await expect(checks.filter({ hasText: 'knx' })).toContainText('Error');
  await expect(checks.filter({ hasText: 'knx' })).toContainText('tunnel disconnected');
  await expect(checks.filter({ hasText: 'database' })).toContainText('OK');
  await expect(page.locator('.facts')).toContainText('2026.12.18');
  // the gateway segment of the status bar leads here from every page
  await page.goto('/');
  await page.getByRole('contentinfo', { name: 'Status' }).getByRole('link', { name: /Gateway/ }).click();
  await expect(page).toHaveURL('/service');
});

for (const width of [320, 375, 820]) {
  test(`${width} px wide: the overview with data does not scroll sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/');
    await expect(page.locator('.top-row')).toHaveCount(5);
    await page.locator('#hourly-table summary').click();
    const overflow = await page.evaluate(
      () => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)),
    );
    expect(overflow).toBeLessThanOrEqual(0);
    // A long value wraps inside its row and leaves room for the name.
    const rows = await page.locator('.top-row').evaluateAll((els) =>
      els.map((row) => {
        const box = row.getBoundingClientRect();
        const value = row.querySelector('.top-value')?.getBoundingClientRect();
        return { right: value ? value.right - box.right : 0, name: (box.width - (value?.width ?? 0)) / box.width };
      }),
    );
    for (const row of rows) {
      expect(row.right).toBeLessThanOrEqual(1);
      expect(row.name).toBeGreaterThanOrEqual(0.5); // share of the row
    }
  });
}

// Wide: the Gateway tile and the health checks share a row from 56.25rem
// (900 px) on. Narrower: they are stacked, and on phones each check keeps
// name and state on one line with the detail below.
test('Service puts status and checks side by side on wide screens', async ({ page }) => {
  const tile = page.locator('.service-top .tile');
  const checks = page.locator('.service-top .panel');
  const sideBySide = async () => {
    const t = await tile.boundingBox();
    const c = await checks.boundingBox();
    return Math.abs(t.y - c.y) < 2 && c.x > t.x + t.width;
  };

  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/service');
  await expect(page.locator('.check')).toHaveCount(5);
  expect(await sideBySide()).toBe(true);
  const t = await tile.boundingBox();
  const c = await checks.boundingBox();
  expect(t.width).toBeLessThan(c.width);

  // Around the breakpoint.
  await page.setViewportSize({ width: 905, height: 900 });
  expect(await sideBySide()).toBe(true);
  await page.setViewportSize({ width: 895, height: 900 });
  expect(await sideBySide()).toBe(false);
  expect((await checks.boundingBox()).y).toBeGreaterThan((await tile.boundingBox()).y + (await tile.boundingBox()).height);

  await page.setViewportSize({ width: 390, height: 900 });
  expect((await checks.boundingBox()).y).toBeGreaterThan((await tile.boundingBox()).y + (await tile.boundingBox()).height);
  for (const row of await page.locator('.check').all()) {
    const name = await row.locator('.check-name').boundingBox();
    const state = await row.locator('.check-state').boundingBox();
    const detail = await row.locator('.check-detail').boundingBox();
    expect(Math.abs(name.y - state.y)).toBeLessThan(4);
    expect(state.x).toBeGreaterThan(name.x + name.width);
    // The detail sits below the name, starting where the name starts.
    expect(detail.y).toBeGreaterThan(name.y + name.height - 1);
    expect(Math.abs(detail.x - name.x)).toBeLessThan(2);
  }
});
