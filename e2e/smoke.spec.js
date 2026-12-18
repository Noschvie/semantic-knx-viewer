// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

const { test, expect } = require('@playwright/test');

test('healthz answers ok', async ({ page }) => {
  const response = await page.goto('/healthz');
  expect(response.status()).toBe(200);
  await expect(page.locator('body')).toHaveText('ok');
});

test('unknown paths are not found', async ({ request }) => {
  const response = await request.get('/does-not-exist');
  expect(response.status()).toBe(404);
});
