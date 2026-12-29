import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Account, HostingDomain, MailDomain, MailDomainsResponse } from '../api/types';
import { formatDateTime } from '../utils/format';
import { StatusPill } from './StatusPill';

type RecordAction = 'verify' | 'rotate' | 'revoke';
interface MailAdmin {
  csrfToken: string;
  busy: boolean;
  onBusyChange: (busy: boolean) => void;
  onJobCreated?: (jobId: string, accountId: string, label: string) => void;
}
interface MailDomainsSectionProps {
  account: Account;
  scopes: readonly string[];
  refreshSignal: number;
  admin?: MailAdmin;
}

export function mailDomainPolicy(account: Account, scopes: readonly string[], admin: boolean, busy: boolean) {
  const manage = admin && hasScope(scopes, 'hosting.mail_domains') && hasScope(scopes, 'hosting.read');
  return {
    verify: manage && !busy && account.lifecycle === 'ready' && account.restrictions.length === 0,
    maintain: manage && !busy && ['ready', 'failed'].includes(account.lifecycle),
  };
}

export function availableMailWebsiteDomains(domains: readonly HostingDomain[], records: readonly MailDomain[]): HostingDomain[] {
  return domains.filter(domain => domain.state === 'present' && !records.some(record => record.hostname === domain.hostname));
}

export function canCreateMailDomain(account: Account, scopes: readonly string[], admin: boolean, busy: boolean, response: MailDomainsResponse): boolean {
  return mailDomainPolicy(account, scopes, admin, busy).verify &&
    response.data.length < response.limits.max_records && response.data.filter(domain => domain.state !== 'revoked').length < response.limits.max_domains;
}

export function mailChallengeUsable(domain: MailDomain, now = Date.now()): boolean {
  return domain.state !== 'revoked' && domain.domain_present && domain.challenge_valid && !!domain.challenge && Date.parse(domain.challenge.expires_at) > now;
}

export function mailProofStatus(domain: MailDomain, now = Date.now()): { text: string; tone: 'pos' | 'warn' | 'neu' } {
  if (domain.state === 'revoked') return { text: 'Quyền sở hữu: đã thu hồi', tone: 'neu' };
  if (!domain.domain_present) return { text: 'Quyền sở hữu: tên miền website đã gỡ', tone: 'warn' };
  if (domain.state === 'verified' && domain.ownership_verified && domain.verification_expires_at && Date.parse(domain.verification_expires_at) > now) return { text: 'Bằng chứng quyền sở hữu còn hiệu lực', tone: 'pos' };
  if (domain.verification_expires_at && Date.parse(domain.verification_expires_at) <= now) return { text: 'Bằng chứng quyền sở hữu đã hết hạn', tone: 'warn' };
  return { text: 'Chưa có bằng chứng quyền sở hữu còn hiệu lực', tone: 'warn' };
}

export function mailDomainConfirmed(typed: string, domain: MailDomain): boolean {
  return typed === domain.hostname;
}

const limitations = 'Mục này chỉ xác minh quyền sở hữu tên miền bằng DNS TXT. Xem hộp thư và kết nối IMAPS nội bộ ở mục Hộp thư; không có email công khai hoặc gửi thư SMTP.';

export function MailDomainList({ response, now = Date.now(), onAction, verifyDisabled = true, maintainDisabled = true }: {
  response: MailDomainsResponse;
  now?: number;
  onAction?: (domain: MailDomain, action: RecordAction) => void;
  verifyDisabled?: boolean;
  maintainDisabled?: boolean;
}) {
  return <>
    <p className="section-desc">{limitations}</p>
    <p className="field-hint">Challenge có hiệu lực {response.limits.challenge_hours} giờ; bằng chứng quyền sở hữu có hiệu lực {response.limits.proof_days} ngày. Trạng thái bản ghi và hiệu lực bằng chứng được hiển thị riêng.</p>
    {!response.data.length ? <p className="section-desc">Chưa có bản ghi xác minh tên miền email. Quản trị viên có thể chọn tên miền website đang được gán để tạo challenge DNS TXT.</p> : null}
    <div className="kv-list" role="list" aria-label="Bản ghi xác minh tên miền email">
      {response.data.map(domain => {
        const proof = mailProofStatus(domain, now);
        const challengeUsable = mailChallengeUsable(domain, now);
        return <div role="listitem" className="restriction-row" key={domain.id}>
          <div className="field" style={{ minWidth: 0, width: '100%', overflowWrap: 'anywhere' }}>
            <div className="pill-list"><span className="cell-primary mono">{domain.hostname}</span><StatusPill text={{ pending: 'Chờ xác minh', verified: 'Đã xác minh', revoked: 'Đã thu hồi' }[domain.state]} tone="neu" /></div>
            <div className="pill-list"><StatusPill text={proof.text} tone={proof.tone} /></div>
            <p className="field-hint">Tên miền website: {domain.domain_present ? 'đang được gán' : 'đã gỡ'} · Tạo lúc {formatDateTime(domain.created_at)}</p>
            <dl className="kv-list">
              <div className="kv-row"><dt className="kv-key">Lần xác minh gần nhất</dt><dd className="kv-val">{domain.verified_at ? formatDateTime(domain.verified_at) : 'Chưa xác minh'}</dd></div>
              <div className="kv-row"><dt className="kv-key">Bằng chứng hết hạn</dt><dd className="kv-val">{domain.verification_expires_at ? formatDateTime(domain.verification_expires_at) : 'Chưa có bằng chứng'}</dd></div>
            </dl>
            {domain.challenge ? <>
              <h3>Bản ghi DNS TXT cần khai báo</h3>
              <dl className="kv-list">
                <div className="kv-row"><dt className="kv-key">Tên TXT</dt><dd className="kv-val mono">{domain.challenge.name}</dd></div>
                <div className="kv-row"><dt className="kv-key">Giá trị TXT</dt><dd className="kv-val mono">{domain.challenge.value}</dd></div>
                <div className="kv-row"><dt className="kv-key">Challenge hết hạn</dt><dd className="kv-val">{formatDateTime(domain.challenge.expires_at)}</dd></div>
              </dl>
              <p className="field-hint">{challengeUsable ? 'Challenge còn hiệu lực.' : 'Challenge hiện không thể dùng để xác minh.'} Thêm đúng tên và giá trị TXT tại nhà cung cấp DNS có thẩm quyền của tên miền, đợi DNS cập nhật rồi nhờ quản trị viên kiểm tra. Nếu nhà cung cấp tự nối hậu tố tên miền, nhập phần tên tương đối tương ứng. Panel không tự chỉnh DNS.</p>
            </> : <p className="field-hint">Không có challenge DNS TXT.</p>}
            {onAction ? <div className="form-actions">
              {domain.state !== 'revoked' ? <button type="button" className="btn btn-primary btn-sm" disabled={verifyDisabled || !challengeUsable} onClick={() => onAction(domain, 'verify')} aria-label={`Kiểm tra DNS TXT ${domain.hostname}`}>Kiểm tra DNS TXT</button> : null}
              <button type="button" className="btn btn-sm" disabled={maintainDisabled || !domain.domain_present || (domain.state === 'revoked' && response.data.filter(record => record.state !== 'revoked').length >= response.limits.max_domains)} onClick={() => onAction(domain, 'rotate')} aria-label={`Đổi challenge ${domain.hostname}`}>{domain.state === 'revoked' ? 'Tạo lại challenge' : 'Đổi challenge'}</button>
              {domain.state !== 'revoked' ? <button type="button" className="btn btn-danger btn-sm" disabled={maintainDisabled} onClick={() => onAction(domain, 'revoke')} aria-label={`Thu hồi xác minh ${domain.hostname}`}>Thu hồi</button> : null}
            </div> : null}
          </div>
        </div>;
      })}
    </div>
    <p className="field-hint">Giới hạn: {response.limits.max_domains} tên miền chưa thu hồi, {response.limits.max_records} bản ghi gồm cả bản ghi đã thu hồi. Không phải hạn mức hộp thư.</p>
  </>;
}

function diagnostic(error: unknown): string {
  if (!(error instanceof ApiError)) return 'Không thể xác nhận kết quả yêu cầu tên miền email.';
  const messages: Record<string, string> = {
    dns_not_verified: 'Chưa tìm thấy TXT khớp. Kiểm tra tên, giá trị và chờ DNS cập nhật.',
    dns_unavailable: 'Không truy vấn được DNS. Hãy thử lại sau.',
    revision_conflict: 'Bản ghi đã thay đổi. Hãy dùng trạng thái mới nhất để thao tác lại.',
    challenge_expired: 'Challenge đã hết hạn. Tạo challenge mới trước khi xác minh.',
  };
  return `${messages[error.code] ?? error.message} (${error.code}${error.requestId ? `, ${error.requestId}` : ''})`;
}

export function mailDomainRetryNeeded(error: unknown): boolean {
  if (!(error instanceof ApiError)) return true;
  if (error.status === 503 && error.code === 'dns_unavailable') return false;
  return !(error.status >= 400 && error.status < 500 && error.status !== 408 && error.status !== 429);
}

interface PendingRequest {
  kind: 'create' | RecordAction;
  label: string;
  key: string;
  run: (key: string) => Promise<{ mail_domain: MailDomain; job_id?: string }>;
}

export function MailDomainsSection({ account, scopes, refreshSignal, admin }: MailDomainsSectionProps) {
  const [response, setResponse] = useState<MailDomainsResponse | null>(null);
  const [webDomains, setWebDomains] = useState<HostingDomain[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [refresh, setRefresh] = useState(0);
  const [selected, setSelected] = useState('');
  const [target, setTarget] = useState<{ domain: MailDomain; action: 'rotate' | 'revoke' } | null>(null);
  const [typed, setTyped] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [retry, setRetry] = useState(false);
  const [jobAccepted, setJobAccepted] = useState(false);
  const [now, setNow] = useState(Date.now);
  const pending = useRef<PendingRequest | null>(null);
  const inFlight = useRef(false);
  const selectId = useId();
  const confirmId = useId();
  const canRead = hasScope(scopes, 'hosting.read');
  const canManage = !!admin && hasScope(scopes, 'hosting.mail_domains') && canRead;
  useEffect(() => { setJobAccepted(false); }, [refreshSignal]);

  useEffect(() => {
    if (!canRead) { setLoading(false); return; }
    const ctrl = new AbortController();
    setLoading(true);
    setLoadError(null);
    setResponse(null);
    void Promise.all([api.listMailDomains(account.id, ctrl.signal), api.listDomains(account.id, ctrl.signal)]).then(([mail, websites]) => {
      if (ctrl.signal.aborted) return;
      setResponse(mail);
      setWebDomains(websites.data);
      setNow(Date.now());
    }).catch((error: unknown) => { if (!ctrl.signal.aborted) setLoadError(diagnostic(error)); })
      .finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [account.id, canRead, refreshSignal, refresh]);

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 30000);
    return () => window.clearInterval(timer);
  }, []);

  const busy = loading || submitting || !!loadError || !!admin?.busy || retry || jobAccepted;
  const policy = mailDomainPolicy(account, scopes, canManage, busy);
  const available = response ? availableMailWebsiteDomains(webDomains, response.data) : [];
  const canCreate = !!response && canCreateMailDomain(account, scopes, canManage, busy, response);
  const reload = () => { setLoading(true); setResponse(null); setRefresh(value => value + 1); };

  const run = async (operation: PendingRequest) => {
    if (!admin || !canManage || inFlight.current || admin.busy || jobAccepted) return;
    const allowed = mailDomainPolicy(account, scopes, true, false);
    if ((operation.kind === 'create' || operation.kind === 'verify') ? !allowed.verify : !allowed.maintain) return;
    pending.current = operation;
    inFlight.current = true;
    setSubmitting(true);
    setResponse(null);
    setActionError(null);
    setNotice(null);
    admin.onBusyChange(true);
    try {
      const result = await operation.run(operation.key);
      if (result.job_id) {
        setJobAccepted(true);
        admin.onJobCreated?.(result.job_id, account.id, operation.label);
      }
      pending.current = null;
      setRetry(false);
      setSelected('');
      setTarget(null);
      setTyped('');
      setNotice(result.job_id ? 'Đã lưu trạng thái mục tiêu và nhận job áp dụng. Chưa xác nhận thay đổi dịch vụ; xem kết quả tác vụ hosting.' : 'Đã xử lý bản ghi xác minh. Đang cập nhật trạng thái.');
      reload();
    } catch (error) {
      setActionError(diagnostic(error));
      if (!mailDomainRetryNeeded(error)) {
        pending.current = null;
        setRetry(false);
        setTarget(null);
        setTyped('');
        if (error instanceof ApiError && error.status === 409) setNotice('Đang tải lại trạng thái mới nhất. Kiểm tra bản ghi và DNS trước khi thao tác tiếp.');
        reload();
      } else {
        setRetry(true);
      }
    } finally {
      inFlight.current = false;
      setSubmitting(false);
      admin.onBusyChange(false);
    }
  };

  const create = (event: FormEvent) => {
    event.preventDefault();
    const domain = available.find(item => item.hostname === selected);
    if (!admin || !canCreate || !domain) return;
    void run({ kind: 'create', label: `Tạo challenge ${domain.hostname}`, key: newIdempotencyKey(), run: key => api.createMailDomain(admin.csrfToken, account.id, domain.hostname, key) });
  };
  const act = (domain: MailDomain, action: RecordAction) => {
    if (!admin || !response || !response.data.some(item => item.id === domain.id && item.revision === domain.revision)) return;
    if (action === 'verify') {
      if (!policy.verify || !mailChallengeUsable(domain)) return;
      void run({ kind: action, label: `Kiểm tra DNS TXT ${domain.hostname}`, key: newIdempotencyKey(), run: key => api.verifyMailDomain(admin.csrfToken, account.id, domain.id, domain.revision, key) });
    } else if (policy.maintain) {
      setTarget({ domain, action }); setTyped(''); setActionError(null);
    }
  };
  const confirm = (event: FormEvent) => {
    event.preventDefault();
    if (!admin || !target || !policy.maintain || !mailDomainConfirmed(typed, target.domain)) return;
    const current = response?.data.find(item => item.id === target.domain.id && item.revision === target.domain.revision && (target.action === 'rotate' || item.state !== 'revoked'));
    if (!current || (target.action === 'rotate' && !current.domain_present)) return;
    const action = target.action;
    void run({ kind: action, label: `${action === 'rotate' ? 'Đổi challenge' : 'Thu hồi xác minh'} ${current.hostname}`, key: newIdempotencyKey(), run: key => action === 'rotate'
      ? api.rotateMailDomainChallenge(admin.csrfToken, account.id, current.id, current.revision, key)
      : api.revokeMailDomain(admin.csrfToken, account.id, current.id, current.revision, key) });
  };

  return <section className="card" aria-label="Xác minh tên miền email">
    <div className="card-head"><h2>Xác minh tên miền email</h2><button type="button" className="btn btn-sm" disabled={!canRead || loading || submitting || retry} onClick={reload}>Làm mới tên miền email</button></div>
    {!canRead ? <p className="section-desc">Cần quyền hosting.read để xem xác minh tên miền email.</p> : <>
      {!canManage ? <StatusPill text="Chỉ đọc" tone="neu" /> : null}
      {loading ? <p role="status">Đang tải tên miền email và tên miền website...</p> : null}
      {submitting ? <p role="status">Đang gửi yêu cầu tên miền email...</p> : null}
      {loadError ? <div className="banner error" role="alert">{loadError}<button type="button" className="btn btn-sm" disabled={loading || submitting || retry} onClick={reload}>Thử tải lại</button></div> : null}
      {actionError ? <div className="banner error" role="alert">{actionError}</div> : null}
      {notice ? <p className="section-desc" role="status">{notice}</p> : null}
      {retry && pending.current ? <div className="banner warn" role="status"><div className="banner-body">Kết quả chưa được xác nhận: {pending.current.label}. Thử lại giữ nguyên nội dung, revision và khóa idempotency.</div><button type="button" className="btn" disabled={submitting || !!admin?.busy || !mailDomainPolicy(account, scopes, canManage, false)[pending.current.kind === 'create' || pending.current.kind === 'verify' ? 'verify' : 'maintain']} onClick={() => { if (pending.current) void run(pending.current); }}>Thử lại cùng yêu cầu</button></div> : null}
      {response ? <>
        <MailDomainList response={response} now={now} onAction={canManage ? act : undefined} verifyDisabled={!policy.verify} maintainDisabled={!policy.maintain} />
        {canManage ? <>
          <h3>Tạo challenge quyền sở hữu</h3>
          <p className="field-hint">Chỉ chọn hostname chính hoặc alias website đang được gán. Tạo và kiểm tra DNS yêu cầu hosting sẵn sàng, không hạn chế và đang rảnh. Có thể đổi challenge hoặc thu hồi khi hosting tạm khóa hoặc lỗi nhưng đang rảnh.</p>
          <form className="field" onSubmit={create}>
            <label htmlFor={selectId}>Tên miền website của tài khoản</label>
            <select id={selectId} className="input" disabled={!canCreate || !available.length} value={available.some(item => item.hostname === selected) ? selected : ''} onChange={event => setSelected(event.target.value)}>
              <option value="">Chọn tên miền đang được gán</option>
              {available.map(domain => <option key={domain.id} value={domain.hostname}>{domain.hostname} ({domain.kind === 'primary' ? 'chính' : 'alias'})</option>)}
            </select>
            {!available.length ? <p className="field-hint">Không có tên miền website mới để chọn. Các hostname đã có bản ghi xác minh không tạo trùng.</p> : null}
            <div className="form-actions"><button type="submit" className="btn btn-primary" disabled={!canCreate || !available.some(item => item.hostname === selected)}>Tạo challenge DNS TXT</button></div>
          </form>
        </> : null}
      </> : null}
      {canManage && target ? <form className="field" onSubmit={confirm} aria-label={`Xác nhận ${target.action === 'rotate' ? 'đổi challenge' : 'thu hồi'} ${target.domain.hostname}`}>
        <h3>{target.action === 'rotate' ? 'Đổi challenge DNS TXT' : 'Thu hồi xác minh quyền sở hữu'}</h3>
        <p className="section-desc">Thao tác xóa hiệu lực bằng chứng quyền sở hữu hiện tại{target.action === 'rotate' ? ' và tạo challenge mới; TXT cũ không còn dùng được' : ' của bản ghi này'}. Không thay đổi tên miền website.</p>
        <label htmlFor={confirmId}>Nhập chính xác <span className="mono" style={{ overflowWrap: 'anywhere' }}>{target.domain.hostname}</span> để xác nhận</label>
        <input id={confirmId} className="input mono" value={typed} autoComplete="off" autoCapitalize="none" spellCheck={false} disabled={!policy.maintain} onChange={event => setTyped(event.target.value)} />
        <div className="form-actions"><button type="button" className="btn" disabled={submitting || retry} onClick={() => { setTarget(null); setTyped(''); }}>Hủy</button><button type="submit" className="btn btn-danger" disabled={!policy.maintain || !mailDomainConfirmed(typed, target.domain)}>Xác nhận {target.action === 'rotate' ? 'đổi challenge' : 'thu hồi'}</button></div>
      </form> : null}
    </>}
  </section>;
}
