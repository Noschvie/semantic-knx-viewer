// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The idle timeout of the sign-in session (#24): the viewer on 4190 has
// SESSION_IDLE_TIMEOUT=1m, the shortest the viewer accepts, and reloads its
// live parts every 5 s. Reloads on the timer must not keep the session alive;
// Retry is the user's own request and does.
const { test, expect } = require('@playwright/test');

const gateway = 'http://127.0.0.1:4188';
const idleTimeout = 60_000;

test('reloads on the timer do not keep the session alive, Retry does', async ({ page, request }) => {
  test.setTimeout(180_000);
  await request.post(`${gateway}/test/reset`);
  // Fails the figures of the overview, so it offers Retry.
  await request.post(`${gateway}/test/scenario`, { data: { fail: ['/api/v2/stats', '/api/v2/health'] } });

  const polls = [];
  const others = [];
  page.on('request', (req) => {
    if (!req.url().includes('/fragments/')) return;
    (req.headers()['x-viewer-poll'] === '1' ? polls : others).push(req.url());
  });

  try {
    await page.goto('/');
    await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
    await page.getByLabel('Username').fill('alice');
    await page.getByLabel('Password').fill('test-password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    const signedIn = Date.now();
    const retry = page.getByRole('button', { name: /Retry/ }).first();
    await expect(retry).toBeVisible();

    // Without activity: the page keeps reloading, then the session would end
    // 60 s after the sign-in. Retry at 30 s moves that to 60 s after the click.
    await page.waitForTimeout(30_000);
    expect(polls.length).toBeGreaterThanOrEqual(4);
    expect(others).toEqual([]);
    await retry.click();
    const clicked = Date.now();
    await expect.poll(() => others.length, { timeout: 5_000 }).toBeGreaterThan(0);
    expect(others.every((url) => url.includes('force=1'))).toBe(true);

    // The next reload after the idle timeout shows the sign-in page.
    await expect(page.getByRole('heading', { name: 'Sign in', level: 1 })).toBeVisible({ timeout: 2 * idleTimeout });
    const ended = Date.now();
    expect(ended - clicked).toBeGreaterThanOrEqual(idleTimeout - 5_000);
    expect(ended - signedIn).toBeGreaterThan(idleTimeout + 20_000);
    await expect(page).toHaveURL(/\/$/);
    await expect(page.locator('body')).not.toContainText('Not available');

    // Signing in again returns to the page, not to a fragment.
    await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
    await page.getByLabel('Username').fill('alice');
    await page.getByLabel('Password').fill('test-password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    expect(new URL(page.url()).pathname).toBe('/');
  } finally {
    await request.post(`${gateway}/test/reset`);
  }
});
