// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Visual snapshots of every page in both themes at the reference sizes (see
// the visual-* projects). The pixels depend on the fonts and the rasteriser
// of the machine, so the baselines come from one pinned environment, the
// Playwright container of CI (E2E_VISUAL_CONTAINER=1); everywhere else
// the tests are skipped. visual.css hides what changes from run to run.
// Update the baselines with the "Visual baselines" workflow (README.md).
const path = require('path');
const { test, expect } = require('@playwright/test');
const { emit, healthy } = require('./helpers');

const enabled = process.env.E2E_VISUAL_CONTAINER === '1';
const gateway = 'http://127.0.0.1:4188';
const auth = 'http://127.0.0.1:4187';
const stylePath = path.join(__dirname, 'visual.css');

test.skip(!enabled, 'baselines exist for the pinned container only (E2E_VISUAL_CONTAINER=1)');
// stylePath is a file of this folder; the page's CSP must not block it.
test.use({ bypassCSP: true });

test.beforeEach(async ({ request }, testInfo) => {
  await healthy(request, testInfo.project.use.baseURL);
});

// Waits for the data of the page and the fonts, then compares the whole page.
// The status bar is fixed to the bottom of the window: the window is made as
// tall as the page, so the bar sits below the content as it does when scrolled
// to the end, instead of across the middle of a full-page capture.
//
// The limit is an absolute number of pixels, so that it does not grow with the
// height of the page: the images come from one pinned container and need
// little tolerance, and a change in a small area must not hide in a tall page.
const pageDiffPixels = 100;
const shellDiffPixels = 30;

async function shot(page, name) {
  // the Live page keeps its stream open, so its network is never idle
  if (new URL(page.url()).pathname !== '/live') await page.waitForLoadState('networkidle');
  await page.evaluate(() => document.fonts.ready);
  const { width } = page.viewportSize();
  let height = 0;
  for (let i = 0; i < 4; i++) {
    const next = await page.evaluate(() =>
      {
      // from tablet size on the content scrolls inside the window
      const content = document.querySelector('.page-content');
      if (content && getComputedStyle(content).overflowY === 'auto') {
        const inner = content.querySelector('.page-content-in').getBoundingClientRect();
        const outside = innerHeight - content.getBoundingClientRect().height + content.clientTop;
        return Math.max(innerHeight, Math.ceil(outside + inner.height));
      }
      return Math.ceil(Math.max(document.documentElement.scrollHeight, document.querySelector('.app-shell').getBoundingClientRect().bottom + scrollY));
    });
    if (next === height) break;
    height = next;
    await page.setViewportSize({ width, height: Math.min(Math.max(height, 400), 10000) });
    await page.waitForTimeout(200);
  }
  await expect(page).toHaveScreenshot(`${name}.png`, {
    animations: 'disabled',
    caret: 'hide',
    stylePath,
    // the mock gateway dates its events relative to now: the age of the oldest
    // event (Overview) and the dates of the oldest and the newest one (Service)
    mask: [
      page.locator('.tile-note', { hasText: 'oldest event' }),
      page.locator('[data-live-state]'),
      page.locator('.fact', { hasText: /Oldest event|Most recent event/ }).locator('dd'),
    ],
    maxDiffPixels: pageDiffPixels,
  });
}

// Compares the parts of the shell that every page shares, each on its own with
// a strict limit: a changed link, a moved brand or another status text is a
// few hundred pixels, far below what a whole page tolerates. The shell is the
// same on every page, so one page per theme and size is enough. The time zone
// of the status bar carries the UTC offset of today, which changes with
// daylight saving time, so it is masked; the version is hidden by visual.css.
async function shellShot(page, locator, name) {
  await expect(locator).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  await expect(locator).toHaveScreenshot(`${name}.png`, {
    animations: 'disabled',
    caret: 'hide',
    stylePath,
    mask: [page.locator('.status-zone')],
    maxDiffPixels: shellDiffPixels,
  });
}

for (const scheme of ['light', 'dark']) {
  test.describe(`${scheme} theme`, () => {
    test.use({ colorScheme: scheme });

    test('overview', async ({ page }) => {
      await page.goto('/');
      await expect(page.locator('.tile').first()).toBeVisible();
      await expect(page.locator('.tile-problem')).toHaveCount(0);
      await shot(page, `overview-${scheme}`);
    });

    test('service', async ({ page }) => {
      await page.goto('/service');
      await expect(page.locator('.checks')).toBeVisible();
      await shot(page, `service-${scheme}`);
    });

    test('live', async ({ page, request }) => {
      await page.goto('/live');
      await expect(page.locator('[data-live-state]')).toContainText('Live since');
      // the row of an unknown ID, a changed DPT and a missing value
      await emit(request, { id: 'dp-120', value: '21.4' });
      await emit(request, { id: 'dp-6', value: '1', dpt: '1.018' });
      await emit(request, { id: 'dp-3', value: null });
      await emit(request, { id: 'dp-x', value: '1', unknown: true });
      await expect(page.locator('.live-table tbody tr')).toHaveCount(4);
      await expect(page.locator('.live-new')).toHaveCount(0, { timeout: 10_000 });
      await shot(page, `live-${scheme}`);
    });

    test('datapoints', async ({ page }) => {
      await page.goto('/datapoints?page=3');
      await expect(page.locator('.dp-table tbody tr').first()).toBeVisible();
      await shot(page, `datapoints-${scheme}`);
    });

    test('devices', async ({ page }) => {
      await page.goto('/devices');
      await expect(page.locator('.dp-table tbody tr').first()).toBeVisible();
      await shot(page, `devices-${scheme}`);
    });

    test('device', async ({ page }) => {
      await page.goto('/devices/d0000000-0003-4000-8000-000000000003');
      await expect(page.locator('.facts')).toBeVisible();
      await shot(page, `device-${scheme}`);
    });

    test('functions', async ({ page }) => {
      await page.goto('/functions?page=2');
      await expect(page.locator('.dp-table tbody tr').first()).toBeVisible();
      await shot(page, `functions-${scheme}`);
    });

    test('function with datapoints', async ({ page }) => {
      await page.goto('/functions/f0000000-0001-4000-8000-000000000001');
      await expect(page.locator('.dp-table tbody tr').first()).toBeVisible();
      await shot(page, `function-${scheme}`);
    });

    test('locations tree', async ({ page }) => {
      await page.goto('/locations');
      await expect(page.locator('.tree-name').first()).toBeVisible();
      await page.getByRole('button', { name: 'Expand all' }).click();
      await shot(page, `locations-${scheme}`);
    });

    test('location', async ({ page }) => {
      await page.goto('/locations/10c00000-0005-4000-8000-000000000005');
      await expect(page.getByText('2 devices.')).toBeVisible();
      await shot(page, `location-${scheme}`);
    });

    test('datapoint with history', async ({ page }) => {
      await page.goto('/datapoints/dp-120');
      await expect(page.locator('.hist-table tbody tr').first()).toBeVisible();
      await shot(page, `datapoint-${scheme}`);
    });

    test('history, rejected range', async ({ page }) => {
      await page.goto('/datapoints/dp-120?range=custom&from=2026-12-02T10:00&to=2026-12-01T10:00');
      await expect(page.getByRole('alert').first()).toBeVisible();
      await shot(page, `history-rejected-${scheme}`);
    });

    test('shell: top bar or phone header, drawer and status bar', async ({ page }) => {
      await page.goto('/service');
      await expect(page.locator('.checks')).toBeVisible();
      await page.waitForLoadState('networkidle');
      const phone = page.viewportSize().width < 720;
      await shellShot(page, page.locator(phone ? '.ph' : '.tb'), `shell-${phone ? 'header' : 'topbar'}-${scheme}`);
      await shellShot(page, page.locator('.status-bar'), `shell-status-${scheme}`);
      if (phone) {
        await page.getByRole('button', { name: 'Open navigation' }).click();
        await shellShot(page, page.getByRole('dialog', { name: 'Navigation' }), `shell-drawer-${scheme}`);
      }
    });

    test('menu', async ({ page }) => {
      await page.goto('/service');
      await expect(page.locator('.checks')).toBeVisible();
      if (page.viewportSize().width >= 720) {
        await page.locator('summary.um-btn').click();
        await expect(page.locator('details.usermenu[open]')).toBeVisible();
      } else {
        await page.getByRole('button', { name: 'Open navigation' }).click();
        await expect(page.getByRole('dialog', { name: 'Navigation' })).toBeVisible();
      }
      await shot(page, `menu-${scheme}`);
    });

    test('sign-in and access denied', async ({ page }) => {
      await page.goto(`${auth}/`);
      await expect(page.getByRole('heading', { name: 'Sign in', level: 1 })).toBeVisible();
      await shot(page, `signin-${scheme}`);
      await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
      await page.getByLabel('Username').fill('bob');
      await page.getByLabel('Password').fill('test-password');
      await page.getByRole('button', { name: 'Sign in' }).click();
      await expect(page.getByRole('heading', { name: 'Access denied' })).toBeVisible();
      await shot(page, `access-denied-${scheme}`);
    });
  });
}

// Last, in both themes: a failed read stays in the viewer's cache for 10 s,
// and healthy() lets every other test wait that out.
test('overview, not available', async ({ page, request }) => {
  await request.post(`${gateway}/test/scenario`, { data: { fail: ['/api/v2/stats', '/api/v2/health'] } });
  for (const scheme of ['light', 'dark']) {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto('/');
    await expect(page.getByRole('button', { name: 'Retry' }).first()).toBeVisible();
    await shot(page, `overview-failed-${scheme}`);
  }
});
