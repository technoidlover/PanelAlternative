import { AdminModifyAccountPage } from './pages/AdminModifyAccountPage';
import { AdminPackageClonePage } from './pages/AdminPackageClonePage';
import { AdminDatabasesPage } from './pages/AdminDatabasesPage';
import { AdminExtensionsPage } from './pages/AdminExtensionsPage';
import { AdminDeveloperPage } from './pages/AdminDeveloperPage';
import type { AdminDatabaseSection } from './utils/adminDatabaseWorkspace';
import { AdminCSRPage } from './pages/AdminCSRPage';
import { AdminBackupRunPage } from './pages/AdminBackupRunPage';
import { AdminFileBackupsPage } from './pages/AdminFileBackupsPage';
import { AdminSystemPage } from './pages/AdminSystemPage';
import type { AdminSystemKind } from './api/adminSystemTypes';
import { useCallback, useEffect, useState } from 'react';
import { createOnceBootResolver, takeBootFragmentToken } from './api/authToken';
import { api, ApiError, hasScope } from './api/client';
import type {
  Account,
  BrowserSession,
  HealthResponse,
  Job,
  Plan,
  PlanEnforcement,
  ServerStatus,
} from './api/types';
import { JobTrackerBanner } from './components/JobTrackerBanner';
import { ShellLayout, type NavItem } from './components/ShellLayout';
import { useJobPoller } from './hooks/useJobPoller';
import { AccountDetailPage, type AccountTool } from './pages/AccountDetailPage';
import { AccountsPage } from './pages/AccountsPage';
import { LoginView } from './pages/LoginView';
import { PlansPage } from './pages/PlansPage';
import { SessionPage } from './pages/SessionPage';
import { UserPortalPage } from './pages/UserPortalPage';
import { WhmHomePage } from './pages/WhmHomePage';
import { whmTools, type WhmTool } from './utils/whm';
import { ServerStatusPage } from './pages/ServerStatusPage';
import { AdminDiagnosticsPage } from './pages/AdminDiagnosticsPage';
import { AdminJobsPage } from './pages/AdminJobsPage';
import { AdminKeysPage } from './pages/AdminKeysPage';
import { AdminAccountActionsPage, type AdminAccountAction } from './pages/AdminAccountActionsPage';
import { AdminPackageActionsPage, type AdminPackageAction } from './pages/AdminPackageActionsPage';
import { AdminAccountSettingsPage } from './pages/AdminAccountSettingsPage';
import { AdminFeatureManagerPage } from './pages/AdminFeatureManagerPage';
import { AdminServicesPage } from './pages/AdminServicesPage';
import { AdminBulkAccountsPage } from './pages/AdminBulkAccountsPage';
import { AdminDNSPage } from './pages/AdminDNSPage';
import { AdminInventoryPage } from './pages/AdminInventoryPage';
import type { AdminInventoryKind } from './api/adminInventoryTypes';
import type { AdminAccountSettingsTool } from './utils/adminAccountSettings';
import { hostingTools, type HostingTool } from './utils/tools';
import { FileNavigationProvider, useFileNavigation } from './components/FileNavigationGuard';

type AdminTab = 'tools' | 'accounts' | 'plans' | 'server' | 'session' | 'diagnostics' | 'queue' | 'keys' | 'account-action' | 'package-clone' | 'modify-account' | 'package-action' | 'account-settings' | 'feature-manager' | 'service-manager' | 'inventory' | 'bulk-accounts' | 'dns' | 'system-inspection' | 'backup-run' | 'file-backups' | 'tls-csr' | 'admin-databases' | 'extensions' | 'developer-api';
type UserTab = 'hosting' | 'session';

// Extract and scrub #login_token=... from the URL before React mounts or sends requests.
const initialBootToken = takeBootFragmentToken();
const resolveBootOnce = createOnceBootResolver({
  bootToken: initialBootToken,
  getHealth: () => api.healthz(),
  exchangeToken: (token) => api.exchangeToken(token),
  getSession: () => api.getSession(),
});

export function App() {
  return <FileNavigationProvider><AppContent /></FileNavigationProvider>;
}

function AppContent() {
  const { allowNavigation, register } = useFileNavigation();
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [healthLoading, setHealthLoading] = useState(true);
  const [healthError, setHealthError] = useState<string | null>(null);

  const [session, setSession] = useState<BrowserSession | null>(null);
  const [sessionLoading, setSessionLoading] = useState(true);
  const [exchangingBootToken, setExchangingBootToken] = useState(Boolean(initialBootToken));
  const [bootExchangeError, setBootExchangeError] = useState<string | null>(null);
  const [loggingOut, setLoggingOut] = useState(false);
  const [logoutError, setLogoutError] = useState<string | null>(null);

  const [adminTab, setAdminTab] = useState<AdminTab>('tools');
  const [databaseSection, setDatabaseSection] = useState<AdminDatabaseSection>('databases');
  const [systemKind, setSystemKind] = useState<AdminSystemKind>('network');
  const [diagnosticKind, setDiagnosticKind] = useState<'services' | 'processes' | 'disks'>('services');
  const [userTab, setUserTab] = useState<UserTab>('hosting');
  const [userTool, setUserTool] = useState<HostingTool>('overview');
  const [selectedAccountId, setSelectedAccountId] = useState<string | null>(null);
  const [accountTool, setAccountTool] = useState<AccountTool>('overview');
  const [accountCreate, setAccountCreate] = useState(false);
  const [createFormRevision, setCreateFormRevision] = useState(0);
  const [adminAccountAction, setAdminAccountAction] = useState<AdminAccountAction>('change-plan');
  const [adminPackageAction, setAdminPackageAction] = useState<AdminPackageAction>('package-create');
  const [adminSettingsTool, setAdminSettingsTool] = useState<AdminAccountSettingsTool>('quota');
  const [inventoryKind, setInventoryKind] = useState<AdminInventoryKind>('aliases');
  const [accountFilter, setAccountFilter] = useState<'all' | 'suspended'>('all');
  const [selectedWhmTool, setSelectedWhmTool] = useState<string | null>(null);
  const [whmStatus, setWhmStatus] = useState<ServerStatus | null>(null);
  const [whmStatusError, setWhmStatusError] = useState<string | null>(null);
  const [whmStatusRetry, setWhmStatusRetry] = useState(0);

  const [accounts, setAccounts] = useState<Account[]>([]);
  const [accountsLoading, setAccountsLoading] = useState(false);
  const [accountsError, setAccountsError] = useState<string | null>(null);
  const [accountsRequestId, setAccountsRequestId] = useState<string | null>(null);

  const [plans, setPlans] = useState<Plan[]>([]);
  const [enforcement, setEnforcement] = useState<PlanEnforcement | null>(null);
  const [plansLoading, setPlansLoading] = useState(false);
  const [plansError, setPlansError] = useState<string | null>(null);
  const [plansRequestId, setPlansRequestId] = useState<string | null>(null);

  const [detailRefreshTick, setDetailRefreshTick] = useState(0);
  const [userRuntimeRefreshError, setUserRuntimeRefreshError] = useState(false);

  useEffect(() => {
    const openLoginLink = () => {
      if (!new URLSearchParams(window.location.hash.slice(1)).has('login_token')) return;
      if (!allowNavigation()) {
        window.history.replaceState(null, '', window.location.pathname + window.location.search);
        return;
      }
      // Same-document links must re-enter the single-use boot exchange.
      window.location.reload();
    };
    window.addEventListener('hashchange', openLoginLink);
    return () => window.removeEventListener('hashchange', openLoginLink);
  }, [allowNavigation]);

  const loadAccounts = useCallback(async (signal?: AbortSignal) => {
    setAccountsLoading(true);
    setAccountsError(null);
    setAccountsRequestId(null);
    try {
      const res = await api.listAccounts(signal);
      setAccounts(res.data ?? []);
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return;
      if (err instanceof ApiError) {
        setAccountsError(`${err.message} (${err.code})`);
        setAccountsRequestId(err.requestId || null);
      } else {
        setAccountsError('Không thể tải danh sách tài khoản hosting.');
      }
    } finally {
      setAccountsLoading(false);
    }
  }, []);

  const loadPlans = useCallback(async (signal?: AbortSignal) => {
    setPlansLoading(true);
    setPlansError(null);
    setPlansRequestId(null);
    try {
      const res = await api.listPlans(signal);
      setPlans(res.data ?? []);
      setEnforcement(res.enforcement ?? null);
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') return;
      if (err instanceof ApiError) {
        setPlansError(`${err.message} (${err.code})`);
        setPlansRequestId(err.requestId || null);
      } else {
        setPlansError('Không thể tải danh sách gói hosting.');
      }
    } finally {
      setPlansLoading(false);
    }
  }, []);

  const handleJobSettled = useCallback(
    (job: Job) => {
      if (session?.role === 'user') {
        if (job.account_id === session.hosting?.id) {
          void api.getAccount(job.account_id).then(account => {
            setUserRuntimeRefreshError(false);
            setSession(previous => previous?.role === 'user' && previous.hosting?.id === account.id ? { ...previous, hosting: account } : previous);
          }).catch(() => setUserRuntimeRefreshError(true));
        }
        return;
      }
      void loadAccounts();
      setDetailRefreshTick((t) => t + 1);
    },
    [loadAccounts, session?.role, session?.hosting?.id],
  );

  const { trackedJobs, trackJob, dismissJob, clearAll } = useJobPoller(handleJobSettled);

  useEffect(() => {
    setWhmStatus(null); setWhmStatusError(null);
    if (session?.role !== 'admin' || !hasScope(session.scopes, 'server.read')) return;
    const ctrl = new AbortController();
    api.getServerStatus(ctrl.signal).then(value => { if (!ctrl.signal.aborted) setWhmStatus(value); })
      .catch(() => { if (!ctrl.signal.aborted) setWhmStatusError('Server status unavailable'); });
    return () => ctrl.abort();
  }, [session?.role, session?.scopes.join(','), whmStatusRetry]);

  const loadHealth = useCallback(async () => {
    setHealthLoading(true);
    setHealthError(null);
    try {
      const h = await api.healthz();
      setHealth(h);
    } catch (err) {
      if (err instanceof ApiError) {
        setHealthError(`${err.message} (${err.code})`);
      } else {
        setHealthError('Không kết nối được tới API /healthz.');
      }
    } finally {
      setHealthLoading(false);
    }
  }, []);

  useEffect(() => {
    let mounted = true;
    void resolveBootOnce().then((res) => {
      if (!mounted) return;
      setHealth(res.health);
      setHealthError(res.healthError);
      setHealthLoading(false);
      setBootExchangeError(res.bootExchangeError);
      setExchangingBootToken(false);
      setSession(res.session);
      setSessionLoading(false);
    });
    return () => {
      mounted = false;
    };
  }, []);

  useEffect(() => {
    if (!session || session.role !== 'admin') return;
    const ctrl = new AbortController();
    if (hasScope(session.scopes, 'hosting.read')) {
      void loadAccounts(ctrl.signal);
    }
    if (hasScope(session.scopes, 'plans.read')) {
      void loadPlans(ctrl.signal);
    }
    return () => ctrl.abort();
  }, [session, loadAccounts, loadPlans]);

  const clearLocalSession = () => {
    clearAll();
    setSession(null);
    setAccounts([]);
    setPlans([]);
    setEnforcement(null);
    setSelectedAccountId(null);
    setAdminTab('tools');
    setUserTab('hosting');
    setUserTool('overview');
    setLoggingOut(false);
    setLogoutError(null);
    setBootExchangeError(null);
  };

  const handleLogout = async () => {
    if (!session || !allowNavigation()) return;
    setLoggingOut(true);
    setLogoutError(null);
    try {
      await api.logout(session.csrf_token);
    } catch (err) {
      // Only clear local UI state when logout succeeds (204) or session is already invalid (401).
      if (!(err instanceof ApiError && err.status === 401)) {
        const msg =
          err instanceof ApiError
            ? `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`
            : 'Không thể kết nối tới máy chủ để đăng xuất.';
        setLogoutError(msg);
        setLoggingOut(false);
        return;
      }
    }

    clearLocalSession();
  };

  if (sessionLoading || exchangingBootToken) {
    return (
      <div className="auth-wrap">
        <main id="main-content" className="auth-sheet" tabIndex={-1}>
          <div className="brand-row" style={{ padding: 0 }}>
            <div className="brand-text">
              <div className="brand-name">Hosting Native</div>
              <div className="brand-sub">Bảng điều khiển hosting</div>
            </div>
          </div>
          <h1>Đang kiểm tra phiên đăng nhập</h1>
          <p className="page-sub">
            {exchangingBootToken
              ? 'Đang xác thực liên kết đăng nhập một lần...'
              : 'Đang kiểm tra phiên làm việc hiện tại...'}
          </p>
        </main>
      </div>
    );
  }

  if (!session) {
    return (
      <LoginView
        health={health}
        healthError={healthError}
        healthLoading={healthLoading}
        exchangingBootToken={exchangingBootToken}
        bootExchangeError={bootExchangeError}
        onRetryHealth={() => void loadHealth()}
        onAuthenticated={(newSession) => {
          setBootExchangeError(null);
          setLogoutError(null);
          setSession(newSession);
        }}
      />
    );
  }

  const activePollCount = trackedJobs.filter(
    (j) => !j.job || j.job.status === 'queued' || j.job.status === 'running',
  ).length;

  const logoutBanner = logoutError ? (
    <div className="banner error" role="alert">
      <div className="banner-body">
        <div className="banner-title">Không thể đăng xuất khỏi phiên</div>
        <div className="banner-meta">
          {logoutError}. Phiên hiện tại vẫn được giữ để tránh mất trạng thái làm việc.
        </div>
      </div>
      <div className="header-actions">
        <button
          type="button"
          className="btn btn-sm"
          onClick={() => void handleLogout()}
          disabled={loggingOut}
        >
          Thử lại đăng xuất
        </button>
        <button
          type="button"
          className="btn btn-sm"
          onClick={() => setLogoutError(null)}
          disabled={loggingOut}
        >
          Đóng
        </button>
      </div>
    </div>
  ) : null;

  if (session.role === 'user') {
    const selectTool = (tool: HostingTool) => {
      if (userTab === 'hosting' && userTool === tool) return;
      if (!allowNavigation()) return;
      setUserTab('hosting');
      setUserTool(tool);
    };
    const allowedTools = hostingTools(session.scopes, session.features);
    const userNav: NavItem[] = [
      { id: 'hosting', label: 'Trang chủ', icon: 'tools' },
      ...allowedTools.filter(tool => ['runtime', 'mailboxes', 'files', 'databases', 'domains', 'dns', 'security', 'usage'].includes(tool.id)).map(tool => ({ id: tool.id, label: tool.label, icon: tool.icon })),
      { id: 'session', label: 'Mật khẩu & bảo mật', icon: 'session' },
    ];
    return (
      <ShellLayout
        role="user"
        scopes={session.scopes}
        accountLabel={session.hosting?.username}
        searchEntries={hostingTools(session.scopes, session.features).map(tool => ({
          id: tool.id, label: tool.label, category: tool.category, keywords: tool.keywords.join(' '),
          onSelect: () => selectTool(tool.id),
        }))}
        navItems={userNav}
        activeNav={userTab === 'hosting' && userTool !== 'overview' ? userTool : userTab}
        onSelectNav={(id) => {
          if (id === 'hosting') { selectTool('overview'); return; }
          if (allowedTools.some(tool => tool.id === id)) { selectTool(id as HostingTool); return; }
          if (id !== userTab && allowNavigation()) setUserTab(id as UserTab);
        }}
        onLogout={() => void handleLogout()}
        loggingOut={loggingOut}
        activePollCount={activePollCount}
      >
        {logoutBanner}
        <JobTrackerBanner jobs={trackedJobs} onDismiss={dismissJob} />
        {userRuntimeRefreshError ? <div className="banner warn" role="status"><div className="banner-body">Đã nhận trạng thái tác vụ nhưng chưa tải lại được cấu hình hosting. Bấm Làm mới trong trang hosting để kiểm tra trước khi gửi thay đổi khác.</div></div> : null}
        {userTab === 'hosting' ? (
          <UserPortalPage features={session.features}
            activeTool={userTool}
            onSelectTool={selectTool}
            scopes={session.scopes}
            csrfToken={session.csrf_token}
            initialHosting={session.hosting}
            runtimeBusy={trackedJobs.some(job => job.accountId === session.hosting?.id && (!job.job || job.job.status === 'queued' || job.job.status === 'running'))}
            onJobAccepted={trackJob}
            onHostingUpdated={(acc) =>
              { setUserRuntimeRefreshError(false); setSession((prev) => (prev ? { ...prev, hosting: acc } : prev)); }
            }
          />
        ) : (
          <SessionPage
            session={session}
            onSessionCleared={clearLocalSession}
            onLogout={() => void handleLogout()}
            loggingOut={loggingOut}
          />
        )}
      </ShellLayout>
    );
  }

  const canReadHosting = hasScope(session.scopes, 'hosting.read');
  const canReadPlans = hasScope(session.scopes, 'plans.read');

  const tools = whmTools(session.scopes);
  const adminNav: NavItem[] = [{ id: 'tools', label: 'Home' },
    ...tools.map(tool => ({ id: tool.id, label: tool.label, group: tool.group, disabled: !tool.action, description: tool.note })),
    { id: 'session', label: 'Mật khẩu & bảo mật', group: 'Preferences' }];
  const resolvedAdminTab: AdminTab = adminTab;
  const selectAdminTab = (id: AdminTab, accountId: string | null = null, tool: AccountTool = 'overview', create = false) => {
    if (!allowNavigation()) return;
    setSelectedWhmTool(null); setAccountFilter('all');
    setAdminTab(id); setSelectedAccountId(accountId); setAccountTool(tool); setAccountCreate(create);
  };
  const openWhmTool = (tool: WhmTool) => {
    if (!tool.action || !allowNavigation()) return;
    setSelectedWhmTool(tool.id); setSelectedAccountId(null); setAccountCreate(false); setAccountFilter('all');
    switch (tool.action) {
      case 'databases': setDatabaseSection(tool.label.includes('User') ? 'users' : 'databases'); setAdminTab('admin-databases'); break;
      case 'extensions': setAdminTab('extensions'); break;
      case 'developer-api': setAdminTab('developer-api'); break;
      case 'tls-csr': setAdminTab('tls-csr'); break;
      case 'backup-run': setAdminTab('backup-run'); break;
      case 'file-backups': setAdminTab('file-backups'); break;
      case 'system-network': case 'system-time': case 'system-software': case 'system-security': case 'system-certificates': setSystemKind(tool.action.slice(7) as AdminSystemKind); setAdminTab('system-inspection'); break;
      case 'accounts': setAdminTab('accounts'); setAccountTool('overview'); break;
      case 'suspended': setAdminTab('accounts'); setAccountTool('overview'); setAccountFilter('suspended'); break;
      case 'create': setAdminTab('accounts'); setAccountCreate(true); setCreateFormRevision(v => v + 1); setAccountTool('overview'); break;
      case 'plans': setAdminTab('plans'); break;
      case 'server': setAdminTab('server'); break;
      case 'feature-manager': setAdminTab('feature-manager'); break;
      case 'bulk-accounts': setAdminTab('bulk-accounts'); break;
      case 'dns': setAdminTab('dns'); break;
      case 'service-manager': setAdminTab('service-manager'); break;
      case 'inventory-aliases': setInventoryKind('aliases'); setAdminTab('inventory'); break;
      case 'inventory-domains': setInventoryKind('domains'); setAdminTab('inventory'); break;
      case 'inventory-over-quota': setInventoryKind('over-quota'); setAdminTab('inventory'); break;
      case 'services': case 'processes': case 'disks': setDiagnosticKind(tool.action); setAdminTab('diagnostics'); break;
      case 'queue': setAdminTab('queue'); break;
      case 'keys': setAdminTab('keys'); break;
      case 'change-plan': case 'suspension': case 'terminate': setAdminAccountAction(tool.action); setAdminTab('account-action'); break;
      case 'package-create': case 'package-edit': case 'package-delete': setAdminPackageAction(tool.action); setAdminTab('package-action'); break;
      case 'settings-quota': setAdminSettingsTool('quota'); setAdminTab('account-settings'); break;
      case 'settings-password': setAdminSettingsTool('password'); setAdminTab('account-settings'); break;
      case 'settings-contact': setAdminTab('modify-account'); break;
      default: setAdminTab('accounts'); setAccountTool(tool.action); break;
    }
  };
  const adminSearch = tools.map(tool => ({ id: tool.id, label: tool.label, category: tool.group,
    keywords: tool.note, disabled: !tool.action, description: tool.note, onSelect: () => openWhmTool(tool) }));
  if (canReadHosting) adminSearch.push(...accounts.filter(account => account.lifecycle !== 'deleted').map(account => ({
    id: account.id, label: account.username, category: 'Accounts', keywords: `${account.hostname} ${account.email}`,
    disabled: false, description: account.hostname, onSelect: () => selectAdminTab('accounts', account.id),
  })));

  return (
    <ShellLayout
      role="admin"
      scopes={session.scopes}
      accountLabel={session.admin?.username ?? 'Quản trị viên'}
      searchEntries={adminSearch}
      navItems={adminNav}
      serverStatus={whmStatus}
      activeNav={selectedWhmTool ?? resolvedAdminTab}
      onSelectNav={(id) => {
        const tool=tools.find(tool => tool.id === id);
        if (tool) openWhmTool(tool); else selectAdminTab(id as AdminTab);
      }}
      onLogout={() => void handleLogout()}
      loggingOut={loggingOut}
      activePollCount={activePollCount}
    >
      {logoutBanner}
      <JobTrackerBanner
        jobs={trackedJobs}
        onDismiss={dismissJob}
        onOpenAccount={(aid) => {
          if (!allowNavigation()) return;
          setAdminTab('accounts');
          setSelectedAccountId(aid);
        }}
      />

      {resolvedAdminTab !== 'tools' ? <nav className="header-actions" aria-label="WHM breadcrumb"><button type="button" className="btn btn-sm" onClick={() => selectAdminTab('tools')}>Home</button><span aria-hidden="true">/</span><span>{selectedWhmTool ? tools.find(tool => tool.id === selectedWhmTool)?.label : 'Account Management'}</span></nav> : null}
      {selectedWhmTool && ['overview','security','databases','runtime'].includes(tools.find(tool => tool.id === selectedWhmTool)?.action ?? '') && !selectedAccountId ? <p className="section-desc" role="status">Chọn tài khoản hosting bên dưới để tiếp tục với công cụ này.</p> : null}
      {resolvedAdminTab === 'tools' ? <WhmHomePage tools={tools} status={whmStatus} error={whmStatusError} onRefresh={() => setWhmStatusRetry(value => value + 1)} onOpen={openWhmTool} /> : null}

      {resolvedAdminTab === 'system-inspection' && hasScope(session.scopes,'server.read') ? <AdminSystemPage key={systemKind} kind={systemKind} scopes={session.scopes} onSelectKind={setSystemKind}/> : null}
      {resolvedAdminTab === 'backup-run' && hasScope(session.scopes,'hosting.read') ? <AdminBackupRunPage csrfToken={session.csrf_token} scopes={session.scopes}/> : null}
      {resolvedAdminTab === 'file-backups' && hasScope(session.scopes,'hosting.read') ? <AdminFileBackupsPage csrfToken={session.csrf_token} scopes={session.scopes}/> : null}
      {resolvedAdminTab === 'tls-csr' && hasScope(session.scopes,'ssl.manage') ? <AdminCSRPage csrfToken={session.csrf_token} scopes={session.scopes}/> : null}
      {resolvedAdminTab === 'admin-databases' && canReadHosting ? <AdminDatabasesPage csrfToken={session.csrf_token} scopes={session.scopes} initialSection={databaseSection} onChanged={()=>void loadAccounts()}/> : null}
      {resolvedAdminTab === 'extensions' && hasScope(session.scopes,'plugins.read') ? <><button className="btn btn-sm" disabled={!hasScope(session.scopes,'server.read')} onClick={()=>{if(allowNavigation())setAdminTab('developer-api')}}>Developer API / OpenAPI</button><AdminExtensionsPage csrfToken={session.csrf_token} scopes={session.scopes}/></> : null}
      {resolvedAdminTab === 'developer-api' && hasScope(session.scopes,'server.read') ? <AdminDeveloperPage scopes={session.scopes}/> : null}
      {resolvedAdminTab === 'server' && hasScope(session.scopes, 'server.read') ? <ServerStatusPage /> : null}
      {resolvedAdminTab === 'feature-manager' && hasScope(session.scopes, 'features.manage') ? <AdminFeatureManagerPage csrfToken={session.csrf_token} scopes={session.scopes} onChanged={() => void loadPlans()} /> : null}
      {resolvedAdminTab === 'bulk-accounts' && canReadHosting && canReadPlans && hasScope(session.scopes,'hosting.change_plan') ? <AdminBulkAccountsPage csrfToken={session.csrf_token} scopes={session.scopes} onChanged={()=>void loadAccounts()}/> : null}
      {resolvedAdminTab === 'dns' && hasScope(session.scopes,'dns.read') ? <AdminDNSPage csrfToken={session.csrf_token} scopes={session.scopes}/> : null}
      {resolvedAdminTab === 'service-manager' && hasScope(session.scopes, 'server.read') ? <AdminServicesPage csrfToken={session.csrf_token} scopes={session.scopes} /> : null}
      {resolvedAdminTab === 'inventory' && canReadHosting ? <AdminInventoryPage key={inventoryKind} kind={inventoryKind} onOpenAccount={aid => selectAdminTab('accounts', aid)} /> : null}
      {resolvedAdminTab === 'diagnostics' && hasScope(session.scopes, 'server.read') ? <AdminDiagnosticsPage key={diagnosticKind} kind={diagnosticKind} csrfToken={session.csrf_token} scopes={session.scopes} /> : null}
      {resolvedAdminTab === 'queue' && hasScope(session.scopes, 'server.read') ? <AdminJobsPage /> : null}
      {resolvedAdminTab === 'keys' && hasScope(session.scopes, 'keys.manage') ? <AdminKeysPage csrfToken={session.csrf_token} scopes={session.scopes} /> : null}
      {resolvedAdminTab === 'account-action' && canReadHosting ? <AdminAccountActionsPage key={adminAccountAction} action={adminAccountAction} plans={plans} scopes={session.scopes} csrfToken={session.csrf_token} onJobAccepted={(jobId, aid, label) => trackJob(jobId, aid, label)} onCompleted={() => void loadAccounts()} /> : null}
      {resolvedAdminTab === 'modify-account' && canReadHosting ? <AdminModifyAccountPage csrfToken={session.csrf_token} scopes={session.scopes} onChanged={() => void loadAccounts()}/> : null}
      {resolvedAdminTab === 'package-clone' && canReadPlans ? <><button className="btn" onClick={() => selectAdminTab('plans')}>Danh sách gói</button><AdminPackageClonePage csrfToken={session.csrf_token} scopes={session.scopes} onChanged={() => void loadPlans()}/></> : null}
      {resolvedAdminTab === 'package-action' && canReadPlans && hasScope(session.scopes,'plans.manage') ? <button className="btn" onClick={() => selectAdminTab('package-clone')}>Sao chép gói</button> : null}
      {resolvedAdminTab === 'package-action' && canReadPlans && hasScope(session.scopes, 'plans.manage') ? <AdminPackageActionsPage key={adminPackageAction} action={adminPackageAction} scopes={session.scopes} csrfToken={session.csrf_token} onChanged={() => void loadPlans()} /> : null}
      {resolvedAdminTab === 'account-settings' && canReadHosting ? <AdminAccountSettingsPage key={adminSettingsTool} tool={adminSettingsTool} scopes={session.scopes} csrfToken={session.csrf_token} onChanged={() => void loadAccounts()} /> : null}

      {resolvedAdminTab === 'accounts' && canReadHosting ? (
        selectedAccountId ? (
          <AccountDetailPage
            key={selectedAccountId}
            accountId={selectedAccountId}
            initialTool={accountTool}
            plans={plans}
            scopes={session.scopes}
            csrfToken={session.csrf_token}
            hasActivePolledJob={trackedJobs.some(
              (j) =>
                j.accountId === selectedAccountId &&
                (!j.job || j.job.status === 'queued' || j.job.status === 'running'),
            )}
            refreshSignal={detailRefreshTick}
            onBack={() => setSelectedAccountId(null)}
            onJobAccepted={(jobId, aid, label) => trackJob(jobId, aid, label)}
            onContactUpdated={() => void loadAccounts()}
          />
        ) : (
          <AccountsPage
            key={accountCreate ? `create-account-${createFormRevision}` : `list-accounts-${accountFilter}`}
            registerNavigationGuard={register}
            initialFilter={accountFilter}
            initialCreate={accountCreate}
            accounts={accounts}
            accountsLoading={accountsLoading}
            accountsError={accountsError}
            accountsRequestId={accountsRequestId}
            plans={plans}
            scopes={session.scopes}
            csrfToken={session.csrf_token}
            onRefresh={() => void loadAccounts()}
            onSelectAccount={(aid) => { if (allowNavigation()) { setAccountTool('overview'); setSelectedAccountId(aid); } }}
            onJobAccepted={(jobId, aid, label) => trackJob(jobId, aid, label)}
          />
        )
      ) : null}

      {resolvedAdminTab === 'plans' && canReadPlans && hasScope(session.scopes,'plans.manage') ? <button className="btn" onClick={() => selectAdminTab('package-clone')}>Sao chép gói</button> : null}
      {resolvedAdminTab === 'plans' && canReadPlans ? (
        <PlansPage
          scopes={session.scopes}
          csrfToken={session.csrf_token}
          onSaved={(plan) => {
            setPlans(current => [...current.filter(p => p.name !== plan.name), plan].sort((a, b) => a.name.localeCompare(b.name)));
            void loadPlans();
          }}
          plans={plans}
          enforcement={enforcement}
          loading={plansLoading}
          error={plansError}
          requestId={plansRequestId}
          onRefresh={() => void loadPlans()}
        />
      ) : null}

      {resolvedAdminTab === 'session' ? (
        <SessionPage
          session={session}
          onSessionCleared={clearLocalSession}
          onLogout={() => void handleLogout()}
          loggingOut={loggingOut}
        />
      ) : null}
    </ShellLayout>
  );
}
