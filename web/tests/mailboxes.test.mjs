import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.mailboxes-', import.meta.url)));
const output = path.join(temp, 'mailboxes.cjs');
await esbuild.build({ stdin: {
  contents: `import React from 'react'; import {renderToStaticMarkup} from 'react-dom/server';
    import {MailboxList} from './src/components/MailboxesSection';
    export * from './src/utils/mailboxes';
    export {mailboxRetryNeeded} from './src/components/MailboxesSection';
    export {api,ApiError} from './src/api/client';
    export const list = props => renderToStaticMarkup(React.createElement(MailboxList, props));`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const m = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const now = Date.parse('2026-12-04T00:00:00Z');
const domain = { id: 'md/a', hostname: 'example.test', state: 'verified', domain_present: true, ownership_verified: true, verification_expires_at: new Date(now + 86400000).toISOString() };
const mailbox = { id: 'mb/a', mail_domain_id: domain.id, local_part: 'info', address: 'info@example.test', state: 'present', revision: 3, ownership_verified: true, domain_present: true, verification_expires_at: domain.verification_expires_at, created_at: new Date(now).toISOString() };
const response = { data: [mailbox], port: 40123, listen_host: '127.0.0.1', transport: 'ssh_tunnel', applied: { available: true, running: false, port: 40122 }, limits: { max_mailboxes: 20, max_records: 40 }, capabilities: { imap: true, lmtp_local: true, public_listener: false, sending: false, mail_storage_in_account_quota: true, per_mailbox_quota: false } };
const account = { id: 'host/a', lifecycle: 'ready', restrictions: [] };
const scopes = ['hosting.read', 'hosting.mailboxes'];

test('mailbox policy separates read-only, creation and recovery across lifecycle, scope and busy states', () => {
  assert.deepEqual(m.mailboxPolicy(account, scopes, true, false), { create: true, maintain: true });
  for (const a of [{ ...account, lifecycle: 'failed' }, { ...account, restrictions: ['admin_suspended'] }, { ...account, restrictions: ['billing_suspended', 'disk_over_limit'] }]) assert.deepEqual(m.mailboxPolicy(a, scopes, true, false), { create: false, maintain: true });
  for (const lifecycle of ['provisioning', 'deleting', 'deleted']) assert.deepEqual(m.mailboxPolicy({ ...account, lifecycle }, scopes, true, false), { create: false, maintain: false });
  for (const [s, admin, busy] of [[scopes, false, false], [scopes, true, true], [['hosting.read'], true, false], [['hosting.mailboxes'], true, false], [['hosting.mail_domains', 'hosting.read'], true, false]]) assert.deepEqual(m.mailboxPolicy(account, s, admin, busy), { create: false, maintain: false });
  assert.equal(m.mailboxPolicy(account, ['*'], true, false).create, true);
});

test('creation requires current server proof and enforces both caps, full address length and permanent tombstones', () => {
  assert.equal(m.mailboxCreateError(domain, 'new', response, now), null);
  for (const d of [{ ...domain, state: 'pending' }, { ...domain, ownership_verified: false }, { ...domain, domain_present: false }, { ...domain, verification_expires_at: null }, { ...domain, verification_expires_at: 'invalid' }, { ...domain, verification_expires_at: new Date(now).toISOString() }]) assert.ok(m.mailboxCreateError(d, 'new', response, now));
  for (const state of ['present', 'absent']) assert.ok(m.mailboxCreateError(domain, 'info', { ...response, data: [{ ...mailbox, state }] }, now));
  for (const data of [Array.from({ length: 20 }, () => mailbox), Array.from({ length: 40 }, () => ({ ...mailbox, state: 'absent' }))]) assert.ok(m.mailboxCreateError(domain, 'new', { ...response, data }, now));
  const local = 'a'.repeat(64);
  assert.equal(m.mailboxCreateError({ ...domain, hostname: 'b'.repeat(189) }, local, response, now), null);
  assert.ok(m.mailboxCreateError({ ...domain, hostname: 'b'.repeat(190) }, local, response, now));
});

test('local part and password validators match native boundaries without silently normalizing secrets', () => {
  for (const local of ['a', '0', 'a.b_c-d', 'a'.repeat(64)]) assert.equal(m.mailboxLocalPartError(local), null);
  for (const local of ['', '.a', '-a', 'A', 'a..b', 'a.', 'a@b', 'a b', 'a/b', 'a'.repeat(65)]) assert.ok(m.mailboxLocalPartError(local));
  for (const password of ['!'.repeat(12), '~'.repeat(128), 'Abcdef12345!']) assert.equal(m.mailboxPasswordError(password), null);
  for (const password of ['!'.repeat(11), '!'.repeat(129), ' space123456!', '12345678901 ', 'abcdefghijk\n', 'abcdefghijk\x7f', 'abcdefghijké', 'abcdefghijk\t']) assert.ok(m.mailboxPasswordError(password));
  assert.equal(m.mailboxDeleteConfirmed(mailbox.address, mailbox), true);
  for (const typed of [mailbox.address + ' ', mailbox.address.toUpperCase(), 'other@example.test']) assert.equal(m.mailboxDeleteConfirmed(typed, mailbox), false);
});

test('mailbox response validator fails closed on malformed records, capabilities, applied metadata and limits', () => {
  assert.equal(m.validMailboxesResponse(response), true);
  for (const local_part of ['Bad', 'a..b', 'a.', 'a'.repeat(65)]) assert.equal(m.validMailboxesResponse({ ...response, data: [{ ...mailbox, local_part, address: `${local_part}@example.test` }] }), false);
  assert.equal(m.validMailboxesResponse({ ...response, data: [{ ...mailbox, address: 'info@' + 'a'.repeat(250) }] }), false);
  assert.equal(m.validMailboxesResponse({ ...response, applied: undefined, status_error: 'unavailable', data: [{ ...mailbox, state: 'absent', ownership_verified: false, verification_expires_at: null }] }), true);
  for (const invalid of [null, {}, { ...response, data: null }, { ...response, data: [null] }, { ...response, data: [{ ...mailbox, revision: 0 }] }, { ...response, data: [{ ...mailbox, created_at: 'invalid' }] }, { ...response, data: [mailbox, mailbox] }, { ...response, data: [{ ...mailbox, state: 'ready' }] }, { ...response, listen_host: '0.0.0.0' }, { ...response, transport: 'public' }, { ...response, port: -1 }, { ...response, port: 65536 }, { ...response, applied: null }, { ...response, applied: { available: true, running: 'yes', port: 123 } }, { ...response, limits: { max_mailboxes: 40, max_records: 40 } }, { ...response, capabilities: { ...response.capabilities, sending: true } }, { ...response, capabilities: { ...response.capabilities, mail_storage_in_account_quota: false } }, { ...response, status_error: 123 }]) assert.equal(m.validMailboxesResponse(invalid), false);
});

test('mailbox API validates GET, encodes paths and protects 202 job mutations with exact revision and stable retry key', async () => {
  const original = globalThis.fetch;
  const calls = [];
  const ctrl = new AbortController();
  try {
    globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response(JSON.stringify(options.method === 'GET' ? response : { job_id: 'job-a', account_id: account.id, status: 'queued' }), { status: options.method === 'GET' ? 200 : 202 }); };
    assert.deepEqual(await m.api.listMailboxes(account.id, ctrl.signal), response);
    assert.equal(calls[0].options.signal, ctrl.signal);
    const input = { mail_domain_id: domain.id, local_part: 'new', password: 'Synthetic123!' };
    await m.api.createMailbox('csrf', account.id, input, 'stable');
    await m.api.resetMailboxPassword('csrf', account.id, mailbox.id, input.password, 3, 'stable');
    await m.api.deleteMailbox('csrf', account.id, mailbox.id, 3, 'stable');
    assert.deepEqual(calls.map(c => c.options.method), ['GET', 'POST', 'POST', 'DELETE']);
    assert.equal(calls[2].url, '/api/v1/hosting-accounts/host%2Fa/mailboxes/mb%2Fa/password');
    assert.equal(calls[3].url, '/api/v1/hosting-accounts/host%2Fa/mailboxes/mb%2Fa');
    for (const call of calls.slice(1)) {
      assert.equal(call.options.headers['X-CSRF-Token'], 'csrf');
      assert.equal(call.options.headers['Idempotency-Key'], 'stable');
      assert.equal(call.options.credentials, 'same-origin');
    }
    assert.deepEqual(calls.slice(1).map(c => JSON.parse(c.options.body)), [input, { password: input.password, expected_revision: 3 }, { expected_revision: 3 }]);
    for (const [status, body] of [[200, response], [202, {}], [202, { job_id: 'job', status: 'queued', account_id: 'wrong' }]]) {
      globalThis.fetch = async () => new Response(JSON.stringify(body), { status });
      await assert.rejects(m.api.deleteMailbox('csrf', account.id, mailbox.id, 3, 'stable'), error => error.code === 'invalid_response');
    }
    globalThis.fetch = async () => new Response(JSON.stringify({ ...response, capabilities: { ...response.capabilities, public_listener: true } }), { status: 200 });
    await assert.rejects(m.api.listMailboxes(account.id), error => error.code === 'invalid_response');
  } finally { globalThis.fetch = original; }
});

test('read-only markup exposes desired/applied state and tunnel limits without credential inputs or mutation actions', () => {
  const html = m.list({ response: { ...response, data: [mailbox, { ...mailbox, id: 'old', address: 'old@example.test', state: 'absent' }], status_error: 'agent unavailable' } });
  for (const text of ['SSH tunnel', '127.0.0.1', 'Không có listener email công khai', 'gửi thư SMTP', 'Maildir', 'quota filesystem', '40123', '40122', 'Không chạy', 'agent unavailable', 'xóa hộp thư (absent)', 'Job thành công']) assert.ok(html.includes(text), text);
  assert.doesNotMatch(html, /<button|<input|<select|password/);
  const admin = m.list({ response: { ...response, data: [{ ...mailbox, state: 'absent' }] }, onAction() {}, disabled: false });
  assert.doesNotMatch(admin, /<button/);
});

test('ambiguous outcomes retain idempotent retry; definitive 4xx require fresh state', () => {
  assert.equal(m.mailboxRetryNeeded(new Error('offline')), true);
  for (const status of [408, 429, 500, 503]) assert.equal(m.mailboxRetryNeeded(new m.ApiError(status, 'failed', '', '')), true);
  for (const status of [400, 401, 403, 404, 409]) assert.equal(m.mailboxRetryNeeded(new m.ApiError(status, 'failed', '', '')), false);
});
