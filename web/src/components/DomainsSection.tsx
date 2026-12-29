import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError } from '../api/client';
import type { Account, DomainsResponse, HostingDomain, Job, MutationAccepted } from '../api/types';
import { domainActions, domainDeleteConfirmed, domainHostnameError } from '../utils/domains';
import { formatDateTime, jobStatusLabel } from '../utils/format';
import { StatusPill } from './StatusPill';

interface DomainsSectionProps {
  account: Account;
  refreshSignal: number;
  admin?: {
    csrfToken: string;
    busy: boolean;
    onBusyChange: (busy: boolean) => void;
    onJobCreated: (jobId: string, accountId: string, label: string) => void;
  };
  jobContext?: { lastJob?: Job };
}

function errorMessage(error: unknown): string {
  return error instanceof ApiError
    ? `${error.message} (${error.code}${error.requestId ? `, ${error.requestId}` : ''})`
    : 'Yêu cầu tên miền thất bại. Vui lòng thử lại.';
}

export function DomainList({ response, onDelete, deleteDisabled = true }: {
  response: DomainsResponse;
  onDelete?: (domain: HostingDomain) => void;
  deleteDisabled?: boolean;
}) {
  return <>
    <p className="section-desc">Alias phục vụ cùng website, runtime và thư mục gốc với hostname chính; không tạo website riêng hay chuyển hướng. Panel chưa quản lý DNS, xác minh quyền sở hữu hoặc cấp TLS/ACME cho website. DNS và TLS chưa được xác minh.</p>
    <p className="field-hint">Danh sách thể hiện trạng thái mục tiêu; kết quả job quyết định trạng thái đã áp dụng. Hostname được giữ chỗ trên toàn hệ thống, kể cả sau khi xóa alias hoặc hosting; chưa hỗ trợ tái sử dụng hay chuyển nhượng.</p>
    {response.data.length === 0 ? <p className="field-hint">Chưa có bản ghi tên miền. Làm mới để kiểm tra danh sách từ API.</p> :
      <div className="kv-list" role="list" aria-label="Tên miền của tài khoản">
        {response.data.map((domain) => <div key={domain.id} role="listitem" className="restriction-row">
          <div style={{ minWidth: 0, overflowWrap: 'anywhere' }}>
            <div className="cell-primary mono">{domain.hostname}</div>
            <p className="cell-sub">{domain.kind === 'primary' ? 'Hostname chính · Không thể xóa' : 'Alias'} · {formatDateTime(domain.created_at)}</p>
            <StatusPill text={domain.state === 'present' ? 'Mục tiêu: present' : 'Mục tiêu: absent · Giữ chỗ'} tone={domain.state === 'present' ? 'info' : 'neu'} />
          </div>
          {onDelete && domain.kind === 'alias' && domain.state === 'present' ?
            <button type="button" className="btn btn-danger btn-sm" disabled={deleteDisabled} aria-label={`Xóa alias ${domain.hostname}`} onClick={() => onDelete(domain)}>Xóa</button> : null}
        </div>)}
      </div>}
    <p className="field-hint">Giới hạn kỹ thuật: {response.limits.max_aliases} alias mục tiêu present, {response.limits.max_records} bản ghi alias gồm cả bản ghi đã xóa. Hostname chính không tính vào giới hạn; đây không phải quota gói.</p>
  </>;
}

export function DomainsSection({ account, refreshSignal, admin, jobContext }: DomainsSectionProps) {
  const [response, setResponse] = useState<DomainsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [revision, setRevision] = useState(0);
  const [hostname, setHostname] = useState('');
  const [hostnameError, setHostnameError] = useState<string | null>(null);
  const [target, setTarget] = useState<HostingDomain | null>(null);
  const [typedName, setTypedName] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const inFlight = useRef(false);
  const hostnameId = useId();
  const confirmId = useId();

  useEffect(() => {
    const ctrl = new AbortController();
    setLoading(true);
    setLoadError(null);
    void api.listDomains(account.id, ctrl.signal).then((result) => {
      if (!ctrl.signal.aborted) setResponse(result);
    }).catch((error: unknown) => {
      if (!ctrl.signal.aborted) setLoadError(errorMessage(error));
    }).finally(() => {
      if (!ctrl.signal.aborted) setLoading(false);
    });
    return () => ctrl.abort();
  }, [account.id, refreshSignal, revision]);

  const actions = response ? domainActions(account, response, loading || Boolean(loadError) || submitting || Boolean(admin?.busy)) : { create: false, delete: false };
  const mutate = async (request: () => Promise<MutationAccepted>, label: string) => {
    if (!admin || inFlight.current) return;
    inFlight.current = true;
    setSubmitting(true);
    admin.onBusyChange(true);
    setActionError(null);
    try {
      const accepted = await request();
      admin.onJobCreated(accepted.job_id, accepted.account_id ?? account.id, label);
      setHostname('');
      setTarget(null);
      setTypedName('');
      setRevision((value) => value + 1);
    } catch (error) {
      setActionError(errorMessage(error));
    } finally {
      inFlight.current = false;
      setSubmitting(false);
      admin.onBusyChange(false);
    }
  };
  const create = (event: FormEvent) => {
    event.preventDefault();
    if (!admin || !response || !actions.create) return;
    const error = domainHostnameError(hostname, response.data);
    setHostnameError(error);
    if (error) return;
    void mutate(() => api.createDomain(admin.csrfToken, account.id, { hostname }), `Thêm alias ${hostname} cho ${account.username}`);
  };
  const remove = (event: FormEvent) => {
    event.preventDefault();
    const current = response?.data.find((domain) => domain.id === target?.id);
    if (!admin || !current || !actions.delete || !domainDeleteConfirmed(typedName, current)) return;
    void mutate(() => api.deleteDomain(admin.csrfToken, account.id, current.id), `Xóa alias ${current.hostname} của ${account.username}`);
  };

  return <section className="card" aria-label="Tên miền">
    <div className="card-head"><h2>Tên miền</h2><button type="button" className="btn btn-sm" disabled={loading || submitting} onClick={() => setRevision((value) => value + 1)}>Làm mới tên miền</button></div>
    {loading ? <p role="status">Đang tải tên miền...</p> : null}
    {loadError ? <div className="banner error" role="alert"><div className="banner-body">{loadError}</div><button type="button" className="btn btn-sm" disabled={loading} onClick={() => setRevision((value) => value + 1)}>Thử lại</button></div> : null}
    {actionError ? <div className="banner error" role="alert">{actionError}</div> : null}
    {response ? <DomainList response={response} onDelete={admin ? (domain) => { setTarget(domain); setTypedName(''); setActionError(null); } : undefined} deleteDisabled={!actions.delete} /> : null}
    {jobContext ? <p className="field-hint">Job hosting gần nhất: {jobContext.lastJob ? `${jobContext.lastJob.id} · ${jobStatusLabel(jobContext.lastJob.status).text}${jobContext.lastJob.error ? ` · ${jobContext.lastJob.error}` : ''}` : 'chưa có dữ liệu job; xem lịch sử tác vụ bên dưới.'}</p> : null}
    {admin ? <>
      <h3>Thêm alias</h3>
      <p className="field-hint">Chỉ thêm khi hosting sẵn sàng, không hạn chế và không có job đang chạy. Có thể xóa alias khi hosting sẵn sàng, tạm khóa hoặc lỗi nếu đang rảnh. Hostname đã được giữ chỗ sẽ bị từ chối; panel không tiết lộ tài khoản đang giữ tên.</p>
      <form className="field" onSubmit={create}>
        <label htmlFor={hostnameId}>Hostname alias</label>
        <input id={hostnameId} className="input mono" value={hostname} required maxLength={253} autoComplete="off" autoCapitalize="none" spellCheck={false} disabled={!actions.create}
          aria-invalid={Boolean(hostnameError)} aria-describedby={`${hostnameId}-hint${hostnameError ? ` ${hostnameId}-error` : ''}`} onChange={(event) => { setHostname(event.target.value); setHostnameError(null); }} />
        <p id={`${hostnameId}-hint`} className="field-hint">DNS ASCII chữ thường hoặc punycode, TLD chứa chữ. Không dùng URL, IP, wildcard, cổng, khoảng trắng, dấu _ hoặc dấu chấm cuối.</p>
        {hostnameError ? <p id={`${hostnameId}-error`} className="field-error" role="alert">{hostnameError}</p> : null}
        <div className="form-actions"><button type="submit" className="btn btn-primary" disabled={!actions.create || !hostname}>{submitting ? 'Đang gửi...' : 'Thêm alias'}</button></div>
      </form>
      {target ? <form className="field" onSubmit={remove} aria-label={`Xác nhận xóa alias ${target.hostname}`}>
        <h3>Xóa alias</h3>
        <p className="section-desc">Job sẽ gỡ định tuyến HTTP cho alias này; website và hostname chính được giữ nguyên. Bản ghi xóa và quyền giữ chỗ hostname vẫn còn, không thể thêm lại tên này.</p>
        <label htmlFor={confirmId}>Nhập chính xác <span className="mono" style={{ overflowWrap: 'anywhere' }}>{target.hostname}</span> để xác nhận</label>
        <input id={confirmId} className="input mono" autoFocus autoComplete="off" autoCapitalize="none" spellCheck={false} value={typedName} disabled={!actions.delete} onChange={(event) => setTypedName(event.target.value)} />
        <div className="form-actions"><button type="button" className="btn" disabled={submitting} onClick={() => { setTarget(null); setTypedName(''); }}>Hủy</button><button type="submit" className="btn btn-danger-solid" disabled={!actions.delete || !domainDeleteConfirmed(typedName, target)}>{submitting ? 'Đang gửi...' : 'Xác nhận xóa alias'}</button></div>
      </form> : null}
    </> : null}
  </section>;
}
