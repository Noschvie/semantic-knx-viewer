// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Helpers shared by the browser tests.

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
    const bad = (await overview.text()).includes('Not available') || (await service.text()).includes('Not available');
    if (!bad) return;
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
  throw new Error('the viewer did not recover from the failed reads');
}

module.exports = { watchConsole, nav, healthy };
