import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Account, PanelPasswordMetadata } from '../api/types';
import { panelPasswordHint, panelPasswordMutable, validPanelPassword } from '../utils/panelPassword';
import { formatDateTime } from '../utils/format';

interface Props { account: Account; scopes: readonly string[]; csrfToken: string; onSessionCleared?: () => void; onDirtyChange?: (dirty: boolean) => void }
interface Pending { method: 'POST' | 'DELETE'; key: string; input: { expected_revision: number; password?: string } }

export function panelPasswordRetryNeeded(error: unknown): boolean {
  return !(error instanceof ApiError && error.status >= 400 && error.status < 500 && ![408, 429].includes(error.status));
}

export function PanelPasswordSection({ account, scopes, csrfToken, onSessionCleared, onDirtyChange }: Props) {
  const [metadata, setMetadata] = useState<PanelPasswordMetadata | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [password, setPassword] = useState('');
  const [current, setCurrent] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [retry, setRetry] = useState(false);
  const [ambiguous, setAmbiguous] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const pending = useRef<Pending | null>(null);
  const inFlight = useRef(false);
  const mounted = useRef(false);
  const id = useId();
  const dirtyObserver = useRef(onDirtyChange); dirtyObserver.current = onDirtyChange;
  useEffect(() => { dirtyObserver.current?.(!!password || !!current || submitting || retry || ambiguous); }, [password, current, submitting, retry, ambiguous]);
  const canRead = hasScope(scopes, 'hosting.read');
  const tenant = !!onSessionCleared;
  const canManage = !tenant && canRead && hasScope(scopes, 'hosting.panel_passwords');
  const mutable = panelPasswordMutable(account);
  const blocked = submitting || retry || ambiguous || !mutable || !metadata || loading || loadError;

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; if (pending.current) delete pending.current.input.password; pending.current = null; };
  }, []);
  useEffect(() => {
    const ctrl = new AbortController();
    setMetadata(null); setLoadError(false); setLoading(canRead);
    if (canRead) void api.getPanelPassword(account.id, ctrl.signal)
      .then(value => { if (!ctrl.signal.aborted) setMetadata(value); })
      .catch(() => { if (!ctrl.signal.aborted) setLoadError(true); })
      .finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [account.id, canRead, refresh]);

  const forget = () => {
    if (pending.current) delete pending.current.input.password;
    pending.current = null; setRetry(false); setPassword(''); setCurrent('');
  };
  const runAdmin = async (operation: Pending) => {
    if (!canManage || !mutable || inFlight.current) return;
    pending.current = operation; inFlight.current = true; setSubmitting(true); setPassword(''); setMessage(null);
    try {
      const ack = await api.setPanelPassword(csrfToken, account.id, operation.input, operation.key, operation.method);
      delete operation.input.password;
      if (!mounted.current) return;
      forget(); setMetadata(ack);
      setMessage('Đã cập nhật mật khẩu hosting. Các phiên đăng nhập và mã đăng nhập một lần đã hết hiệu lực.');
    } catch (error) {
      if (!mounted.current) { delete operation.input.password; return; }
      if (panelPasswordRetryNeeded(error)) {
        setRetry(true); setMessage('Chưa xác nhận được kết quả. Thử lại cùng yêu cầu để lấy xác nhận, hoặc bỏ yêu cầu và tải trạng thái hiện tại.');
      } else {
        forget(); setMetadata(null); setRefresh(value => value + 1);
        setMessage(error instanceof ApiError && error.status === 409 ? 'Phiên bản đã thay đổi. Kiểm tra trạng thái mới trước khi gửi lại.' : 'Không thể cập nhật mật khẩu. Kiểm tra quyền hoặc trạng thái hosting.');
      }
    } finally { inFlight.current = false; if (mounted.current) setSubmitting(false); }
  };
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const next = password, old = current;
    setPassword(''); setCurrent('');
    if (blocked || inFlight.current || !metadata) return;
    if (!validPanelPassword(next) || (tenant && !validPanelPassword(old))) { setMessage(panelPasswordHint); return; }
    if (!tenant) {
      if (canManage) await runAdmin({ method: 'POST', key: newIdempotencyKey(), input: { expected_revision: metadata.revision, password: next } });
      return;
    }
    if (!metadata.enabled) return;
    inFlight.current = true; setSubmitting(true); setMessage(null);
    try {
      await api.changePanelPassword(csrfToken, old, next);
      if (mounted.current) onSessionCleared?.();
    } catch (error) {
      if (!mounted.current) return;
      if (panelPasswordRetryNeeded(error)) {
        setAmbiguous(true); setMessage('Chưa xác nhận được thay đổi. Không tự gửi lại. Hãy về đăng nhập và thử mật khẩu mới; nếu không được, liên hệ quản trị viên.');
      } else {
        setMessage('Không đổi được mật khẩu. Kiểm tra mật khẩu hiện tại hoặc liên hệ quản trị viên.');
      }
    } finally { inFlight.current = false; if (mounted.current) setSubmitting(false); }
  };

  if (!canRead) return null;
  return <section className="card" aria-label="Mật khẩu hosting">
    <div className="card-head"><h2>Mật khẩu hosting</h2>
      <button className="btn btn-sm" type="button" disabled={submitting || retry || ambiguous || loading}
        onClick={() => setRefresh(value => value + 1)}>Tải lại</button></div>
    <p className="section-desc">Tài khoản hosting: <strong>{account.username}</strong>.</p>
    {loading ? <p role="status">Đang tải trạng thái mật khẩu...</p> : null}
    {loadError ? <p role="alert">Không tải được trạng thái mật khẩu. Hãy tải lại trước khi thao tác.</p> : null}
    {metadata ? <dl className="kv-list">
      <div className="kv-row"><dt className="kv-key">Đăng nhập bằng mật khẩu</dt><dd className="kv-val">{metadata.enabled ? 'Đã bật' : 'Chưa bật'}</dd></div>
      <div className="kv-row"><dt className="kv-key">Cập nhật lần cuối</dt><dd className="kv-val">{metadata.updated_at === null ? 'Chưa thiết lập' : formatDateTime(metadata.updated_at)}</dd></div>
    </dl> : null}
    {message ? <p role="status" className="section-desc">{message}</p> : null}
    {!mutable ? <p className="field-hint">Hosting đang xóa hoặc đã xóa, không thể đổi mật khẩu.</p> : null}
    {tenant && metadata && !metadata.enabled ? <p className="field-hint">Mật khẩu chưa bật. Liên hệ quản trị viên để thiết lập trước khi tự đổi.</p> : null}
    {canManage || tenant ? <form className="field" onSubmit={e => void submit(e)} noValidate>
      {tenant ? <><label htmlFor={`${id}-current`}>Mật khẩu hiện tại</label>
        <input id={`${id}-current`} className="input" type="password" autoComplete="off" value={current} spellCheck={false}
          onChange={e => setCurrent(e.target.value)} disabled={blocked || !metadata?.enabled} aria-describedby={`${id}-hint`} />
        </> : null}
      <label htmlFor={`${id}-new`}>Mật khẩu hosting mới</label>
      <input id={`${id}-new`} className="input" type="password" autoComplete="off" value={password} spellCheck={false}
        onChange={e => setPassword(e.target.value)} disabled={blocked || (tenant && !metadata?.enabled)} aria-describedby={`${id}-hint`} />
      <p id={`${id}-hint`} className="field-hint">{panelPasswordHint}</p>
      <p className="field-hint">{tenant ? 'Đổi mật khẩu' : 'Đổi hoặc tắt mật khẩu'} sẽ đăng xuất mọi phiên hosting và vô hiệu hóa mã đăng nhập một lần.{tenant ? ' Hãy đăng nhập lại bằng mật khẩu mới.' : ''}</p>
      <div className="form-actions"><button className="btn btn-primary" type="submit"
        disabled={blocked || !validPanelPassword(password) || (tenant && (!metadata?.enabled || !validPanelPassword(current)))}>
        {submitting ? 'Đang gửi...' : tenant ? 'Đổi mật khẩu hosting' : 'Đặt lại mật khẩu hosting'}</button>
        {canManage ? <button className="btn btn-danger" type="button" disabled={blocked || !metadata?.enabled}
          onClick={() => { if (metadata) void runAdmin({ method: 'DELETE', key: newIdempotencyKey(), input: { expected_revision: metadata.revision } }); }}>Tắt mật khẩu hosting</button> : null}</div>
    </form> : <p className="field-hint">Bạn không có quyền đặt lại hoặc tắt mật khẩu hosting.</p>}
    {retry ? <div className="form-actions">
      <button className="btn" type="button" disabled={submitting || !mutable} onClick={() => { if (pending.current) void runAdmin(pending.current); }}>Thử lại cùng yêu cầu</button>
      <button className="btn" type="button" disabled={submitting} onClick={() => { forget(); setMessage(null); setRefresh(value => value + 1); }}>Bỏ yêu cầu và tải trạng thái</button>
    </div> : null}
    {ambiguous ? <button className="btn" type="button" onClick={onSessionCleared}>Về đăng nhập với mật khẩu mới</button> : null}
  </section>;
}
