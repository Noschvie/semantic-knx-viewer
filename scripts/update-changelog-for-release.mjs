#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Update CHANGELOG.md for a release: rename the "Unreleased" section to the
 * released version with its date and add a new empty "Unreleased" section.
 *
 * Usage: node scripts/update-changelog-for-release.mjs <version> [YYYY-MM-DD]
 * Example: node scripts/update-changelog-for-release.mjs v0.1.0
 *
 * The date defaults to today (UTC).
 */

import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const dirname = path.dirname(fileURLToPath(import.meta.url));

const version = process.argv[2];
if (!version) {
  console.error('❌ Error: Version argument required (e.g., v0.1.0)');
  process.exit(1);
}

const match = version.match(/^v?((?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*))$/);
if (!match) {
  console.error(`❌ Error: Invalid version format "${version}" (expected: v0.1.0)`);
  process.exit(1);
}

const releaseDate = process.argv[3] ?? new Date().toISOString().slice(0, 10);
// The pattern alone accepts dates such as 2026-02-31; a real date survives the
// round trip through Date unchanged.
if (
  !/^\d{4}-\d{2}-\d{2}$/.test(releaseDate)
  || Number.isNaN(Date.parse(`${releaseDate}T00:00:00Z`))
  || new Date(`${releaseDate}T00:00:00Z`).toISOString().slice(0, 10) !== releaseDate
) {
  console.error(`❌ Error: Invalid date "${releaseDate}" (expected: YYYY-MM-DD)`);
  process.exit(1);
}

const changelogPath = path.resolve(dirname, '../CHANGELOG.md');
if (!fs.existsSync(changelogPath)) {
  console.error(`❌ Error: CHANGELOG.md not found at ${changelogPath}`);
  process.exit(1);
}

const original = fs.readFileSync(changelogPath, 'utf-8');
const usesCrlf = original.includes('\r\n');
let content = original.replace(/\r\n/g, '\n');

// "Unreleased\n----------" (Keep a Changelog style)
const unreleased = /^Unreleased[ \t]*\n-+[ \t]*\n/m;
if (!unreleased.test(content)) {
  console.error('❌ Error: Could not find "Unreleased" section in CHANGELOG.md');
  console.error('Expected format:');
  console.error('Unreleased');
  console.error('----------');
  process.exit(1);
}

// A rerun of the release workflow after the changelog commit must not add the
// release a second time.
const released = new RegExp(`^${match[1].replace(/\./g, '\\.')} \\(`, 'm');
if (released.test(content)) {
  console.error(`❌ Error: CHANGELOG.md already contains a section for ${match[1]}`);
  process.exit(1);
}

const heading = `${match[1]} (${releaseDate})`;
content = content.replace(
  unreleased,
  `Unreleased\n----------\n\n${heading}\n${'-'.repeat(heading.length)}\n`,
);

if (usesCrlf) {
  content = content.replace(/\n/g, '\r\n');
}
fs.writeFileSync(changelogPath, content, 'utf-8');

console.log('✅ Successfully updated CHANGELOG.md');
console.log(`   Renamed "Unreleased" → "${heading}"`);
console.log('   Created new "Unreleased" section for next release');
