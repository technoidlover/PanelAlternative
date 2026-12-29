import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError } from '../api/client';
import type { AdminPasswordMetadata } from '../api/types';
import { panelPasswordHint, validPanelPassword } from '../utils/panelPassword';
import { formatDateTime } from '../utils/format';

interface Props { username: string; csrfToken: string; onSessionCleared: () => void }

export function adminPasswordOutcomeUnknown(error: unknown): boolean {
  return !(error instanceof ApiError && error.status >= 400 && error.status < 500 && ![408, 429].includes(error.status));
}

export function AdminPasswordSection({ username, csrfToken, onSessionCleared }: Props) {
  const [metadata, setMetadata] = useState<AdminPasswordMetadata | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const [current, setCurrent] = useState('');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [ambiguous, setAmbiguous] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const inFlight = useRef(false);
  const mounted = useRef(false);
  const id = useId();
  const blocked = loading || loadError || !metadata?.enabled || submitting || ambiguous;

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  useEffect(() => {
    const ctrl = new AbortController();
    setMetadata(null); setLoadError(false); setLoading(true);
    void api.getAdminPassword(ctrl.signal)
      .then(value => {
        if (ctrl.signal.aborted) return;
        if (value.username !== username) { setLoadError(true); return; }
        setMetadata(value);
      })
      .catch(() => { if (!ctrl.signal.aborted) setLoadError(true); })
      .finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [username, refresh]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const old = current, next = password;
    setCurrent(''); setPassword('');
    if (blocked || inFlight.current) return;
    if (!validPanelPassword(old) || !validPanelPassword(next)) { setMessage(panelPasswordHint); return; }
    inFlight.current = true; setSubmitting(true); setMessage(null);
    try {
      await api.changeAdminPassword(csrfToken, old, next);
      if (mounted.current) onSessionCleared();
    } catch (error) {
      if (!mounted.current) return;
      if (adminPasswordOutcomeUnknown(error)) {
        setAmbiguous(true);
        setMessage('Chưa xác nhận được thay đổi. Không tự gửi lại. Hãy về đăng nhập và thử mật khẩu mới; nếu không được, cần kiểm tra qua công cụ quản trị trên máy chủ.');
      } else {
        setMessage('Không đổi được mật khẩu. Kiểm tra mật khẩu hiện tại và phiên đăng nhập.');
      }
    } finally { inFlight.current = false; if (mounted.current) setSubmitting(false); }
  };

  return <section className="card" aria-label="Mật khẩu quản trị">
    <div className="card-head"><h2>Mật khẩu quản trị</h2>
      <button type="button" className="btn btn-sm" disabled={loading || submitting || ambiguous}
        onClick={() => setRefresh(value => value + 1)}>Tải lại</button></div>
    {loading ? <p role="status">Đang tải trạng thái mật khẩu...</p> : null}
    {loadError ? <p role="alert">Không tải được trạng thái mật khẩu. Hãy tải lại trước khi thao tác.</p> : null}
    {metadata ? <dl className="kv-list">
      <div className="kv-row"><dt className="kv-key">Tên đăng nhập</dt><dd className="kv-val">{metadata.username}</dd></div>
      <div className="kv-row"><dt className="kv-key">Đăng nhập bằng mật khẩu</dt><dd className="kv-val">{metadata.enabled ? 'Đã bật' : 'Chưa bật'}</dd></div>
      <div className="kv-row"><dt className="kv-key">Cập nhật lần cuối</dt><dd className="kv-val">{formatDateTime(metadata.updated_at)}</dd></div>
    </dl> : null}
    {metadata && !metadata.enabled ? <p className="field-hint">Đăng nhập bằng mật khẩu chưa bật. Cần thiết lập trên máy chủ trước khi đổi tại đây.</p> : null}
    {message ? <p role="status">{message}</p> : null}
    <form className="field" onSubmit={e => void submit(e)} noValidate>
      <label htmlFor={`${id}-current`}>Mật khẩu hiện tại</label>
      <input id={`${id}-current`} className="input" type="password" autoComplete="current-password" spellCheck={false}
        value={current} onChange={e => setCurrent(e.target.value)} disabled={blocked} aria-describedby={`${id}-hint`} />
      <label htmlFor={`${id}-new`}>Mật khẩu quản trị mới</label>
      <input id={`${id}-new`} className="input" type="password" autoComplete="new-password" spellCheck={false}
        value={password} onChange={e => setPassword(e.target.value)} disabled={blocked} aria-describedby={`${id}-hint`} />
      <p id={`${id}-hint`} className="field-hint">{panelPasswordHint}</p>
      <p className="field-hint">Đổi mật khẩu sẽ đăng xuất mọi phiên của tài khoản này. Hãy đăng nhập lại bằng mật khẩu mới.</p>
      <div className="form-actions"><button className="btn btn-primary" type="submit"
        disabled={blocked || !validPanelPassword(current) || !validPanelPassword(password)}>
        {submitting ? 'Đang gửi...' : 'Đổi mật khẩu quản trị'}</button></div>
    </form>
    {ambiguous ? <button className="btn" type="button" onClick={onSessionCleared}>Về đăng nhập với mật khẩu mới</button> : null}
  </section>;
}
