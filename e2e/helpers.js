// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Helpers shared by the browser tests.
const { expect } = require('@playwright/test');

// Collects console errors and uncaught page errors (failed assets and
// Content-Security-Policy violations included). A test ends with
// expect(problems).toEqual([]).
function watchConsole(page) {
  const problems = [];
  page.on('console', (message) => {
    if (message.type() !== 'error') return;
    problems.push(`${message.text()} (${message.location().url || ''})`);
  });
  page.on('pageerror', (error) => problems.push(String(error)));
  return problems;
}

// The main navigation of the top bar (desktop and tablet).
function nav(page, name) {
  return page.getByRole('navigation', { name: 'Main' }).first().getByRole('link', { name, exact: true });
}

// A failed read of the gateway stays in the viewer's cache for at least 10 s,
// whatever the test did to the mock afterwards. Resets the mock and waits
// until the overview and the service page of the viewer show data again.
async function healthy(request, viewer) {
  await request.post('http://127.0.0.1:4188/test/reset');
  for (let i = 0; i < 30; i++) {
    const [overview, service] = await Promise.all([
      request.get(`${viewer}/fragments/overview`),
      request.get(`${viewer}/fragments/service`),
    ]);
    const bad =
      !overview.ok() ||
      !service.ok() ||
      (await overview.text()).includes('Not available') ||
      (await service.text()).includes('Not available');
    if (!bad) return;
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
  throw new Error('the viewer did not recover from the failed reads');
}

// Fails the given gateway paths and waits until the viewer's cache holds the
// failure for each given fragment (forced reads; the viewer may ask the gateway
// again after 2 s), so a page loaded next cannot be served an older success.
async function failing(request, paths, fragments) {
  await request.post('http://127.0.0.1:4188/test/scenario', { data: { fail: paths } });
  for (const fragment of fragments) {
    const url = `${fragment}${fragment.includes('?') ? '&' : '?'}force=1`;
    let failed = false;
    for (let i = 0; i < 20 && !failed; i++) {
      failed = (await (await request.get(url)).text()).includes('Retry');
      if (!failed) await new Promise((resolve) => setTimeout(resolve, 1000));
    }
    if (!failed) throw new Error(`${fragment} did not show the failure`);
  }
}

// The visible parts of the top bar follow each other without overlapping and
// end inside the window.
async function expectTopBarFits(page) {
  const { overlaps, right, width } = await page.evaluate(() => {
    const parts = [...document.querySelectorAll('.tb .brand-mark, .tb .brand-name, .tb .tb-group, .tb .um-btn')]
      .map((element) => ({ name: element.textContent.trim(), box: element.getBoundingClientRect() }))
      .filter(({ box }) => box.width > 0);
    return {
      overlaps: parts.slice(1).filter(({ box }, i) => box.left < parts[i].box.right).map(({ name }) => name),
      right: parts.at(-1).box.right,
      width: document.documentElement.clientWidth,
    };
  });
  expect(overlaps, 'overlapping parts of the top bar').toEqual([]);
  expect(right).toBeLessThanOrEqual(width);
}

// Sends a value change through the mock gateway once the viewer has subscribed
// to its datapoints; see emit in mock-gateway.js.
async function emit(request, change) {
  await expect(async () => {
    const answer = await request.post('http://127.0.0.1:4188/test/emit', { data: change });
    expect((await answer.json()).reached).toBeGreaterThan(0);
  }).toPass({ timeout: 10_000 });
}

module.exports = { emit, watchConsole, nav, healthy, failing, expectTopBarFits };
