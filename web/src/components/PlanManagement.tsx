import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, newIdempotencyKey } from '../api/client';
import type { Plan } from '../api/types';
import { formatBytes } from '../utils/format';
import { planForm, planInput, planLimitFields, validatePlanForm, type PlanForm } from '../utils/plans';

export type PlanEdit = { kind: 'create' } | { kind: 'publish' | 'status'; plan: Plan };

function diagnostic(error: unknown): string {
  return error instanceof ApiError
    ? `${error.message} (${error.code}${error.requestId ? `, ${error.requestId}` : ''})`
    : 'Không thể xác nhận kết quả. Thử lại để gửi đúng yêu cầu với cùng khóa idempotency.';
}

export function PlanEditor({ edit, csrfToken, onClose, onSaved, onConflict }: {
  edit: PlanEdit; csrfToken: string; onClose: () => void; onSaved: (plan: Plan) => void; onConflict: () => void;
}) {
  const base = edit.kind === 'create' ? undefined : edit.plan;
  const [form, setForm] = useState(() => planForm(base));
  const [errors, setErrors] = useState<Partial<Record<keyof PlanForm, string>>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [conflict, setConflict] = useState(false);
  const [retry, setRetry] = useState(false);
  const pending = useRef<{ key: string; run: (key: string) => Promise<{ plan: Plan }> } | null>(null);
  const submitting = useRef(false);
  const id = useId();
  const title = edit.kind === 'create' ? 'Tạo gói hosting' : edit.kind === 'publish'
    ? `Xuất bản phiên bản mới: ${base!.name}` : `${base!.active ? 'Ngừng cung cấp' : 'Kích hoạt lại'} gói ${base!.name}`;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (submitting.current || conflict) return;
    if (!pending.current) {
      if (edit.kind === 'status') {
        const input = { expected_version: edit.plan.version, active: !edit.plan.active };
        pending.current = { key: newIdempotencyKey(), run: key => api.setPlanActive(csrfToken, edit.plan.name, input, key) };
      } else {
        const validation = validatePlanForm(form);
        setErrors(validation);
        if (Object.keys(validation).length) return;
        const { name, ...limits } = planInput(form);
        const input = { ...limits, expected_version: base?.version ?? 0 };
        pending.current = { key: newIdempotencyKey(), run: key => edit.kind === 'create'
          ? api.createPlan(csrfToken, { name, ...limits }, key)
          : api.publishPlanVersion(csrfToken, name, input, key) };
      }
    }
    submitting.current = true;
    setBusy(true);
    setError(null);
    try {
      const result = await pending.current.run(pending.current.key);
      pending.current = null;
      onSaved(result.plan);
    } catch (err) {
      setError(diagnostic(err));
      if (err instanceof ApiError && err.status === 409) {
        pending.current = null;
        setConflict(true);
        setRetry(false);
        onConflict();
      } else if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 408 && err.status !== 429) {
        pending.current = null;
        setRetry(false);
      } else {
        setRetry(true);
      }
    } finally {
      submitting.current = false;
      setBusy(false);
    }
  };

  return <section className="card" aria-labelledby={`${id}-title`}>
    <div className="card-head"><h2 id={`${id}-title`}>{title}</h2></div>
    <p className="section-desc">{edit.kind === 'status'
      ? `Thay đổi trạng thái danh mục tại v${base!.version}. Tài khoản hiện có giữ nguyên phiên bản và giới hạn đã gán.`
      : edit.kind === 'publish'
        ? `Dựa trên v${base!.version}. Phiên bản đã xuất bản không thể sửa. Tài khoản hiện có chỉ đổi khi áp dụng lại gói.`
        : 'Tên gói dùng chung cho các phiên bản. Giới hạn nhập theo byte và số nguyên dương.'}</p>
    {error ? <div className="banner error" role="alert">{error}</div> : null}
    {conflict ? <p className="section-desc" role="status">Gói đã thay đổi. Đóng biểu mẫu, tải lại danh mục rồi mở thao tác từ phiên bản mới nhất.</p> : null}
    {retry ? <p className="section-desc" role="status">Kết quả chưa được xác nhận. Biểu mẫu giữ nguyên để thử lại cùng yêu cầu.</p> : null}
    <form className="form-grid" onSubmit={submit} noValidate>
      {edit.kind !== 'status' ? <>
        <div className="field full"><label htmlFor={`${id}-name`}>Tên gói</label>
          <input id={`${id}-name`} className="input" value={form.name} disabled={edit.kind === 'publish' || busy || retry || conflict}
            onChange={e => setForm(f => ({ ...f, name: e.target.value }))} aria-invalid={!!errors.name} aria-describedby={errors.name ? `${id}-name-error` : undefined} />
          {errors.name ? <span id={`${id}-name-error`} className="field-error" role="alert">{errors.name}</span> : null}
        </div>
        {planLimitFields.map(([field, label]) => <div className="field" key={field}>
          <label htmlFor={`${id}-${field}`}>{label}</label>
          <input id={`${id}-${field}`} className="input" type="text" inputMode="numeric" value={form[field]} disabled={busy || retry || conflict}
            onChange={e => setForm(f => ({ ...f, [field]: e.target.value }))} aria-invalid={!!errors[field]} aria-describedby={errors[field] ? `${id}-${field}-error` : undefined} />
          {errors[field] ? <span id={`${id}-${field}-error`} className="field-error" role="alert">{errors[field]}</span> : null}
        </div>)}
      </> : null}
      <div className="field full"><div className="form-actions">
        <button className="btn btn-primary" type="submit" disabled={busy || conflict}>{busy ? 'Đang gửi...' : retry ? 'Thử lại cùng yêu cầu' : edit.kind === 'publish' ? 'Xuất bản phiên bản mới' : edit.kind === 'status' ? 'Xác nhận thay đổi trạng thái' : 'Tạo gói'}</button>
        <button className="btn" type="button" disabled={busy} onClick={onClose}>Đóng</button>
      </div></div>
    </form>
  </section>;
}

export function PlanHistory({ name, onClose }: { name: string; onClose: () => void }) {
  const [versions, setVersions] = useState<Plan[]>([]);
  const [cursor, setCursor] = useState<string | null>(null);
  const [before, setBefore] = useState<string | undefined>();
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const ctrl = new AbortController();
    setBusy(true);
    setError(null);
    void api.listPlanVersions(name, ctrl.signal, before).then(result => {
      if (ctrl.signal.aborted) return;
      setVersions(previous => before ? [...previous, ...result.data.filter(plan => !previous.some(p => p.version === plan.version))] : result.data);
      setCursor(result.next_cursor);
    }).catch((err: unknown) => { if (!ctrl.signal.aborted) setError(diagnostic(err)); })
      .finally(() => { if (!ctrl.signal.aborted) setBusy(false); });
    return () => ctrl.abort();
  }, [name, before, revision]);
  return <section className="card" aria-label={`Lịch sử phiên bản ${name}`}>
    <div className="card-head"><h2>Lịch sử phiên bản: {name}</h2><button type="button" className="btn btn-sm" onClick={onClose}>Đóng lịch sử</button></div>
    <p className="section-desc">Mới nhất trước. Mỗi phiên bản giữ nguyên giới hạn khi được xuất bản.</p>
    {versions.map(plan => <div className="restriction-row" key={plan.version}>
      <div><div className="cell-primary">v{plan.version}</div><p className="cell-sub">{plan.cpu_percent}% CPU · RAM {formatBytes(plan.memory_bytes)} · {plan.tasks_max} tasks · Đĩa {formatBytes(plan.disk_bytes)} · {plan.inodes.toLocaleString('vi-VN')} inode</p></div>
    </div>)}
    {busy ? <p className="section-desc" role="status">Đang tải lịch sử phiên bản...</p> : null}
    {error ? <div className="banner error" role="alert">{error}<button type="button" className="btn btn-sm" onClick={() => setRevision(v => v + 1)}>Thử lại lịch sử</button></div> : null}
    {!busy && !error && !versions.length ? <p className="section-desc">Chưa có phiên bản trong lịch sử.</p> : null}
    {!busy && !error && cursor ? <div className="form-actions"><button type="button" className="btn" onClick={() => { setBusy(true); setBefore(cursor); }}>Tải phiên bản cũ hơn</button></div> : null}
  </section>;
}
