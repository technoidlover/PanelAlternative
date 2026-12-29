import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import type { Account } from '../api/types';

interface Props {
  onDirtyChange?: (dirty: boolean) => void;
  account: Account;
  scopes: string[];
  csrfToken: string;
  busy: boolean;
  onSaved: (email: string) => void;
  onRefresh: () => void;
}
interface Pending {
  key: string;
  input: { email: string; expected_email: string };
  observedEmail: string;
  lifecycle: string;
}

function validEmail(email: string): boolean {
  return email.length > 0 && email.length <= 254 && /^[\x21-\x7e]+$/.test(email) && /^[^\s@]+@[^\s@]+$/.test(email);
}

function validAccount(value: Account, accountId: string): boolean {
  return !!value && value.id === accountId && typeof value.email === 'string' &&
    ['ready', 'failed', 'provisioning', 'deleting', 'deleted'].includes(value.lifecycle);
}

function sameContact(left: Account, right: Account): boolean {
  return left.id === right.id && left.email === right.email && left.lifecycle === right.lifecycle;
}

export function AccountContactSection(props: Props) {
  return <ContactEditor key={props.account.id} {...props} />;
}

function ContactEditor({ account, scopes, csrfToken, busy, onSaved, onRefresh, onDirtyChange }: Props) {
  const id = useId();
  const permitted = hasScope(scopes, 'hosting.modify');
  const [metadata, setMetadata] = useState<{ source: Account; value: Account } | null>(null);
  const current = metadata && sameContact(metadata.source, account) ? metadata.value : account;
  const mutable = current.lifecycle === 'ready' || current.lifecycle === 'failed';
  const [editing, setEditing] = useState(false);
  const [email, setEmail] = useState('');
  const [snapshot, setSnapshot] = useState(account);
  const [confirmed, setConfirmed] = useState<{ old: string; email: string } | null>(null);
  const [pending, setPending] = useState<Pending | null>(null);
  const [working, setWorking] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [blockedSource, setBlockedSource] = useState<Account | null>(null);
  const [checked, setChecked] = useState<{ source: Account; value: Account } | null>(null);
  const [message, setMessage] = useState('');
  const [invalid, setInvalid] = useState(false);
  const inFlight = useRef(false);
  const mounted = useRef(false);
  const latest = useRef({ account, permitted });
  latest.current = { account, permitted };
  const shownEmail = confirmed && account.email === confirmed.old ? confirmed.email : current.email;
  const dirtyObserver = useRef(onDirtyChange); dirtyObserver.current = onDirtyChange;
  useEffect(() => { dirtyObserver.current?.(working || !!pending || (editing && email !== shownEmail)); }, [working, pending, editing, email, shownEmail]);
  const locked = busy || working || !permitted || !mutable;
  const observed = useRef(account);
  const propsChanged = !sameContact(account, observed.current);

  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);

  const begin = () => {
    if (locked || pending || inFlight.current || !latest.current.permitted) return;
    setSnapshot({ ...current, email: shownEmail });
    observed.current = account;
    setEmail(shownEmail); setEditing(true); setInvalid(false); setChecked(null);
    if (blockedSource && sameContact(blockedSource, account)) {
      setConflict(true); setMessage('Hãy tải lại thông tin trước khi sửa email tiếp.');
    } else { setConflict(false); setMessage(''); }
  };

  const run = async (operation: Pending) => {
    if (locked || inFlight.current || !latest.current.permitted) return;
    inFlight.current = true; setWorking(true); setPending(operation); setChecked(null); setMessage('');
    let saved = false;
    let mutationKnown = false;
    const source = account;
    try {
      await api.updateAccountContact(csrfToken, account.id, operation.input, operation.key);
      mutationKnown = true;
      if (!mounted.current) return;
      setPending(null);
      const value = await api.getAccount(account.id);
      if (!mounted.current) return;
      if (!validAccount(value, account.id)) throw new Error();
      const stable = latest.current.permitted && sameContact(latest.current.account, source) &&
        latest.current.account.email === operation.observedEmail && latest.current.account.lifecycle === operation.lifecycle;
      if (stable) { setMetadata({ source, value }); setConfirmed(null); }
      if (!stable || value.email !== operation.input.email || value.lifecycle !== operation.lifecycle) {
        setConflict(true); setBlockedSource(source);
        setMessage('Thông tin hosting đã thay đổi trong lúc lưu. Hãy tải lại để kiểm tra email hiện tại.');
      } else {
        setConfirmed({ old: operation.observedEmail, email: operation.input.email });
        setEditing(false); setMessage('Đã lưu email liên hệ.'); saved = true;
      }
    } catch (error) {
      if (!mounted.current) return;
      if (mutationKnown) {
        setPending(null); setConflict(true); setBlockedSource(source);
        setMessage('Yêu cầu lưu đã được xác nhận nhưng chưa đọc được email hiện tại. Hãy tải lại thông tin trước khi sửa tiếp.');
      } else if (error instanceof ApiError && error.status >= 400 && error.status < 500 && ![408, 429].includes(error.status)) {
        setPending(null);
        if (error.status === 409) {
          setConflict(true); setBlockedSource(source);
          setMessage('Thông tin hoặc trạng thái hosting đã thay đổi. Hãy tải lại thông tin trước khi lưu tiếp.');
        } else if (error.status === 400) {
          setInvalid(true); setMessage('Email liên hệ không hợp lệ. Hãy kiểm tra và sửa lại.');
        } else {
          setConflict(true); setBlockedSource(source); setMessage('Không thể lưu email. Hãy kiểm tra quyền và tải lại thông tin hosting.');
        }
      } else {
        setMessage('Chưa xác nhận được kết quả lưu. Bạn có thể kiểm tra và gửi lại, hoặc tải thông tin mới để xem email hiện tại.');
      }
    } finally {
      inFlight.current = false;
      if (mounted.current) setWorking(false);
    }
    if (saved) onSaved(operation.input.email);
  };

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (locked || pending || conflict || propsChanged || inFlight.current) return;
    const next = email.trim();
    if (!validEmail(next)) {
      setInvalid(true); setMessage('Email liên hệ không hợp lệ. Hãy kiểm tra và sửa lại.'); return;
    }
    if (next === snapshot.email) return;
    void run({ key: newIdempotencyKey(), input: { email: next, expected_email: snapshot.email },
      observedEmail: account.email, lifecycle: account.lifecycle });
  };

  const refresh = async () => {
    if (busy || !permitted || inFlight.current || !latest.current.permitted) return;
    inFlight.current = true; setWorking(true); setChecked(null);
    const source = account;
    let refreshed = false;
    try {
      const value = await api.getAccount(account.id);
      if (!mounted.current || !sameContact(latest.current.account, source) || !latest.current.permitted) return;
      if (!validAccount(value, account.id)) throw new Error();
      if (pending) {
        setChecked({ source, value }); setMessage('Đã tải thông tin mới. Kiểm tra email hiện tại trước khi bỏ yêu cầu đang chờ.');
      } else {
        setSnapshot(value); observed.current = value; setConflict(false); setBlockedSource(null);
        setMetadata({ source, value });
        setConfirmed({ old: account.email, email: value.email }); setInvalid(false);
        setMessage('Đã tải thông tin mới. Hãy kiểm tra email trước khi lưu.');
      }
      refreshed = true;
    } catch {
      if (mounted.current) setMessage('Không tải được thông tin mới. Hãy thử tải lại; yêu cầu đang chờ vẫn được giữ nguyên.');
    } finally {
      inFlight.current = false;
      if (mounted.current) setWorking(false);
    }
    if (refreshed) onRefresh();
  };

  if (!permitted) return null;
  return <section className="card" aria-labelledby={`${id}-title`}>
    <div className="card-head"><h2 id={`${id}-title`}>Thông tin liên hệ</h2></div>
    <dl className="kv-list"><div className="kv-row"><dt className="kv-key">Email liên hệ</dt>
      <dd className="kv-val">{shownEmail}</dd></div></dl>
    {!mutable ? <p className="field-hint">Hosting đang được tạo, đang xóa hoặc đã xóa. Chưa thể sửa email liên hệ.</p> : null}
    {message ? <p id={`${id}-message`} role={invalid || conflict ? 'alert' : 'status'}>{message}</p> : null}
    {!editing ? <button className="btn btn-sm" type="button" disabled={locked} onClick={begin}>Sửa email liên hệ</button> :
      <form className="field" noValidate onSubmit={submit}>
        <label htmlFor={`${id}-email`}>Email liên hệ mới</label>
        <input className="input" id={`${id}-email`} type="email" autoComplete="email" value={email}
          readOnly={!!pending || conflict || propsChanged} disabled={locked} aria-invalid={invalid}
          aria-describedby={message ? `${id}-message` : undefined}
          onChange={event => { setEmail(event.target.value); setInvalid(false); setMessage(''); }} />
        {propsChanged && !pending ? <p role="status">Thông tin hosting vừa được cập nhật. Hãy tải lại hoặc hủy rồi mở lại để sửa.</p> : null}
        <div className="form-actions">
          <button className="btn btn-primary" type="submit" disabled={locked || !!pending || conflict || propsChanged || email.trim() === snapshot.email}>
            {working ? 'Đang xử lý...' : 'Lưu email liên hệ'}</button>
          <button className="btn" type="button" disabled={busy || working || !!pending}
            onClick={() => { if (inFlight.current || pending) return; setEditing(false); setEmail(''); setMessage(''); setInvalid(false); }}>Hủy</button>
        </div>
      </form>}
    {pending ? <button className="btn" type="button" disabled={locked}
      onClick={() => void run(pending)}>Kiểm tra và gửi lại</button> : null}
    {editing && (pending || conflict || propsChanged) ? <button className="btn" type="button" disabled={busy || working}
      onClick={() => void refresh()}>Tải lại thông tin</button> : null}
    {pending && checked && (sameContact(checked.source, account) || sameContact(checked.value, account)) ? <div>
      <p>Email hiện tại: <strong>{checked.value.email}</strong></p>
      <button className="btn" type="button" disabled={busy || working} onClick={() => {
        if (inFlight.current) return;
        setPending(null); setChecked(null); setConflict(false); setBlockedSource(null); setEditing(false); setEmail('');
        setMetadata(checked);
        setConfirmed({ old: account.email, email: checked.value.email }); setMessage('Đã bỏ yêu cầu đang chờ. Hãy kiểm tra thông tin trước khi sửa tiếp.');
      }}>Bỏ yêu cầu đang chờ</button>
    </div> : null}
  </section>;
}
