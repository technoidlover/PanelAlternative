import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.themes-test-', import.meta.url)));
const output = path.join(temp, 'themes.cjs');
await esbuild.build({
  stdin: {
    contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
      import {ShellLayout} from './src/components/ShellLayout';
      export * from './src/utils/theme';
      export {toolSearchShortcutAllowed} from './src/components/ShellLayout';
      export const shell = props => renderToStaticMarkup(React.createElement(ShellLayout, props));`,
    resolveDir: fileURLToPath(new URL('..', import.meta.url)),
  },
  bundle: true, platform: 'node', format: 'cjs', outfile: output,
});
const { DEFAULT_THEME, THEME_STORAGE_KEY, normalizeTheme, readTheme, applyTheme, saveTheme, initializeTheme, toolSearchShortcutAllowed, shell } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

function withBrowser(windowValue, documentValue, run) {
  const priorWindow = Object.getOwnPropertyDescriptor(globalThis, 'window');
  const priorDocument = Object.getOwnPropertyDescriptor(globalThis, 'document');
  Object.defineProperty(globalThis, 'window', { configurable: true, value: windowValue });
  Object.defineProperty(globalThis, 'document', { configurable: true, value: documentValue });
  try { run(); } finally {
    if (priorWindow) Object.defineProperty(globalThis, 'window', priorWindow); else delete globalThis.window;
    if (priorDocument) Object.defineProperty(globalThis, 'document', priorDocument); else delete globalThis.document;
  }
}

test('Meridian is the SSR-safe default and only the named themes are accepted', () => {
  assert.equal(DEFAULT_THEME, 'meridian');
  for (const value of [null, undefined, '', 'dark', 'light', 'Jupiter', '{}', 1, {}, 'meridian']) {
    assert.equal(normalizeTheme(value), 'meridian');
  }
  assert.equal(normalizeTheme('jupiter'), 'jupiter');
  withBrowser(undefined, undefined, () => {
    assert.equal(readTheme(), 'meridian');
    assert.equal(initializeTheme(), 'meridian');
    assert.equal(saveTheme('jupiter'), 'jupiter');
  });
});

test('initialization reads only the theme key, applies the dataset and never writes storage', () => {
  for (const [stored, expected] of [[null, 'meridian'], ['dark', 'meridian'], ['jupiter', 'jupiter'], ['meridian', 'meridian']]) {
    const reads = [];
    const doc = { documentElement: { dataset: {} } };
    withBrowser({ localStorage: {
      getItem(key) { reads.push(key); return stored; },
      setItem() { assert.fail('initialization must not write storage'); },
    } }, doc, () => {
      assert.equal(initializeTheme(), expected);
      assert.equal(doc.documentElement.dataset.theme, expected);
      assert.deepEqual(reads, ['hosting-native.theme.v1']);
    });
  }
});

test('selection changes the root and persists only the theme, leaving authentication untouched', () => {
  const values = new Map([['auth', 'unchanged']]);
  const doc = { documentElement: { dataset: {} } };
  withBrowser({ localStorage: { setItem: (key, value) => values.set(key, value) } }, doc, () => {
    assert.equal(saveTheme('jupiter'), 'jupiter');
    assert.equal(doc.documentElement.dataset.theme, 'jupiter');
    assert.deepEqual([...values], [['auth', 'unchanged'], [THEME_STORAGE_KEY, 'jupiter']]);
    assert.equal(saveTheme('bad-value'), 'meridian');
    assert.equal(values.get(THEME_STORAGE_KEY), 'meridian');
    assert.equal(applyTheme('jupiter'), 'jupiter');
    assert.equal(values.get(THEME_STORAGE_KEY), 'meridian');
  });
});

test('blocked storage getters, reads and writes do not prevent theme changes', () => {
  for (const browser of [
    { get localStorage() { throw new Error('blocked'); } },
    { localStorage: { getItem() { throw new Error('blocked'); }, setItem() { throw new Error('quota'); } } },
  ]) {
    const doc = { documentElement: { dataset: {} } };
    withBrowser(browser, doc, () => {
      assert.equal(readTheme(), 'meridian');
      assert.equal(saveTheme('jupiter'), 'jupiter');
      assert.equal(doc.documentElement.dataset.theme, 'jupiter');
    });
  }
});

test('Ctrl+K and Command+K focus search while slash keeps its native editing exclusions', () => {
  const event = { key: 'k', ctrlKey: true, metaKey: false, altKey: false, shiftKey: false, defaultPrevented: false, target: { closest: () => ({}) } };
  assert.equal(toolSearchShortcutAllowed(event), true);
  assert.equal(toolSearchShortcutAllowed({ ...event, key: 'K', ctrlKey: false, metaKey: true }), true);
  assert.equal(toolSearchShortcutAllowed({ ...event, ctrlKey: false }), false);
  for (const flag of ['altKey', 'shiftKey', 'defaultPrevented']) assert.equal(toolSearchShortcutAllowed({ ...event, [flag]: true }), false);
  assert.equal(toolSearchShortcutAllowed({ ...event, key: '/', ctrlKey: false }), false);
  assert.equal(toolSearchShortcutAllowed({ ...event, key: '/', ctrlKey: false, target: null }), true);
});

test('the shell exposes an account-facing native theme selector without altering navigation or logout', () => {
  withBrowser(undefined, undefined, () => {
    const html = shell({ role: 'user', scopes: ['hosting.read'], navItems: [{ id: 'files', label: 'Tệp' }], activeNav: 'files',
      onSelectNav() {}, onLogout() {}, loggingOut: false, activePollCount: 0, children: 'Current content' });
    assert.match(html, /<label[^>]*>Giao diện<\/label>/);
    assert.match(html, /<select[^>]*aria-describedby=/);
    assert.match(html, /<option value="meridian" selected="">Meridian<\/option>/);
    assert.match(html, /<option value="jupiter">Jupiter<\/option>/);
    assert.match(html, /Chọn giao diện bảng điều khiển của bạn/);
    assert.match(html, /aria-current="page"/);
    assert.match(html, /Hosting Native/);
    assert.match(html, /Đăng xuất/);
    assert.match(html, /Current content/);
  });
});
