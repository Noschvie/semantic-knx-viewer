// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The main flows with the keyboard alone (K7): Tab, Shift+Tab, Enter and
// Space reach and operate every control, and every control that gets the
// focus shows it. The contrast of the focus ring is measured in
// contrast.spec.js.
const { test, expect } = require('@playwright/test');
const { emit, watchConsole } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

// Presses Tab until the target has the focus (at most `limit` times) and
// checks that it draws a focus indicator.
async function tabTo(page, target, limit = 60) {
  for (let i = 0; i < limit; i++) {
    await page.keyboard.press('Tab');
    const focused = await target.evaluate((el) => el === document.activeElement).catch(() => false);
    if (focused) {
      const outline = await target.evaluate((el) => {
        const cs = getComputedStyle(el);
        return { style: cs.outlineStyle, width: parseFloat(cs.outlineWidth) };
      });
      expect(outline.style, 'focus indicator').not.toBe('none');
      expect(outline.width, 'focus indicator').toBeGreaterThanOrEqual(2);
      return;
    }
  }
  throw new Error(`Tab did not reach ${target} within ${limit} stops`);
}

test('the navigation, the list, the search and a datapoint work with the keyboard', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await expect(page.locator('.tile').first()).toBeVisible();

  const main = page.getByRole('navigation', { name: 'Main' }).first();
  await tabTo(page, main.getByRole('link', { name: 'Datapoints', exact: true }));
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: 'Datapoints' })).toBeVisible();

  // typing in the search field and Enter submit the search
  const field = page.getByRole('searchbox', { name: 'Search datapoints' });
  await tabTo(page, field);
  await page.keyboard.type('kitchen');
  await Promise.all([page.waitForURL((url) => url.searchParams.get('q') === 'kitchen'), page.keyboard.press('Enter')]);
  await expect(page.locator('.dp-table tbody tr')).toHaveCount(1);

  // the name of the row opens the datapoint
  const link = page.locator('.dp-table tbody tr').first().locator('th a');
  await tabTo(page, link);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: 'Kitchen temperature' })).toBeVisible();
  expect(problems).toEqual([]);
});

test('the pages of the list are reached with the keyboard', async ({ page }) => {
  await page.goto('/datapoints');
  await expect(page.locator('.dp-table tbody tr').first()).toBeVisible();
  // 50 rows with a link each, after the top bar and the filters
  await tabTo(page, page.getByRole('link', { name: 'Next' }), 80);
  await page.keyboard.press('Enter');
  await expect(page.locator('.dp-count')).toHaveText('Showing 51–100 of 130 datapoints');
});

test('the history ranges and the custom range work with the keyboard', async ({ page }) => {
  await page.goto('/datapoints/dp-120');
  const ranges = page.getByRole('navigation', { name: 'Range of the history' });
  await expect(ranges).toBeVisible();

  await tabTo(page, ranges.getByRole('link', { name: '7 days' }));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/range=7d/);
  await expect(ranges.getByRole('link', { name: '7 days' })).toHaveAttribute('aria-current', 'true');

  // the custom range: both fields, then the button, with Enter
  const form = page.getByRole('form', { name: 'Custom range' });
  // datetime-local values are wall-clock times of the viewer's zone (TZ=Europe/Vienna), not of the browser's
  const stamp = (ms) => {
    const p = Object.fromEntries(
      new Intl.DateTimeFormat('en-CA', {
        timeZone: 'Europe/Vienna', hourCycle: 'h23',
        year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
      }).formatToParts(new Date(Date.now() + ms)).map((part) => [part.type, part.value]),
    );
    return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`;
  };
  await tabTo(page, form.getByLabel('From'));
  await form.getByLabel('From').fill(stamp(-3 * 86_400_000));
  await form.getByLabel('To').fill(stamp(0));
  await tabTo(page, form.getByRole('button', { name: 'Show range' }));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/range=custom/);
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.locator('.hist-table tbody tr').first()).toBeVisible();
});

test('Retry of a failed history is operated with the keyboard', async ({ page, request }) => {
  await request.post(`${gateway}/test/scenario`, { data: { fail: ['/api/v2/datapoints/dp-128/history-events'] } });
  await page.goto('/datapoints/dp-128');
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();
  await request.post(`${gateway}/test/scenario`, { data: { fail: [] } });
  await page.waitForTimeout(2500); // a failed read may be repeated after 2 s
  await tabTo(page, retry);
  await page.keyboard.press('Space');
  await expect(page.locator('.hist-table tbody tr').first()).toBeVisible();
});

test('the Live page works with the keyboard', async ({ page, request }) => {
  await page.goto('/live');
  await expect(page.locator('[data-live-state]')).toContainText('Live since');
  await emit(request, { id: 'dp-120', value: '20' });
  const events = page.locator('.live-table tbody th');
  await expect(events).toHaveCount(1);

  await tabTo(page, page.getByRole('button', { name: 'Pause' }));
  await page.keyboard.press('Space');
  await emit(request, { id: 'dp-1', value: '1' });
  await expect(page.locator('[data-live-info]')).toHaveText('Paused, 1 new event.');
  await page.keyboard.press('Enter'); // the button keeps the focus as Resume
  await expect(events).toHaveCount(2);

  await tabTo(page, page.getByRole('searchbox', { name: 'Filter events' }));
  await page.keyboard.type('living');
  await expect(events).toHaveCount(1);
  await page.keyboard.press('ControlOrMeta+a');
  await page.keyboard.press('Delete');
  await tabTo(page, page.locator('#live-dpt summary'));
  await page.keyboard.press('Enter');
  await tabTo(page, page.getByRole('checkbox', { name: /^9\.001/ }));
  await page.keyboard.press('Space');
  await expect(events).toHaveText([/Kitchen temperature/]);
  await page.keyboard.press('Escape');
  await expect(page.locator('#live-dpt summary')).toBeFocused();

  // new rows do not take the focus from a link in the list
  await tabTo(page, events.getByRole('link', { name: 'Kitchen temperature' }));
  await emit(request, { id: 'dp-120', value: '21' });
  await expect(events).toHaveCount(2);
  await expect(events.nth(1).getByRole('link')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL('/datapoints/dp-120');
});
