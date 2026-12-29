import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope } from '../api/client';
import type { Account, MutationAccepted, SFTPKey, SFTPResponse } from '../api/types';
import { publicKeyError, sftpActions, sftpKeyConfirmed, sftpNameError } from '../utils/sftp';
import { formatDateTime } from '../utils/format';

interface Props {
  account: Account;
  scopes: string[];
  refreshSignal: number;
  admin?: {
    csrfToken: string;
    busy: boolean;
    onBusyChange: (busy: boolean) => void;
    onJobCreated: (jobId: string, accountId: string, label: string) => void;
  };
}
const message = (error: unknown) => error instanceof ApiError
  ? `${error.message} (${error.code}${error.requestId ? `, ${error.requestId}` : ''})`
  : error instanceof Error ? error.message : 'Yêu cầu SFTP thất bại. Hãy thử lại.';

export function SFTPStatus({ response }: { response: SFTPResponse }) {
  const applied = response.applied;
  return <>
    <dl className="kv-list">
      <div className="kv-row"><dt className="kv-key">Mục tiêu SFTP</dt><dd className="kv-val">{response.enabled ? 'Bật' : 'Tắt'}</dd></div>
      <div className="kv-row"><dt className="kv-key">Native đã áp dụng</dt><dd className="kv-val">{applied?.available ? (applied.running ? 'Đang chạy' : 'Đã dừng') : 'Không khả dụng, chưa biết trạng thái chạy'}</dd></div>
      <div className="kv-row"><dt className="kv-key">SSH username</dt><dd className="kv-val mono">{response.username}</dd></div>
      <div className="kv-row"><dt className="kv-key">Địa chỉ trên node</dt><dd className="kv-val mono">{response.listen_host}:{response.port || 'chưa cấp cổng'}</dd></div>
      {applied?.available ? <>
        <div className="kv-row"><dt className="kv-key">Host public key</dt><dd className="kv-val mono">{applied.host_public_key || 'Chưa có host public key'}</dd></div>
        <div className="kv-row"><dt className="kv-key">Host fingerprint</dt><dd className="kv-val mono">{applied.host_fingerprint || 'Chưa có host fingerprint'}</dd></div>
      </> : null}
    </dl>
    {!applied?.available || response.status_error ? <p role="alert" className="banner error">Không lấy được trạng thái native. {response.status_error} Làm mới để thử lại. Cấu hình mục tiêu vẫn đọc được; thay đổi và job phục hồi chưa xác nhận được áp dụng. Chưa thể xác nhận trạng thái chạy hoặc host key.</p> : null}
    <p className="section-desc">SFTP bản dev chỉ nghe loopback trên node; chưa có SFTP công khai hoặc gateway. Operator cung cấp SSH tunnel. Tài khoản {response.username} có nologin, không thể tự mở SSH tunnel. SSH chính cổng 22 không bị thay đổi.</p>
    {response.port > 0 ? <>
      <p className="field-hint">Ví dụ dành cho operator: ánh xạ cổng máy bạn 10022 tới {response.listen_host}:{response.port} trên node. Thay các placeholder bằng tài khoản SSH operator được cấp và địa chỉ server, không dùng tài khoản hosting hoặc hostname website.</p>
      <pre className="sftp-command mono">{`ssh -N -L 127.0.0.1:10022:${response.listen_host}:${response.port} <ssh-operator>@<server>`}</pre>
      <p className="field-hint">Sau đó kết nối SFTP tới 127.0.0.1, cổng 10022, username {response.username}, dùng private key tương ứng ở máy bạn. Đối chiếu host fingerprint thực tế ở trên trước khi chấp nhận; chưa có host key thì chưa thể xác minh máy chủ. Không nhập private key vào panel.</p>
    </> : <p className="field-hint">Chưa cấp cổng SFTP. Cổng được cấp khi bật lần đầu, giữ qua tắt/bật cho đến khi xóa hosting thành công.</p>}
    <p className="field-hint">Vùng SFTP: {response.directories.join(', ')}. Chỉ public key ssh-ed25519; không shell, exec, PTY, mật khẩu hoặc forwarding trong phiên SFTP. CPU/RAM/tasks dùng cgroup hosting; dung lượng và inode dùng quota hosting.</p>
  </>;
}

export function SFTPSection({ account, scopes, refreshSignal, admin }: Props) {
  const [response, setResponse] = useState<SFTPResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const [pending, setPending] = useState(false);
  const [acceptedJob, setAcceptedJob] = useState<{ id: string; refresh: number } | null>(null);
  const [name, setName] = useState('');
  const [publicKey, setPublicKey] = useState('');
  const [target, setTarget] = useState<SFTPKey | 'disable' | null>(null);
  const [typed, setTyped] = useState('');
  const inFlight = useRef(false);
  const ids = useId();
  const canRead = hasScope(scopes, 'hosting.read') && !['deleting', 'deleted'].includes(account.lifecycle);
  const manage = admin && hasScope(scopes, 'hosting.sftp') ? admin : undefined;
  const jobBusy = acceptedJob !== null && acceptedJob.refresh === refreshSignal;

  useEffect(() => {
    const ctrl = new AbortController();
    setResponse(null); setLoadError(''); setTarget(null); setTyped('');
    if (!canRead) { setLoading(false); return () => ctrl.abort(); }
    setLoading(true);
    void api.getSFTP(account.id, ctrl.signal).then(result => {
      if (!ctrl.signal.aborted) setResponse(result);
    }).catch((err: unknown) => { if (!ctrl.signal.aborted) setLoadError(message(err)); })
      .finally(() => { if (!ctrl.signal.aborted) setLoading(false); });
    return () => ctrl.abort();
  }, [account.id, canRead, refreshSignal, revision]);

  const actions = response ? sftpActions(account, response, loading || Boolean(loadError) || pending || jobBusy || Boolean(manage?.busy) || !manage?.csrfToken) : { add: false, enable: false, disable: false, revoke: false };
  const mutate = async (request: () => Promise<MutationAccepted>, label: string) => {
    if (!manage || inFlight.current) return;
    inFlight.current = true; setPending(true); manage.onBusyChange(true); setError('');
    try {
      const accepted = await request();
      if (!accepted?.job_id) throw new Error('API chưa trả job_id; làm mới để kiểm tra trước khi gửi lại.');
      setAcceptedJob({ id: accepted.job_id, refresh: refreshSignal });
      manage.onJobCreated(accepted.job_id, accepted.account_id ?? account.id, label);
      setName(''); setPublicKey(''); setTarget(null); setTyped(''); setRevision(value => value + 1);
    } catch (err) { setError(message(err)); }
    finally { inFlight.current = false; setPending(false); manage.onBusyChange(false); }
  };
  const add = (event: FormEvent) => {
    event.preventDefault();
    if (!manage || !response || !actions.add) return;
    const invalid = sftpNameError(name) || publicKeyError(publicKey);
    if (invalid) { setError(invalid); return; }
    if (response.keys.some(key => key.public_key === publicKey)) { setError('Public key đã được giữ chỗ trên hosting này, kể cả key đã thu hồi.'); return; }
    void mutate(() => api.addSFTPKey(manage.csrfToken, account.id, { name, public_key: publicKey }), `Thêm public key SFTP cho ${account.username}`);
  };
  const confirm = (event: FormEvent) => {
    event.preventDefault();
    if (!manage || !target) return;
    if (target === 'disable') {
      if (actions.disable && typed === account.username) void mutate(() => api.setSFTP(manage.csrfToken, account.id, false), `Tắt SFTP ${account.username}`);
    } else {
      const current = response?.keys.find(key => key.id === target.id);
      if (actions.revoke && current && sftpKeyConfirmed(typed, current)) void mutate(() => api.revokeSFTPKey(manage.csrfToken, account.id, current.id), `Thu hồi public key SFTP ${current.name}`);
    }
  };
  return <section className="card sftp-section" aria-label="SFTP">
    <div className="card-head"><h2>SFTP</h2>{canRead ? <button type="button" className="btn btn-sm" disabled={loading || pending} onClick={() => setRevision(value => value + 1)}>Làm mới SFTP</button> : null}</div>
    {!canRead ? <p>Phiên cần hosting.read; không xem được SFTP khi hosting đang xóa hoặc đã xóa.</p> : <>
      {loading ? <p role="status">Đang tải SFTP...</p> : null}
      {loadError ? <div className="banner error" role="alert">{loadError}<button type="button" className="btn" onClick={() => setRevision(value => value + 1)}>Thử lại SFTP</button></div> : null}
      {error ? <p className="banner error" role="alert">{error}</p> : null}
      {acceptedJob ? <p role="status">Job thay đổi: {acceptedJob.id}. Xem kết quả job và trạng thái native bên dưới.</p> : null}
      {response ? <>
        <SFTPStatus response={response} />
        <h3>Public keys</h3>
        <p className="field-hint">{response.keys.filter(key => key.state === 'present').length}/{response.limits.max_keys} key present; {response.keys.length}/{response.limits.max_records} bản ghi. Fingerprint đã thu hồi vẫn được giữ chỗ trong hosting này; cùng key được phép dùng ở hosting khác. Thêm key không tự bật SFTP.</p>
        {response.keys.length === 0 ? <p>Chưa có public key. Quản trị viên cần thêm key trước khi bật SFTP.</p> : <div className="kv-list">{response.keys.map(key => <div className="restriction-row" key={key.id}>
          <div className="sftp-key"><div className="cell-primary">{key.name}</div><p>{key.state === 'present' ? 'Mục tiêu: present' : 'Mục tiêu: absent (đã thu hồi)'}</p><p className="mono">{key.fingerprint}</p><p className="mono">{key.public_key}</p><p className="field-hint">{formatDateTime(key.created_at)} (UTC+7)</p></div>
          {manage && key.state === 'present' ? <button type="button" className="btn btn-danger btn-sm" disabled={!actions.revoke} onClick={() => { setTarget(key); setTyped(''); }}>Thu hồi {key.name}</button> : null}
        </div>)}</div>}
        <p className="section-desc">Tạm khóa hoặc vượt quota dừng SFTP, kể cả phiên đang kết nối. Dùng quản lý tệp của panel để xóa phục hồi, kể cả tệp lớn. Gỡ disk_over_limit sau phục hồi không gỡ khóa quản trị hoặc thanh toán.</p>
        <p className="field-hint">Tắt SFTP hoặc thu hồi key sẽ đóng phiên khi job áp dụng, có thể ngắt truyền tệp. Thu hồi key present cuối cùng tự tắt SFTP; cổng vẫn được giữ. Unit SFTP riêng; đồng bộ toàn hosting vẫn có thể khởi động lại ứng dụng. Host key giữ qua tắt/bật, bị xóa khi xóa hosting hoàn tất.</p>
        {manage ? <>
          <p className="field-hint">Cần quyền riêng hosting.sftp. Chỉ bật/thêm key khi ready, không hạn chế, không có job. Tắt/thu hồi cho phép khi ready hoặc failed, kể cả bị khóa, nếu rảnh. API key gắn hosting và cổng user chỉ đọc SFTP.</p>
          <div className="form-actions"><button type="button" className="btn" disabled={!actions.enable} onClick={() => { if (actions.enable) void mutate(() => api.setSFTP(manage.csrfToken, account.id, true), `Bật SFTP ${account.username}`); }}>Bật SFTP</button><button type="button" className="btn btn-danger" disabled={!actions.disable} onClick={() => { setTarget('disable'); setTyped(''); }}>Tắt SFTP</button></div>
          <form className="field" onSubmit={add}>
            <h3>Thêm public key</h3><label htmlFor={`${ids}-name`}>Tên public key (1..64 byte)</label><input id={`${ids}-name`} className="input" value={name} disabled={!actions.add} onChange={event => setName(event.target.value)} aria-invalid={Boolean(name && sftpNameError(name))} required />
            {name && sftpNameError(name) ? <p className="field-error">{sftpNameError(name)}</p> : null}
            <label htmlFor={`${ids}-key`}>Public key ssh-ed25519</label><textarea id={`${ids}-key`} className="input mono" autoComplete="off" autoCapitalize="none" spellCheck={false} value={publicKey} disabled={!actions.add} onChange={event => setPublicKey(event.target.value)} aria-describedby={`${ids}-key-hint`} required />
            <p className="field-hint" id={`${ids}-key-hint`}>Chỉ dán public key một dòng: ssh-ed25519 và dữ liệu base64. Không dán private key, comment hoặc tùy chọn authorized_keys.</p>
            <div className="form-actions"><button type="submit" className="btn btn-primary" disabled={!actions.add || Boolean(sftpNameError(name)) || Boolean(publicKeyError(publicKey))}>Thêm public key</button></div>
          </form>
          {target ? <form className="field" onSubmit={confirm} onKeyDown={event => { if (event.key === 'Escape' && !pending) setTarget(null); }}>
            <h3>{target === 'disable' ? 'Xác nhận tắt SFTP' : 'Xác nhận thu hồi key'}</h3><p>Phiên SFTP sẽ bị ngắt khi áp dụng. Nhập chính xác {target === 'disable' ? account.username : target.name}.</p>
            <label htmlFor={`${ids}-confirm`}>Tên xác nhận</label><input id={`${ids}-confirm`} className="input" autoFocus autoComplete="off" value={typed} disabled={pending} onChange={event => setTyped(event.target.value)} />
            <div className="form-actions"><button type="submit" className="btn btn-danger" disabled={target === 'disable' ? !actions.disable || typed !== account.username : !actions.revoke || !sftpKeyConfirmed(typed, target)}>Xác nhận</button><button type="button" className="btn" disabled={pending} onClick={() => setTarget(null)}>Hủy</button></div>
          </form> : null}
        </> : <p className="field-hint">SFTP chỉ đọc. Chỉ quản trị viên có quyền hosting.sftp mới thay đổi được cấu hình và public keys.</p>}
      </> : null}
    </>}
  </section>;
}
