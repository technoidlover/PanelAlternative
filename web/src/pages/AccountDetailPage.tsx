import { useCallback, useEffect, useId, useState, type FormEvent } from 'react';
import { api, ApiError, hasScope } from '../api/client';
import type {
  Account,
  Job,
  LoginLinkResponse,
  Plan,
  RuntimeOption,
  SuspensionReason,
} from '../api/types';
import { ConfirmDeleteDialog } from '../components/ConfirmDeleteDialog';
import { StatusPill } from '../components/StatusPill';
import { RuntimeDetails } from '../components/RuntimeDetails';
import { DatabasesSection } from '../components/DatabasesSection';
import { DatabaseUsersSection } from '../components/DatabaseUsersSection';
import { DatabaseBackupsSection } from '../components/DatabaseBackupsSection';
import { databaseBackupJobLabel } from '../utils/databaseBackups';
import { DomainsSection } from '../components/DomainsSection';
import { MailDomainsSection } from '../components/MailDomainsSection';
import { MailboxesSection } from '../components/MailboxesSection';
import '../styles/account-workspace.css';
import { useFileNavigation } from '../components/FileNavigationGuard';
import { FilesSection } from '../components/FilesSection';
import { SFTPSection } from '../components/SFTPSection';
import { UsageSection } from '../components/UsageSection';
import { PanelPasswordSection } from '../components/PanelPasswordSection';
import { AccountContactSection } from '../components/AccountContactSection';
import { defaultEntrypoint, entrypointError, isTcpRuntime, runtimeInput, runtimeUploadHint } from '../utils/runtime';
import { activePlans, canApplyPlan } from '../utils/plans';
import {
  formatBytes,
  formatDateTime,
  jobStatusLabel,
  lifecycleLabel,
  restrictionLabel,
} from '../utils/format';

const accountTools = [
  { id: 'overview', label: 'Thông tin tài khoản', description: 'Thông tin liên hệ, gói dịch vụ và trạng thái hosting.' },
  { id: 'files', label: 'Tệp', description: 'Quản lý tệp và kiểm tra dung lượng, inode của tài khoản.' },
  { id: 'sftp', label: 'SFTP', description: 'Thông tin kết nối và khóa truy cập SFTP.' },
  { id: 'databases', label: 'Cơ sở dữ liệu', description: 'Quản lý cơ sở dữ liệu và người dùng cơ sở dữ liệu.' },
  { id: 'backups', label: 'Sao lưu', description: 'Sao lưu và khôi phục vào cơ sở dữ liệu mới.' },
  { id: 'domains', label: 'Tên miền', description: 'Quản lý tên miền và cấu hình website của tài khoản.' },
  { id: 'runtime', label: 'Ứng dụng', description: 'Chọn ngôn ngữ và phiên bản cho website hoặc ứng dụng.' },
  { id: 'security', label: 'Bảo mật', description: 'Mật khẩu panel, liên kết đăng nhập tạm thời và lý do hạn chế.' },
  { id: 'email', label: 'Email', description: 'Quản lý tên miền email và hộp thư theo khả năng máy chủ.' },
  { id: 'jobs', label: 'Tác vụ', description: 'Lịch sử và kết quả các job đồng bộ của tài khoản.' },
] as const;
export type AccountTool = typeof accountTools[number]['id'];

interface AccountDetailPageProps {
  accountId: string;
  initialTool?: AccountTool;
  plans: Plan[];
  scopes: string[];
  csrfToken: string;
  hasActivePolledJob: boolean;
  refreshSignal: number;
  onBack: () => void;
  onJobAccepted: (jobId: string, accountId: string, label: string) => void;
  onContactUpdated?: () => void;
}

export function AccountDetailPage({
  accountId,
  initialTool,
  plans,
  scopes,
  csrfToken,
  hasActivePolledJob,
  refreshSignal,
  onBack,
  onJobAccepted,
  onContactUpdated,
}: AccountDetailPageProps) {
  const { allowNavigation } = useFileNavigation();
  const [toolSelection, setToolSelection] = useState<{ accountId: string; tool: AccountTool }>({ accountId, tool: initialTool ?? 'overview' });
  const activeTool = toolSelection.tool;
  // Reconcile incoming shortcuts only; local navigation must not reset to initialTool.
  useEffect(() => {
    const tool = initialTool ?? 'overview';
    if (toolSelection.accountId === accountId && toolSelection.tool === tool) return;
    if (!allowNavigation()) return;
    setToolSelection({ accountId, tool });
  }, [accountId, initialTool, allowNavigation]);
  const currentTool = accountTools.find(tool => tool.id === activeTool)!;
  const workspaceId = useId();
  const [account, setAccount] = useState<Account | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [jobs, setJobs] = useState<Job[]>([]);
  const [jobsLoading, setJobsLoading] = useState(true);
  const [jobsError, setJobsError] = useState<string | null>(null);

  const [selectedPlan, setSelectedPlan] = useState('');
  const [runtimes, setRuntimes] = useState<RuntimeOption[]>([]);
  const [runtimesLoading, setRuntimesLoading] = useState(true);
  const [runtimesError, setRuntimesError] = useState<string | null>(null);
  const [catalogRetry, setCatalogRetry] = useState(0);
  const [selectedRuntime, setSelectedRuntime] = useState('');
  const [entrypoint, setEntrypoint] = useState('server.js');
  const [mutating, setMutating] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);

  // Ephemeral 60s user login link kept strictly in memory.
  const [loginLink, setLoginLink] = useState<LoginLinkResponse | null>(null);
  const [linkSecondsLeft, setLinkSecondsLeft] = useState(0);
  const [linkLoading, setLinkLoading] = useState(false);
  const [linkError, setLinkError] = useState<string | null>(null);
  const [linkCopied, setLinkCopied] = useState(false);

  const planSelectId = useId();
  const runtimeSelectId = useId();
  const entrypointId = useId();
  const runtimeHintId = useId();

  const canReadRuntimes = hasScope(scopes, 'hosting.read');
  const canConfigureRuntime = hasScope(scopes, 'hosting.runtime');
  const canChangePlan = hasScope(scopes, 'hosting.change_plan');
  const canSuspendBilling = hasScope(scopes, 'hosting.suspend');
  const canSuspendAdmin =
    hasScope(scopes, 'hosting.suspend') && hasScope(scopes, 'hosting.admin_suspend');
  const canReconcile = hasScope(scopes, 'hosting.create');
  const canDelete = hasScope(scopes, 'hosting.delete');
  const canAutologin = hasScope(scopes, 'hosting.autologin');
  const canReadPlans = hasScope(scopes, 'plans.read');

  const loadAll = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true);
      setJobsLoading(true);
      setLoadError(null);
      setJobsError(null);

      try {
        const acc = await api.getAccount(accountId, signal);
        setAccount(acc);
        setSelectedRuntime(JSON.stringify([acc.runtime || 'static', acc.runtime_version || '']));
        setEntrypoint(acc.entrypoint || defaultEntrypoint(acc.runtime || 'static'));
        setSelectedPlan((prev) => prev || acc.plan_name);
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') return;
        setLoadError(
          err instanceof ApiError
            ? `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`
            : 'Không thể tải chi tiết tài khoản.',
        );
      } finally {
        setLoading(false);
      }

      try {
        const res = await api.listJobs(accountId, signal);
        setJobs(res.data ?? []);
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') return;
        setJobsError(
          err instanceof ApiError
            ? `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`
            : 'Không thể tải lịch sử tác vụ.',
        );
      } finally {
        setJobsLoading(false);
      }
    },
    [accountId],
  );

  useEffect(() => {
    const ctrl = new AbortController();
    setRuntimes([]);
    setRuntimesError(null);
    if (!canReadRuntimes || !canConfigureRuntime) {
      setRuntimesLoading(false);
      return () => ctrl.abort();
    }
    setRuntimesLoading(true);
    void api.listRuntimes(ctrl.signal).then((res) => {
      if (!ctrl.signal.aborted) setRuntimes(res.data);
    }).catch((err: unknown) => {
      if (ctrl.signal.aborted) return;
      setRuntimesError(err instanceof ApiError
        ? `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`
        : 'Không thể tải danh mục runtime.');
    }).finally(() => {
      if (!ctrl.signal.aborted) setRuntimesLoading(false);
    });
    return () => ctrl.abort();
  }, [canReadRuntimes, canConfigureRuntime, catalogRetry]);

  useEffect(() => {
    setLoginLink(null);
    setLinkSecondsLeft(0);
    setLinkError(null);
    setLinkCopied(false);
    setActionError(null);
    setSelectedPlan('');

    const ctrl = new AbortController();
    void loadAll(ctrl.signal);
    return () => ctrl.abort();
  }, [accountId, refreshSignal, loadAll]);

  // Countdown and auto-expire the ephemeral login URL in memory.
  useEffect(() => {
    if (!loginLink || linkSecondsLeft <= 0) return;
    const timer = window.setInterval(() => {
      setLinkSecondsLeft((sec) => {
        if (sec <= 1) {
          setLoginLink(null);
          setLinkCopied(false);
          return 0;
        }
        return sec - 1;
      });
    }, 1000);
    return () => window.clearInterval(timer);
  }, [loginLink, linkSecondsLeft]);

  const busyWithJob =
    hasActivePolledJob ||
    jobs.some((j) => j.status === 'queued' || j.status === 'running');
  const isDeleted = account?.lifecycle === 'deleted';
  const isDeleting = account?.lifecycle === 'deleting';
  const runtimeDisabled = loading || mutating !== null || busyWithJob || isDeleted || isDeleting || account?.lifecycle === 'provisioning';
  const installedRuntimes = runtimes.filter((runtime) => runtime.installed);
  const runtimeChoice = installedRuntimes.find((runtime) => JSON.stringify([runtime.id, runtime.version]) === selectedRuntime);
  const entrypointValidation = runtimeChoice ? entrypointError(runtimeChoice.id, entrypoint) : null;

  const runMutation = async (
    key: string,
    label: string,
    fn: () => Promise<{ job_id: string; account_id?: string }>,
  ) => {
    setMutating(key);
    setActionError(null);
    try {
      const accepted = await fn();
      onJobAccepted(accepted.job_id, accepted.account_id ?? accountId, label);
      void loadAll();
    } catch (err) {
      if (err instanceof ApiError) {
        setActionError(
          `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`,
        );
      } else {
        setActionError('Thao tác thất bại, vui lòng thử lại.');
      }
    } finally {
      setMutating(null);
    }
  };

  const handlePlanSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!account || !canChangePlan || mutating !== null || busyWithJob || isDeleted || isDeleting || loading || !selectedPlan.trim()) return;
    if (canReadPlans && !canApplyPlan(account, plans.find(p => p.name === selectedPlan.trim()))) return;
    await runMutation('plan', `Đổi gói ${account.username} sang ${selectedPlan.trim()}`, () =>
      api.changePlan(csrfToken, account.id, selectedPlan.trim()),
    );
  };

  const handleRuntimeSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!account || !runtimeChoice || !canConfigureRuntime || runtimeDisabled || runtimesLoading || runtimesError) return;
    if (entrypointValidation) return;
    await runMutation('runtime', `Áp dụng runtime ${runtimeChoice.id} cho ${account.username}`, () =>
      api.configureRuntime(csrfToken, account.id, runtimeInput(runtimeChoice, entrypoint)),
    );
  };

  const handleToggleRestriction = async (reason: SuspensionReason, active: boolean) => {
    if (!account) return;
    if (active) {
      await runMutation(reason, `Mở khóa ${reason} cho ${account.username}`, () =>
        api.unsuspendAccount(csrfToken, account.id, reason),
      );
    } else {
      await runMutation(reason, `Khóa ${reason} cho ${account.username}`, () =>
        api.suspendAccount(csrfToken, account.id, reason),
      );
    }
  };

  const handleReconcile = async () => {
    if (!account) return;
    await runMutation('reconcile', `Đồng bộ lại ${account.username}`, () =>
      api.reconcileAccount(csrfToken, account.id),
    );
  };

  const handleConfirmDelete = async () => {
    if (!account) return;
    setMutating('delete');
    setActionError(null);
    try {
      const accepted = await api.deleteAccount(csrfToken, account.id);
      setDeleteDialogOpen(false);
      onJobAccepted(
        accepted.job_id,
        accepted.account_id ?? account.id,
        `Xóa tài khoản ${account.username}`,
      );
      void loadAll();
    } catch (err) {
      setDeleteDialogOpen(false);
      if (err instanceof ApiError) {
        setActionError(
          `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`,
        );
      } else {
        setActionError('Không thể gửi yêu cầu xóa tài khoản.');
      }
    } finally {
      setMutating(null);
    }
  };

  const handleCreateLoginLink = async () => {
    if (!account) return;
    setLinkLoading(true);
    setLinkError(null);
    setLinkCopied(false);
    try {
      const res = await api.createLoginLink(csrfToken, account.id);
      setLoginLink(res);
      setLinkSecondsLeft(res.expires_in > 0 ? res.expires_in : 60);
    } catch (err) {
      setLoginLink(null);
      setLinkSecondsLeft(0);
      if (err instanceof ApiError) {
        setLinkError(
          `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`,
        );
      } else {
        setLinkError('Không thể tạo liên kết đăng nhập.');
      }
    } finally {
      setLinkLoading(false);
    }
  };

  const handleCopyLoginUrl = async () => {
    if (!loginLink?.login_url) return;
    try {
      await navigator.clipboard.writeText(loginLink.login_url);
      setLinkCopied(true);
    } catch {
      setLinkError('Trình duyệt không cho phép sao chép tự động.');
    }
  };

  const activeRestrictions = account?.restrictions ?? [];
  const hasBillingSuspension = activeRestrictions.includes('billing_suspended');
  const hasAdminSuspension = activeRestrictions.includes('admin_suspended');
  const currentPlanSpec = account?.plan;
  const availablePlans = activePlans(plans);

  return (
    <div className="account-workspace">
      <div className="page-header">
        <div>
          <div style={{ marginBottom: 8 }}>
            <button type="button" className="btn btn-sm" onClick={() => { if (mutating === null && !linkLoading && allowNavigation()) onBack(); }} disabled={mutating !== null || linkLoading}>
              Quay lại danh sách
            </button>
          </div>
          <div className="pill-list" style={{ alignItems: 'center' }}>
            <h1 className="mono">{account ? account.username : 'Chi tiết tài khoản'}</h1>
            {account ? (
              <StatusPill
                text={lifecycleLabel(account.lifecycle, account.restrictions).text}
                tone={lifecycleLabel(account.lifecycle, account.restrictions).tone}
              />
            ) : null}
            {activeRestrictions.map((r) => (
              <StatusPill key={r} text={restrictionLabel(r).title} tone="warn" />
            ))}
          </div>
          <p className="page-sub">
            {account
              ? account.hostname
              : 'Đang tải thông tin chi tiết tài khoản hosting.'}
          </p>
        </div>

        <div className="header-actions">
          <button
            type="button"
            className="btn"
            onClick={() => void loadAll()}
            disabled={loading}
          >
            {loading ? 'Đang tải...' : 'Làm mới'}
          </button>
          {account && canReconcile && !isDeleted && !isDeleting ? (
            <button
              type="button"
              className={account.lifecycle === 'failed' ? 'btn btn-primary' : 'btn'}
              onClick={() => void handleReconcile()}
              disabled={mutating !== null || busyWithJob}
            >
              {mutating === 'reconcile'
                ? 'Đang gửi...'
                : account.lifecycle === 'failed'
                  ? 'Đồng bộ lại sau lỗi (Reconcile)'
                  : 'Đồng bộ lại'}
            </button>
          ) : null}
        </div>
      </div>

      {loadError ? (
        <div className="banner error" role="alert">
          <div className="banner-body">
            <div className="banner-title">Không tải được thông tin tài khoản</div>
            <div className="banner-meta">{loadError}</div>
          </div>
          <button type="button" className="btn btn-sm" onClick={() => void loadAll()}>
            Thử lại
          </button>
        </div>
      ) : null}

      {actionError ? (
        <div className="banner error" role="alert">
          <div className="banner-body">
            <div className="banner-title">Thao tác không thành công</div>
            <div className="banner-meta">{actionError}</div>
          </div>
        </div>
      ) : null}

      {account?.lifecycle === 'failed' ? (
        <div className="banner warn" role="status">
          <div className="banner-body">
            <div className="banner-title">Trạng thái tài khoản đang ở mức Lỗi (failed)</div>
            <div className="banner-meta">
              Kiểm tra lỗi trong mục Tác vụ và dùng nút Đồng bộ lại sau lỗi khi nút Linux đã sẵn sàng.
            </div>
          </div>
        </div>
      ) : null}

      {account ? (
        <>
          <nav className="account-tool-nav" aria-label="Công cụ tài khoản">
            {accountTools.map(tool => (
              <button key={tool.id} type="button" className="account-tool-button"
                aria-current={activeTool === tool.id ? 'page' : undefined}
                aria-controls={`${workspaceId}-content`}
                disabled={mutating !== null || linkLoading}
                onClick={() => {
                  if (tool.id === activeTool || mutating !== null || linkLoading || !allowNavigation()) return;
                  setToolSelection({ accountId, tool: tool.id });
                }}>
                {tool.label}
              </button>
            ))}
          </nav>
          <section id={`${workspaceId}-content`} className="account-tool-content" aria-labelledby={`${workspaceId}-heading`}>
            <header className="account-tool-heading">
              <h2 id={`${workspaceId}-heading`}>{currentTool.label}</h2>
              <p className="section-desc">{currentTool.description}</p>
            </header>
          {activeTool === 'overview' ? (
            <>
              <div className="detail-grid">
                <AccountContactSection key={account.id} account={account} scopes={scopes} csrfToken={csrfToken}
                  busy={loading || mutating !== null || busyWithJob}
                  onSaved={(email) => { setAccount(current => current ? { ...current, email } : current); onContactUpdated?.(); }}
                  onRefresh={() => void loadAll()} />
                <section className="card" aria-label="Thông tin tài khoản">
                  <div className="card-head">
                    <h2>Thông tin cơ bản</h2>
                  </div>
                  <dl className="kv-list">
                    <div className="kv-row">
                      <dt className="kv-key">Tên đăng nhập</dt>
                      <dd className="kv-val mono">{account.username}</dd>
                    </div>
                    <div className="kv-row">
                      <dt className="kv-key">Tên miền</dt>
                      <dd className="kv-val mono">{account.hostname}</dd>
                    </div>
                    <div className="kv-row">
                      <dt className="kv-key">Email liên hệ</dt>
                      <dd className="kv-val">{account.email}</dd>
                    </div>
                    <div className="kv-row">
                      <dt className="kv-key">Gói hiện tại</dt>
                      <dd className="kv-val">
                        {account.plan_name} v{account.plan_version}
                        {currentPlanSpec
                          ? ` (${currentPlanSpec.cpu_percent}% CPU, ${formatBytes(currentPlanSpec.memory_bytes)} RAM, ${currentPlanSpec.tasks_max} tasks, ${formatBytes(currentPlanSpec.disk_bytes)} đĩa, ${currentPlanSpec.inodes} inode)`
                          : ''}
                      </dd>
                    </div>
                    <div className="kv-row">
                      <dt className="kv-key">Ngày tạo</dt>
                      <dd className="kv-val">{formatDateTime(account.created_at)}</dd>
                    </div>
                  </dl>
                </section>

                {canChangePlan && !isDeleted ? (
                  <section className="card" aria-label="Thay đổi gói hosting">
                    <div className="card-head">
                      <h2>Đổi gói tài nguyên</h2>
                    </div>
                    <p className="section-desc">
                      Chọn gói mới và theo dõi tiến trình cập nhật. Việc đổi gói có thể tạm dừng website.
                    </p>
                    <form onSubmit={handlePlanSubmit} className="field">
                      <label htmlFor={planSelectId}>Chọn gói áp dụng</label>
                      {canReadPlans ? (
                        <select
                          id={planSelectId}
                          className="input"
                          value={availablePlans.some(p => p.name === selectedPlan) ? selectedPlan : ''}
                          onChange={(e) => setSelectedPlan(e.target.value)}
                          disabled={mutating !== null || busyWithJob || isDeleting}
                        >
                          <option value="">Chọn gói đang cung cấp</option>
                          {availablePlans.map((p) => (
                            <option key={p.name} value={p.name}>
                              {p.name} (v{p.version}, {p.cpu_percent}% CPU, {formatBytes(p.memory_bytes)}, {p.tasks_max} tasks, {formatBytes(p.disk_bytes)} đĩa, {p.inodes} inode)
                            </option>
                          ))}
                        </select>
                      ) : (
                        <input
                          id={planSelectId}
                          className="input mono"
                          type="text"
                          value={selectedPlan}
                          onChange={(e) => setSelectedPlan(e.target.value)}
                          disabled={mutating !== null || busyWithJob || isDeleting}
                        />
                      )}
                      <div className="form-actions" style={{ marginTop: 8 }}>
                        <button
                          type="submit"
                          className="btn btn-primary"
                          disabled={
                            mutating !== null ||
                            busyWithJob ||
                            isDeleting ||
                            loading ||
                            !selectedPlan.trim() ||
                            (canReadPlans ? !canApplyPlan(account, plans.find(p => p.name === selectedPlan.trim())) : selectedPlan.trim() === account.plan_name)
                          }
                        >
                          {mutating === 'plan' ? 'Đang gửi...' : 'Áp dụng gói mới'}
                        </button>
                      </div>
                    </form>
                  </section>
                ) : null}
              </div>

              {(canSuspendBilling || canSuspendAdmin) && !isDeleted ? (
                <section className="card" aria-label="Trạng thái tạm khóa độc lập">
                  <div className="card-head">
                      <h2>Tạm khóa hoặc mở lại tài khoản</h2>
                    <span className="field-hint">
                      Mở khóa một lý do không tự động gỡ lý do khác đang còn hiệu lực
                    </span>
                  </div>

                  {canSuspendBilling ? (
                    <div className="restriction-row">
                      <div>
                        <div className="pill-list" style={{ alignItems: 'center' }}>
                          <span className="cell-primary">
                            {restrictionLabel('billing_suspended').title}
                          </span>
                          <StatusPill
                            text={hasBillingSuspension ? 'Đang khóa' : 'Không khóa'}
                            tone={hasBillingSuspension ? 'warn' : 'neu'}
                          />
                        </div>
                        <p className="cell-sub">{restrictionLabel('billing_suspended').detail}</p>
                      </div>
                      <button
                        type="button"
                        className="btn"
                        onClick={() =>
                          void handleToggleRestriction('billing_suspended', hasBillingSuspension)
                        }
                        disabled={mutating !== null || busyWithJob || isDeleting}
                      >
                        {mutating === 'billing_suspended'
                          ? 'Đang gửi...'
                          : hasBillingSuspension
                            ? 'Mở khóa billing'
                            : 'Khóa billing'}
                      </button>
                    </div>
                  ) : null}

                  {canSuspendAdmin ? (
                    <div className="restriction-row">
                      <div>
                        <div className="pill-list" style={{ alignItems: 'center' }}>
                          <span className="cell-primary">
                            {restrictionLabel('admin_suspended').title}
                          </span>
                          <StatusPill
                            text={hasAdminSuspension ? 'Đang khóa' : 'Không khóa'}
                            tone={hasAdminSuspension ? 'neg' : 'neu'}
                          />
                        </div>
                        <p className="cell-sub">{restrictionLabel('admin_suspended').detail}</p>
                      </div>
                      <button
                        type="button"
                        className={hasAdminSuspension ? 'btn' : 'btn btn-danger'}
                        onClick={() =>
                          void handleToggleRestriction('admin_suspended', hasAdminSuspension)
                        }
                        disabled={mutating !== null || busyWithJob || isDeleting}
                      >
                        {mutating === 'admin_suspended'
                          ? 'Đang gửi...'
                          : hasAdminSuspension
                            ? 'Mở khóa admin'
                            : 'Khóa admin'}
                      </button>
                    </div>
                  ) : null}
                </section>
              ) : null}

              {canDelete && !isDeleted ? (
                <section
                  className="card"
                  style={{ borderColor: '#f3c5c2' }}
                  aria-label="Vùng nguy hiểm: xóa tài khoản"
                >
                  <div className="card-head">
                    <div>
                      <h2>Xóa tài khoản hosting</h2>
                      <p className="section-desc">
                        Chấm dứt quyền truy cập và xóa dữ liệu hosting của <span className="mono">{account.username}</span>, bao gồm
                        các bản sao lưu cơ sở dữ liệu cục bộ; không giữ bản sao lưu để khôi phục
                        hosting đã xóa.
                      </p>
                    </div>
                    <button
                      type="button"
                      className="btn btn-danger"
                      onClick={() => setDeleteDialogOpen(true)}
                      disabled={mutating !== null || (busyWithJob && !isDeleting)}
                    >
                      {isDeleting ? 'Thử lại xóa tài khoản' : 'Xóa tài khoản'}
                    </button>
                  </div>
                </section>
              ) : null}
            </>
          ) : null}
          {activeTool === 'files' ? (
            <>
              <FilesSection key={`files-${account.id}`} account={account} scopes={scopes} csrfToken={csrfToken}
                busy={loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob}
                refreshSignal={refreshSignal}
                onBusyChange={(value) => setMutating(value ? 'files' : null)} />

              <UsageSection key={`usage-${account.id}`} account={account} scopes={scopes} refreshSignal={refreshSignal} />
            </>
          ) : null}
          {activeTool === 'sftp' ? (
            <>
              <SFTPSection key={`sftp-${account.id}`} account={account} scopes={scopes} refreshSignal={refreshSignal}
                admin={hasScope(scopes, 'hosting.sftp') ? {
                  csrfToken,
                  busy: loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob,
                  onBusyChange: (value) => setMutating(value ? 'sftp' : null),
                  onJobCreated: (jobId, id, label) => { onJobAccepted(jobId, id, label); void loadAll(); },
                } : undefined} />
            </>
          ) : null}
          {activeTool === 'databases' ? (
            <>
              <DatabasesSection key={account.id} account={account} refreshSignal={refreshSignal}
                jobContext={{ lastJob: jobs[0] }}
                admin={hasScope(scopes, 'hosting.databases') ? {
                  csrfToken,
                  busy: loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob,
                  onBusyChange: (busy) => setMutating(busy ? 'database' : null),
                  onJobCreated: (jobId, id, label) => {
                    onJobAccepted(jobId, id, label);
                    void loadAll();
                  },
                } : undefined} />

              <DatabaseUsersSection key={`database-users-${account.id}`} account={account} scopes={scopes} refreshSignal={refreshSignal}
                admin={hasScope(scopes, 'hosting.database_users') ? {
                  csrfToken,
                  busy: loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob,
                  onBusyChange: busy => setMutating(busy ? 'database-users' : null),
                  onJobCreated: (jobId, id, label) => { onJobAccepted(jobId, id, label); void loadAll(); },
                } : undefined} />
            </>
          ) : null}
          {activeTool === 'backups' ? (
            <>
              <DatabaseBackupsSection key={`database-backups-${account.id}`} account={account} scopes={scopes} refreshSignal={refreshSignal}
                admin={hasScope(scopes, 'hosting.database_backups') ? {
                  csrfToken,
                  busy: loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob,
                  onBusyChange: busy => setMutating(busy ? 'database-backups' : null),
                  onJobCreated: (jobId, id, label) => { onJobAccepted(jobId, id, label); void loadAll(); },
                } : undefined} />
            </>
          ) : null}
          {activeTool === 'domains' ? (
            <>
              <DomainsSection key={`domains-${account.id}`} account={account} refreshSignal={refreshSignal}
                jobContext={{ lastJob: jobs[0] }}
                admin={hasScope(scopes, 'hosting.domains') ? {
                  csrfToken,
                  busy: loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob,
                  onBusyChange: (busy) => setMutating(busy ? 'domain' : null),
                  onJobCreated: (jobId, id, label) => {
                    onJobAccepted(jobId, id, label);
                    void loadAll();
                  },
                } : undefined} />
            </>
          ) : null}
          {activeTool === 'runtime' ? (
            <>
              <section className="card" aria-label="Cấu hình runtime">
                <div className="card-head"><h2>Quản lý ứng dụng</h2></div>
                <dl className="kv-list"><RuntimeDetails account={account} /></dl>
                {canConfigureRuntime && !isDeleted ? (
                  <>
                    <p className="section-desc" id={runtimeHintId}>
                      Thay đổi môi trường chạy không xóa tệp ứng dụng. Theo dõi kết quả trong Lịch sử thao tác trước khi truy cập website.
                      {' '}PHP, Node, Java và .NET ở mốc MVP chỉ kết nối loopback, chưa gọi được API bên ngoài.
                    </p>
                    {!canReadRuntimes ? <p className="field-hint">Cần quyền hosting.read để tải danh mục runtime.</p> : null}
                    {runtimesLoading ? <p role="status">Đang tải danh mục runtime...</p> : null}
                    {runtimesError ? (
                      <div className="banner error" role="alert">
                        <div className="banner-body"><div className="banner-title">Không tải được danh mục runtime</div><div className="banner-meta">{runtimesError}</div></div>
                        <button type="button" className="btn btn-sm" onClick={() => setCatalogRetry((value) => value + 1)}>Thử lại</button>
                      </div>
                    ) : null}
                    {canReadRuntimes && !runtimesLoading && !runtimesError ? (
                      installedRuntimes.length === 0 ? <p className="field-hint">Không có runtime đã cài đặt trong danh mục.</p> : (
                        <form onSubmit={handleRuntimeSubmit} className="field" aria-describedby={runtimeHintId}>
                          <label htmlFor={runtimeSelectId}>Runtime đã cài đặt</label>
                          <select id={runtimeSelectId} className="input" value={runtimeChoice ? selectedRuntime : ''}
                            onChange={(e) => {
                              const choice = installedRuntimes.find((runtime) => JSON.stringify([runtime.id, runtime.version]) === e.target.value);
                              setSelectedRuntime(e.target.value);
                              setEntrypoint(choice && choice.id === account.runtime
                                ? account.entrypoint || defaultEntrypoint(choice.id)
                                : defaultEntrypoint(choice?.id || 'static'));
                            }} disabled={runtimeDisabled} required>
                            <option value="" disabled>Chọn runtime</option>
                            {installedRuntimes.map((runtime) => {
                              const value = JSON.stringify([runtime.id, runtime.version]);
                              return <option key={value} value={value}>{runtime.id}{runtime.version ? ` ${runtime.version}` : ''}</option>;
                            })}
                          </select>
                          {runtimeChoice && isTcpRuntime(runtimeChoice.id) ? (
                            <>
                              <label htmlFor={entrypointId}>Entrypoint trong app/</label>
                              <input id={entrypointId} className="input mono" value={entrypoint}
                                onChange={(e) => setEntrypoint(e.target.value)} disabled={runtimeDisabled}
                                placeholder={defaultEntrypoint(runtimeChoice.id)} aria-invalid={Boolean(entrypointValidation)}
                                aria-describedby={`${entrypointId}-hint${entrypointValidation ? ` ${entrypointId}-error` : ''}`} />
                              <p id={`${entrypointId}-hint`} className="field-hint">Mặc định {defaultEntrypoint(runtimeChoice.id)}. Đường dẫn tương đối trong app/, tối đa 128 byte; phần mở rộng phân biệt hoa thường.</p>
                              {entrypointValidation ? <p id={`${entrypointId}-error`} role="alert" className="field-hint">{entrypointValidation}</p> : null}
                              {runtimeUploadHint(runtimeChoice.id) ? <p className="field-hint">{runtimeUploadHint(runtimeChoice.id)}</p> : null}
                            </>
                          ) : null}
                          <div className="form-actions">
                            <button type="submit" className="btn btn-primary" disabled={runtimeDisabled || !runtimeChoice || Boolean(entrypointValidation)}>
                              {mutating === 'runtime' ? 'Đang gửi...' : 'Áp dụng runtime'}
                            </button>
                          </div>
                        </form>
                      )
                    ) : null}
                  </>
                ) : null}
              </section>
            </>
          ) : null}
          {activeTool === 'security' ? (
            <>
              <PanelPasswordSection key={`panel-password-${account.id}`} account={account} scopes={scopes} csrfToken={csrfToken} />

              {activeRestrictions.length > 0 ? <section className="card" aria-label="Tất cả lý do hạn chế">
                <div className="card-head"><h2>Lý do hạn chế đang áp dụng</h2></div>
                {activeRestrictions.map((reason) => <div className="restriction-row" key={reason}><div><div className="cell-primary">{restrictionLabel(reason).title}</div><p className="cell-sub">{restrictionLabel(reason).detail}</p></div></div>)}
              </section> : null}

              {canAutologin && !isDeleted && !isDeleting ? (
                <section className="card" aria-label="Liên kết đăng nhập cổng người dùng">
                  <div className="card-head">
                      <h2>Đăng nhập vào hosting</h2>
                    <button
                      type="button"
                      className="btn"
                      onClick={() => void handleCreateLoginLink()}
                      disabled={linkLoading}
                    >
                      {linkLoading ? 'Đang tạo liên kết...' : 'Tạo liên kết tạm thời (60 giây)'}
                    </button>
                  </div>
                  <p className="section-desc">
                    Liên kết chứa token dùng một lần trong fragment URL, chỉ giữ trong bộ nhớ trình
                    duyệt tối đa 60 giây và không lưu cache.
                  </p>

                  {linkError ? (
                    <div className="banner error" role="alert">
                      <div className="banner-body">
                        <div className="banner-title">Không tạo được liên kết đăng nhập</div>
                        <div className="banner-meta">{linkError}</div>
                      </div>
                    </div>
                  ) : null}

                  {loginLink ? (
                    <div className="card-muted" role="status" aria-live="polite">
                      <div className="card-head">
                        <span className="banner-title">
                          Liên kết đăng nhập tạm thời (hết hạn sau {linkSecondsLeft} giây)
                        </span>
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => {
                            setLoginLink(null);
                            setLinkSecondsLeft(0);
                            setLinkCopied(false);
                          }}
                        >
                          Ẩn liên kết
                        </button>
                      </div>
                      <div className="mono" style={{ wordBreak: 'break-all' }}>
                        {loginLink.login_url}
                      </div>
                      <div className="form-actions">
                        <a
                          href={loginLink.login_url}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="btn btn-primary btn-sm"
                        >
                          Mở cổng user trong tab mới
                        </a>
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => void handleCopyLoginUrl()}
                        >
                          {linkCopied ? 'Đã sao chép' : 'Sao chép liên kết'}
                        </button>
                      </div>
                    </div>
                  ) : null}
                </section>
              ) : null}
            </>
          ) : null}
          {activeTool === 'email' ? (
            <>
              <MailDomainsSection key={`mail-domains-${account.id}`} account={account} scopes={scopes} refreshSignal={refreshSignal}
                admin={hasScope(scopes, 'hosting.mail_domains') ? {
                  csrfToken,
                  busy: loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob,
                  onBusyChange: busy => setMutating(busy ? 'mail-domains' : null),
                  onJobCreated: (jobId, id, label) => { onJobAccepted(jobId, id, label); void loadAll(); },
                } : undefined} />

              <MailboxesSection key={`mailboxes-${account.id}`} account={account} scopes={scopes} refreshSignal={refreshSignal}
                admin={hasScope(scopes, 'hosting.mailboxes') ? {
                  csrfToken,
                  busy: loading || jobsLoading || Boolean(jobsError) || Boolean(loadError) || mutating !== null || busyWithJob,
                  onBusyChange: busy => setMutating(busy ? 'mailboxes' : null),
                  onJobCreated: (jobId, id, label) => { onJobAccepted(jobId, id, label); void loadAll(); },
                } : undefined} />
            </>
          ) : null}
          {activeTool === 'jobs' ? (
            <>
              <section className="card" aria-label="Lịch sử tác vụ của tài khoản">
                <div className="card-head">
                  <h2>Lịch sử thao tác</h2>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => void loadAll()}
                    disabled={jobsLoading}
                  >
                    {jobsLoading ? 'Đang tải...' : 'Cập nhật lịch sử'}
                  </button>
                </div>

                {jobsError ? (
                  <div className="banner error" role="alert">
                    <div className="banner-body">
                      <div className="banner-title">Không tải được lịch sử job</div>
                      <div className="banner-meta">{jobsError}</div>
                    </div>
                  </div>
                ) : null}

                {!jobsLoading && !jobsError && jobs.length === 0 ? (
                  <div className="empty-box">
                    <div className="empty-title">Chưa có lịch sử tác vụ nào</div>
                    <p className="empty-desc">
                      Các yêu cầu tạo, đổi gói, khóa/mở hoặc xóa tài khoản sẽ ghi nhận job tại đây.
                    </p>
                  </div>
                ) : null}

                {jobs.length > 0 ? (
                  <>
                    <div className="table-wrap desktop-table-wrap">
                      <table className="data-table">
                        <thead>
                          <tr>
                            <th>ID job</th>
                            <th>Thao tác</th>
                            <th>Trạng thái</th>
                            <th className="n">Lần thử</th>
                            <th>Chi tiết lỗi</th>
                            <th className="n">Thời gian tạo</th>
                          </tr>
                        </thead>
                        <tbody>
                          {jobs.map((job) => {
                            const badge = jobStatusLabel(job.status);
                            return (
                              <tr key={job.id}>
                                <td className="mono">{job.id}</td>
                                <td>{databaseBackupJobLabel(job.operation) ?? (job.operation === 'delete' ? 'Xóa (delete)' : 'Đồng bộ (apply)')}</td>
                                <td>
                                  <StatusPill text={badge.text} tone={badge.tone} />
                                </td>
                                <td className="n">{job.attempts}</td>
                                <td className="cell-sub">{job.error || '-'}</td>
                                <td className="n">{formatDateTime(job.created_at)}</td>
                              </tr>
                            );
                          })}
                        </tbody>
                      </table>
                    </div>

                    <ul className="mobile-card-list" aria-label="Lịch sử job">
                      {jobs.map((job) => {
                        const badge = jobStatusLabel(job.status);
                        return (
                          <li key={job.id} className="mobile-row-card">
                            <div className="mobile-row-top">
                              <span className="mono cell-primary">{job.id}</span>
                              <StatusPill text={badge.text} tone={badge.tone} />
                            </div>
                            <div className="mobile-row-meta">
                              <span>{databaseBackupJobLabel(job.operation) ?? (job.operation === 'delete' ? 'Xóa' : 'Đồng bộ')}</span>
                              <span>Lần thử: {job.attempts}</span>
                              <span>{formatDateTime(job.created_at)}</span>
                            </div>
                            {job.error ? (
                              <div className="field-error">{job.error}</div>
                            ) : null}
                          </li>
                        );
                      })}
                    </ul>
                  </>
                ) : null}
              </section>
            </>
          ) : null}
          </section>
        </>
      ) : null}

      <ConfirmDeleteDialog
        account={deleteDialogOpen ? account : null}
        submitting={mutating === 'delete'}
        onConfirm={() => void handleConfirmDelete()}
        onCancel={() => setDeleteDialogOpen(false)}
      />
    </div>
  );
}
