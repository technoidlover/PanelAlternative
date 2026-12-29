import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-sftp-test-'));
const output = path.join(temp, 'sftp.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server'; import {SFTPStatus,SFTPSection} from './src/components/SFTPSection'; export * from './src/utils/sftp'; export {api,ApiError} from './src/api/client'; export const status = response => renderToStaticMarkup(React.createElement(SFTPStatus,{response})); export const section = props => renderToStaticMarkup(React.createElement(SFTPSection,props));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const { api, ApiError, publicKeyError, sftpNameError, validSFTPResponse, sftpActions, sftpKeyConfirmed, status, section } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const blob = Buffer.concat([Buffer.from([0,0,0,11]), Buffer.from('ssh-ed25519'), Buffer.from([0,0,0,32]), Buffer.alloc(32, 7)]);
const pub = `ssh-ed25519 ${blob.toString('base64')}`;
const key = { id: 'key/id', name: 'operator', public_key: pub, fingerprint: 'SHA256:fixture', state: 'present', created_at: '2026-12-03T00:00:00Z' };
const response = { enabled: true, port: 30041, username: 'hp_tenant', listen_host: '127.0.0.1', transport: 'ssh_tunnel', directories: ['public_html','app','private','tmp'], keys: [key], limits: { max_keys: 10, max_records: 20 }, capabilities: { shell: false, password_auth: false, public_listener: false, per_tenant_cgroup: true }, applied: { available: true, running: false, host_public_key: pub, host_fingerprint: 'SHA256:host-fixture' } };
const account = { id: 'own/id', username: 'tenant', lifecycle: 'ready', restrictions: [] };

test('SFTP exact GET DTO, optional status_error and absent applied preserve desired state', async () => {
  const original = globalThis.fetch;
  try {
    for (const payload of [response, { ...response, applied: undefined, status_error: 'agent unavailable' }]) {
      globalThis.fetch = async (url, options) => {
        assert.equal(url, '/api/v1/hosting-accounts/own%2Fid/sftp');
        assert.equal(options.credentials, 'same-origin');
        assert.equal(options.signal, controller.signal);
        return new Response(JSON.stringify(payload));
      };
      const controller = new AbortController();
      assert.deepEqual(await api.getSFTP(account.id, controller.signal), JSON.parse(JSON.stringify(payload)));
    }
    for (const payload of [null, {}, { ...response, keys: [{ ...key, state: 'revoked' }] }, { ...response, listen_host: '0.0.0.0' }, { ...response, applied: { running: true } }, { ...response, status_error: 500 }]) {
      globalThis.fetch = async () => new Response(JSON.stringify(payload));
      await assert.rejects(api.getSFTP(account.id), err => err.code === 'invalid_response');
    }
  } finally { globalThis.fetch = original; }
});

test('SFTP mutations use exact bodies, encoded IDs, CSRF and independent idempotency keys; errors keep diagnostics', async () => {
  const original = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify({ job_id: 'job', status: 'queued' }), { status: 202 }); };
  try {
    await api.setSFTP('csrf', account.id, false);
    await api.addSFTPKey('csrf', account.id, { name: key.name, public_key: pub });
    await api.revokeSFTPKey('csrf', account.id, key.id);
    assert.deepEqual(calls.map(call => call.url), ['/api/v1/hosting-accounts/own%2Fid/sftp', '/api/v1/hosting-accounts/own%2Fid/sftp/keys', '/api/v1/hosting-accounts/own%2Fid/sftp/keys/key%2Fid']);
    assert.deepEqual(JSON.parse(calls[0].options.body), { enabled: false });
    assert.deepEqual(JSON.parse(calls[1].options.body), { name: 'operator', public_key: pub });
    assert.equal(calls[2].options.body, undefined);
    assert.deepEqual(calls.map(call => call.options.method), ['POST','POST','DELETE']);
    for (const call of calls) assert.equal(call.options.headers['X-CSRF-Token'], 'csrf');
    assert.equal(new Set(calls.map(call => call.options.headers['Idempotency-Key'])).size, 3);
    for (const code of [403,404,409,503]) {
      globalThis.fetch = async () => new Response(JSON.stringify({ code: 'sftp_error', error: 'Cannot apply' }), { status: code, headers: { 'X-Request-ID': 'sftp-request' } });
      await assert.rejects(api.revokeSFTPKey('csrf', account.id, key.id), err => err instanceof ApiError && err.status === code && err.requestId === 'sftp-request');
    }
  } finally { globalThis.fetch = original; }
});

test('public-key-only validation checks the SSH wire payload; labels use bytes and reject control/surrounding whitespace', () => {
  assert.equal(publicKeyError(pub), null);
  for (const value of ['', `${pub} comment`, `${pub}\n`, `${pub}\n${pub}`, `restrict ${pub}`, '-----BEGIN OPENSSH PRIVATE KEY-----', pub.replace('ssh-ed25519 ', 'ssh-rsa '), `ssh-ed25519 ${Buffer.alloc(51).toString('base64')}`, `ssh-ed25519 ${'é'.repeat(68)}`]) assert.ok(publicKeyError(value));
  for (const value of ['a', 'é'.repeat(32), 'laptop public']) assert.equal(sftpNameError(value), null);
  for (const value of ['', 'a'.repeat(65), 'é'.repeat(33), ' space', 'space ', 'line\nbreak', 'a\0b', 'a\u0085b']) assert.ok(sftpNameError(value));
});

test('SFTP actions cover quotas, tombstone limits, failed/suspended recovery, first setup and busy lifecycle', () => {
  assert.deepEqual(sftpActions(account, response, false), { add: true, enable: false, disable: true, revoke: true });
  for (const restriction of ['disk_over_limit','admin_suspended','billing_suspended']) assert.deepEqual(sftpActions({ ...account, restrictions: [restriction] }, response, false), { add: false, enable: false, disable: true, revoke: true });
  assert.deepEqual(sftpActions({ ...account, lifecycle: 'failed' }, response, false), { add: false, enable: false, disable: true, revoke: true });
  const allFalse = { add: false, enable: false, disable: false, revoke: false };
  for (const lifecycle of ['provisioning','deleting','deleted','unknown']) assert.deepEqual(sftpActions({ ...account, lifecycle }, response, false), allFalse);
  assert.deepEqual(sftpActions(account, response, true), allFalse);
  assert.equal(sftpActions(account, { ...response, keys: Array(10).fill(key) }, false).add, false);
  assert.equal(sftpActions(account, { ...response, keys: Array(20).fill({ ...key, state: 'absent' }) }, false).add, false);
  const firstSetup = { ...response, enabled: false, port: 0, keys: [], applied: undefined, status_error: 'not provisioned' };
  assert.equal(sftpActions(account, firstSetup, false).add, true);
  assert.equal(sftpActions(account, firstSetup, false).enable, false);
  assert.equal(sftpActions(account, { ...firstSetup, keys: [key] }, false).enable, true);
  assert.equal(sftpActions(account, { ...response, applied: undefined, status_error: 'unavailable' }, false).revoke, true);
  assert.equal(sftpKeyConfirmed('operator', key), true);
  assert.equal(sftpKeyConfirmed('operator ', key), false);
  assert.equal(sftpKeyConfirmed('operator', { ...key, state: 'absent' }), false);
});

test('native applied state is independent of desired; missing applied never fabricates host identity or running', () => {
  const html = status(response);
  assert.match(html, /Mục tiêu SFTP/); assert.match(html, /Đã dừng/); assert.match(html, /SHA256:host-fixture/);
  assert.match(html, /127.0.0.1:10022:127.0.0.1:30041/);
  assert.match(html, /&lt;ssh-operator&gt;@&lt;server&gt;/);
  assert.match(html, /nologin/); assert.match(html, /gateway/); assert.match(html, /cổng 22 không bị thay đổi/);
  const unavailable = status({ ...response, applied: undefined, status_error: '<agent failure>' });
  assert.match(unavailable, /&lt;agent failure&gt;/); assert.doesNotMatch(unavailable, /SHA256:host-fixture|Đang chạy|Đã dừng/);
  const readOnly = section({ account, scopes: ['hosting.read'], refreshSignal: 0 });
  assert.match(readOnly, /Đang tải SFTP/); assert.doesNotMatch(readOnly, /<form|textarea/);
  assert.equal(validSFTPResponse(response), true);
});
