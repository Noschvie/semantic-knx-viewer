// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Load test (K15): five sessions at once keep different pages open against
// the mock gateway. Their live parts reload every POLL_INTERVAL (5 s), the
// caches live METRICS_CACHE_TTL (5 s). The gateway must see each path at
// most once per cache period, however many sessions ask, and the viewer
// must keep answering quickly.
const { test, expect } = require('@playwright/test');
const { emit, watchConsole } = require('./helpers');

const gateway = 'http://127.0.0.1:4188';
const ttlSeconds = 5;
const windowSeconds = 17;
const pages = ['/', '/service', '/datapoints', '/datapoints/dp-120', '/datapoints/dp-120?range=7d'];
const p95Limit = 1000; // ms; the viewer reads from its caches

test('five parallel sessions cost the gateway one request per path and cache period', async ({ browser, request }, testInfo) => {
  test.setTimeout(120_000);
  await request.post(`${gateway}/test/reset`);

  const durations = [];
  const reloads = pages.map(() => 0);
  const contexts = await Promise.all(pages.map(() => browser.newContext({ baseURL: testInfo.project.use.baseURL })));
  const sessions = await Promise.all(contexts.map((context) => context.newPage()));
  const problems = sessions.map((page) => watchConsole(page));
  sessions.forEach((page, i) => {
    page.on('requestfinished', (req) => {
      if (!new URL(req.url()).pathname.startsWith('/fragments/')) return;
      reloads[i]++;
      const t = req.timing();
      if (t.responseEnd >= 0) durations.push(t.responseEnd);
    });
  });
  await Promise.all(sessions.map((page, i) => page.goto(pages[i])));
  await new Promise((resolve) => setTimeout(resolve, windowSeconds * 1000));
  await Promise.all(contexts.map((context) => context.close()));

  const counts = await (await request.get(`${gateway}/test/requests`)).json();
  const cap = Math.ceil(windowSeconds / ttlSeconds) + 1;
  const summary = Object.entries(counts).map(([path, n]) => `${path} ${n}`);
  testInfo.annotations.push({ type: 'gateway requests', description: summary.join(', ') });

  // every session reloaded its live parts several times ...
  reloads.forEach((n, i) => expect(n, `reloads of ${pages[i]}`).toBeGreaterThanOrEqual(3));
  durations.sort((a, b) => a - b);
  expect(durations.length).toBeGreaterThanOrEqual(pages.length * 3);
  const p95 = durations[Math.min(durations.length - 1, Math.floor(durations.length * 0.95))];
  testInfo.annotations.push({
    type: 'fragment response time',
    description: `${durations.length} reloads, median ${durations[Math.floor(durations.length / 2)].toFixed(0)} ms, p95 ${p95.toFixed(0)} ms, max ${durations.at(-1).toFixed(0)} ms`,
  });
  expect(p95, 'p95 of the reloads').toBeLessThan(p95Limit);

  // ... and the gateway was asked once per cache period for all of them. The
  // detail page reads its one datapoint and its relations (device, functions)
  // at every reload instead (not cached on purpose: they show the state of
  // now), so those paths are bounded per open page.
  // The two ranges of dp-120 are two cache entries behind one gateway path.
  expect(Object.keys(counts).length).toBeGreaterThan(0);
  const detailPages = pages.filter((path) => path.startsWith('/datapoints/dp-120')).length;
  const limits = {
    '/api/v2/datapoints/dp-120': detailPages * cap,
    '/api/v2/datapoints/dp-120/device': detailPages * cap,
    '/api/v2/datapoints/dp-120/functions': detailPages * cap,
    '/api/v2/datapoints/dp-120/history-events': 2 * cap,
  };
  for (const [path, n] of Object.entries(counts)) {
    expect(n, `${path} within ${windowSeconds} s (${summary.join(', ')})`).toBeLessThanOrEqual(limits[path] ?? cap);
  }
  expect(problems.flat()).toEqual([]);
});

// K20: the sessions on the Live page share one WebSocket of the viewer.
test('five sessions on the Live page share one gateway connection', async ({ browser, request }, testInfo) => {
  test.setTimeout(150_000);
  const sockets = async () => (await request.get(`${gateway}/test/ws`)).json();
  // connections of the viewers that earlier tests used close after 30 s
  await expect.poll(async () => (await sockets()).clients, { timeout: 45_000, intervals: [1000] }).toBe(0);
  await request.post(`${gateway}/test/reset`);

  const contexts = await Promise.all(pages.map(() => browser.newContext({ baseURL: testInfo.project.use.baseURL })));
  const sessions = await Promise.all(contexts.map((context) => context.newPage()));
  const problems = sessions.map((page) => watchConsole(page));
  await Promise.all(sessions.map((page) => page.goto('/live')));
  for (const page of sessions) await expect(page.locator('[data-live-state]')).toContainText('Live since');
  // one connection, each of the 130 datapoints subscribed once
  await expect.poll(sockets).toMatchObject({ clients: 1, subscriptions: 130 });

  for (let i = 0; i < windowSeconds; i++) {
    await emit(request, { id: 'dp-120', value: String(20 + i), count: 5 });
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
  for (const page of sessions) {
    await expect(page.locator('[data-live-total]')).toHaveText(`${5 * windowSeconds} events since the page was opened`);
    await expect(page.locator('.live-marker')).toHaveCount(0); // nothing skipped, nothing interrupted
  }
  expect(await sockets()).toMatchObject({ clients: 1, subscriptions: 130 });
  const counts = await (await request.get(`${gateway}/test/requests`)).json();
  const cap = Math.ceil(windowSeconds / ttlSeconds) + 2; // and the time to open five pages
  expect(counts['/messaging/ws']).toBe(1);
  for (const [path, n] of Object.entries(counts)) expect(n, path).toBeLessThanOrEqual(cap);

  // four pages leave: the connection stays; the last one leaves: it closes
  await Promise.all(contexts.slice(1).map((context) => context.close()));
  await new Promise((resolve) => setTimeout(resolve, 2000));
  expect((await sockets()).clients).toBe(1);
  await contexts[0].close();
  await expect.poll(async () => (await sockets()).clients, { timeout: 45_000, intervals: [1000] }).toBe(0);
  expect(new Set((await sockets()).actions)).toEqual(new Set(['subscribe']));
  expect(problems.flat()).toEqual([]);
});
