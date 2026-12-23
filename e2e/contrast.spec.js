// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// WCAG 2.2 AA contrast as the page paints it (K7), in both themes at 1180 and
// 375 px:
// - every visible text run of every page and state, 4.5:1 (3:1 large text);
// - the boundary of every control that draws one, 3:1 (WCAG 1.4.11);
// - the focus ring of every Tab stop, 3:1 (WCAG 2.4.7, 1.4.11).
// Pages: Overview, Service, Datapoints (list, search, detail, history with a
// chart and a table), the failed states with Retry, the user
// menu, the drawer and the account sheet; sign-in and access denied.
const { test, expect } = require('@playwright/test');
const { emit, failing, watchConsole } = require('./helpers');
const { boundaries, focusRings, lowContrast, textRuns, weakBoundaries, weakRings } = require('./contrast');

const gateway = 'http://127.0.0.1:4188';
const auth = 'http://127.0.0.1:4187';
const mock = 'http://127.0.0.1:4184';

const controls =
  'button, input:not([type="hidden"]):not([type="radio"]):not([type="checkbox"]), select, textarea, summary, a.button, .seg';

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

// Text and control boundaries of the page as it is now. The buttons of the theme control
// are exempt: the group draws the boundary and the selected button has an accent underline.
async function measure(page, label) {
  // no hover left over from the last click
  await page.mouse.move(0, 0);
  const problems = [];
  const text = lowContrast(await textRuns(page, 'body'));
  if (text.length) problems.push(`${label} text: ${text.join(' | ')}`);
  const edge = weakBoundaries(await boundaries(page, 'body', controls), (b) => b.inSeg);
  if (edge.length) problems.push(`${label} boundary: ${edge.join(' | ')}`);
  return problems;
}

// Waits until the live parts of the page have loaded their data.
async function settled(page) {
  // the Live page keeps its stream open, so its network is never idle
  if (new URL(page.url()).pathname === '/live') await expect(page.locator('[data-live-state]')).toContainText('Live since');
  else await page.waitForLoadState('networkidle');
  await page.evaluate(() => document.fonts.ready);
}

for (const scheme of ['light', 'dark']) {
  for (const viewport of [
    { width: 1180, height: 820 },
    { width: 375, height: 812 },
  ]) {
    test.describe(`${scheme} theme at ${viewport.width} px`, () => {
      test.use({ colorScheme: scheme, viewport });

      test('pages with data', async ({ page }) => {
        test.setTimeout(90_000);
        const console = watchConsole(page);
        const problems = [];
        for (const [path, ready] of [
          ['/', () => page.locator('.tile').first()],
          ['/service', () => page.locator('.checks')],
          ['/datapoints', () => page.locator('.dp-table tbody tr').first()],
          ['/datapoints?q=kitchen', () => page.locator('.dp-table tbody tr').first()],
          ['/datapoints/dp-1', () => page.locator('.hist-ranges')],
          ['/datapoints/dp-120', () => page.locator('.hist-table tbody tr').first()],
          ['/datapoints/dp-6', () => page.getByRole('heading', { level: 1 })],
          ['/datapoints/dp-3', () => page.getByRole('heading', { level: 1 })],
          ['/datapoints/dp-2', () => page.getByRole('heading', { level: 1 })],
          ['/devices', () => page.locator('.dp-count')],
          ['/devices?q=hostile', () => page.locator('.dp-table tbody tr').first()],
          ['/devices/d0000000-0003-4000-8000-000000000003', () => page.locator('.facts')],
          ['/devices/d0000000-0007-4000-8000-000000000007', () => page.locator('.facts')],
          ['/locations', () => page.locator('.dp-count')],
          ['/locations?q=pantry', () => page.locator('.tree-hit').first()],
          ['/locations/10c00000-0002-4000-8000-000000000002', () => page.locator('.loc-list li').first()],
          ['/locations/10c00000-0005-4000-8000-000000000005', () => page.getByText('No child locations.')],
          ['/functions', () => page.locator('.dp-count')],
          ['/functions?q=function+001', () => page.locator('.dp-table tbody tr').first()],
          ['/functions/f0000000-0001-4000-8000-000000000001', () => page.locator('.dp-table tbody tr').first()],
          ['/functions/f0000000-0002-4000-8000-000000000002', () => page.locator('.loc-path')],
          ['/functions/f0000000-0006-4000-8000-000000000006', () => page.getByRole('heading', { level: 1 })],
        ]) {
          await page.goto(path);
          await expect(ready()).toBeVisible();
          await settled(page);
          problems.push(...(await measure(page, path)));
        }
        // the overview with its tables open
        await page.goto('/');
        for (const summary of await page.locator('details.chart-table > summary').all()) await summary.click();
        problems.push(...(await measure(page, '/ (tables open)')));
        expect(problems).toEqual([]);
        expect(console).toEqual([]);
      });

      test('failed states, history ranges, Live and the menus', async ({ page, request }) => {
        test.setTimeout(120_000);
        const problems = [];

        // Not available, with Retry (the failures are in the viewer's cache before the pages load)
        await failing(
          request,
          ['/api/v2/stats', '/api/v2/health', '/api/v2/datapoints/dp-128/history-events'],
          ['/fragments/overview', '/fragments/service', '/fragments/datapoints/dp-128/history'],
        );
        await page.goto('/');
        await expect(page.getByRole('button', { name: /Retry/ }).first()).toBeVisible();
        problems.push(...(await measure(page, 'overview, failed')));
        await page.goto('/service');
        await expect(page.getByRole('button', { name: /Retry/ }).first()).toBeVisible();
        problems.push(...(await measure(page, 'service, failed')));
        await page.goto('/datapoints/dp-128');
        await expect(page.getByRole('button', { name: /Retry/ }).first()).toBeVisible();
        problems.push(...(await measure(page, 'history, failed')));
        await request.post(`${gateway}/test/reset`);

        // the tree with every node open
        await page.goto('/locations');
        await page.getByRole('button', { name: 'Expand all' }).click();
        await expect(page.locator('.tree-toggle[aria-expanded="false"]')).toHaveCount(0);
        problems.push(...(await measure(page, '/locations (expanded)')));

        // a location that does not exist
        await page.goto('/locations/does-not-exist');
        await expect(page.getByRole('heading', { level: 1, name: 'Location not found' })).toBeVisible();
        problems.push(...(await measure(page, 'location not found')));

        // a device that does not exist
        await page.goto('/devices/does-not-exist');
        await expect(page.getByRole('heading', { level: 1, name: 'Device not found' })).toBeVisible();
        problems.push(...(await measure(page, 'device not found')));

        // a function that does not exist
        await page.goto('/functions/does-not-exist');
        await expect(page.getByRole('heading', { level: 1, name: 'Function not found' })).toBeVisible();
        problems.push(...(await measure(page, 'function not found')));

        // the history ranges, a rejected custom range and the reduced chart
        await page.goto('/datapoints/dp-120?range=7d');
        await expect(page.locator('.hist-table tbody tr').first()).toBeVisible();
        problems.push(...(await measure(page, 'history 7 days')));
        await page.goto('/datapoints/dp-120?range=custom&from=2026-12-02T10:00&to=2026-12-01T10:00');
        await expect(page.getByRole('alert').first()).toBeVisible();
        problems.push(...(await measure(page, 'history, rejected range')));
        await page.goto('/datapoints/dp-127?range=7d');
        await expect(page.locator('[data-chart-reduced]')).toBeVisible();
        problems.push(...(await measure(page, 'history, reduced chart')));

        // Live: events, a marker, the DPT selection, and refused by the gateway
        await page.goto('/live');
        await expect(page.locator('[data-live-state]')).toContainText('Live since');
        await emit(request, { id: 'dp-120', value: '21.4' });
        await emit(request, { id: 'dp-6', value: '1', dpt: '1.018' });
        await expect(page.locator('.live-new').first()).toBeVisible();
        await request.post(`${gateway}/test/ws-close`, { data: { code: 1011 } });
        await expect(page.locator('.live-marker')).toBeVisible({ timeout: 35_000 });
        await emit(request, { id: 'dp-120', value: '21.6' });
        await expect(page.locator('.live-new').first()).toBeVisible();
        problems.push(...(await measure(page, 'live')));
        await page.locator('#live-dpt summary').click();
        await expect(page.locator('.live-dpt-list label').first()).toBeVisible();
        problems.push(...(await measure(page, 'live, DPT selection')));

        // user menu, or drawer and account sheet on the phone
        await page.goto('/datapoints');
        if (page.viewportSize().width >= 720) {
          await page.locator('summary.um-btn').click();
          await expect(page.locator('.um-menu').first()).toBeVisible();
          problems.push(...(await measure(page, 'user menu')));
        } else {
          await page.getByRole('button', { name: 'Open navigation' }).click();
          await expect(page.getByRole('dialog', { name: 'Navigation' })).toBeVisible();
          problems.push(...(await measure(page, 'drawer')));
          await page.keyboard.press('Escape');
          await page.getByRole('button', { name: /Account/ }).click();
          await expect(page.getByRole('dialog', { name: 'Account' })).toBeVisible();
          problems.push(...(await measure(page, 'account sheet')));
        }
        expect(problems).toEqual([]);
      });

      test('sign-in and access denied', async ({ page }) => {
        const problems = [];
        await page.goto(`${auth}/`);
        await expect(page.getByRole('heading', { name: 'Sign in', level: 1 })).toBeVisible();
        problems.push(...(await measure(page, 'sign-in')));
        await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
        await page.getByLabel('Username').fill('bob');
        await page.getByLabel('Password').fill('test-password');
        await page.getByRole('button', { name: 'Sign in' }).click();
        await expect(page.getByRole('heading', { name: 'Access denied' })).toBeVisible();
        problems.push(...(await measure(page, 'access denied')));
        expect(problems).toEqual([]);
        await page.request.get(`${mock}/test/health`);
      });

      test('focus ring of every Tab stop', async ({ page }) => {
        test.setTimeout(90_000);
        const problems = [];
        for (const path of ['/', '/live', '/service', '/datapoints', '/datapoints/dp-120', '/devices', '/devices/d0000000-0003-4000-8000-000000000003', '/locations', '/locations?q=pantry', '/locations/10c00000-0002-4000-8000-000000000002', '/functions', '/functions/f0000000-0001-4000-8000-000000000001']) {
          await page.goto(path);
          await settled(page);
          const rings = weakRings(await focusRings(page));
          if (rings.length) problems.push(`${path}: ${rings.join(' | ')}`);
        }
        // the controls that open only on demand: the user menu, or the drawer and the account sheet on the phone
        await page.goto('/datapoints');
        await settled(page);
        const ringsOf = async (label) => {
          const rings = weakRings(await focusRings(page, 20));
          if (rings.length) problems.push(`${label}: ${rings.join(' | ')}`);
        };
        if (page.viewportSize().width >= 720) {
          await page.locator('summary.um-btn').click();
          await expect(page.locator('.um-menu').first()).toBeVisible();
          await ringsOf('user menu');
        } else {
          await page.getByRole('button', { name: 'Open navigation' }).click();
          await expect(page.getByRole('dialog', { name: 'Navigation' })).toBeVisible();
          await ringsOf('drawer');
          await page.keyboard.press('Escape');
          await page.getByRole('button', { name: /Account/ }).click();
          await expect(page.getByRole('dialog', { name: 'Account' })).toBeVisible();
          await ringsOf('account sheet');
        }
        expect(problems).toEqual([]);
      });
    });
  }
}
