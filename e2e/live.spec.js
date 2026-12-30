// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The Live page (K19): it starts empty and shows value changes of the mock
// gateway, newest first; filter, pause, clear, the connection state and the
// markers of interruptions.
const { test, expect } = require('@playwright/test');
const { emit, nav, watchConsole } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';

const state = (page) => page.locator('[data-live-state]');
const rows = (page) => page.locator('.live-table tbody tr:not(.live-marker)');
const markers = (page) => page.locator('.live-marker');
const names = (page) => page.locator('.live-table tbody th');
const connections = async (request) => (await request.get(`${gateway}/test/ws`)).json();

async function open(page, path = '/live') {
  await page.goto(path);
  await expect(state(page)).toHaveText(/^Live since \d\d:\d\d:\d\d$/);
}

// Hides or shows the tab as the browser would tell the page.
async function setHidden(page, hidden) {
  await page.evaluate((value) => {
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => value });
    document.dispatchEvent(new Event('visibilitychange'));
  }, hidden);
}

test.beforeEach(async ({ request }) => {
  await request.post(`${gateway}/test/reset`);
});

test('starts empty and shows changes, newest first', async ({ page, request }) => {
  const problems = watchConsole(page);
  await open(page);
  await expect(page.getByText('Waiting for events')).toBeVisible();
  await expect(page.locator('.live-table')).toBeHidden();

  await emit(request, { id: 'dp-120', value: '21.5' });
  await emit(request, { id: 'dp-1', value: '0' });
  await expect(names(page)).toHaveText([/^Living room light\s+new$/, /^Kitchen temperature\s+new$/]);
  const kitchen = rows(page).nth(1);
  await expect(kitchen.locator('.dp-value')).toHaveText('21.5\u00a0°C');
  await expect(kitchen.locator('time')).toHaveText(/^\d\d:\d\d:\d\d\.\d{3}$/);
  await expect(kitchen).toContainText('9.001');
  await expect(kitchen).toContainText('2/0/1');
  await expect(page.locator('[data-live-total]')).toHaveText('2 events since the page was opened');
  await expect(page.locator('.live-new')).toHaveCount(0, { timeout: 8_000 });

  // an unknown ID, a value under another DPT, no value; gateway text is text
  await emit(request, { id: 'dp-x', unknown: true });
  await expect(names(page).first()).toContainText('9/9/9 Not in the datapoint list');
  await emit(request, { id: 'dp-6', value: '1', dpt: '1.018' });
  await expect(rows(page).first()).toContainText('DPT changed');
  await emit(request, { id: 'dp-3', value: null });
  await expect(rows(page).first().locator('td[data-label="Value"]')).toHaveText('Not available');
  await emit(request, { id: 'dp-2', value: '1' });
  await expect(names(page).first()).toContainText('<b>Hostile</b> name');

  await page.getByRole('link', { name: 'Kitchen temperature' }).click();
  await expect(page).toHaveURL('/datapoints/dp-120');
  await expect(page.getByRole('heading', { level: 1, name: 'Kitchen temperature' })).toBeVisible();
  expect(problems).toEqual([]);
});

test('relative dimming is shown in words', async ({ page, request }) => {
  await open(page);
  const value = rows(page).first().locator('.dp-value');
  for (const [sent, shown] of [
    ['{"increase":true,"stepCode":1}', 'Brighter'],
    ['{"increase":false,"stepCode":1}', 'Darker'],
    ['{"increase":false,"stepCode":0}', 'Stop'],
  ]) {
    await emit(request, { id: 'dp-70', value: sent });
    await expect(value).toHaveText(shown);
  }
});

test('the filter applies to shown and arriving events and survives a reload', async ({ page, request }) => {
  await open(page);
  await emit(request, { id: 'dp-120', value: '21' });
  await emit(request, { id: 'dp-1', value: '1' });
  await expect(rows(page)).toHaveCount(2);

  await page.getByRole('searchbox', { name: 'Filter events' }).fill('KITCH');
  await expect(names(page)).toHaveCount(1);
  await expect(page).toHaveURL('/live?q=KITCH');
  await expect(page.locator('[data-live-info]')).toHaveText('1 of 2 events match the filter.');
  await emit(request, { id: 'dp-4', value: '1' });
  await expect(page.locator('[data-live-total]')).toHaveText(/^3 events/);
  await expect(rows(page)).toHaveCount(1);
  await page.keyboard.press('Enter'); // does not load the page again
  await expect(rows(page)).toHaveCount(1);

  await page.getByRole('button', { name: 'Clear filter' }).click();
  await expect(rows(page)).toHaveCount(3);
  await page.locator('#live-dpt summary').click();
  await expect(page.locator('.live-dpt-list label').first()).toContainText('1.001');
  await page.getByRole('checkbox', { name: /^1\.001/ }).check();
  await expect(rows(page)).toHaveCount(2);
  await page.getByRole('checkbox', { name: /^16\.000/ }).check();
  await expect(page).toHaveURL('/live?dpt=1.001&dpt=16.000');
  await page.keyboard.press('Escape');
  await expect(page.locator('.live-dpt-menu')).toBeHidden();

  await page.reload();
  await expect(state(page)).toContainText('Live since');
  await expect(page.locator('#live-dpt summary')).toHaveText('DPT: 1.001, 16.000');
  await expect(rows(page)).toHaveCount(0);
  await emit(request, { id: 'dp-120', value: '21' });
  await expect(page.getByText('No event matches the filter.')).toBeVisible();
  await emit(request, { id: 'dp-5', value: 'Stage two' });
  await expect(names(page)).toHaveText([/Cellar/]);
});

test('Pause counts new events, Resume shows them, Clear empties the list', async ({ page, request }) => {
  await open(page);
  await emit(request, { id: 'dp-120', value: '20' });
  await expect(rows(page)).toHaveCount(1);
  await page.getByRole('button', { name: 'Pause' }).press('Enter');
  await emit(request, { id: 'dp-120', value: '21', count: 3 });
  await expect(page.locator('[data-live-info]')).toHaveText('Paused, 3 new events.');
  await expect(rows(page)).toHaveCount(1);
  await page.getByRole('button', { name: 'Resume' }).press('Enter');
  await expect(rows(page)).toHaveCount(4);
  await expect(rows(page).last()).toContainText('20');
  await page.getByRole('button', { name: 'Clear', exact: true }).press('Enter');
  await expect(rows(page)).toHaveCount(0);
  await expect(page.getByText('Waiting for events')).toBeVisible();
});

test('keeps the newest 500 events and says how many were dropped', async ({ page, request }) => {
  await open(page);
  await emit(request, { id: 'dp-120', value: '1', count: 20 });
  await emit(request, { id: 'dp-1', value: '1', count: 500 });
  await expect(page.locator('[data-live-total]')).toHaveText(/^520 events/);
  await expect(rows(page)).toHaveCount(500);
  await expect(page.locator('[data-live-info]')).toHaveText('Only the newest 500 events are kept, 20 older events removed.');
  await expect(names(page).last()).toContainText('Living room light');
});

for (const code of [1011, 4401]) {
  test(`a connection closed with ${code} is marked and comes back`, async ({ page, request }) => {
    const problems = watchConsole(page);
    await open(page);
    await emit(request, { id: 'dp-120', value: '20' });
    await expect(rows(page)).toHaveCount(1);
    await request.post(`${gateway}/test/ws-close`, { data: { code } });
    await expect(markers(page)).toHaveText(/^Connection interrupted from \d\d:\d\d:\d\d to \d\d:\d\d:\d\d; changes in between are not shown\.$/, { timeout: 20_000 });
    await expect(state(page)).toContainText('Live since');
    await emit(request, { id: 'dp-120', value: '21' });
    await expect(rows(page)).toHaveCount(2);
    await expect(page.locator('.live-table tbody tr').nth(1)).toHaveClass('live-marker');
    expect(problems).toEqual([]);
  });
}

test('a hidden tab receives nothing and marks the gap when it is shown again', async ({ page, request }) => {
  await open(page);
  await emit(request, { id: 'dp-120', value: '20' });
  await expect(rows(page)).toHaveCount(1);
  await setHidden(page, true);
  await page.waitForTimeout(1200);
  await emit(request, { id: 'dp-120', value: '21' }); // the viewer still has its connection
  await setHidden(page, false);
  await expect(markers(page)).toHaveCount(1);
  await emit(request, { id: 'dp-120', value: '22' });
  await expect(rows(page)).toHaveCount(2);
  await expect(page.locator('.live-table')).not.toContainText('21\u00a0°C');
  await expect(markers(page)).toHaveCount(1);
});

test('boosted navigation closes the stream and a new visit starts empty', async ({ page, request }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await nav(page, 'Live').click();
  await expect(state(page)).toContainText('Live since');
  await emit(request, { id: 'dp-120', value: '20' });
  await expect(rows(page)).toHaveCount(1);
  await nav(page, 'Service').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Service' })).toBeVisible();
  await page.goBack();
  await expect(state(page)).toContainText('Live since');
  await expect(rows(page)).toHaveCount(0);
  await emit(request, { id: 'dp-120', value: '21' });
  await expect(rows(page)).toHaveCount(1);
  expect(problems).toEqual([]);
});

test('rows, a marker and the DPT selection do not scroll sideways at any width', async ({ page, request }) => {
  await open(page);
  await emit(request, { id: 'dp-5', value: 'Ventilation-stage-three-boost-mode-active-until-manual-reset' });
  await expect(rows(page)).toHaveCount(1);
  await setHidden(page, true);
  await setHidden(page, false);
  await expect(markers(page)).toHaveCount(1);
  await page.locator('#live-dpt summary').click();
  await expect(page.locator('.live-dpt-list label').first()).toBeVisible();
  for (const width of [320, 375, 720, 820, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    const box = await page.locator('.live-dpt-menu').boundingBox();
    expect(box.x + box.width, `menu at ${width}`).toBeLessThanOrEqual(width);
    const overflow = await page.evaluate(() => Math.max(...[document.scrollingElement, document.querySelector('.page-content')].map((el) => el.scrollWidth - el.clientWidth)));
    expect(overflow, `page at ${width}`).toBeLessThanOrEqual(0);
  }
});

test('a tab with the scripts of an older version loads the page in full', async ({ page }) => {
  await page.goto('/');
  await page.evaluate(() => {
    window.sameDocument = true;
    document.addEventListener('htmx:configRequest', (event) => { event.detail.headers['X-Viewer-Assets'] = 'older'; });
  });
  await nav(page, 'Live').click();
  await expect(state(page)).toContainText('Live since');
  expect(await page.evaluate(() => window.sameDocument)).toBeUndefined();
  // from here on the versions match and navigation is boosted again
  await page.evaluate(() => { window.sameDocument = true; });
  await nav(page, 'Service').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Service' })).toBeVisible();
  expect(await page.evaluate(() => window.sameDocument)).toBe(true);
});

test('a stream that is held back on the way is named', async ({ page }) => {
  await page.route('**/live/events*', () => {}); // never answered
  await page.goto('/live');
  await expect(page.locator('[data-live-reason]')).toHaveText(/^No answer from the viewer yet\./, { timeout: 8000 });
  await expect(state(page)).toHaveText('Connecting');
});

// Last: the hub keeps its connection for 30 s after the last page, so a refusal
// shows only once that has gone.
test('a refusal by the gateway is shown with Retry', async ({ page, request }) => {
  test.setTimeout(90_000);
  await expect.poll(async () => (await connections(request)).clients, { timeout: 45_000, intervals: [1000] }).toBe(0);
  await request.post(`${gateway}/test/scenario`, { data: { refuseWs: 403 } });
  await page.goto('/live');
  await expect(state(page)).toHaveText('Live updates not available');
  await expect(page.locator('[data-live-reason]')).toHaveText('The gateway does not allow read-only live updates.');
  await request.post(`${gateway}/test/reset`);
  await page.getByRole('button', { name: 'Retry' }).press('Enter');
  await expect(state(page)).toContainText('Live since');
  // the viewer never sent anything but subscribe
  expect(new Set((await connections(request)).actions)).toEqual(new Set(['subscribe']));
  await expect(page.getByRole('button', { name: 'Retry' })).toBeHidden();
  await expect(page.getByRole('button', { name: 'Pause' })).toBeFocused();
});
