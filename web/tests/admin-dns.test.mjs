import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-dns-'));
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const output = path.join(temp, 'dns.cjs');
await esbuild.build({ stdin: { contents: `export * from './src/utils/adminDNS'; export {api} from './src/api/client';
 import React from 'react';import {renderToStaticMarkup} from 'react-dom/server';
 import {AdminDNSPage,DNSZoneForm} from './src/pages/AdminDNSPage';
 export const page=p=>renderToStaticMarkup(React.createElement(AdminDNSPage,p));
 export const form=p=>renderToStaticMarkup(React.createElement(DNSZoneForm,{onSave:()=>{},onCancel:()=>{},...p}));`, resolveDir: root },
 bundle: true, platform: 'node', format: 'cjs', outfile: output, loader: { '.css': 'empty' } });
const m = await import(pathToFileURL(output).href);
const date = '2026-12-09T00:00:00Z', version = 'a'.repeat(64), other = 'b'.repeat(64), id = 'dns_' + 'a'.repeat(24);
const record = (type = 'A', patch = {}) => ({ name: 'www', type, ttl: 300, value: type === 'AAAA' ? '2001:db8::1' : '192.0.2.1', ...patch });
const input = (extra = []) => ({ name: 'example.test', primary_ns: 'ns1.example.test.', hostmaster: 'hostmaster.example.test.',
 records: [{ name: '@', type: 'NS', ttl: 300, value: 'ns1.example.test.' }, ...extra] });
const zone = (patch = {}) => ({ zone: { ...input(), serial: 1 }, version, applied_version: version, status: 'ready', created_at: date, updated_at: date, ...patch });
const catalog = (data = [zone()]) => ({ data, record_types: ['A', 'AAAA', 'CNAME', 'MX', 'NS', 'TXT'], max_zones: 100, max_records: 256 });
const operation = (status = 'queued', patch = {}) => ({ id, zone_name: 'example.test', action: 'upsert', status, error: '', created_at: date, updated_at: date, ...patch });
const signal = () => new AbortController().signal;

test('zone/SOA and all six native record types validate with literal TXT and valid addresses', () => {
 assert.equal(m.dnsZoneInputError(input()), '');
 for (const r of [record(), record('AAAA'), record('AAAA', { value: '::' }), record('AAAA', { value: '::ffff:192.0.2.1' }),
  record('CNAME', { value: 'target.example.test.' }), record('MX', { name: '@', value: 'mail.example.test.', priority: 0 }),
  record('NS', { value: 'ns2.example.test' }), record('TXT', { value: 'quote "; backslash \\ and tiếng Việt', ttl: 0 })]) assert.equal(m.dnsZoneInputError(input([r])), '', JSON.stringify(r));
 assert.equal(m.dnsOwner('@', 'example.test'), 'example.test.');
 assert.equal(m.dnsOwner('_dmarc', 'example.test'), '_dmarc.example.test.');
 assert.equal(m.dnsOwner('*.www', 'example.test'), '*.www.example.test.');
 assert.equal(m.dnsOwner('www.example.test.', 'example.test'), 'www.example.test.');
 assert.equal(m.dnsHostname('mail.example.test'), 'mail.example.test.');
 assert.equal(m.dnsHostname('192.0.2.1'), null);
 assert.deepEqual(m.DNS_SOA, { ttl: 300, refresh: 3600, retry: 600, expire: 1209600, minimum: 300 });
});

test('zone and record boundaries reject malformed names, IP families, bytes, TTL and MX fields', () => {
 for (const name of ['', 'localhost', 'EXAMPLE.test', 'example.test.', 'example.test\n', '-bad.test', 'a..test', 'tên.test', 'a'.repeat(64) + '.test']) assert.equal(m.validDNSZoneName(name), false, name);
 for (const owner of ['outside.test.', 'notexample.test.', 'bad..name', 'bad\n', 'www.*', 'www.example.test..']) assert.equal(m.dnsOwner(owner, 'example.test'), null, owner);
 for (const patch of [{ primary_ns: '192.0.2.1' }, { hostmaster: 'owner@example.test' }, { records: [] }, { records: Array(257).fill(record()) }]) assert.ok(m.dnsZoneInputError({ ...input(), ...patch }));
 for (const r of [record('A', { value: '::1' }), record('A', { value: '192.168.01.1' }), record('A', { value: '256.0.0.1' }), record('A', { value: ' 192.0.2.1' }),
  record('AAAA', { value: '192.0.2.1' }), record('AAAA', { value: 'fe80::1%eth0' }), record('AAAA', { value: '1::2::3' }), record('AAAA', { value: '1:2:3:4:5:6:7' }),
  record('AAAA', { value: '1:2:3:4:5:6:7:8:9' }), record('AAAA', { value: '::gg' }), record('AAAA', { value: '1:2:3:4:5:6:7:8::' }),
  record('CNAME', { value: 'relative' }), record('NS', { value: 'ns.example.test\n' }), record('TXT', { value: '' }), record('TXT', { value: 'é'.repeat(513) }),
  record('TXT', { value: '\u0000' }), record('TXT', { value: '\u202e' }), record('TXT', { value: '\ud800' }), record('SRV'),
  record('A', { ttl: -1 }), record('A', { ttl: 604801 }), record('A', { ttl: 1.5 }), record('A', { ttl: NaN }),
  record('A', { priority: 0 }), record('MX', { value: 'mail.example.test' }), record('MX', { value: 'mail.example.test', priority: 65536 }),
  record('MX', { value: 'mail.example.test', priority: -1 })]) assert.ok(m.dnsZoneInputError(input([r])), JSON.stringify(r));
 assert.equal(m.dnsZoneInputError(input([record('TXT', { value: 'é'.repeat(512) })])), '');
});

test('zone-wide validation preserves primary apex NS, RRset TTL, unique records and CNAME consistency', () => {
 const cname = (name, value) => record('CNAME', { name, value });
 for (const value of [input([record(), record()]), input([record(), record('A', { value: '192.0.2.2', ttl: 301 })]),
  input([cname('@', 'target.example.test.')]), input([cname('www', 'target.example.test.'), record()]),
  input([cname('www', 'a.example.test.'), cname('www', 'b.example.test.')]),
  input([cname('www', 'mail.example.test.'), cname('mail', 'www.example.test.')]),
  input([record('AAAA'), record('AAAA', { value: '2001:0db8:0:0:0:0:0:1' })]),
  { ...input(), records: [record()] }]) assert.ok(m.dnsZoneInputError(value));
 assert.equal(m.dnsZoneInputError(input([record(), record('A', { value: '192.0.2.2' })])), '');
});

test('SRV and CAA validate typed fields, unknown properties and canonical duplicates', () => {
 const srv = record('SRV', { name: '_sip._tcp', value: 'www.example.test.', priority: 0, weight: 20, port: 5060 });
 const caa = record('CAA', { name: '@', value: 'ca.example; accounturi=https://ca.example/a', flags: 128, tag: 'issue' });
 for (const r of [srv, { ...srv, value: '.', port: 0 }, caa, { ...caa, tag: 'issuewild' }, { ...caa, tag: 'iodef', value: 'mailto:security@example.test' }]) assert.equal(m.dnsZoneInputError(input([r])), '');
 for (const r of [{ ...srv, priority: undefined }, { ...srv, weight: undefined }, { ...srv, port: undefined }, { ...srv, port: 65536 }, { ...srv, weight: -1 }, { ...srv, flags: 0 }, { ...srv, value: 'relative' }, { ...srv, value: '192.0.2.1' }, { ...caa, flags: undefined }, { ...caa, flags: 256 }, { ...caa, tag: 'issue;include' }, { ...caa, tag: 'x'.repeat(16) }, { ...caa, value: '' }, { ...caa, weight: 0 }, record('A', { tag: 'issue' }), record('TXT', { port: 0 })]) assert.ok(m.dnsZoneInputError(input([r])), JSON.stringify(r));
 assert.ok(m.dnsZoneInputError(input([srv, { ...srv, value: 'www.example.test' }])));
 assert.equal(m.dnsZoneInputError(input([srv, { ...srv, port: 5061 }])), '');
 assert.ok(m.dnsZoneInputError(input([srv, record('CNAME', { value: 'other.example.test' })])));
 assert.ok(m.validAdminDNSZonesResponse({ ...catalog(), record_types: [...m.DNS_RECORD_TYPES] }));
 assert.equal(m.validAdminDNSZonesResponse({ ...catalog(), record_types: [...m.DNS_RECORD_TYPES, 'SOA'] }), false);
 const markup = m.form({ initial: zone({ zone: { ...input([srv, caa]), serial: 1 } }), disabled: false });
 for (const label of ['Weight SRV', 'Port SRV', 'Flags CAA', 'Tag CAA']) assert.ok(markup.includes(label));
});

test('64 KiB exact JSON request limit counts UTF-8 and expected_version independently of record limits', async () => {
 const value = input(Array.from({ length: 64 }, (_, i) => record('TXT', { name: `txt${i}`, value: 'é'.repeat(500) })));
 assert.equal(m.dnsZoneInputError(value), '');
 assert.equal(m.dnsPayloadBytes(value), Buffer.byteLength(JSON.stringify(value), 'utf8'));
 assert.ok(m.dnsRequestError(value));
 assert.throws(() => m.freezeDNSMutation({ kind: 'create', name: value.name, key: 'oversize-key', input: value }), /dns_payload_too_large/);
 let called = false;
 await assert.rejects(m.executeDNSMutation({ createAdminDNSZone: async () => { called = true; } }, 'csrf', { kind: 'create', name: value.name, key: 'oversize-key', input: value }, signal()), /dns_payload_too_large/);
 assert.equal(called, false);
 // Both payloads are otherwise valid zones, but the update's version envelope
 // consumes the remaining bytes even when the create payload fits exactly.
 const near = input(Array.from({ length: 60 }, (_, i) => record('TXT', { name: `txt${i}`, value: 'x'.repeat(950) })));
 const target = 65536 - 40;
 while (m.dnsPayloadBytes(near) < target) {
  const r = near.records.find(r => r.type === 'TXT' && r.value.length < 1024);
  if (!r) { near.records.push(record('TXT', { name: `txt${near.records.length}`, value: 'x' })); continue; }
  r.value += 'x';
 }
 assert.equal(m.dnsZoneInputError(near), '');
 assert.equal(m.dnsRequestError(near), '');
 assert.ok(m.dnsRequestError({ ...near, expected_version: version }));
 assert.throws(() => m.freezeDNSMutation({ kind: 'update', name: near.name, key: 'oversize-key', input: { ...near, expected_version: version } }), /dns_payload_too_large/);
 assert.match(m.form({ initial: zone({ zone: { ...near, serial: 1 } }), disabled: false }), /Nội dung yêu cầu vượt 64 KiB/);
});

test('runtime responses bind canonical IDs, names, timestamps, metadata and applied versions', () => {
 assert.ok(m.validAdminDNSZone(zone(), 'example.test'));
 assert.ok(m.validAdminDNSZone(zone({ status: 'pending', applied_version: '' })));
 assert.ok(m.validAdminDNSZonesResponse(catalog()));
 for (const patch of [{ status: 'deleted' }, { status: ['ready'] }, { version: version + '\n' }, { applied_version: other },
  { created_at: '2026-02-30T00:00:00Z' }, { zone: { ...input(), serial: 0 } }, { zone: { ...input(), serial: 4294967296 } }]) assert.equal(m.validAdminDNSZone(zone(patch)), false);
 assert.equal(m.validAdminDNSZone(zone(), 'foreign.test'), false);
 assert.equal(m.validAdminDNSZonesResponse(catalog([zone(), zone()])), false);
 assert.equal(m.validAdminDNSZonesResponse({ ...catalog(), record_types: ['A'] }), false);
 assert.equal(m.validAdminDNSZonesResponse({ ...catalog(), max_records: 0 }), false);
 for (const status of ['queued', 'running', 'succeeded', 'failed', 'uncertain']) assert.ok(m.validAdminDNSOperation(operation(status), { id, zone: 'example.test', action: 'upsert' }));
 assert.equal(m.validAdminDNSOperation(operation(), { id: 'dns_' + 'b'.repeat(24) }), false);
 assert.equal(m.validAdminDNSOperation(operation('queued', { status: ['queued'] })), false);
 assert.equal(m.validAdminDNSOperation(operation('queued', { action: 'create' })), false);
 assert.ok(m.validAdminDNSOperationsResponse({ data: [operation()] }));
 assert.equal(m.validAdminDNSOperationsResponse({ data: [operation(), operation()] }), false);
 assert.ok(m.validAdminDNSAccepted({ operation_id: id, zone_name: 'example.test', status: 'queued', version }));
 assert.equal(m.validAdminDNSAccepted({ operation_id: id, zone_name: 'example.test', status: 'queued' }), false);
 assert.equal(m.validAdminDNSAccepted({ operation_id: id, zone_name: 'example.test', status: 'queued', version }, 'foreign.test'), false);
 assert.ok(m.validAdminDNSRecoveryAccepted({ operation_id: id, zone_name: 'example.test', status: 'queued' }, 'example.test', id));
 assert.throws(() => m.dnsZonePath('../bad')); assert.throws(() => m.dnsOperationPath(id + '\n'));
});

test('write gates require both DNS scopes and CSRF; pending or uncertain catalogs lock changes', () => {
 assert.ok(m.canManageDNS(['dns.read', 'dns.manage'], 'csrf'));
 assert.ok(m.canManageDNS(['*'], 'csrf'));
 for (const scopes of [[], ['dns.read'], ['dns.manage'], ['hosting.read', 'server.manage']]) assert.equal(m.canManageDNS(scopes, 'csrf'), false);
 assert.equal(m.canManageDNS(['*'], ''), false);
 assert.equal(m.dnsCatalogBusy([zone()], []), false);
 for (const status of ['pending', 'uncertain']) assert.equal(m.dnsCatalogBusy([zone({ status })], []), true);
 for (const status of ['queued', 'running', 'uncertain']) assert.equal(m.dnsCatalogBusy([], [operation(status)]), true);
 assert.match(m.page({ scopes: [], csrfToken: '' }), /Cần quyền dns.read/);
 assert.doesNotMatch(m.page({ scopes: [], csrfToken: '' }), /Tạo zone<\/button>/);
 assert.match(m.page({ scopes: ['dns.read'], csrfToken: 'csrf' }), /Chỉ đọc/);
 const html = m.form({ initial: zone({ zone: { ...input([record('MX', { value: 'mail.example.test.', priority: 10 })]), serial: 1 } }), disabled: false });
 for (const term of ['Primary NS', 'Hostmaster', 'TTL', '3600', '1209600', 'Lưu toàn bộ zone', 'Độ ưu tiên MX', 'Gỡ khỏi bản nháp']) assert.ok(html.includes(term), term);
 assert.match(html, /scope="col"/); assert.match(html, /data-label="Giá trị"/);
 assert.match(m.form({ initial: zone(), disabled: true }), /<fieldset disabled=""/);
 assert.match(m.form({ disabled: false }), /Chưa có bản ghi trong bản nháp/);
});

test('mutations freeze payload, version and exact delete/recovery confirmations before any write', async () => {
 const draft = { kind: 'update', name: 'example.test', key: 'frozen-dns-key', input: { ...input([record()]), expected_version: version } };
 const frozen = m.freezeDNSMutation(draft);
 draft.input.records[1].value = '192.0.2.9'; draft.key = 'new-key'; draft.input.expected_version = other;
 assert.equal(frozen.key, 'frozen-dns-key'); assert.equal(frozen.input.records[1].value, '192.0.2.1'); assert.equal(frozen.input.expected_version, version);
 assert.ok(Object.isFrozen(frozen)); assert.ok(Object.isFrozen(frozen.input)); assert.ok(Object.isFrozen(frozen.input.records[0]));
 assert.throws(() => { frozen.input.records.push(record()); });
 for (const confirmation of ['', 'EXAMPLE.test', 'example.test ', ' example.test']) assert.throws(() => m.freezeDNSMutation({ kind: 'delete', name: 'example.test', key: 'delete-key', input: { expected_version: version, confirmation } }));
 assert.throws(() => m.freezeDNSMutation({ kind: 'delete', name: 'example.test', key: 'delete-key', input: { expected_version: '', confirmation: 'example.test' } }));
 assert.throws(() => m.freezeDNSMutation({ kind: 'recover', name: 'example.test', key: 'recover-key', id, action: 'upsert', input: { confirmation: 'example.test' } }));
 const calls = [], client = { updateAdminDNSZone: async (...args) => { calls.push(args); throw new Error('response_lost'); } };
 await assert.rejects(m.executeDNSMutation(client, 'csrf', frozen, signal()), /response_lost/);
 assert.equal(calls.length, 1);
 await assert.rejects(m.executeDNSMutation(client, 'csrf', frozen, signal()), /response_lost/);
 assert.equal(calls.length, 2); assert.equal(calls[0][2], calls[1][2]); assert.equal(calls[0][3], calls[1][3]); assert.equal(calls[0][3], 'frozen-dns-key');
});

test('polling is bounded, identity-bound, cancelable and never retries failed or uncertain mutations', async () => {
 const statuses = ['queued', 'running', 'succeeded'], updates = [], delay = async () => {};
 const expected = { id, zone: 'example.test', action: 'upsert' };
 const result = await m.pollDNSOperation(async () => operation(statuses.shift()), expected, signal(), op => updates.push(op.status), { delay });
 assert.equal(result.status, 'succeeded'); assert.deepEqual(updates, ['queued', 'running', 'succeeded']);
 for (const status of ['failed', 'uncertain']) {
  let reads = 0; const result = await m.pollDNSOperation(async () => { reads++; return operation(status); }, expected, signal(), () => {});
  assert.equal(reads, 1); assert.equal(result.status, status);
 }
 let reads = 0;
 await assert.rejects(m.pollDNSOperation(async () => { reads++; return operation(); }, expected, signal(), () => {}, { delay, maxReads: 3 }), /poll_limit/); assert.equal(reads, 3);
 await assert.rejects(m.pollDNSOperation(async () => operation('succeeded', { zone_name: 'foreign.test' }), expected, signal(), () => {}), /invalid_response/);
 const controller = new AbortController(); let actualSignal;
 const pending = m.dnsRead(s => { actualSignal = s; return new Promise(() => {}); }, controller.signal);
 controller.abort(); await assert.rejects(pending, /read_aborted/); assert.equal(actualSignal.aborted, true);
 await assert.rejects(m.dnsRead(() => new Promise(() => {}), signal(), 5), /read_timeout/);
 const asleep = new AbortController(), sleeping = m.dnsPollDelay(10000, asleep.signal); asleep.abort(); await assert.rejects(sleeping, /poll_aborted/);
});

test('completion readback requires exact applied version or confirmed deletion from both detail and catalog', async () => {
 const expected = { name: 'example.test', action: 'upsert', version };
 const done = await m.readDNSCompletion(async () => zone(), async () => catalog(), expected, signal()); assert.equal(done.zone.version, version);
 for (const value of [zone({ status: 'pending', applied_version: '' }), zone({ version: other, applied_version: other }), null]) {
  await assert.rejects(m.readDNSCompletion(async () => value, async () => catalog(), expected, signal()), /readback_mismatch/);
 }
 await assert.rejects(m.readDNSCompletion(async () => zone(), async () => catalog([]), expected, signal()), /readback_mismatch/);
 const missing = async () => { throw Object.assign(new Error('not found'), { status: 404 }); };
 const deletion = { name: 'example.test', action: 'delete' };
 assert.equal((await m.readDNSCompletion(missing, async () => catalog([]), deletion, signal())).zone, undefined);
 await assert.rejects(m.readDNSCompletion(missing, async () => catalog(), deletion, signal()), /readback_mismatch/);
 await assert.rejects(m.readDNSCompletion(async () => zone(), async () => catalog([]), deletion, signal()), /zone_still_present/);
 await assert.rejects(m.readDNSCompletion(async () => { throw Object.assign(new Error('forbidden'), { status: 403 }); }, async () => catalog([]), deletion, signal()), /forbidden/);
});

test('all write dispatches preserve exact CSRF, name, version, confirmation and frozen key', async () => {
 const calls = [];
 const client = Object.fromEntries(['createAdminDNSZone', 'updateAdminDNSZone', 'deleteAdminDNSZone', 'recoverAdminDNSOperation'].map(method =>
  [method, async (...args) => { calls.push({ method, args }); return { operation_id: id, zone_name: 'example.test', status: 'queued', version }; }]));
 const cases = [
  { kind: 'create', name: 'example.test', key: 'create-dns-key', input: input() },
  { kind: 'update', name: 'example.test', key: 'update-dns-key', input: { ...input(), expected_version: version } },
  { kind: 'delete', name: 'example.test', key: 'delete-dns-key', input: { expected_version: version, confirmation: 'example.test' } },
  { kind: 'recover', name: 'example.test', key: 'recover-dns-key', id, action: 'upsert', version, input: { confirmation: 'example.test' } },
 ];
 for (const request of cases) {
  const frozen = m.freezeDNSMutation(request);
  await m.executeDNSMutation(client, 'csrf-current', frozen, signal());
  const { method, args } = calls.at(-1);
  assert.equal(args[0], 'csrf-current');
  if (request.kind === 'create') { assert.equal(method, 'createAdminDNSZone'); assert.deepEqual(args[1], frozen.input); assert.equal(args[2], frozen.key); }
  else { assert.equal(args[1], request.kind === 'recover' ? id : frozen.name); assert.deepEqual(args[2], frozen.input); assert.equal(args[3], frozen.key); }
  assert.ok(args.at(-1) instanceof AbortSignal);
 }
 assert.equal(calls.length, 4);
});

// Runs automatically once the parent's shared client wrappers have been added.
test('shared client uses guarded DNS endpoints, exact 202 acceptance and abortable requests', { skip: typeof m.api.getAdminDNSZones !== 'function' }, async () => {
 const original = globalThis.fetch;
 const calls = [], requestSignal = signal();
 try {
  globalThis.fetch = async (url, options) => { calls.push({ url: String(url), options }); return Response.json(catalog()); };
  await m.api.getAdminDNSZones(requestSignal);
  assert.equal(calls[0].url, '/api/v1/admin/dns/zones'); assert.equal(calls[0].options.signal, requestSignal);
  const cases = [
   ['createAdminDNSZone', ['csrf', input(), 'dns-frozen-key', requestSignal], 'POST', '/api/v1/admin/dns/zones'],
   ['updateAdminDNSZone', ['csrf', 'example.test', { ...input(), expected_version: version }, 'dns-frozen-key', requestSignal], 'PATCH', '/api/v1/admin/dns/zones/example.test'],
   ['deleteAdminDNSZone', ['csrf', 'example.test', { expected_version: version, confirmation: 'example.test' }, 'dns-frozen-key', requestSignal], 'DELETE', '/api/v1/admin/dns/zones/example.test'],
   ['recoverAdminDNSOperation', ['csrf', id, { confirmation: 'example.test' }, 'dns-frozen-key', requestSignal], 'POST', `/api/v1/admin/dns/operations/${id}/recover`],
  ];
  for (const [method, args, verb, endpoint] of cases) {
   globalThis.fetch = async (url, options) => { calls.push({ url: String(url), options }); return Response.json({ operation_id: id, zone_name: 'example.test', status: 'queued', ...(method === 'recoverAdminDNSOperation' ? {} : { version }) }, { status: 202 }); };
   await m.api[method](...args);
   const call = calls.at(-1); assert.equal(call.url, endpoint); assert.equal(call.options.method, verb); assert.equal(call.options.signal, requestSignal);
   assert.equal(call.options.headers['X-CSRF-Token'], 'csrf'); assert.equal(call.options.headers['Idempotency-Key'], 'dns-frozen-key');
   assert.deepEqual(JSON.parse(call.options.body), args[method === 'createAdminDNSZone' ? 1 : 2]);
   globalThis.fetch = async () => Response.json({ operation_id: id, zone_name: 'example.test', status: 'queued', version });
   await assert.rejects(m.api[method](...args), e => e.code === 'invalid_response');
  }
  globalThis.fetch = async () => Response.json({ code: 'forbidden', error: 'scope denied' }, { status: 403 });
  await assert.rejects(m.api.getAdminDNSZones(requestSignal), e => e.status === 403);
 } finally { globalThis.fetch = original; }
});
