import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope, newIdempotencyKey } from '../api/client';
import { validPanelPassword } from '../utils/panelPassword';
import type { Account, AccountsResponse, CreateAccountInput, Plan } from '../api/types';
import { StatusPill } from '../components/StatusPill';
import { lifecycleLabel, validateCreateAccount } from '../utils/format';
import { activePlans } from '../utils/plans';

type StatusFilter = 'all' | 'ready' | 'provisioning' | 'failed' | 'suspended' | 'deleted';

interface AccountsPageProps {
  registerNavigationGuard?: (guard: () => boolean) => () => void;
  initialCreate?: boolean;
  initialFilter?: StatusFilter;
  accounts: Account[];
  accountsLoading: boolean;
  accountsError: string | null;
  accountsRequestId: string | null;
  plans: Plan[];
  scopes: string[];
  csrfToken: string;
  onRefresh: () => void;
  onSelectAccount: (accountId: string) => void;
  onJobAccepted: (jobId: string, accountId: string, label: string) => void;
}

export function AccountsPage({
  registerNavigationGuard,
  initialCreate = false,
  initialFilter = 'all',
  accounts,
  accountsLoading,
  plans,
  scopes,
  csrfToken,
  onRefresh,
  onSelectAccount,
  onJobAccepted,
}: AccountsPageProps) {
  const [search, setSearch] = useState('');
  const [exporting, setExporting] = useState(false);
  const [exportError, setExportError] = useState<string | null>(null);
  const exportPending = useRef(false);
  const exportAbort = useRef<AbortController | null>(null);
  useEffect(() => () => exportAbort.current?.abort(), []);
  const [filter, setFilter] = useState<StatusFilter>(initialFilter);
  const [submittedSearch, setSubmittedSearch] = useState('');
  const [page, setPage] = useState(1);
  const [refresh, setRefresh] = useState(0);
  const [list, setList] = useState<{ key: string; result?: AccountsResponse; error?: string }>({ key: '' });
  const queryKey = JSON.stringify([submittedSearch, filter, page, refresh]);
  const currentList = list.key === queryKey && !accountsLoading ? list : undefined;
  const loading = !currentList || (!currentList.result && !currentList.error);
  const listError = currentList?.error;
  const result = currentList?.result;
  const filtered = result?.data ?? [];
  const pagination = result?.pagination;

  useEffect(() => {
    if (accountsLoading) return;
    const controller = new AbortController();
    let active = true;
    setList({ key: queryKey });
    api.listAccounts(controller.signal, { q: submittedSearch, status: filter, page, per_page: 25 })
      .then((response) => {
        if (!active) return;
        const p = response.pagination;
        if (!Array.isArray(response.data) || !p || p.page !== page || p.per_page !== 25 ||
            !Number.isSafeInteger(p.total) || p.total < 0 || p.total_pages !== Math.ceil(p.total / 25)) {
          throw new Error('Danh sách trả về không hợp lệ. Vui lòng thử lại.');
        }
        setList({ key: queryKey, result: response });
      })
      .catch(() => {
        if (!active) return;
        setList({ key: queryKey, error: 'Không thể tải danh sách tài khoản. Vui lòng thử lại.' });
      });
    return () => { active = false; controller.abort(); };
  }, [accounts, accountsLoading, queryKey, submittedSearch, filter, page]);

  const refreshList = () => { setRefresh((value) => value + 1); onRefresh(); };
  const exportCSV = async () => {
    if (exportPending.current) return;
    exportPending.current = true; setExporting(true); setExportError(null);
    const controller = new AbortController(); exportAbort.current = controller;
    const timeout = window.setTimeout(() => controller.abort(), 30000);
    try {
      const blob = await api.exportAccounts({ q: submittedSearch, status: filter }, controller.signal);
      if (controller.signal.aborted) return;
      const url = URL.createObjectURL(blob), anchor = document.createElement('a');
      anchor.href = url; anchor.download = `hosting-accounts-${new Date().toISOString().slice(0,10)}.csv`; document.body.appendChild(anchor);
      try { anchor.click(); } finally { anchor.remove(); window.setTimeout(() => URL.revokeObjectURL(url), 1000); }
    } catch (err) {
      setExportError(controller.signal.aborted ? 'Xuất CSV đã bị hủy hoặc hết thời gian. Hãy thử lại.' : err instanceof Error ? err.message : 'Không thể xuất CSV.');
    } finally {
      window.clearTimeout(timeout); exportPending.current = false; setExporting(false); exportAbort.current = null;
    }
  };
  const clearFilters = () => { setSearch(''); setSubmittedSearch(''); setFilter('all'); setPage(1); };

  const [showCreate, setShowCreate] = useState(initialCreate);

  const availablePlans = activePlans(plans);
  const defaultPlan = availablePlans[0]?.name ?? '';
  const [form, setForm] = useState<CreateAccountInput>({
    username: '',
    email: '',
    hostname: '',
    plan_name: defaultPlan,
  });
  const [fieldErrors, setFieldErrors] = useState<
    Partial<Record<keyof CreateAccountInput, string>>
  >({});
  const [createSubmitting, setCreateSubmitting] = useState(false);
  const [createError, setCreateError] = useState<string | null>(null);
  const [initialPassword, setInitialPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [passwordEnabled, setPasswordEnabled] = useState(false);
  const [createRetry, setCreateRetry] = useState(false);
  const createRequest = useRef<{ key: string; input: CreateAccountInput } | null>(null);
  const createGuard = useRef(false);
  const createEpoch = useRef(0);
  const createContext = JSON.stringify([csrfToken, scopes.join(',')]);
  const leaveCreate = useRef<() => boolean>(() => true);
  leaveCreate.current = () => {
    if (createGuard.current || createSubmitting) return false;
    if (createRetry) return window.confirm('Yêu cầu tạo hosting có thể đã được xử lý. Đóng và quên dữ liệu đang giữ? Kiểm tra username trước khi tạo lại; đóng không hủy yêu cầu trên máy chủ.');
    return !passwordEnabled || (!initialPassword && !confirmPassword) || window.confirm('Đóng biểu mẫu và quên mật khẩu đang nhập?');
  };
  useEffect(() => registerNavigationGuard?.(() => leaveCreate.current()), [registerNavigationGuard]);
  useEffect(() => {
    createEpoch.current++; createGuard.current = false;
    if (createRequest.current) delete createRequest.current.input.password;
    createRequest.current = null; setCreateRetry(false); setInitialPassword(''); setConfirmPassword(''); setPasswordEnabled(false); setCreateSubmitting(false);
    return () => { createEpoch.current++; if (createRequest.current) delete createRequest.current.input.password; createRequest.current = null; };
  }, [createContext]);

  const canCreate = hasScope(scopes, 'hosting.create');
  const canReadPlans = hasScope(scopes, 'plans.read');

  const searchId = useId();
  const userId = useId();
  const emailId = useId();
  const hostId = useId();
  const planId = useId();
  const initialPasswordId = useId();
  const confirmPasswordId = useId();

  const handleOpenCreate = () => {
    if (createSubmitting || createRetry) return;
    if (showCreate) { setInitialPassword(''); setConfirmPassword(''); setPasswordEnabled(false); }
    setForm((prev) => ({
      ...prev,
      plan_name: availablePlans.some(p => p.name === prev.plan_name) ? prev.plan_name : defaultPlan,
    }));
    setFieldErrors({});
    setCreateError(null);
    setShowCreate((v) => !v);
  };

  const handleCreateSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (createGuard.current || !canCreate || !csrfToken) return;
    const cleaned: CreateAccountInput = createRequest.current?.input ?? {
      username: form.username.trim(),
      email: form.email.trim(),
      hostname: form.hostname.trim().toLowerCase(),
      plan_name: form.plan_name.trim(),
      ...(passwordEnabled ? { password: initialPassword } : {}),
    };
    const errs: Partial<Record<keyof CreateAccountInput, string>> = createRequest.current ? {} : validateCreateAccount(cleaned);
    if (!createRequest.current && canReadPlans && !availablePlans.some(p => p.name === cleaned.plan_name)) errs.plan_name = 'Chọn gói đang cung cấp trong danh mục.';
    if (!createRequest.current && passwordEnabled && (!validPanelPassword(initialPassword) || initialPassword !== confirmPassword)) errs.password = 'Mật khẩu phải gồm 16–128 ký tự ASCII hiển thị, không có khoảng trắng; hai lần nhập phải khớp.';
    setFieldErrors(errs);
    if (Object.keys(errs).length > 0) return;
    const request = createRequest.current ?? { key: newIdempotencyKey(), input: cleaned };
    createRequest.current = request; createGuard.current = true;
    const epoch = createEpoch.current;
    setInitialPassword(''); setConfirmPassword('');
    setCreateSubmitting(true);
    setCreateError(null);
    try {
      const accepted = await api.createAccount(csrfToken, request.input, request.key);
      if (epoch !== createEpoch.current) return;
      if (typeof accepted.job_id !== 'string' || !accepted.job_id || typeof accepted.account_id !== 'string' || !accepted.account_id) throw new Error('invalid accepted account');
      delete request.input.password; createRequest.current = null; setCreateRetry(false); setPasswordEnabled(false);
      setForm({
        username: '',
        email: '',
        hostname: '',
        plan_name: defaultPlan,
      });
      setShowCreate(false);
      onJobAccepted(
        accepted.job_id,
        accepted.account_id ?? '',
        `Tạo hosting ${cleaned.username}`,
      );
      refreshList();
    } catch (err) {
      if (epoch !== createEpoch.current) return;
      const uncertain = !(err instanceof ApiError && err.status >= 400 && err.status < 500 && ![408,429].includes(err.status));
      setCreateRetry(uncertain);
      if (!uncertain) { delete request.input.password; createRequest.current = null; }
      if (err instanceof ApiError) {
        setCreateError(
          `Không thể xác nhận tạo hosting (${err.code}${err.requestId ? `, ${err.requestId}` : ''}).`,
        );
      } else {
        setCreateError('Không thể gửi yêu cầu tạo tài khoản hosting.');
      }
    } finally {
      if (epoch === createEpoch.current) { createGuard.current = false; setCreateSubmitting(false); }
    }
  };

  const tabs: { id: StatusFilter; label: string }[] = [
    { id: 'all', label: 'Tất cả' },
    { id: 'ready', label: 'Sẵn sàng' },
    { id: 'provisioning', label: 'Đang xử lý' },
    { id: 'suspended', label: 'Đang khóa' },
    { id: 'failed', label: 'Lỗi' },
    { id: 'deleted', label: 'Đã xóa' },
  ];

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Danh sách tài khoản</h1>
          <p className="page-sub">
            Quản lý tài khoản, tên miền và gói hosting.
          </p>
        </div>
        <div className="header-actions">
          <button type="button" className="btn" disabled={exporting || loading} onClick={() => void exportCSV()}>{exporting ? 'Đang xuất CSV…' : 'Xuất CSV'}</button>
          <button
            type="button"
            className="btn"
            onClick={refreshList}
            disabled={loading}
          >
            {loading ? 'Đang tải...' : 'Làm mới'}
          </button>
          {canCreate ? (
            <button
              type="button"
              className="btn btn-primary"
              aria-expanded={showCreate}
              onClick={handleOpenCreate}
              disabled={createSubmitting || createRetry}
            >
              {showCreate ? 'Đóng biểu mẫu' : 'Tạo tài khoản'}
            </button>
          ) : null}
        </div>
      </div>

      {exportError ? <p className="banner error" role="alert">{exportError}</p> : null}
      <p className="field-hint">CSV áp dụng bộ lọc đã tìm trên tất cả các trang, tối đa 10.000 tài khoản/8 MiB. Các ô có tiền tố công thức được bảo vệ khi mở bằng bảng tính.</p>

      {showCreate && canCreate ? (
        <section className="card-muted" aria-label="Tạo tài khoản hosting mới">
          <div className="card-head">
            <h2>Tạo tài khoản hosting mới</h2>
            <span className="field-hint">Theo dõi tiến trình sau khi tạo tài khoản</span>
          </div>

          {createError ? (
            <div className="banner error" role="alert">
              <div className="banner-body">
                <div className="banner-title">Không thể tạo tài khoản</div>
                <div className="banner-meta">{createError}</div>
              </div>
            </div>
          ) : null}

          {createRetry ? <p role="alert">Chưa xác định yêu cầu đã được xử lý chưa. Dữ liệu và mã yêu cầu được giữ nguyên trong phiên này; thử lại không tạo yêu cầu mới. Đóng sẽ quên mật khẩu và tra cứu username trước khi tạo lại.</p> : null}
          <form onSubmit={handleCreateSubmit} noValidate className="form-grid">
            <fieldset disabled={createSubmitting || createRetry} style={{ display: 'contents', border: 0, margin: 0, padding: 0 }}>
            <div className="field">
              <label htmlFor={userId}>Tên đăng nhập</label>
              <input
                id={userId}
                className="input mono"
                type="text"
                value={form.username}
                onChange={(e) => setForm((f) => ({ ...f, username: e.target.value }))}
                placeholder="shop01"
                autoComplete="off"
                spellCheck={false}
                aria-invalid={Boolean(fieldErrors.username)}
                aria-describedby={`${userId}-hint${fieldErrors.username ? ` ${userId}-err` : ''}`}
              />
              <span id={`${userId}-hint`} className="field-hint">
                3–24 chữ cái thường hoặc chữ số, bắt đầu bằng chữ cái.
              </span>
              {fieldErrors.username ? (
                <span id={`${userId}-err`} className="field-error" role="alert">
                  {fieldErrors.username}
                </span>
              ) : null}
            </div>

            <div className="field">
              <label htmlFor={emailId}>Email liên hệ</label>
              <input
                id={emailId}
                className="input"
                type="email"
                value={form.email}
                onChange={(e) => setForm((f) => ({ ...f, email: e.target.value }))}
                placeholder="quantri@tenmien.test"
                autoComplete="off"
                aria-invalid={Boolean(fieldErrors.email)}
                aria-describedby={fieldErrors.email ? `${emailId}-err` : undefined}
              />
              {fieldErrors.email ? (
                <span id={`${emailId}-err`} className="field-error" role="alert">
                  {fieldErrors.email}
                </span>
              ) : null}
            </div>

            <div className="field">
              <label htmlFor={hostId}>Tên miền chính</label>
              <input
                id={hostId}
                className="input mono"
                type="text"
                value={form.hostname}
                onChange={(e) => setForm((f) => ({ ...f, hostname: e.target.value }))}
                placeholder="shop01.example.test"
                autoComplete="off"
                spellCheck={false}
                aria-invalid={Boolean(fieldErrors.hostname)}
                aria-describedby={fieldErrors.hostname ? `${hostId}-err` : undefined}
              />
              {fieldErrors.hostname ? (
                <span id={`${hostId}-err`} className="field-error" role="alert">
                  {fieldErrors.hostname}
                </span>
              ) : null}
            </div>

            <div className="field">
              <label htmlFor={planId}>Gói hosting</label>
              {canReadPlans ? (
                <select
                  id={planId}
                  className="input"
                  value={form.plan_name}
                  onChange={(e) => setForm((f) => ({ ...f, plan_name: e.target.value }))}
                  aria-invalid={Boolean(fieldErrors.plan_name)}
                >
                  <option value="">Chọn gói đang cung cấp</option>
                  {availablePlans.map((p) => (
                    <option key={p.name} value={p.name}>
                      {p.name} (v{p.version}, {p.cpu_percent}% CPU)
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  id={planId}
                  className="input mono"
                  type="text"
                  value={form.plan_name}
                  onChange={(e) => setForm((f) => ({ ...f, plan_name: e.target.value }))}
                  placeholder="basic"
                  aria-invalid={Boolean(fieldErrors.plan_name)}
                />
              )}
              {fieldErrors.plan_name ? (
                <span className="field-error" role="alert">
                  {fieldErrors.plan_name}
                </span>
              ) : null}
            </div>

            <div className="field full"><label><input type="checkbox" checked={passwordEnabled} onChange={e => { setPasswordEnabled(e.target.checked); setInitialPassword(''); setConfirmPassword(''); }} /> Thiết lập mật khẩu đăng nhập panel</label><p className="field-hint">Tùy chọn. Nếu bỏ chọn, giữ quy trình API cũ và chưa bật đăng nhập bằng mật khẩu. Không đặt mật khẩu hệ điều hành/SFTP.</p></div>
            {passwordEnabled ? <>
              <div className="field"><label htmlFor={initialPasswordId}>Mật khẩu panel ban đầu</label><input className="input" id={initialPasswordId} type="password" value={initialPassword} onChange={e => setInitialPassword(e.target.value)} autoComplete="new-password" aria-invalid={!!fieldErrors.password} /></div>
              <div className="field"><label htmlFor={confirmPasswordId}>Nhập lại mật khẩu panel</label><input className="input" id={confirmPasswordId} type="password" value={confirmPassword} onChange={e => setConfirmPassword(e.target.value)} autoComplete="new-password" aria-invalid={!!fieldErrors.password} /></div>
              {fieldErrors.password ? <p className="field-error field full" role="alert">{fieldErrors.password}</p> : null}
            </> : null}
            </fieldset>
            <div className="field full">
              <div className="form-actions">
                <button
                  type="submit"
                  className="btn btn-primary"
                  disabled={createSubmitting || (!createRetry && canReadPlans && !availablePlans.some(p => p.name === form.plan_name))}
                >
                  {createSubmitting ? 'Đang gửi yêu cầu...' : createRetry ? 'Thử lại cùng yêu cầu' : 'Khởi tạo hosting'}
                </button>
                <button
                  type="button"
                  className="btn"
                  onClick={() => { if (createRequest.current) { const username = createRequest.current.input.username; setSearch(username); setSubmittedSearch(username); setFilter('all'); setPage(1); setRefresh(v => v + 1); delete createRequest.current.input.password; } createRequest.current = null; setCreateRetry(false); setInitialPassword(''); setConfirmPassword(''); setPasswordEnabled(false); setShowCreate(false); }}
                  disabled={createSubmitting}
                >
                  {createRetry ? 'Đóng và tra cứu tài khoản' : 'Hủy'}
                </button>
              </div>
            </div>
          </form>
        </section>
      ) : null}

      <div className="tabs-bar" role="group" aria-label="Lọc theo trạng thái tài khoản">
        {tabs.map((tab) => (
          <button
            key={tab.id}
            type="button"
            className="tab-btn"
            aria-pressed={filter === tab.id}
            onClick={() => { setFilter(tab.id); setPage(1); }}
          >
            <span>{tab.label}</span>
          </button>
        ))}
      </div>

      <form className="form-actions" role="search" onSubmit={(event) => {
        event.preventDefault(); setSubmittedSearch(search.trim()); setPage(1);
      }}>
        <div className="search-box">
          <label htmlFor={searchId}>
            Tìm tài khoản hosting
          </label>
          <input
            id={searchId}
            className="input"
            type="search"
            maxLength={128}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Tên đăng nhập, tên miền, email hoặc mã tài khoản"
          />
        </div>
        <button type="submit" className="btn">Tìm kiếm</button>
        <button type="button" className="btn" onClick={clearFilters}>Xóa bộ lọc</button>
      </form>

      <div aria-live="polite" role="status">
        {loading ? 'Đang tải danh sách tài khoản…' : pagination ? `${pagination.total} tài khoản khớp bộ lọc` : ''}
      </div>
      {listError ? (
        <div className="banner error" role="alert">
          <div className="banner-body">
            <div className="banner-title">Không thể tải danh sách tài khoản</div>
            <div className="banner-meta">{listError}</div>
          </div>
          <button type="button" className="btn btn-sm" onClick={refreshList}>Thử lại</button>
        </div>
      ) : null}
      {!loading && !listError && filtered.length === 0 ? (
        <div className="empty-box">
          <div className="empty-title">{submittedSearch || filter !== 'all' ? 'Không tìm thấy tài khoản khớp bộ lọc' : page > 1 ? 'Trang này không còn tài khoản' : 'Chưa có tài khoản hosting'}</div>
          <p className="empty-desc">{submittedSearch || filter !== 'all' ? 'Thử từ khóa khác hoặc xóa bộ lọc.' : page > 1 ? 'Quay lại trang trước để tiếp tục xem.' : 'Tạo tài khoản để bắt đầu quản lý hosting.'}</p>
          {canCreate && !submittedSearch && filter === 'all' && page === 1 && !showCreate ? (
            <button type="button" className="btn btn-primary" onClick={handleOpenCreate}>Tạo tài khoản đầu tiên</button>
          ) : null}
        </div>
      ) : null}

      {filtered.length > 0 ? (
        <>
          <div className="table-wrap desktop-table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Tài khoản</th>
                  <th>Tên miền</th>
                  <th>Email</th>
                  <th>Gói</th>
                  <th>Trạng thái</th>
                  <th className="n">Thao tác</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map((acc) => {
                  const badge = lifecycleLabel(acc.lifecycle, acc.restrictions);
                  return (
                    <tr key={acc.id}>
                      <td>
                        <div className="cell-primary mono">{acc.username}</div>
                      </td>
                      <td>
                        <div className="mono">{acc.hostname}</div>
                        <div className="cell-sub mono">{acc.id}</div>
                      </td>
                      <td>{acc.email}</td>
                      <td>{acc.plan_name} v{acc.plan_version}</td>
                      <td>
                        <div className="pill-list">
                          <StatusPill text={badge.text} tone={badge.tone} />
                        </div>
                      </td>
                      <td className="n">
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => onSelectAccount(acc.id)}
                        >
                          Chi tiết
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          <ul className="mobile-card-list" aria-label="Danh sách tài khoản">
            {filtered.map((acc) => {
              const badge = lifecycleLabel(acc.lifecycle, acc.restrictions);
              return (
                <li key={acc.id} className="mobile-row-card">
                  <div className="mobile-row-top">
                    <div>
                      <div className="cell-primary mono">{acc.username}</div>
                      <div className="cell-sub mono">{acc.hostname}</div>
                    </div>
                    <StatusPill text={badge.text} tone={badge.tone} />
                  </div>
                  <div className="mobile-row-meta">
                    <span>Gói: {acc.plan_name} v{acc.plan_version}</span>
                    <span>{acc.email}</span>
                  </div>
                  <div className="mobile-row-actions">
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => onSelectAccount(acc.id)}
                    >
                      Mở chi tiết
                    </button>
                  </div>
                </li>
              );
            })}
          </ul>
        </>
      ) : null}
      {pagination && !listError ? (
        <nav className="toolbar" aria-label="Phân trang tài khoản">
          <span className="field-hint">{pagination.total > 0 && filtered.length > 0 ? `${(page - 1) * 25 + 1}–${(page - 1) * 25 + filtered.length} / ${pagination.total} tài khoản · ` : ''}Trang {page} / {Math.max(1, pagination.total_pages)}</span>
          <button type="button" className="btn" disabled={loading || page <= 1} onClick={() => setPage((value) => value - 1)}>Trang trước</button>
          <button type="button" className="btn" disabled={loading || page >= pagination.total_pages} onClick={() => setPage((value) => value + 1)}>Trang sau</button>
        </nav>
      ) : null}
    </>
  );
}
