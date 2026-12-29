export type DNSLookupType = 'ALL' | 'A' | 'AAAA' | 'MX' | 'CNAME' | 'NS' | 'TXT' | 'SOA' | 'CAA';
export interface DNSRecord { name: string; type: string; ttl: number; text: string }
export interface DNSQueryResult {
  type: string;
  rcode: string;
  status: 'answer' | 'no_records' | 'nxdomain' | 'dns_error';
  truncated: boolean;
  records: DNSRecord[];
}
export interface DNSLookupResult { domain: string; query_type: DNSLookupType; queried_at: string; queries: DNSQueryResult[] }
