import test from 'node:test';
import assert from 'node:assert/strict';
import esbuild from 'esbuild';
import { fileURLToPath } from 'node:url';

const build = await esbuild.build({
  entryPoints: [fileURLToPath(new URL('../src/utils/fileVisibility.ts', import.meta.url))],
  bundle: true, platform: 'node', format: 'esm', write: false,
});
const { FILE_VISIBILITY_STORAGE_KEY, hasHiddenPath, visibleFileEntries, visibleAncestor, readShowHidden, saveShowHidden } =
  await import('data:text/javascript;base64,' + Buffer.from(build.outputFiles[0].text).toString('base64'));

function withWindow(value, run) {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'window');
  try {
    if (value === undefined) delete globalThis.window;
    else Object.defineProperty(globalThis, 'window', { configurable: true, value });
    run();
  } finally {
    if (original) Object.defineProperty(globalThis, 'window', original);
    else delete globalThis.window;
  }
}

test('hidden paths use slash segments, including dot and dot-dot, rather than extensions', () => {
  for (const path of ['', '/', '///', 'a.txt', 'a..txt', '/a.txt//b.tar.gz/', 'a/b/c']) {
    assert.equal(hasHiddenPath(path), false, path);
  }
  for (const path of ['.', '..', '...', '.secret', '/.secret/', 'a/.secret/x', '//a///.secret//x/', 'a/./b', 'a/../b', 'a/.../b', 'a/.first/.second']) {
    assert.equal(hasHiddenPath(path), true, path);
  }
});

test('visible ancestor normalizes empty segments and stops before the first hidden segment', () => {
  for (const [path, expected] of [
    ['', ''], ['///', ''], ['a/b', 'a/b'], ['/a//b/', 'a/b'], ['a.txt/b..txt', 'a.txt/b..txt'],
    ['a/.secret/x', 'a'], ['.secret', ''], ['/.secret/x', ''],
    ['//a///b//.first/c/.second/', 'a/b'], ['a/./b', 'a'], ['a/../b', 'a'], ['../a', ''], ['a/.../b', 'a'],
  ]) assert.equal(visibleAncestor(path), expected, path);
});

test('entry filtering uses the entire path, preserves order and objects, and never mutates input', () => {
  const entry = (path, name) => Object.freeze({ path, name, type: 'file', size: 0, modified_at: '' });
  const entries = Object.freeze([
    entry('public/a.txt', '.misleading'),
    entry('public/.secret/normal.txt', 'normal.txt'),
    entry('.env', 'env'),
    entry('public/b..txt', 'b..txt'),
    entry('public/../normal.txt', 'normal.txt'),
  ]);
  const snapshot = [...entries];
  const visible = visibleFileEntries(entries, false);
  assert.deepEqual(visible, [entries[0], entries[3]]);
  assert.equal(visible[0], entries[0]);
  const all = visibleFileEntries(entries, true);
  assert.deepEqual(all, snapshot);
  assert.notEqual(all, entries);
  assert.deepEqual(entries, snapshot);
  assert.deepEqual(visibleFileEntries([], false), []);
});

test('storage reads accept only the exact literal true and use the versioned key', () => {
  assert.equal(FILE_VISIBILITY_STORAGE_KEY, 'hosting-native.files.show-hidden.v1');
  for (const value of [null, undefined, '', 'false', 'TRUE', 'True', '1', ' true', 'true ', '"true"', '{}', true, 'true']) {
    withWindow({ localStorage: { getItem(key) {
      assert.equal(key, FILE_VISIBILITY_STORAGE_KEY);
      return value;
    } } }, () => assert.equal(readShowHidden(), value === 'true'));
  }
});

test('storage persists only literal preference values under the fixed key', () => {
  const values = new Map();
  const calls = [];
  withWindow({ localStorage: {
    getItem: key => values.get(key) ?? null,
    setItem(key, value) { calls.push([key, value]); values.set(key, value); },
  } }, () => {
    assert.equal(readShowHidden(), false);
    assert.equal(saveShowHidden(true), true);
    assert.equal(readShowHidden(), true);
    assert.equal(saveShowHidden(false), true);
    assert.equal(readShowHidden(), false);
  });
  assert.deepEqual(calls, [[FILE_VISIBILITY_STORAGE_KEY, 'true'], [FILE_VISIBILITY_STORAGE_KEY, 'false']]);
});

test('unavailable or blocked storage safely defaults to false and reports failed writes', () => {
  const blocked = () => { throw new DOMException('Blocked', 'SecurityError'); };
  for (const value of [
    undefined, {}, { localStorage: null },
    { get localStorage() { return blocked(); } },
    { localStorage: { getItem: blocked, setItem: blocked } },
  ]) withWindow(value, () => {
    assert.equal(readShowHidden(), false);
    assert.equal(saveShowHidden(true), false);
    assert.equal(saveShowHidden(false), false);
  });
});
