import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-web-test-'));
const bundleOut = path.join(tmpDir, 'authToken.mjs');

await esbuild.build({
  entryPoints: [path.resolve(import.meta.dirname, '../src/api/authToken.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: bundleOut,
});

const { createOnceBootResolver } = await import(pathToFileURL(bundleOut).href);

test('createOnceBootResolver exchanges single-use boot token only once across StrictMode remounts', async () => {
  let exchangeCalls = 0;
  let healthCalls = 0;
  let sessionCalls = 0;

  const resolveBootOnce = createOnceBootResolver({
    bootToken: 'a'.repeat(64),
    getHealth: async () => {
      healthCalls += 1;
      return { status: 'ok', role: 'user' };
    },
    exchangeToken: async (token) => {
      exchangeCalls += 1;
      assert.equal(token.length, 64);
      await new Promise((r) => setTimeout(r, 20));
      return { role: 'user', scopes: ['hosting.read'], csrf_token: 'csrf_1' };
    },
    getSession: async () => {
      sessionCalls += 1;
      return { role: 'user', scopes: ['hosting.read'], csrf_token: 'csrf_2' };
    },
  });

  // Simulate React StrictMode mount -> cleanup -> remount calling resolveBootOnce concurrently
  const [r1, r2] = await Promise.all([resolveBootOnce(), resolveBootOnce()]);
  // And a subsequent invocation after resolution
  const r3 = await resolveBootOnce();

  assert.equal(exchangeCalls, 1);
  assert.equal(healthCalls, 1);
  assert.equal(sessionCalls, 0);
  assert.equal(r1.session?.csrf_token, 'csrf_1');
  assert.equal(r2.session?.csrf_token, 'csrf_1');
  assert.equal(r3.session?.csrf_token, 'csrf_1');
});

test('createOnceBootResolver falls back to getSession when bootToken is absent', async () => {
  let exchangeCalls = 0;
  let sessionCalls = 0;

  const resolveBootOnce = createOnceBootResolver({
    bootToken: null,
    getHealth: async () => ({ status: 'ok', role: 'admin' }),
    exchangeToken: async () => {
      exchangeCalls += 1;
      throw new Error('should not be called');
    },
    getSession: async () => {
      sessionCalls += 1;
      return { role: 'admin', scopes: ['*'], csrf_token: 'csrf_admin' };
    },
  });

  const [r1, r2] = await Promise.all([resolveBootOnce(), resolveBootOnce()]);
  assert.equal(exchangeCalls, 0);
  assert.equal(sessionCalls, 1);
  assert.equal(r1.session?.role, 'admin');
  assert.equal(r2.session?.csrf_token, 'csrf_admin');
});
