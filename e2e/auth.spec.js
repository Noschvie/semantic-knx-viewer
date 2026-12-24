// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Sign-in with Keycloak (phase 2): the viewer on 4187 with OIDC_ISSUER_URL
// pointing at the mock provider (mock-oidc.js).
const { test, expect } = require('@playwright/test');
const { watchConsole } = require('./helpers');

const mock = 'http://127.0.0.1:4184';

// Plays the login form of the mock provider.
async function signIn(page, username, password = 'test-password') {
  await expect(page.getByRole('heading', { name: 'Test Keycloak' })).toBeVisible();
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

async function signOut(page) {
  await page.locator('.usermenu > summary').click();
  await page.locator('.usermenu').getByRole('button', { name: 'Sign out' }).click();
}

test('pages ask for sign-in and return to the requested page afterwards', async ({ page }) => {
  const problems = watchConsole(page);
  const response = await page.goto('/datapoints');
  expect(response.status()).toBe(401);
  await expect(page.getByRole('heading', { name: 'Sign in', level: 1 })).toBeVisible();
  await expect(page.locator('body')).not.toContainText('No sign-in');
  await expect(page.locator('.status-bar')).toHaveCount(0);

  await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
  await signIn(page, 'alice');

  await expect(page).toHaveURL(/\/datapoints$/);
  await expect(page.getByRole('heading', { name: 'Datapoints', level: 1 })).toBeVisible();
  await expect(page.locator('.usermenu .um-first')).toHaveText('alice');
  await expect(page.locator('.usermenu')).not.toContainText('No sign-in');
  // The browser logs the intended 401 of the first request as a console error.
  expect(problems.filter((p) => !p.includes('status of 401'))).toEqual([]);
});

test('a user without the client role sees access denied', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
  await signIn(page, 'bob');

  await expect(page.getByRole('heading', { name: 'Access denied', level: 1 })).toBeVisible();
  await expect(page.getByText('bob has no access')).toBeVisible();
  await expect(page.locator('main code').first()).toHaveText('knx-viewer');
  await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);

  const response = await page.goto('/datapoints');
  expect(response.status()).toBe(403);
  await expect(page.getByRole('heading', { name: 'Datapoints', level: 1 })).toHaveCount(0);

  await page.getByRole('button', { name: 'Sign out' }).first().click();
  await expect(page).toHaveURL(/127\.0\.0\.1:4187\/$/);
});

test('wrong credentials at the provider do not sign in', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
  await signIn(page, 'alice', 'wrong-password');
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Sign in', level: 1 })).toBeVisible();
});

test('sign-out ends the session and the Keycloak session', async ({ page, request }) => {
  await request.delete(`${mock}/test/logouts`);
  await page.goto('/');
  await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
  await signIn(page, 'alice');
  await expect(page.locator('.usermenu .um-first')).toHaveText('alice');

  await signOut(page);
  await expect(page).toHaveURL(/127\.0\.0\.1:4187\/$/);
  await expect(page.getByRole('heading', { name: 'Sign in', level: 1 })).toBeVisible();
  expect(await (await request.get(`${mock}/test/logouts`)).json()).toEqual([{ idTokenHint: true }]);

  // The old session is gone: protected pages ask for sign-in again.
  const response = await page.goto('/datapoints');
  expect(response.status()).toBe(401);
});

test('protected URLs give nothing without a session', async ({ request }) => {
  for (const path of ['/', '/live', '/live/events', '/datapoints', '/devices', '/locations', '/functions', '/service', '/unknown']) {
    const response = await request.get(path);
    expect(response.status(), path).toBe(401);
    expect(await response.text(), path).not.toContain('Datapoints');
  }
  const ok = await request.get('/healthz');
  expect(ok.status()).toBe(200);

  // A forged logout without the CSRF token of a session changes nothing.
  const forged = await request.post('/auth/logout', { form: { csrf_token: 'forged' }, maxRedirects: 0 });
  expect([303, 403]).toContain(forged.status());
});

test('tokens and secrets never reach the page, the storage or the cookies', async ({ page, context }) => {
  await page.goto('/');
  await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
  await signIn(page, 'alice');
  await expect(page.locator('.usermenu .um-first')).toHaveText('alice');

  const html = await page.content();
  expect(html).not.toContain('e2e-secret');
  expect(html).not.toMatch(/eyJ[\w-]+\.[\w-]+\.[\w-]+/);

  const storage = await page.evaluate(() => JSON.stringify({ ...localStorage, ...sessionStorage }));
  expect(storage).not.toMatch(/eyJ|e2e-secret/);

  const cookies = await context.cookies();
  expect(cookies.map((cookie) => cookie.name)).toEqual(['knx_viewer_session']);
  expect(cookies[0].httpOnly).toBe(true);
  expect(cookies[0].sameSite).toBe('Lax');
  expect(cookies[0].value).not.toMatch(/eyJ/);
});
