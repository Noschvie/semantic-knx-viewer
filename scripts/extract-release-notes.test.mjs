// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { test } from 'node:test';
import { extractSection, releaseNotes, unwrapLines } from './extract-release-notes.mjs';

const REPO = 'Noschvie/semantic-knx-viewer';
const changelog = `# Changelog

Unreleased
----------

2026-12-30.1
------------

### Fixed

- Second
  line

2026-12-30
----------

2026-12-24
----------

- Oldest
`;

test('only the section of the version is returned', () => {
  assert.equal(extractSection(changelog, 'v2026.12.30.1'), '### Fixed\n\n- Second\n  line');
  assert.equal(extractSection(changelog, 'v2026.12.24'), '- Oldest');
  assert.equal(extractSection(changelog.replaceAll('\n', '\r\n'), 'v2026.12.24'), '- Oldest');
});

test('an unknown version has no section', () => {
  assert.equal(extractSection(changelog, 'v2026.12.3'), null);
  assert.equal(releaseNotes(changelog, 'v2026.12.3', REPO), null);
});

test('the notes contain the section and a link to the changelog of the tag', () => {
  assert.equal(releaseNotes(changelog, 'v2026.12.30.1', REPO), '### Fixed\n\n- Second line\n\n---\n\n'
    + `All versions: [CHANGELOG.md](https://github.com/${REPO}/blob/v2026.12.30.1/CHANGELOG.md)\n`);
});

test('an empty section leads to a link only', () => {
  assert.equal(releaseNotes(changelog, 'v2026.12.30', REPO),
    `See [CHANGELOG.md](https://github.com/${REPO}/blob/v2026.12.30/CHANGELOG.md) for details.\n`);
});

test('wrapped lines are joined, the structure is kept', () => {
  const input = [
    '### Added', 'text', '', '- **A** — first', '  second', '  - nested', '    third', '- B', '',
    '| a | b |', '| --- | --- |', '| 1 | 2 |', '', '```bash', 'one', '  two', '```', 'after',
  ].join('\n');
  assert.equal(unwrapLines(input), [
    '### Added', 'text', '', '- **A** — first second', '  - nested third', '- B', '',
    '| a | b |', '| --- | --- |', '| 1 | 2 |', '', '```bash', 'one', '  two', '```', 'after',
  ].join('\n'));
});

test('notes stay below the limit of GitHub', () => {
  const long = changelog.replace('- Oldest', '- entry\n'.repeat(20_000));
  const notes = releaseNotes(long, 'v2026.12.24', REPO);
  assert.ok(notes.length < 125_000);
  assert.match(notes, /- entry\n\n_Shortened/);
});
