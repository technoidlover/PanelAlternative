import type { DNSLookupResult, DNSLookupType } from '../api/dnsTypes';

export const DNS_LOOKUP_TYPES: readonly DNSLookupType[] = ['ALL', 'A', 'AAAA', 'MX', 'CNAME', 'NS', 'TXT', 'SOA', 'CAA'];
const labelPattern = /^[a-z0-9_](?:[a-z0-9_-]*[a-z0-9_])?(?![\s\S])/i;

export function normalizeDNSDomain(raw: string): string | null {
  if (typeof raw !== 'string' || !/^[\x21-\x7e]+$/.test(raw)) return null;
  const domain = (raw.endsWith('.') ? raw.slice(0, -1) : raw).toLowerCase();
  if (domain.length > 253 || /^\d+\.\d+\.\d+\.\d+$/.test(domain)) return null;
  const labels = domain.split('.');
  return labels.length >= 2 && labels.every(label => label.length <= 63 && labelPattern.test(label)) ? domain : null;
}

function object(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

function timestamp(value: unknown): boolean {
  if (typeof value !== 'string' || value.length > 64) return false;
  const match = /^(\d{4})-(\d{2})-(\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(?:\.\d+)?(?:[Zz]|([+-])(\d{2}):(\d{2}))$/.exec(value);
  if (!match || match[0] !== value) return false;
  const [, year, month, day, hour, minute, second, , offsetHour, offsetMinute] = match;
  const y = Number(year), m = Number(month), d = Number(day);
  const leap = y % 4 === 0 && (y % 100 !== 0 || y % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];
  return m >= 1 && m <= 12 && d >= 1 && d <= days[m - 1] && Number(hour) <= 23 && Number(minute) <= 59 &&
    Number(second) <= 59 && Number(offsetHour ?? 0) <= 23 && Number(offsetMinute ?? 0) <= 59 && Number.isFinite(Date.parse(value));
}

function record(value: unknown): boolean {
  if (!object(value) || typeof value.name !== 'string' || value.name.length > 254 || !value.name.endsWith('.')) return false;
  const name = value.name.slice(0, -1);
  if (name && !name.split('.').every(label => label.length <= 63 && (label === '*' || labelPattern.test(label)))) return false;
  if (typeof value.type !== 'string' || !/^[A-Z][A-Z0-9-]{0,31}(?![\s\S])/.test(value.type) ||
      typeof value.ttl !== 'number' || !Number.isInteger(value.ttl) || value.ttl < 0 || value.ttl > 0xffffffff ||
      typeof value.text !== 'string' || !value.text.length || value.text.length > 4096 ||
      /[\x00-\x08\x0a-\x1f\x7f-\x9f]/.test(value.text)) return false;
  // TextEncoder replaces lone surrogates; reject those rather than count replacement bytes.
  for (let i = 0; i < value.text.length; i++) {
    const unit = value.text.charCodeAt(i);
    if (unit >= 0xd800 && unit <= 0xdbff) {
      const next = value.text.charCodeAt(++i);
      if (!(next >= 0xdc00 && next <= 0xdfff)) return false;
    } else if (unit >= 0xdc00 && unit <= 0xdfff) return false;
  }
  return new TextEncoder().encode(value.text).length <= 4096;
}

export function validDNSLookupResult(value: unknown, expectedDomain: string, expectedType: DNSLookupType): value is DNSLookupResult {
  if (normalizeDNSDomain(expectedDomain) !== expectedDomain || !DNS_LOOKUP_TYPES.includes(expectedType) || !object(value) ||
      value.domain !== expectedDomain || value.query_type !== expectedType || !timestamp(value.queried_at) || !Array.isArray(value.queries)) return false;
  const types = expectedType === 'ALL' ? ['A', 'AAAA', 'MX'] : [expectedType];
  if (value.queries.length !== types.length) return false;
  return Array.from(value.queries).every((query, index) => {
    if (!object(query) || query.type !== types[index] || typeof query.truncated !== 'boolean' ||
        typeof query.rcode !== 'string' || !/^[A-Z][A-Z0-9]{0,31}(?![\s\S])/.test(query.rcode) ||
        !Array.isArray(query.records) || query.records.length > 64 || !Array.from(query.records).every(record) ||
        (query.truncated && query.records.length !== 64)) return false;
    switch (query.status) {
      case 'answer': return query.rcode === 'NOERROR' && query.records.length > 0;
      case 'no_records': return query.rcode === 'NOERROR' && query.records.length === 0 && !query.truncated;
      case 'nxdomain': return query.rcode === 'NXDOMAIN';
      case 'dns_error': return query.rcode !== 'NOERROR' && query.rcode !== 'NXDOMAIN';
      default: return false;
    }
  });
}
