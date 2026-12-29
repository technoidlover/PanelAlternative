import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(fileURLToPath(new URL('../node_modules/.dns-lookup-', import.meta.url)));
const output = path.join(temp, 'test.cjs');
await esbuild.build({ stdin: { contents: `
  import React from 'react';
  import { renderToStaticMarkup } from 'react-dom/server';
  import { DNSLookupSection, DNSLookupResults, DNSLookupFeedback } from './src/components/DNSLookupSection';
  export * from './src/utils/dnsLookup';
  export { dnsLookupErrorMessage } from './src/components/DNSLookupSection';
  export { ApiError } from './src/api/client';
  export const section = props => renderToStaticMarkup(React.createElement(DNSLookupSection, props));
  export const results = result => renderToStaticMarkup(React.createElement(DNSLookupResults, { result }));
  export const feedback = state => renderToStaticMarkup(React.createElement(DNSLookupFeedback, { state }));
`, resolveDir: fileURLToPath(new URL('..', import.meta.url)) }, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const m = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const rr = { name: 'example.com.', type: 'A', ttl: 300, text: 'example.com.\t300\tIN\tA\t192.0.2.1' };
const query = (type = 'A') => ({ type, rcode: 'NOERROR', status: 'answer', truncated: false, records: [{ ...rr, type }] });
const result = (type = 'A') => ({ domain: 'example.com', query_type: type, queried_at: '2026-12-07T01:02:03.123456789Z', queries: type === 'ALL' ? ['A', 'AAAA', 'MX'].map(query) : [query(type)] });
const valid = value => m.validDNSLookupResult(value, 'example.com', value?.query_type ?? 'A');

test('normalization preserves the strict ASCII domain boundary without trimming or URL coercion', () => {
  for (const [input, expected] of [['EXAMPLE.COM.', 'example.com'], ['_dmarc.Example.COM', '_dmarc.example.com'], ['a-b.c_', 'a-b.c_']]) assert.equal(m.normalizeDNSDomain(input), expected);
  for (const input of ['', 'localhost', '.example.com', 'example..com', 'example.com..', '-a.com', 'a-.com', '*.example.com',
    ' example.com', 'example.com ', 'example.com\n', 'a\tb.com', 'a\0b.com', 'éxample.com', 'ｅxample.com',
    'https://example.com', 'example.com:53', 'u@example.com', 'example.com/path', 'example.com?x', 'example.com#x',
    '127.0.0.1', '999.000.2.3.', '::1', '[::1]', `${'a'.repeat(64)}.com`]) assert.equal(m.normalizeDNSDomain(input), null, JSON.stringify(input));
  const max = [63, 63, 63, 61].map(n => 'a'.repeat(n)).join('.');
  assert.equal(max.length, 253);
  assert.equal(m.normalizeDNSDomain(`${max}.`), max);
  assert.equal(m.normalizeDNSDomain(`${max}a`), null);
});

test('all query types and ALL exact ordered completeness are enforced', () => {
  assert.deepEqual(m.DNS_LOOKUP_TYPES, ['ALL', 'A', 'AAAA', 'MX', 'CNAME', 'NS', 'TXT', 'SOA', 'CAA']);
  for (const type of m.DNS_LOOKUP_TYPES) assert.equal(valid(result(type)), true, type);
  const all = result('ALL');
  for (const queries of [null, [], Array(3), all.queries.slice(0, 2), [...all.queries].reverse(), [query(), query(), query('MX')], [...all.queries, query('NS')]]) assert.equal(valid({ ...all, queries }), false);
  assert.equal(m.validDNSLookupResult(result(), 'other.com', 'A'), false);
  assert.equal(m.validDNSLookupResult(result(), 'example.com', 'NS'), false);
  assert.equal(valid({ ...result(), domain: 'EXAMPLE.COM' }), false);
  assert.equal(valid({ ...result(), domain: 'example.com.' }), false);
  assert.equal(valid({ ...result(), queries: [query('NS')] }), false);
  for (const value of [null, [], {}, { ...result(), queries: [null] }]) assert.equal(valid(value), false);
});

test('DNS status, rcode, empty records and explicit truncation cannot contradict each other', () => {
  for (const [status, rcode] of [['no_records', 'NOERROR'], ['nxdomain', 'NXDOMAIN'], ['dns_error', 'SERVFAIL'], ['dns_error', 'REFUSED'], ['dns_error', 'RCODE99']]) {
    const q = { ...query(), status, rcode, records: [] };
    assert.equal(valid({ ...result(), queries: [q] }), true);
    assert.equal(valid({ ...result(), queries: [{ ...q, records: [rr] }] }), status !== 'no_records');
    assert.equal(valid({ ...result(), queries: [{ ...q, truncated: true }] }), false);
  }
  for (const changes of [{ status: 'answer', records: [] }, { status: 'answer', rcode: 'SERVFAIL' }, { status: 'nxdomain' },
    { status: 'dns_error', records: [] }, { status: 'no_records', rcode: 'NXDOMAIN', records: [] },
    { truncated: undefined }, { truncated: 1 }, { records: null }, { records: Array(1) }, { rcode: 'NOERROR\n' }, { status: 'unknown' }]) {
    assert.equal(valid({ ...result(), queries: [{ ...query(), ...changes }] }), false, JSON.stringify(changes));
  }
  assert.equal(valid({ ...result(), queries: [{ ...query(), truncated: true }] }), false);
  assert.equal(valid({ ...result(), queries: [{ ...query(), truncated: true, records: Array(64).fill(rr) }] }), true);
  assert.equal(valid({ ...result(), queries: [{ ...query(), records: Array(64).fill(rr) }] }), true);
  assert.equal(valid({ ...result(), queries: [{ ...query(), records: Array(65).fill(rr) }] }), false);
});

test('negative CNAME chains preserve NXDOMAIN or DNS error and show their records', () => {
  const cname = { name: 'example.com.', type: 'CNAME', ttl: 60, text: 'example.com.\t60\tIN\tCNAME\tmissing.example.net.' };
  for (const [status, rcode] of [['nxdomain', 'NXDOMAIN'], ['dns_error', 'SERVFAIL']]) {
    const payload = { ...result(), queries: [{ ...query(), status, rcode, records: [cname] }] };
    assert.equal(valid(payload), true);
    assert.match(m.results(payload), /missing.example.net/);
    assert.match(m.results(payload), new RegExp(rcode));
    assert.equal(valid({ ...payload, queries: [{ ...payload.queries[0], truncated: true }] }), false);
    assert.equal(valid({ ...payload, queries: [{ ...payload.queries[0], truncated: true, records: Array(64).fill(cname) }] }), true);
  }
});

test('service failures have actionable and distinct feedback without reflecting untrusted server text', () => {
  for (const [status, code, expected] of [[504, '', 'hết thời gian chờ'], [400, 'dns_timeout', 'hết thời gian chờ'],
    [429, '', 'đang bận'], [400, 'busy', 'đang bận'], [502, '', 'không khả dụng'], [503, '', 'không khả dụng'],
    [400, 'dns_unavailable', 'không khả dụng'], [404, '', 'Tài khoản không khả dụng'], [403, '', 'không có quyền'],
    [200, 'invalid_response', 'không khớp yêu cầu']]) {
    const message = m.dnsLookupErrorMessage(new m.ApiError(status, code, '<script>untrusted</script>', ''));
    assert.ok(message.includes(expected), `${status}/${code}: ${message}`);
    assert.doesNotMatch(message, /script|untrusted/);
  }
  assert.match(m.dnsLookupErrorMessage(new TypeError('Failed to fetch')), /Không thể kết nối/);
});

test('records enforce DNS name, uint32 TTL, UTF-8 byte bounds and tab-only control characters', () => {
  const withRecord = record => valid({ ...result(), queries: [{ ...query(), records: [record] }] });
  for (const changes of [{ ttl: 0 }, { ttl: 4294967295 }, { name: '.' }, { name: '_sip._tcp.example.com.' },
    { type: 'TYPE65535' }, { text: 'é'.repeat(2048) }, { text: '😀'.repeat(1024) }, { text: '<script>alert(1)</script>\t' }]) assert.equal(withRecord({ ...rr, ...changes }), true);
  for (const changes of [{ name: '' }, { name: 'example.com' }, { name: 'a\n.com.' }, { name: 'a\n.' }, { name: 'é.com.' },
    { name: `${'a'.repeat(64)}.com.` }, { name: `${'a.'.repeat(128)}` }, { type: 'A\n' }, { type: 'A'.repeat(33) },
    { ttl: -1 }, { ttl: 4294967296 }, { ttl: 0.1 }, { ttl: '300' }, { ttl: NaN }, { ttl: Infinity },
    { text: 'é'.repeat(2049) }, { text: '\ud800' }, { text: '\udc00' }, { text: '😀'.repeat(1025) }]) assert.equal(withRecord({ ...rr, ...changes }), false, JSON.stringify(changes));
  for (let code = 0; code <= 159; code++) {
    if (code !== 9 && (code < 32 || code >= 127)) assert.equal(withRecord({ ...rr, text: `a${String.fromCharCode(code)}b` }), false);
  }
});

test('timestamps require RFC3339 syntax and real calendar dates and clock ranges', () => {
  for (const queried_at of ['2024-02-29T23:59:59Z', '2026-12-07T08:02:03+07:00', '2026-12-07T01:02:03.123456789Z']) assert.equal(valid({ ...result(), queried_at }), true);
  for (const queried_at of ['2026-02-29T00:00:00Z', '2026-04-31T00:00:00Z', '1900-02-29T00:00:00Z', '2026-13-01T00:00:00Z', '2026-01-00T00:00:00Z',
    '2026-12-07', '2026-12-07 01:02:03Z', '2026-12-07T01:02:03', '2026-12-07T24:00:00Z', '2026-12-07T01:60:00Z',
    '2026-12-07T01:02:60Z', '2026-12-07T01:02:03+24:00', '2026-12-07T01:02:03+07:60', '2026-12-07T01:02:03Z\n']) assert.equal(valid({ ...result(), queried_at }), false, queried_at);
});

test('SSR renders scoped idle form, explicit unavailable states, NS option and honest capability copy', () => {
  const account = { id: 'host-a', hostname: 'example.com', lifecycle: 'ready' };
  const html = m.section({ account, scopes: ['hosting.read'] });
  assert.match(html, /Theo dõi DNS \(Track DNS\)/);
  assert.match(html, /value="example.com"/);
  assert.match(html, /value="NS"/);
  assert.match(html, /Tổng quát \(A, AAAA, MX\)/);
  assert.match(html, /Traceroute: chưa được triển khai/);
  assert.match(html, /không xác minh DNSSEC/);
  assert.doesNotMatch(html, /Kết quả tra cứu|Đang tra cứu DNS/);
  assert.match(m.section({ account, scopes: ['*'] }), /<form/);
  for (const props of [{ account, scopes: [] }, ...['deleting', 'deleted'].map(lifecycle => ({ account: { ...account, lifecycle }, scopes: ['*'] }))]) {
    const unavailable = m.section(props);
    assert.match(unavailable, /không khả dụng/);
    assert.doesNotMatch(unavailable, /<form/);
  }
});

test('SSR distinguishes empty, nonexistent, DNS failure and network feedback and safely escapes raw RR text', () => {
  const payload = result('ALL');
  payload.queries = [
    { ...query(), status: 'no_records', records: [] },
    { ...query('AAAA'), status: 'nxdomain', rcode: 'NXDOMAIN', records: [] },
    { ...query('MX'), status: 'dns_error', rcode: 'SERVFAIL', records: [] },
  ];
  const html = m.results(payload);
  assert.match(html, /NOERROR: Không có bản ghi/);
  assert.match(html, /NXDOMAIN: Tên miền hoặc đích phân giải không tồn tại/);
  assert.match(html, /Lỗi DNS \(SERVFAIL\)/);
  assert.doesNotMatch(html, /<table/);
  const dangerous = result();
  dangerous.queries[0].records[0].text = '<img src=x onerror=alert(1)>';
  dangerous.queries[0].truncated = true;
  assert.match(m.results(dangerous), /&lt;img/);
  assert.doesNotMatch(m.results(dangerous), /<img|Không có bản ghi/);
  assert.match(m.results(dangerous), /danh sách bản ghi chưa đầy đủ/);
  assert.match(m.feedback({ status: 'error', message: 'Không thể kết nối <script>' }), /role="alert".*Không thể kết nối &lt;script&gt;/);
  assert.match(m.feedback({ status: 'loading' }), /role="status"/);
  assert.match(m.feedback({ status: 'cancelled' }), /Đã hủy/);
});
