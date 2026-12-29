import { useEffect, useId, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { api, ApiError, hasScope } from '../api/client';
import type { Account } from '../api/types';
import type { DNSLookupResult, DNSLookupType } from '../api/dnsTypes';
import { DNS_LOOKUP_TYPES, normalizeDNSDomain, validDNSLookupResult } from '../utils/dnsLookup';
import { formatDateTime } from '../utils/format';
import './DNSLookupSection.css';

export type DNSLookupState = { status: 'idle' | 'loading' | 'cancelled' } |
  { status: 'error'; message: string } | { status: 'loaded'; result: DNSLookupResult };

export function dnsLookupErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 403) return 'Bạn không có quyền tra cứu DNS cho tài khoản này.';
    if (error.status === 404) return 'Tài khoản không khả dụng hoặc không còn tồn tại. Hãy làm mới trang.';
    if (error.status === 504 || error.code === 'dns_timeout') return 'Tra cứu DNS hết thời gian chờ. Hãy thử lại.';
    if (error.status === 429 || error.code === 'busy' || error.code === 'dns_busy') return 'Dịch vụ tra cứu DNS đang bận. Hãy thử lại sau.';
    if (error.status === 502 || error.status === 503 || error.code === 'dns_unavailable') return 'Dịch vụ phân giải DNS hiện không khả dụng. Hãy thử lại.';
    if (error.code === 'invalid_response') return 'Phản hồi DNS không hợp lệ hoặc không khớp yêu cầu. Hãy thử lại.';
  }
  if (error instanceof Error && error.message === 'invalid_response') return 'Phản hồi DNS không hợp lệ hoặc không khớp yêu cầu. Hãy thử lại.';
  return 'Không thể kết nối dịch vụ tra cứu DNS. Kiểm tra kết nối và thử lại.';
}

export function DNSLookupResults({ result }: { result: DNSLookupResult }) {
  return <div className="dns-results">
    <h3>Kết quả tra cứu</h3>
    <dl className="dns-summary">
      <div><dt>Tên miền</dt><dd>{result.domain}</dd></div>
      <div><dt>Loại truy vấn</dt><dd>{result.query_type}</dd></div>
      <div><dt>Thời gian (UTC+7)</dt><dd><time dateTime={result.queried_at}>{formatDateTime(result.queried_at)}</time></dd></div>
    </dl>
    {result.queries.map(query => <section className="dns-query" key={query.type} aria-label={`Kết quả ${query.type}`}>
      <h4>{query.type} — {query.rcode}</h4>
      {query.truncated && <p className="dns-warning" role="status">Kết quả đã bị giới hạn; danh sách bản ghi chưa đầy đủ.</p>}
      {query.status === 'no_records' && <p>NOERROR: Không có bản ghi cho loại truy vấn này.</p>}
      {query.status === 'nxdomain' && <p>NXDOMAIN: Tên miền hoặc đích phân giải không tồn tại theo phản hồi DNS.</p>}
      {query.status === 'dns_error' && <p role="status">Lỗi DNS ({query.rcode}): Máy chủ phân giải chưa trả lời thành công. Hãy tra cứu lại.</p>}
      {query.records.length > 0 && <div className="dns-table-scroll" tabIndex={0} role="region" aria-label={`Bản ghi ${query.type}`}>
        <table className="dns-records"><thead><tr><th scope="col">Tên</th><th scope="col">Loại</th><th scope="col">TTL (giây)</th><th scope="col">Nội dung bản ghi</th></tr></thead>
          <tbody>{query.records.map((record, index) => <tr key={index}><td>{record.name}</td><td>{record.type}</td><td>{record.ttl}</td><td><pre>{record.text}</pre></td></tr>)}</tbody>
        </table>
      </div>}
    </section>)}
  </div>;
}

export function DNSLookupFeedback({ state }: { state: DNSLookupState }) {
  if (state.status === 'error') return <div className="banner error" role="alert"><p>{state.message}</p></div>;
  return <p className="section-desc" role="status" aria-live="polite">{
    state.status === 'loading' ? 'Đang tra cứu DNS…' : state.status === 'cancelled' ? 'Đã hủy tra cứu. Có thể tra cứu lại.' :
      state.status === 'loaded' ? 'Đã nhận kết quả tra cứu DNS.' : 'Nhập tên miền và chọn Tra cứu để bắt đầu.'
  }</p>;
}

export function DNSLookupSection({ account, scopes }: { account: Account; scopes: string[] }) {
  // Remount the request owner when account, hostname or availability changes.
  // This prevents even one render of the previous account's result.
  const available = hasScope(scopes, 'hosting.read') && !['deleting', 'deleted'].includes(account.lifecycle);
  return <DNSLookupForm key={JSON.stringify([account.id, account.hostname, available])} account={account} available={available} />;
}

function DNSLookupForm({ account, available }: { account: Account; available: boolean }) {
  const id = useId();
  const [domain, setDomain] = useState(account.hostname);
  const [queryType, setQueryType] = useState<DNSLookupType>('ALL');
  const [state, setState] = useState<DNSLookupState>({ status: 'idle' });
  const [invalid, setInvalid] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  const generation = useRef(0);
  const invalidate = () => {
    generation.current++;
    pending.current?.abort();
    pending.current = null;
  };
  useEffect(() => () => { generation.current++; pending.current?.abort(); }, []);

  function clear() {
    invalidate();
    setInvalid(false);
    setState({ status: 'idle' });
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!available || pending.current) return;
    const normalized = normalizeDNSDomain(domain);
    if (!normalized) {
      setInvalid(true);
      setState({ status: 'error', message: 'Tên miền không hợp lệ. Dùng tên ASCII có ít nhất hai nhãn; không nhập URL, IP, cổng hoặc khoảng trắng.' });
      input.current?.focus();
      return;
    }
    setInvalid(false);
    const controller = new AbortController();
    pending.current = controller;
    const current = ++generation.current;
    setState({ status: 'loading' });
    try {
      const result = await api.lookupDNS(account.id, normalized, queryType, controller.signal);
      if (current !== generation.current || controller.signal.aborted) return;
      if (!validDNSLookupResult(result, normalized, queryType)) throw new Error('invalid_response');
      setState({ status: 'loaded', result });
    } catch (error) {
      if (current !== generation.current || controller.signal.aborted) return;
      setState({ status: 'error', message: dnsLookupErrorMessage(error) });
    } finally {
      if (current === generation.current) pending.current = null;
    }
  }

  return <section className="card dns-lookup-section" aria-labelledby={`${id}-title`}>
    <div className="card-head"><h2 id={`${id}-title`}>Theo dõi DNS (Track DNS)</h2></div>
    {!available ? <p className="section-desc" role="status">Tra cứu DNS không khả dụng: cần quyền hosting.read và tài khoản chưa bị xóa hoặc đang xóa.</p> : <>
      <h3>Tra cứu tên miền (Domain Lookup)</h3>
      <form onSubmit={submit} noValidate>
        <div className="dns-form-grid">
          <div className="field"><label htmlFor={`${id}-domain`}>Tên miền</label>
            <input ref={input} id={`${id}-domain`} className="input" value={domain} onChange={event => { clear(); setDomain(event.target.value); }}
              type="text" autoCapitalize="none" autoCorrect="off" spellCheck={false} aria-invalid={invalid} aria-describedby={`${id}-hint${invalid ? ` ${id}-feedback` : ''}`} />
            <p className="field-hint" id={`${id}-hint`}>Ví dụ: example.com hoặc _dmarc.example.com. Không thêm khoảng trắng.</p>
          </div>
          <div className="field"><label htmlFor={`${id}-type`}>Loại bản ghi</label>
            <select className="input" id={`${id}-type`} value={queryType} onChange={event => { clear(); setQueryType(event.target.value as DNSLookupType); }}>
              {DNS_LOOKUP_TYPES.map(type => <option key={type} value={type}>{type === 'ALL' ? 'ALL — Tổng quát (A, AAAA, MX)' : type}</option>)}
            </select>
          </div>
        </div>
        <div className="form-actions">
          <button className="btn btn-primary" type="submit" disabled={state.status === 'loading'}>{state.status === 'error' ? 'Thử lại' : 'Tra cứu'}</button>
          {state.status === 'loading' && <button className="btn" type="button" onClick={() => { invalidate(); setState({ status: 'cancelled' }); }}>Hủy tra cứu</button>}
        </div>
      </form>
      <div id={`${id}-feedback`}><DNSLookupFeedback state={state} /></div>
      {state.status === 'loaded' && <DNSLookupResults result={state.result} />}
    </>}
    <p className="section-desc">Kết quả dùng bộ phân giải DNS của hệ thống và có thể được lưu đệm; không phải phản hồi trực tiếp từ máy chủ có thẩm quyền, không xác minh DNSSEC.</p>
    <p className="section-desc">Traceroute: chưa được triển khai.</p>
  </section>;
}
