import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Account, ConfigureRuntimeInput, RuntimeOption } from '../api/types';
import { defaultEntrypoint, entrypointError, isTcpRuntime, runtimeInput, runtimeUploadHint } from '../utils/runtime';
import { RuntimeDetails } from './RuntimeDetails';
import { useFileNavigation } from './FileNavigationGuard';

const runtimeNames: Record<string, string> = { static: 'Website tĩnh', php: 'PHP', node: 'Node.js', java: 'Java', dotnet: '.NET' };
const choiceKey = (option: RuntimeOption) => JSON.stringify([option.id, option.version]);

export function RuntimeChoices({ options, value, disabled, id, onChange }: {
  options: RuntimeOption[]; value: string; disabled: boolean; id: string; onChange: (value: string) => void;
}) {
  return <select id={id} className="input" value={value} disabled={disabled} required onChange={event => onChange(event.target.value)}>
    <option value="" disabled>Chọn runtime</option>
    {options.map(option => <option key={choiceKey(option)} value={choiceKey(option)} disabled={!option.installed}>
      {runtimeNames[option.id] ?? option.id}{option.version ? ` ${option.version}` : ''}{option.installed ? '' : ' — chưa cài trên máy chủ'}
    </option>)}
  </select>;
}

export function RuntimeManager({ account, scopes, csrfToken, busy = false, onJobAccepted }: {
  account: Account; scopes: string[]; csrfToken: string; busy?: boolean;
  onJobAccepted?: (jobId: string, accountId: string, label: string) => void;
}) {
  const formId = useId();
  const [options, setOptions] = useState<RuntimeOption[]>([]);
  const [loading, setLoading] = useState(true);
  const [catalogError, setCatalogError] = useState<string | null>(null);
  const [retry, setRetry] = useState(0);
  const [selection, setSelection] = useState('');
  const [entrypoint, setEntrypoint] = useState('');
  const [confirmed, setConfirmed] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [pending, setPending] = useState<{ key: string; input: ConfigureRuntimeInput } | null>(null);
  const alive = useRef(true);
  const sending = useRef(false);
  const navigation = useFileNavigation();
  const canWrite = hasScope(scopes, 'hosting.runtime');
  const canRead = hasScope(scopes, 'hosting.read');
  const choice = options.find(option => choiceKey(option) === selection);
  const validation = choice ? entrypointError(choice.id, entrypoint) : null;
  const blocked = account.lifecycle !== 'ready' || (account.restrictions?.length ?? 0) > 0;
  const disabled = busy || blocked || submitting || !csrfToken || !onJobAccepted;

  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  useEffect(() => {
    if (!canWrite || !canRead) { setLoading(false); return; }
    const ctrl = new AbortController();
    setLoading(true); setCatalogError(null); setOptions([]); setSelection('');
    api.listRuntimes(ctrl.signal).then(result => {
      if (ctrl.signal.aborted) return;
      setOptions(result.data);
      const current = result.data.find(option => option.id === (account.runtime || 'static') && option.version === (account.runtime_version || ''));
      setSelection(current ? choiceKey(current) : '');
      setEntrypoint(account.entrypoint || defaultEntrypoint(account.runtime || 'static'));
      setConfirmed(false);
    }).catch(error => {
      if (!ctrl.signal.aborted) setCatalogError(error instanceof ApiError ? error.message : 'Không tải được runtime. Vui lòng thử lại.');
    }).finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [account.id, account.runtime, account.runtime_version, account.entrypoint, retry, canRead, canWrite]);

  useEffect(() => navigation.register(() => !sending.current && (!pending || window.confirm('Yêu cầu đổi runtime chưa được xác nhận. Rời trang và kiểm tra trạng thái hosting trước khi gửi yêu cầu mới?'))), [navigation, pending]);
  useEffect(() => {
    if (!pending && !submitting) return;
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); };
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [pending, submitting]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!canWrite || disabled || sending.current || (!pending && (!choice?.installed || validation || !confirmed))) return;
    const attempt = pending ?? { key: newIdempotencyKey(), input: runtimeInput(choice!, entrypoint) };
    setPending(attempt); setSubmitting(true); setActionError(null); sending.current = true;
    try {
      const accepted = await api.configureRuntime(csrfToken, account.id, attempt.input, attempt.key);
      if (!alive.current) return;
      setPending(null); setConfirmed(false);
      onJobAccepted?.(accepted.job_id, account.id, `Đổi runtime: ${runtimeNames[attempt.input.runtime] ?? attempt.input.runtime}`);
    } catch (error) {
      if (!alive.current) return;
      if (error instanceof ApiError && error.status >= 400 && error.status < 500) setPending(null);
      setActionError(error instanceof ApiError ? error.message : 'Kết nối bị gián đoạn. Chưa xác nhận yêu cầu đã được tiếp nhận.');
    } finally {
      sending.current = false;
      if (alive.current) setSubmitting(false);
    }
  }

  return <section className="card" aria-label="Thông tin ứng dụng">
    <div className="card-head"><h2>Quản lý runtime</h2></div>
    <dl className="kv-list"><RuntimeDetails account={account} /></dl>
    <p className="section-desc">Mọi gói hosting đều được dùng toàn bộ runtime hệ thống hỗ trợ. CPU, RAM và dung lượng vẫn theo hạn mức gói.</p>
    <p className="section-desc">Mỗi hosting hiện chạy một runtime. Đổi runtime thay cách phục vụ website, giữ nguyên tệp và dữ liệu của bạn.</p>
    {!canWrite ? <p className="field-hint" role="status">Phiên này chỉ có quyền xem. Đăng nhập lại bằng tài khoản hosting để quản lý runtime.</p> : <>
      {blocked ? <p className="section-desc" role="status">Chỉ đổi runtime khi hosting sẵn sàng và không bị tạm khóa hoặc vượt hạn mức. Bạn vẫn có thể quản lý tệp để giảm dung lượng.</p> : null}
      {loading ? <p role="status">Đang tải runtime...</p> : null}
      {catalogError ? <div className="banner error" role="alert"><div className="banner-body">{catalogError}</div><button type="button" className="btn btn-sm" disabled={submitting || Boolean(pending)} onClick={() => setRetry(value => value + 1)}>Thử lại</button></div> : null}
      {!loading && !catalogError && options.length === 0 ? <p role="status">Máy chủ chưa cung cấp danh mục runtime.</p> : null}
      {!loading && !catalogError && options.length > 0 ? <form className="field" onSubmit={event => void submit(event)}>
        <label htmlFor={`${formId}-runtime`}>Runtime</label>
        <RuntimeChoices id={`${formId}-runtime`} options={options} value={selection} disabled={disabled || Boolean(pending)} onChange={value => {
          const next = options.find(option => choiceKey(option) === value);
          setSelection(value); setEntrypoint(next && next.id === account.runtime ? account.entrypoint || defaultEntrypoint(next.id) : defaultEntrypoint(next?.id || 'static'));
          setConfirmed(false); setActionError(null);
        }} />
        {choice && isTcpRuntime(choice.id) ? <>
          <label htmlFor={`${formId}-entry`}>Tệp khởi chạy trong app/</label>
          <input id={`${formId}-entry`} className="input mono" value={entrypoint} disabled={disabled || Boolean(pending)} placeholder={defaultEntrypoint(choice.id)}
            aria-invalid={Boolean(validation)} aria-describedby={`${formId}-entry-help`} onChange={event => { setEntrypoint(event.target.value); setConfirmed(false); }} />
          <p id={`${formId}-entry-help`} className="field-hint">{validation || 'Dùng đường dẫn tương đối, ví dụ ' + defaultEntrypoint(choice.id) + '.'}</p>
          {runtimeUploadHint(choice.id) ? <p className="field-hint">{runtimeUploadHint(choice.id)}</p> : null}
          {choice.id === 'node' ? <p className="field-hint">Tải mã Node.js vào app/. Ứng dụng sử dụng HOST và PORT do hệ thống cấp.</p> : null}
        </> : null}
        {choice?.id === 'php' || choice?.id === 'static' ? <p className="field-hint">Tệp website được phục vụ từ public_html/.</p> : null}
        <label className="field-hint"><input type="checkbox" checked={confirmed} disabled={disabled || Boolean(pending)} onChange={event => setConfirmed(event.target.checked)} /> Tôi đã chuẩn bị tệp ứng dụng và đồng ý áp dụng cấu hình này cho website.</label>
        {actionError ? <div className="banner error" role="alert"><div className="banner-body">{actionError}{pending ? ' Gửi lại sẽ dùng cùng mã yêu cầu để tránh tạo tác vụ trùng.' : ''}</div></div> : null}
        <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={disabled || (!pending && (!choice?.installed || Boolean(validation) || !confirmed))}>
          {submitting ? 'Đang gửi...' : pending ? 'Gửi lại cùng yêu cầu' : 'Áp dụng runtime'}
        </button></div>
      </form> : null}
    </>}
  </section>;
}
