// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

import { extractSection } from './extract-release-notes.mjs';

const script = fileURLToPath(new URL('update-changelog-for-release.mjs', import.meta.url));
const changelog = '# Changelog\n\nUnreleased\n----------\n\n- New\n\n0.4.0 (2026-12-24)\n------------------\n\n- Old\n';

// The script changes the CHANGELOG.md above its own folder, so it runs as a copy.
function project(t) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'changelog-'));
  t.after(() => fs.rmSync(root, { recursive: true }));
  fs.mkdirSync(path.join(root, 'scripts'));
  fs.copyFileSync(script, path.join(root, 'scripts', 'update.mjs'));
  const file = path.join(root, 'CHANGELOG.md');
  fs.writeFileSync(file, changelog);
  return {
    read: () => fs.readFileSync(file, 'utf-8'),
    add: (text) => fs.writeFileSync(file, fs.readFileSync(file, 'utf-8').replace('----------\n', `----------\n\n${text}\n`)),
    release: (version) => spawnSync(process.execPath, [path.join(root, 'scripts', 'update.mjs'), version]).status,
  };
}

test('two releases on one day get their own sections, which the release notes find', (t) => {
  const p = project(t);
  assert.equal(p.release('v2026.12.30'), 0);
  p.add('- Newer');
  assert.equal(p.release('v2026.12.30.1'), 0);
  assert.match(p.read(), /^Unreleased\n-{10}\n\n2026-12-30\.1\n-{12}\n/m);
  assert.equal(extractSection(p.read(), 'v2026.12.30.1'), '- Newer');
  assert.equal(extractSection(p.read(), 'v2026.12.30'), '- New');
  assert.match(p.read(), /^0\.4\.0 \(2026-12-24\)$/m);
});

test('a version is released once, also when only the further release exists', (t) => {
  const p = project(t);
  assert.equal(p.release('v2026.12.30.1'), 0);
  assert.equal(p.release('v2026.12.30.1'), 1);
  assert.equal(p.release('v2026.12.30'), 0);
});

test('anything but a real date is refused and changes nothing', (t) => {
  const p = project(t);
  for (const version of ['v0.5.0', 'v2026.2.3', 'v2026.02.31', 'v2026.13.01', 'v2026.12.30.0', 'v2026.12.30-rc1', '']) {
    assert.equal(p.release(version), 1, version);
  }
  assert.equal(p.read(), changelog);
});
