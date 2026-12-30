// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Location tree and detail against the mock gateway (mock-gateway.js): 29
// locations. House (1) holds the floors Ground floor (2), First floor (3) and
// Basement (4), eight rooms each. Two rooms are called Pantry: number 5 on
// the ground floor and number 10 in the basement. Hall 5 (29) is a child of
// Bedroom 5 (28), which is in the basement, so the tree is four levels deep.
const { test, expect } = require('@playwright/test');
const { watchConsole, nav, failing } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

const locationId = (n) => `10c00000-${String(n).padStart(4, '0')}-4000-8000-${String(n).padStart(12, '0')}`;
const ids = { house: 1, ground: 2, first: 3, basement: 4, pantryGround: 5, pantryBasement: 10, bedroom5: 28, hall5: 29 };
const link = (page, name, nth = 0) => page.locator('.tree-name', { hasText: name }).nth(nth);
const toggle = (page, name, open) => page.getByRole('button', { name: `${open ? 'Collapse' : 'Expand'} ${name}`, exact: true });
const search = async (page, text) => {
  await page.getByRole('searchbox', { name: 'Search locations' }).fill(text);
  await Promise.all([
    page.waitForURL((url) => url.searchParams.get('q') === text),
    page.getByRole('button', { name: 'Search' }).click(),
  ]);
};

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
  // The viewer may hold a failed tree from an earlier test.
  await expect
    .poll(async () => {
      const html = await (await request.get('/fragments/locations?force=1')).text();
      return html.includes('29 locations') && !html.includes('Retry');
    }, { timeout: 40_000, intervals: [1000] })
    .toBe(true);
});

test('the tree opens at the top level and expands by mouse and keyboard', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await nav(page, 'Locations').click();
  await expect(page).toHaveURL('/locations');
  await expect(page.getByRole('heading', { level: 1, name: 'Locations' })).toBeVisible();
  await expect(page.locator('.dp-count')).toHaveText('29 locations');

  await expect(link(page, 'House')).toBeVisible();
  await expect(link(page, 'Ground floor')).toBeVisible();
  await expect(link(page, 'Basement')).toBeVisible();
  await expect(page.getByText('3 children').first()).toBeVisible();
  await expect(link(page, 'Bedroom 5')).toBeHidden();

  await toggle(page, 'Ground floor', false).click();
  await expect(toggle(page, 'Ground floor', true)).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator(`a.tree-name[href="/locations/${locationId(ids.pantryGround)}"]`)).toBeVisible();
  await expect(page.locator(`a.tree-name[href="/locations/${locationId(ids.pantryBasement)}"]`)).toBeHidden();
  await expect(link(page, 'Bedroom 5')).toBeHidden();

  // the keyboard: Enter and Space on the focused toggle
  const first = toggle(page, 'First floor', false);
  await first.focus();
  await page.keyboard.press('Enter');
  await expect(toggle(page, 'First floor', true)).toBeVisible();
  await expect(toggle(page, 'First floor', true)).toBeFocused();
  await page.keyboard.press('Space');
  await expect(toggle(page, 'First floor', false)).toBeFocused();

  await page.getByRole('button', { name: 'Expand all' }).click();
  await expect(link(page, 'Hall 5')).toBeVisible();
  await expect(page.locator('.tree-toggle[aria-expanded="false"]')).toHaveCount(0);
  await page.getByRole('button', { name: 'Collapse all' }).click();
  await expect(link(page, 'Ground floor')).toBeHidden();
  await expect(page.locator('.tree-toggle[aria-expanded="true"]')).toHaveCount(0);
  expect(problems).toEqual([]);
});

test('the state of the tree survives a reload of the live part', async ({ page }) => {
  await page.goto('/locations');
  await toggle(page, 'Basement', false).click();
  await expect(link(page, 'Bedroom 5')).toBeVisible();
  await toggle(page, 'House', true).click();
  await expect(link(page, 'Basement')).toBeHidden();

  const reloaded = page.waitForResponse((response) => response.url().includes('/fragments/locations'));
  await page.getByRole('button', { name: 'Refresh' }).click();
  await reloaded;
  await expect(toggle(page, 'House', false)).toBeVisible();
  await expect(page.locator('.tree-toggle[data-name="Basement"]')).toHaveAttribute('aria-expanded', 'true');
  await expect(page.locator('.tree-toggle[aria-expanded="true"]')).toHaveCount(1);
  await toggle(page, 'House', false).click();
  await expect(link(page, 'Bedroom 5')).toBeVisible();
});

test('the search keeps the ancestors, and rooms of the same name say where they are', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/locations');
  await search(page, 'pantry');
  await expect(page.locator('.dp-count')).toHaveText('2 matches of 29 locations');
  await expect(page.locator('.tree-hit')).toHaveCount(2);
  await expect(link(page, 'House')).toBeVisible();
  await expect(link(page, 'Ground floor')).toBeVisible();
  await expect(link(page, 'Basement')).toBeVisible();
  await expect(link(page, 'First floor')).toBeHidden();
  await expect(page.getByText('in House / Ground floor')).toBeVisible();
  await expect(page.getByText('in House / Basement')).toBeVisible();

  // an internal ID finds a location, too
  await search(page, 'house_29');
  await expect(page.locator('.tree-hit')).toHaveText('Hall 5');
  await expect(link(page, 'Bedroom 5')).toBeVisible();

  await search(page, 'zzz-nothing');
  await expect(page.getByText('No locations match “zzz-nothing”.')).toBeVisible();
  expect(problems).toEqual([]);
});

test('the tree opens at the node of a link and the detail page leads back to it', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto(`/locations/${locationId(ids.hall5)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Hall 5' })).toBeVisible();
  await expect(page).toHaveTitle('Hall 5 · Semantic KNX Viewer');

  const crumbs = page.getByRole('navigation', { name: 'Breadcrumb' });
  await expect(crumbs).toContainText('Locations');
  await expect(crumbs.getByRole('link', { name: 'Bedroom 5' })).toHaveAttribute('href', `/locations/${locationId(ids.bedroom5)}`);
  await expect(page.locator('.loc-path')).toHaveText(/House\s*\/\s*Basement\s*\/\s*Bedroom 5\s*\/\s*Hall 5/);

  await crumbs.getByRole('link', { name: 'Locations' }).click();
  await expect(page).toHaveURL(`/locations?node=${locationId(ids.hall5)}`);
  await expect(page.locator('.tree-name[aria-current="true"]')).toHaveText('Hall 5');
  await expect(link(page, 'Hall 5')).toBeVisible();
  await expect(link(page, 'Hall 5')).toBeInViewport();
  expect(problems).toEqual([]);
});

test('the detail page shows properties, child locations, devices and functions', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/locations');
  await link(page, 'Ground floor').click();
  await expect(page).toHaveURL(`/locations/${locationId(ids.ground)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Ground floor' })).toBeVisible();

  const facts = page.locator('.facts');
  await expect(facts).toContainText('Floor');
  await expect(facts).toContainText('house_2');
  await expect(facts).toContainText(locationId(ids.ground));
  await expect(page.getByText('8 child locations.')).toBeVisible();
  await expect(page.locator('.loc-list li')).toHaveCount(8);
  await expect(page.getByText('No devices.')).toBeVisible();
  await expect(page.getByText('No functions.')).toBeVisible();
  await expect(page.getByText('Assignment not available')).toHaveCount(0);

  await page.locator('.loc-list a', { hasText: 'Pantry' }).click();
  await expect(page).toHaveURL(`/locations/${locationId(ids.pantryGround)}`);
  await expect(page.getByText('No child locations.')).toBeVisible();
  await expect(page.locator('.loc-path')).toHaveText(/House\s*\/\s*Ground floor\s*\/\s*Pantry/);
  // the assignments of the gateway: two devices and two functions, linked
  await expect(page.getByText('2 devices.')).toBeVisible();
  await expect(page.getByText('5 functions.')).toBeVisible();
  // by individual address: Device 01 has 1.1.60
  await expect(page.locator('.loc-list a[href^="/devices/"]')).toHaveText(['Device 26', 'Device 01']);
  await expect(page.locator('.loc-list a[href^="/functions/"]')).toHaveText(['Function 002', 'Function 027', 'Function 052', 'Function 102', 'Function 127']);
  await expect(page.locator('.loc-list li', { hasText: 'Device 01' }).locator('.tree-kind')).toHaveText('1.1.60');
  await page.locator('.loc-list a[href^="/devices/"]', { hasText: 'Device 01' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Device 01' })).toBeVisible();
  await page.goBack();
  await expect(page.getByText('2 devices.')).toBeVisible();

  await page.locator('.loc-path').getByRole('link', { name: 'House' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'House' })).toBeVisible();
  await expect(page.getByText('3 child locations.')).toBeVisible();
  expect(problems).toEqual([]);
});

// Whether the text of an element is on one line, by the vertical middle of its
// parts: links and separators on one line differ in height.
const onOneLine = (locator) => locator.evaluate((el) => {
  const range = document.createRange();
  range.selectNodeContents(el);
  const middles = [...range.getClientRects()].filter((r) => r.width > 0).map((r) => (r.top + r.bottom) / 2);
  return middles.length > 0 && Math.max(...middles) - Math.min(...middles) < 6;
});

test('resource ID and path stay on one line, phones do not scroll sideways', async ({ page }) => {
  const paths = [
    `/locations/${locationId(ids.pantryGround)}`,
    '/devices/d0000000-0003-4000-8000-000000000003',
    '/functions/f0000000-0001-4000-8000-000000000001',
  ];
  for (const width of [1440, 1080, 992, 768, 720, 390, 320]) {
    await page.setViewportSize({ width, height: 900 });
    for (const path of paths) {
      await page.goto(path);
      const id = page.locator('.fact-id dd');
      await expect(id).toHaveText(path.split('/').pop());
      if (width >= 720) expect(await onOneLine(id), `${path} at ${width}`).toBe(true);
      if (width >= 720 && path.startsWith('/locations')) {
        expect(await onOneLine(page.locator('.loc-path')), `path at ${width}`).toBe(true);
      }
      const overflow = await page.evaluate(() => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)));
      expect(overflow, `${path} at ${width}`).toBeLessThanOrEqual(0);
    }
  }
});

test('an unknown location is a 404 with a way back', async ({ page }) => {
  const response = await page.goto('/locations/does-not-exist?q=bath');
  expect(response.status()).toBe(404);
  await expect(page.getByRole('heading', { level: 1, name: 'Location not found' })).toBeVisible();
  await page.getByRole('link', { name: 'Back to the locations' }).click();
  await expect(page).toHaveURL(/\/locations\?q=bath$/);
});

test('the relations of a location are read, and only the standard routes', async ({ page, request }) => {
  await page.goto('/locations');
  await expect(page.locator('.dp-count')).toHaveText('29 locations');
  await page.goto(`/locations/${locationId(ids.ground)}`);
  await expect(page.locator('.loc-list li')).toHaveCount(8);
  const counts = await (await request.get(`${gateway}/test/requests`)).json();
  const id = /^\/api\/v2\/locations\/[^/]+(\/(childlocations|parentlocation|devices|functions))?$/;
  for (const path of Object.keys(counts).filter((p) => p.startsWith('/api/v2/locations/'))) expect(path).toMatch(id);
  expect(counts[`/api/v2/locations/${locationId(ids.ground)}/childlocations`]).toBeGreaterThanOrEqual(1);
  expect(counts[`/api/v2/locations/${locationId(ids.ground)}/devices`]).toBeGreaterThanOrEqual(1);
  expect(counts[`/api/v2/locations/${locationId(ids.ground)}/functions`]).toBeGreaterThanOrEqual(1);
});

test('devices that could not be read are shown as not available, the functions stay', async ({ page, request }) => {
  const set = (fail) => request.post(`${gateway}/test/scenario`, { data: { fail } });
  await set([`/api/v2/locations/${locationId(ids.pantryGround)}/devices`]);
  await page.goto(`/locations/${locationId(ids.pantryGround)}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Pantry' })).toBeVisible();
  await expect(page.getByText('5 functions.')).toBeVisible();
  await expect(page.getByText('Not available').first()).toBeVisible();
  const retry = page.getByRole('button', { name: 'Retry' });
  await expect(retry).toBeVisible();

  await set([]);
  await retry.click();
  await expect(page.getByText('2 devices.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Retry' })).toHaveCount(0);
});

test('children that could not be read are shown as not available and Retry reads them again', async ({ page, request }) => {
  const path = `/api/v2/locations/${locationId(ids.first)}/childlocations`;
  await failing(request, [path], ['/fragments/locations']);
  await page.goto('/locations');
  const note = page.locator('.dp-note');
  await expect(note).toContainText('The tree is possibly incomplete');
  await expect(note).toContainText('The children of 1 location could not be read.');
  await expect(page.locator('.tree-row', { hasText: 'First floor' })).toContainText('Children not available');
  // the rooms of the other floors are still there
  await expect(link(page, 'Ground floor')).toBeVisible();

  await request.post(`${gateway}/test/reset`);
  await page.waitForTimeout(2500); // a failed read may be repeated after 2 s
  await note.getByRole('button', { name: 'Retry' }).click();
  await expect(page.locator('.dp-note')).toHaveCount(0);
  await expect(page.locator('.tree-row', { hasText: 'First floor' })).toContainText('8 children');
});

for (const width of [320, 375, 820]) {
  test(`${width} px wide: the tree and the detail page do not scroll sideways`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const overflow = () =>
      page.evaluate(() => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)));

    await page.goto('/locations');
    await page.getByRole('button', { name: 'Expand all' }).click();
    await expect(link(page, 'Hall 5')).toBeVisible();
    expect(await overflow()).toBeLessThanOrEqual(0);
    await expect(page.getByRole('button', { name: 'Collapse Basement' }).first()).toBeVisible();
    const box = await toggle(page, 'Basement', true).boundingBox();
    expect(box.height).toBeGreaterThanOrEqual(44);

    await page.goto(`/locations/${locationId(ids.hall5)}`);
    await expect(page.locator('.loc-path')).toBeVisible();
    expect(await overflow()).toBeLessThanOrEqual(0);
  });
}
