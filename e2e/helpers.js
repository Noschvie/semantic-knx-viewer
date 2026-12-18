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

module.exports = { watchConsole, nav };
