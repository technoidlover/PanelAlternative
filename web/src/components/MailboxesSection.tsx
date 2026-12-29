import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Account, Mailbox, MailboxesResponse, MailDomain, MutationAccepted } from '../api/types';
import { mailboxCreateError, mailboxDeleteConfirmed, mailboxDomainUsable, mailboxPasswordError, mailboxPolicy } from '../utils/mailboxes';
import { formatDateTime } from '../utils/format';
import { StatusPill } from './StatusPill';

interface MailboxAdmin {
  csrfToken: string;
  busy: boolean;
  onBusyChange: (busy: boolean) => void;
  onJobCreated: (jobId: string, accountId: string, label: string) => void;
}
interface Props { account: Account; scopes: readonly string[]; refreshSignal: number; admin?: MailboxAdmin }
interface Pending {
  kind: 'create' | 'password' | 'delete';
  label: string;
  key: string;
  password: string;
  domainId?: string;
  local?: string;
  target?: Mailbox;
}

export function MailboxList({ response, onAction, disabled = true }: {
  response: MailboxesResponse;
  onAction?: (mailbox: Mailbox, action: 'password' | 'delete') => void;
  disabled?: boolean;
}) {
  return <>
    <p className="section-desc">Bản ghi thể hiện trạng thái mục tiêu. Job thành công mới xác nhận đã áp dụng; trạng thái dịch vụ bên dưới không xác nhận riêng từng hộp thư. Địa chỉ đã xóa giữ bản ghi và không thể tạo lại hoặc khôi phục.</p>
    {!response.data.length ? <p className="section-desc">Chưa có bản ghi hộp thư.</p> : null}
    <div className="kv-list" role="list" aria-label="Hộp thư của tài khoản">
      {response.data.map(mailbox => <div className="restriction-row" role="listitem" key={mailbox.id}>
        <div style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
          <div className="cell-primary mono">{mailbox.address}</div>
          <p className="cell-sub">Mục tiêu: {mailbox.state === 'present' ? 'có hộp thư (present)' : 'xóa hộp thư (absent), bản ghi lưu'} · Revision {mailbox.revision}</p>
          <p className="field-hint">Tên miền: {mailbox.domain_present ? 'đang được gán' : 'đã gỡ'} · {mailbox.ownership_verified && mailbox.verification_expires_at && Date.parse(mailbox.verification_expires_at) > Date.now() ? 'Bằng chứng còn hiệu lực' : 'Chưa có bằng chứng còn hiệu lực'}</p>
          <p className="field-hint">Bằng chứng hết hạn: {mailbox.verification_expires_at ? formatDateTime(mailbox.verification_expires_at) : 'Chưa có'} · Tạo lúc {formatDateTime(mailbox.created_at)}</p>
          {onAction && mailbox.state === 'present' ? <div className="form-actions">
            <button type="button" className="btn btn-sm" disabled={disabled} onClick={() => onAction(mailbox, 'password')} aria-label={`Đổi mật khẩu ${mailbox.address}`}>Đổi mật khẩu</button>
            <button type="button" className="btn btn-danger btn-sm" disabled={disabled} onClick={() => onAction(mailbox, 'delete')} aria-label={`Xóa hộp thư ${mailbox.address}`}>Xóa</button>
          </div> : null}
        </div>
      </div>)}
    </div>
    <h3>Kết nối IMAPS nội bộ</h3>
    <p className="section-desc">Chỉ truy cập IMAPS qua SSH tunnel do người vận hành thiết lập tới 127.0.0.1 trên máy chủ. Không có listener email công khai hay gửi thư SMTP. LMTP chỉ chuyển phát nội bộ.</p>
    <dl className="kv-list">
      <div className="kv-row"><dt className="kv-key">Cổng mục tiêu</dt><dd className="kv-val">{response.port || 'Chưa cấp cổng'}</dd></div>
      <div className="kv-row"><dt className="kv-key">Dịch vụ đã áp dụng</dt><dd className="kv-val">{response.applied ? `${response.applied.available ? 'Có dịch vụ' : 'Chưa sẵn sàng'} · ${response.applied.running ? 'Đang chạy' : 'Không chạy'} · cổng ${response.applied.port}` : 'Chưa có dữ liệu xác nhận'}</dd></div>
    </dl>
    {response.status_error ? <p className="banner warn" role="status">Không xác nhận được trạng thái dịch vụ: {response.status_error}</p> : null}
    <p className="field-hint">Maildir được quản lý dùng chung quota filesystem theo UID của hosting. Chưa có số liệu dung lượng riêng hoặc quota cho từng hộp thư. Giới hạn kỹ thuật: {response.limits.max_mailboxes} hộp thư present, {response.limits.max_records} bản ghi kể cả đã xóa.</p>
  </>;
}

export function mailboxRetryNeeded(error: unknown): boolean {
  return !(error instanceof ApiError && error.status >= 400 && error.status < 500 && ![408, 429].includes(error.status));
}

export function MailboxesSection({ account, scopes, refreshSignal, admin }: Props) {
  const [response, setResponse] = useState<MailboxesResponse | null>(null);
  const [domains, setDomains] = useState<MailDomain[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [refresh, setRefresh] = useState(0);
  const [domainId, setDomainId] = useState('');
  const [local, setLocal] = useState('');
  const [password, setPassword] = useState('');
  const [target, setTarget] = useState<{ mailbox: Mailbox; action: 'password' | 'delete' } | null>(null);
  const [typed, setTyped] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [retry, setRetry] = useState(false);
  const [acceptedJob, setAcceptedJob] = useState(false);
  const [, tick] = useState(0);
  const pending = useRef<Pending | null>(null);
  const inFlight = useRef(false);
  const mounted = useRef(false);
  const id = useId();
  const canRead = hasScope(scopes, 'hosting.read');
  const canManage = !!admin && canRead && hasScope(scopes, 'hosting.mailboxes');
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; if (pending.current) pending.current.password = ''; pending.current = null; };
  }, []);
  useEffect(() => { setAcceptedJob(false); }, [refreshSignal]);
  useEffect(() => { const timer = window.setInterval(() => tick(value => value + 1), 30000); return () => window.clearInterval(timer); }, []);
  useEffect(() => {
    const ctrl = new AbortController();
    setResponse(null); setDomains([]); setLoadError(false);
    if (!canRead) { setLoading(false); return; }
    setLoading(true);
    void Promise.all([api.listMailboxes(account.id, ctrl.signal), canManage ? api.listMailDomains(account.id, ctrl.signal) : Promise.resolve(null)])
      .then(([mailboxes, mailDomains]) => { if (!ctrl.signal.aborted) { setResponse(mailboxes); setDomains(mailDomains?.data ?? []); } })
      .catch(() => { if (!ctrl.signal.aborted) setLoadError(true); })
      .finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [account.id, canRead, canManage, refreshSignal, refresh]);
  const busy = loading || loadError || submitting || retry || acceptedJob || !!admin?.busy;
  const policy = mailboxPolicy(account, scopes, canManage, busy);
  const available = domains.filter(domain => mailboxDomainUsable(domain));
  const selected = available.find(domain => domain.id === domainId);
  const createError = response && selected && local ? mailboxCreateError(selected, local, response) : null;
  const clear = () => { if (pending.current) pending.current.password = ''; pending.current = null; setPassword(''); setTarget(null); setTyped(''); setRetry(false); };
  const reload = () => { setResponse(null); setLoading(true); setRefresh(value => value + 1); };
  const run = async (operation: Pending) => {
    if (!admin || !canManage || inFlight.current || admin.busy || acceptedJob) return;
    const allowed = mailboxPolicy(account, scopes, true, false);
    if (operation.kind === 'create' ? !allowed.create : !allowed.maintain) return;
    pending.current = operation; inFlight.current = true; setSubmitting(true); setPassword(''); setActionError(null); admin.onBusyChange(true);
    try {
      let ack: MutationAccepted;
      if (operation.kind === 'create') ack = await api.createMailbox(admin.csrfToken, account.id, { mail_domain_id: operation.domainId!, local_part: operation.local!, password: operation.password }, operation.key);
      else if (operation.kind === 'password') ack = await api.resetMailboxPassword(admin.csrfToken, account.id, operation.target!.id, operation.password, operation.target!.revision, operation.key);
      else ack = await api.deleteMailbox(admin.csrfToken, account.id, operation.target!.id, operation.target!.revision, operation.key);
      operation.password = '';
      if (!mounted.current) return;
      clear(); setLocal(''); setAcceptedJob(true);
      admin.onJobCreated(ack.job_id, ack.account_id ?? account.id, operation.label); reload();
    } catch (error) {
      if (!mounted.current) return;
      // Server error text may echo input. Never render it for password operations.
      setActionError('Không xác nhận được kết quả yêu cầu hộp thư.');
      if (mailboxRetryNeeded(error)) setRetry(true);
      else { clear(); reload(); setActionError('Yêu cầu bị từ chối. Đang tải lại trạng thái; kiểm tra quyền, revision và bằng chứng tên miền.'); }
    } finally {
      inFlight.current = false;
      if (mounted.current) { setSubmitting(false); admin.onBusyChange(false); }
    }
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!response || !canManage || retry) return;
    if (target) {
      const current = response.data.find(item => item.id === target.mailbox.id && item.revision === target.mailbox.revision && item.state === 'present');
      if (!policy.maintain || !current || (target.action === 'delete' && !mailboxDeleteConfirmed(typed, current))) return;
      const error = target.action === 'password' ? mailboxPasswordError(password) : null;
      if (error) { setActionError(error); return; }
      void run({ kind: target.action, target: current, password: target.action === 'password' ? password : '', key: newIdempotencyKey(), label: `${target.action === 'password' ? 'Đổi mật khẩu' : 'Xóa hộp thư'} ${current.address}` });
    } else {
      if (!policy.create || !selected) return;
      const error = mailboxCreateError(selected, local, response) ?? mailboxPasswordError(password);
      if (error) { setActionError(error); return; }
      void run({ kind: 'create', domainId: selected.id, local, password, key: newIdempotencyKey(), label: `Tạo hộp thư ${local}@${selected.hostname}` });
    }
  };
  return <section className="card" aria-label="Hộp thư">
    <div className="card-head"><h2>Hộp thư</h2><button type="button" className="btn btn-sm" disabled={!canRead || loading || submitting || retry} onClick={reload}>Làm mới hộp thư</button></div>
    {!canRead ? <p className="section-desc">Cần quyền hosting.read để xem hộp thư.</p> : <>
      {!canManage ? <StatusPill text="Chỉ đọc" tone="neu" /> : null}
      {loading ? <p role="status">Đang tải hộp thư...</p> : null}
      {loadError ? <div className="banner error" role="alert">Không thể tải hộp thư hoặc tên miền. <button className="btn btn-sm" type="button" onClick={reload}>Thử tải lại</button></div> : null}
      {actionError ? <p className="banner error" role="alert">{actionError}</p> : null}
      {submitting ? <p role="status">Đang gửi yêu cầu...</p> : null}
      {acceptedJob ? <p role="status">Đã nhận job, chưa xác nhận áp dụng. Đang chờ kết quả tác vụ hosting.</p> : null}
      {retry && pending.current ? <div className="banner warn" role="status"><p>Kết quả chưa rõ. Thử lại giữ nguyên nội dung, revision và khóa idempotency; mật khẩu chỉ giữ tạm trong phiên này.</p><button type="button" className="btn" disabled={submitting || !!admin?.busy || !mailboxPolicy(account, scopes, canManage, false)[pending.current.kind === 'create' ? 'create' : 'maintain']} onClick={() => { if (pending.current) void run(pending.current); }}>Thử lại cùng yêu cầu</button></div> : null}
      {response ? <MailboxList response={response} onAction={canManage ? (mailbox, action) => { if (!policy.maintain) return; setTarget({ mailbox, action }); setPassword(''); setTyped(''); setActionError(null); } : undefined} disabled={!policy.maintain} /> : null}
      {canManage && response && !retry ? <form className="field" onSubmit={submit}>
        <h3>{target ? `${target.action === 'delete' ? 'Xóa hộp thư' : 'Đổi mật khẩu'} ${target.mailbox.address}` : 'Tạo hộp thư'}</h3>
        {!target ? <>
          <p className="field-hint">Chỉ tạo khi hosting sẵn sàng, không hạn chế, đang rảnh và tên miền có bằng chứng hiện còn hiệu lực. Đổi mật khẩu và xóa dùng được khi hosting sẵn sàng hoặc lỗi, kể cả đang tạm khóa.</p>
          <label htmlFor={`${id}-domain`}>Tên miền đã xác minh</label>
          <select id={`${id}-domain`} className="input" value={selected ? domainId : ''} disabled={!policy.create} required onChange={event => setDomainId(event.target.value)}><option value="">Chọn tên miền</option>{available.map(domain => <option key={domain.id} value={domain.id}>{domain.hostname}</option>)}</select>
          {!available.length ? <p className="field-hint">Chưa có tên miền với bằng chứng còn hiệu lực. Kiểm tra mục Xác minh tên miền email.</p> : null}
          <label htmlFor={`${id}-local`}>Tên hộp thư trước @</label>
          <input id={`${id}-local`} className="input" disabled={!policy.create} value={local} required maxLength={64} autoCapitalize="none" autoComplete="off" spellCheck={false} aria-invalid={!!createError} aria-describedby={`${id}-local-hint${createError ? ` ${id}-local-error` : ''}`} onChange={event => setLocal(event.target.value)} />
          <p id={`${id}-local-hint`} className="field-hint">1–64 ký tự a–z, 0–9, dấu chấm, _ hoặc -; bắt đầu bằng chữ hoặc số, không có hai dấu chấm liên tiếp hay dấu chấm cuối. Địa chỉ đầy đủ tối đa 254 byte.</p>
          {createError ? <p id={`${id}-local-error`} className="field-error" aria-live="polite">{createError}</p> : null}
        </> : null}
        {target?.action === 'delete' ? <>
          <p className="section-desc">Yêu cầu xóa hộp thư và dữ liệu qua job. Không thể khôi phục hoặc tái sử dụng địa chỉ.</p>
          <label htmlFor={`${id}-confirm`}>Nhập chính xác {target.mailbox.address} để xác nhận</label>
          <input id={`${id}-confirm`} className="input" value={typed} disabled={!policy.maintain} autoComplete="off" autoCapitalize="none" spellCheck={false} onChange={event => setTyped(event.target.value)} />
        </> : <>
          <label htmlFor={`${id}-password`}>Mật khẩu mới</label>
          <input id={`${id}-password`} className="input" type="password" autoComplete="new-password" value={password} minLength={12} maxLength={128} required disabled={target ? !policy.maintain : !policy.create} aria-describedby={`${id}-password-hint`} onChange={event => setPassword(event.target.value)} />
          <p id={`${id}-password-hint`} className="field-hint">12–128 ký tự ASCII in được (33–126), không có dấu cách. Không lưu mật khẩu trong trình duyệt; xóa khỏi biểu mẫu khi gửi.</p>
        </>}
        <div className="form-actions">
          {target ? <button type="button" className="btn" disabled={submitting} onClick={clear}>Hủy</button> : null}
          <button type="submit" className={target?.action === 'delete' ? 'btn btn-danger-solid' : 'btn btn-primary'} disabled={target ? !policy.maintain || (target.action === 'delete' ? !mailboxDeleteConfirmed(typed, target.mailbox) : !!mailboxPasswordError(password)) : !policy.create || !selected || !!mailboxCreateError(selected, local, response) || !!mailboxPasswordError(password)}>{target ? target.action === 'delete' ? 'Xác nhận xóa hộp thư' : 'Đổi mật khẩu' : 'Tạo hộp thư'}</button>
        </div>
      </form> : null}
    </>}
  </section>;
}
