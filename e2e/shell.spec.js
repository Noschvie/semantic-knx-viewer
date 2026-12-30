// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The app shell at the reference viewports, in both themes, with keyboard and
// on the phone with its drawer.
const { test, expect } = require('@playwright/test');
const { watchConsole, nav, expectTopBarFits } = require('./helpers');

const pages = [
  { path: '/', name: 'Overview' },
  { path: '/live', name: 'Live' },
  { path: '/datapoints', name: 'Datapoints' },
  { path: '/devices', name: 'Devices' },
  { path: '/locations', name: 'Locations' },
  { path: '/functions', name: 'Functions' },
  { path: '/service', name: 'Service' },
];

// 320 px is the smallest supported width (K7).
const viewports = [
  { name: 'phone 320', width: 320, height: 640 },
  { name: 'phone 375', width: 375, height: 812 },
  { name: 'tablet portrait', width: 820, height: 1180 },
  { name: 'tablet landscape', width: 1180, height: 820 },
  { name: 'desktop', width: 1440, height: 900 },
  { name: 'wide', width: 1920, height: 1080 },
];

async function horizontalOverflow(page) {
  return page.evaluate(
    () => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)),
  );
}

for (const colorScheme of ['light', 'dark']) {
  for (const viewport of viewports) {
    test(`${viewport.name}, ${colorScheme}: every page fits and shows the shell`, async ({ page }) => {
      const problems = watchConsole(page);
      await page.emulateMedia({ colorScheme });
      await page.setViewportSize({ width: viewport.width, height: viewport.height });
      for (const { path, name } of pages) {
        await page.goto(path);
        await expect(page.locator('html')).toHaveAttribute('data-theme', colorScheme);
        await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
        await expect(page.locator('.readonly-badge')).toContainText('Read-only');
        await expect(page.getByRole('contentinfo', { name: 'Status' })).toBeVisible();
        expect(await horizontalOverflow(page), `${path} scrolls sideways`).toBeLessThanOrEqual(0);
        if (viewport.width >= 720) {
          // only the content scrolls: no second scrollbar at the window
          const windowScrolls = await page.evaluate(() => document.documentElement.scrollHeight - innerHeight);
          expect(windowScrolls, `${path} scrolls the window`).toBeLessThanOrEqual(0);
        }
        // the status bar does not cover the end of the page
        await page.evaluate(() => {
          window.scrollTo(0, document.documentElement.scrollHeight);
          const content = document.querySelector('.page-content');
          content.scrollTop = content.scrollHeight;
        });
        const content = await page.locator('.page-content-in > *').last().boundingBox();
        const bar = await page.locator('.status-bar').boundingBox();
        expect(content.y + content.height, `${path} content ends under the status bar`).toBeLessThanOrEqual(bar.y + 1);
      }
      expect(problems).toEqual([]);
    });
  }
}

// Between the phone header and the desktop the pages need nearly the whole bar.
for (const width of [720, 768, 820, 960, 991, 992, 1180]) {
  test(`top bar at ${width} px: brand, pages and user menu do not overlap`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/');
    await expectTopBarFits(page);
    // signed in with a long name, as userMenu renders it
    await page.locator('.um-btn').evaluate((button) => {
      button.className = 'um-btn';
      button.innerHTML = '<span class="avatar">M</span><span class="um-first">maximiliane-mustermann</span><span class="um-caret">▼</span>';
    });
    await expectTopBarFits(page);
  });
}

test('desktop: the top bar lists the pages and marks the current one', async ({ page }) => {
  await page.goto('/datapoints');
  const links = page.getByRole('navigation', { name: 'Main' }).first().getByRole('link');
  await expect(links).toHaveText(['Overview', 'Live', 'Datapoints', 'Devices', 'Locations', 'Functions', 'Service']);
  await expect(nav(page, 'Datapoints')).toHaveAttribute('aria-current', 'page');
  await expect(nav(page, 'Overview')).not.toHaveAttribute('aria-current', 'page');
  await expect(page.locator('.ph')).toBeHidden();

  // boosted navigation swaps the page and moves the marker
  await nav(page, 'Service').click();
  await expect(page).toHaveURL('/service');
  await expect(page.getByRole('heading', { level: 1, name: 'Service' })).toBeVisible();
  await expect(nav(page, 'Service')).toHaveAttribute('aria-current', 'page');
  await expect(page).toHaveTitle('Service · Semantic KNX Viewer');
});

test('the status bar shows the time zone with its UTC offset and the version', async ({ page }) => {
  await page.goto('/');
  const bar = page.getByRole('contentinfo', { name: 'Status' });
  // The test server runs with TZ=Europe/Vienna: +01:00 or +02:00.
  await expect(bar).toContainText(/times in Europe\/Vienna \(UTC\+0[12]:00\)/);
  await expect(bar).toContainText('Gateway');
  await expect(bar).toContainText('Database');
  await expect(bar.locator('.status-version')).toHaveText('dev');
});

test('keyboard: the skip link comes first and moves the focus to the content', async ({ page }) => {
  await page.goto('/datapoints');
  await page.keyboard.press('Tab');
  const skip = page.getByRole('link', { name: 'Skip to content' });
  await expect(skip).toBeFocused();
  await expect(skip).toBeVisible();
  await page.keyboard.press('Enter');
  await expect(page.locator('#main')).toBeFocused();

  // then the brand, the pages and the user menu, in this order
  await page.goto('/');
  await page.keyboard.press('Tab');
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Semantic KNX Viewer home' })).toBeFocused();
  for (const name of ['Overview', 'Live', 'Datapoints', 'Devices', 'Locations', 'Functions', 'Service']) {
    await page.keyboard.press('Tab');
    await expect(nav(page, name)).toBeFocused();
  }
  await page.keyboard.press('Tab');
  await expect(page.locator('summary.um-btn')).toBeFocused();
});

test.describe('theme and user menu', () => {
  test('the menu opens, shows No sign-in and closes on Escape', async ({ page }) => {
    await page.goto('/');
    const summary = page.locator('summary.um-btn');
    await expect(summary).toContainText('No sign-in');
    await page.keyboard.press('Tab');
    await summary.focus();
    await page.keyboard.press('Enter');
    const menu = page.locator('.um-menu');
    await expect(menu).toBeVisible();
    await expect(menu).toContainText('everyone who reaches this port can read the KNX data');
    await expect(menu.getByRole('button', { name: 'Sign out' })).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(menu).toBeHidden();
    await expect(summary).toBeFocused();

    await summary.click();
    await expect(menu).toBeVisible();
    await page.locator('h1').click();
    await expect(menu).toBeHidden();
  });

  test('Light, Dark and Auto switch the theme and are remembered', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await page.goto('/');
    const theme = page.getByRole('group', { name: 'Theme' }).first();
    await page.locator('summary.um-btn').click();
    await expect(theme.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true');

    await theme.getByRole('button', { name: 'Dark' }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await expect(theme.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true');

    // remembered across pages, set before the first paint
    await page.goto('/service');
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await page.reload();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');

    await page.locator('summary.um-btn').click();
    await theme.getByRole('button', { name: 'Light' }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    await page.emulateMedia({ colorScheme: 'dark' });
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');

    // Auto follows the system again
    await theme.getByRole('button', { name: 'Auto' }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await page.emulateMedia({ colorScheme: 'light' });
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
    await expect(page.locator('[data-theme-note]').first()).toBeVisible();
  });
});

test.describe('phone header, drawer and account sheet', () => {
  test.use({ viewport: { width: 375, height: 812 } });

  test('the drawer lists the pages, navigates and closes', async ({ page }) => {
    const problems = watchConsole(page);
    await page.goto('/datapoints');
    await expect(page.locator('.tb')).toBeHidden();
    await expect(page.locator('.ph-title')).toHaveText('Datapoints');

    const burger = page.getByRole('button', { name: 'Open navigation' });
    const drawer = page.getByRole('dialog', { name: 'Navigation' });
    await burger.click();
    await expect(drawer).toBeVisible();
    await expect(drawer.getByRole('link')).toHaveText(['Overview', 'Live', 'Datapoints', 'Devices', 'Locations', 'Functions', 'Service']);
    await expect(drawer.getByRole('link', { name: 'Datapoints' })).toHaveAttribute('aria-current', 'page');

    // Escape closes it and gives the focus back to the menu button.
    await page.keyboard.press('Escape');
    await expect(drawer).toBeHidden();
    await expect(burger).toBeFocused();

    // The close button and the backdrop close it too.
    await burger.click();
    await drawer.getByRole('button', { name: 'Close navigation' }).click();
    await expect(drawer).toBeHidden();
    await burger.click();
    await page.mouse.click(360, 400); // beside the 300 px drawer
    await expect(drawer).toBeHidden();

    // A page from the drawer: boosted navigation, the drawer is gone.
    await burger.click();
    await drawer.getByRole('link', { name: 'Service' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Service' })).toBeVisible();
    await expect(page.locator('.ph-title')).toHaveText('Service');
    await expect(page.locator('dialog[open]')).toHaveCount(0);
    expect(problems).toEqual([]);
  });

  test('the account sheet and the drawer share the theme', async ({ page }) => {
    await page.goto('/');
    await page.getByRole('button', { name: 'Account menu: no sign-in' }).click();
    const sheet = page.getByRole('dialog', { name: 'Account' });
    await expect(sheet).toBeVisible();
    await expect(sheet).toContainText('No sign-in');
    await sheet.getByRole('button', { name: 'Dark' }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await page.keyboard.press('Escape');

    await page.getByRole('button', { name: 'Open navigation' }).click();
    const drawer = page.getByRole('dialog', { name: 'Navigation' });
    await expect(drawer.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true');
    await drawer.getByRole('button', { name: 'Auto' }).click();
  });

  test('controls have at least 44 px touch targets', async ({ page }) => {
    await page.goto('/');
    for (const locator of [
      page.getByRole('button', { name: 'Open navigation' }),
      page.getByRole('button', { name: 'Account menu: no sign-in' }),
    ]) {
      const box = await locator.boundingBox();
      expect(box.height).toBeGreaterThanOrEqual(44);
      expect(box.width).toBeGreaterThanOrEqual(44);
    }
  });
});

test.describe('phone without JavaScript', () => {
  test.use({ viewport: { width: 375, height: 812 }, javaScriptEnabled: false });

  test('the pages stay in the row that scrolls sideways', async ({ page }) => {
    await page.goto('/datapoints');
    await expect(page.locator('.ph')).toBeHidden();
    await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
    await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Service' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Service' })).toBeVisible();
  });
});

test('fonts load from the viewer and no request leaves it', async ({ page }) => {
  const external = [];
  page.on('request', (request) => {
    if (!request.url().startsWith('http://127.0.0.1:4183/')) external.push(request.url());
  });
  await page.goto('/');
  const fonts = await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family);
  });
  expect(fonts.join()).toContain('Geist');
  expect(external).toEqual([]);
});
