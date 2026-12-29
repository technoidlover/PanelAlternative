import { useCallback, useEffect, useState } from 'react';
import { api, ApiError } from '../api/client';
import type { Account, TenantFeatures } from '../api/types';
import { StatusPill } from '../components/StatusPill';
import { RuntimeManager } from '../components/RuntimeManager';
import { UserDatabaseWorkspace } from '../components/UserDatabaseWorkspace';
import { useJobPoller } from '../hooks/useJobPoller';
import { DomainsSection } from '../components/DomainsSection';
import { DNSLookupSection } from '../components/DNSLookupSection';
import { MailDomainsSection } from '../components/MailDomainsSection';
import { MailboxesSection } from '../components/MailboxesSection';
import { FilesSection } from '../components/FilesSection';
import { SFTPSection } from '../components/SFTPSection';
import { UsageSection } from '../components/UsageSection';
import { accountRestriction, HostingOverview } from '../components/HostingOverview';
import { hostingTools, type HostingTool } from '../utils/tools';
import { formatBytes, lifecycleLabel } from '../utils/format';

export type { HostingTool } from '../utils/tools';

interface UserPortalPageProps {
  initialHosting: Account | undefined;
  activeTool?: HostingTool;
  onSelectTool?: (tool: HostingTool) => void;
  scopes?: string[];
  features?: TenantFeatures;
  csrfToken?: string;
  onHostingUpdated: (account: Account) => void;
  runtimeBusy?: boolean;
  onJobAccepted?: (jobId: string, accountId: string, label: string) => void;
}

function PlanSnapshot({ hosting }: { hosting: Account }) {
  return (
    <section className="card" aria-label="Thông số gói và giới hạn hiện tại">
      <div className="card-head">
        <h2>Gói và giới hạn hiện tại</h2>
        <StatusPill text="Chỉ đọc" tone="neu" />
      </div>
      <details className="tool-help"><summary>Phạm vi giới hạn</summary><p className="section-desc">
        Gói đang gán cho tài khoản là <span className="mono">{hosting.plan_name}{hosting.plan_version == null ? '' : ` v${hosting.plan_version}`}</span>.
        Giới hạn dưới đây thuộc phiên bản đã gán, được giữ nguyên khi danh mục có phiên bản mới.
      </p>
      <p className="section-desc">Giới hạn cấu hình theo gói, không phải mức sử dụng thực tế.</p></details>
      <dl className="kv-list">
        {hosting.plan ? <>
          <div className="kv-row"><dt className="kv-key">CPU</dt><dd className="kv-val">{hosting.plan.cpu_percent}%</dd></div>
          <div className="kv-row"><dt className="kv-key">RAM tối đa</dt><dd className="kv-val">{formatBytes(hosting.plan.memory_bytes)}</dd></div>
          <div className="kv-row"><dt className="kv-key">Tasks tối đa</dt><dd className="kv-val">{hosting.plan.tasks_max}</dd></div>
          <div className="kv-row"><dt className="kv-key">Đĩa theo gói</dt><dd className="kv-val">{formatBytes(hosting.plan.disk_bytes)}</dd></div>
          <div className="kv-row"><dt className="kv-key">Tệp và thư mục theo gói</dt><dd className="kv-val">{hosting.plan.inodes.toLocaleString('vi-VN')}</dd></div>
        </> : <div className="kv-row"><dt className="kv-key">Giới hạn gói</dt><dd className="kv-val">Không có dữ liệu phiên bản đã gán. Hãy làm mới tài khoản.</dd></div>}
        <div className="kv-row">
          <dt className="kv-key">CPU của website tĩnh</dt>
          <dd className="kv-val">Website tĩnh dùng máy chủ web chung, chưa đo CPU riêng cho tài khoản</dd>
        </div>
      </dl>
    </section>
  );
}

export function UserPortalPage({
  initialHosting,
  activeTool = 'overview',
  onSelectTool,
  scopes = [],
  features,
  csrfToken = '',
  onHostingUpdated,
  runtimeBusy = false,
  onJobAccepted,
}: UserPortalPageProps) {
  const [hosting, setHosting] = useState<Account | undefined>(initialHosting);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [databaseRefresh, setDatabaseRefresh] = useState(0);
  const [databaseSubmitting, setDatabaseSubmitting] = useState(false);
  const databaseJobs = useJobPoller(() => { setDatabaseRefresh(value => value + 1); });
  const databaseBusy = databaseSubmitting || databaseJobs.trackedJobs.some(entry => entry.job?.status !== 'succeeded' && entry.job?.status !== 'failed');
  useEffect(() => { databaseJobs.clearAll(); setDatabaseSubmitting(false); }, [initialHosting?.id, databaseJobs.clearAll]);
  const acceptDatabaseJob = (jobId: string, accountId: string, label: string) => {
    databaseJobs.trackJob(jobId, accountId, label);
    onJobAccepted?.(jobId, accountId, label);
  };

  useEffect(() => {
    setHosting(initialHosting);
  }, [initialHosting]);

  const refreshHosting = useCallback(async () => {
    const id = hosting?.id ?? initialHosting?.id;
    if (!id) return;
    setLoading(true);
    setError(null);
    try {
      const latest = await api.getAccount(id);
      setHosting(latest);
      setDatabaseRefresh((value) => value + 1);
      onHostingUpdated(latest);
    } catch (err) {
      setError(
        err instanceof ApiError
          ? `${err.message} (${err.code}${err.requestId ? `, ${err.requestId}` : ''})`
          : 'Không thể cập nhật trạng thái hosting.',
      );
    } finally {
      setLoading(false);
    }
  }, [hosting?.id, initialHosting?.id, onHostingUpdated]);

  if (!hosting) {
    return (
      <>
        <div className="page-header">
          <div>
            <h1>Hosting của tôi</h1>
            <p className="page-sub">Không tìm thấy thông tin tài khoản hosting gắn với phiên này.</p>
          </div>
        </div>
        <div className="empty-box">
          <div className="empty-title">Chưa có dữ liệu hosting</div>
          <p className="empty-desc">
            Phiên hiện tại không gắn với tài khoản hosting hợp lệ hoặc tài khoản đã bị xóa.
          </p>
        </div>
      </>
    );
  }

  const badge = lifecycleLabel(hosting.lifecycle, hosting.restrictions);
  const restrictions = hosting.restrictions ?? [];
  const selectedTool = hostingTools(scopes, features).find((tool) => tool.id === activeTool);

  return (
    <>
      <div className="page-header">
        <div>
          <div className="pill-list" style={{ alignItems: 'center' }}>
            <h1>{activeTool === 'overview' ? 'Hosting của tôi' : selectedTool?.label ?? 'Công cụ không khả dụng'}</h1>
            <StatusPill text={badge.text} tone={badge.tone} />
          </div>
          <p className="page-sub">
            {hosting.hostname} · {hosting.username}
          </p>
        </div>
        <div className="header-actions">
          <button
            type="button"
            className="btn"
            onClick={() => void refreshHosting()}
            disabled={loading}
          >
            {loading ? 'Đang tải...' : 'Làm mới'}
          </button>
        </div>
      </div>

      {error ? (
        <div className="banner error" role="alert">
          <div className="banner-body">
            <div className="banner-title">Không thể làm mới thông tin hosting</div>
            <div className="banner-meta">{error}</div>
          </div>
          <button type="button" className="btn btn-sm" onClick={() => void refreshHosting()}>
            Thử lại
          </button>
        </div>
      ) : null}

      {restrictions.length > 0 ? (
        <section className="banner warn" aria-label="Thông báo hạn chế tài khoản" role="status">
          <div className="banner-body">
            <div className="banner-title">
              Tài khoản đang có {restrictions.length} lý do hạn chế hoạt động
            </div>
            <div className="banner-meta">
              Website sẽ trả về 503 cho tới khi toàn bộ các hạn chế bên dưới được gỡ bỏ.
            </div>
          </div>
        </section>
      ) : null}

      <div className={activeTool === 'overview' ? 'hosting-portal-home' : 'tool-workspace'}>
        <div>
          {activeTool === 'overview' ? (
            <HostingOverview key={hosting.id} account={hosting} scopes={scopes} features={features} refreshSignal={databaseRefresh} onSelectTool={onSelectTool} />
          ) : (
            <>
              <nav className="header-actions" aria-label="Đường dẫn công cụ">
                <button type="button" className="btn btn-sm" disabled={!onSelectTool}
                  onClick={() => onSelectTool?.('overview')}>Tất cả công cụ</button>
                <span aria-hidden="true">/</span><span aria-current="page">{selectedTool?.label ?? 'Công cụ không khả dụng'}</span>
              </nav>
              {!selectedTool ? <p className="section-desc" role="status">Phiên hiện tại không có quyền truy cập công cụ này.</p> : <>
                {activeTool === 'usage' ? <UsageSection key={`usage-${hosting.id}`} account={hosting} scopes={scopes} refreshSignal={databaseRefresh} /> : null}
                {activeTool === 'sftp' ? <SFTPSection key={`sftp-${hosting.id}`} account={hosting} scopes={scopes} refreshSignal={databaseRefresh} /> : null}
                {activeTool === 'databases' ? <UserDatabaseWorkspace key={hosting.id} account={hosting} scopes={scopes} csrfToken={csrfToken} refreshSignal={databaseRefresh} busy={databaseBusy || runtimeBusy || loading} jobs={databaseJobs.trackedJobs} onBusyChange={setDatabaseSubmitting} onJobAccepted={acceptDatabaseJob} /> : null}
                {activeTool === 'domains' ? <DomainsSection key={`domains-${hosting.id}`} account={hosting} refreshSignal={databaseRefresh} /> : null}
                {activeTool === 'dns' ? <DNSLookupSection key={`dns-${hosting.id}`} account={hosting} scopes={scopes} /> : null}
                {activeTool === 'mail-domains' ? <MailDomainsSection key={`mail-domains-${hosting.id}`} account={hosting} scopes={scopes} refreshSignal={databaseRefresh} /> : null}
                {activeTool === 'mailboxes' ? <MailboxesSection key={`mailboxes-${hosting.id}`} account={hosting} scopes={scopes} refreshSignal={databaseRefresh} /> : null}
                {activeTool === 'files' ? <FilesSection key={`files-${hosting.id}`} account={hosting} scopes={scopes} csrfToken={csrfToken} busy={loading} refreshSignal={databaseRefresh} /> : null}
                {activeTool === 'runtime' ? <RuntimeManager key={hosting.id} account={hosting} scopes={scopes} csrfToken={csrfToken} busy={runtimeBusy || loading} onJobAccepted={onJobAccepted} /> : null}
                {activeTool === 'limits' ? <PlanSnapshot hosting={hosting} /> : null}
                {activeTool === 'security' ? <>
                  <section className="card" aria-label="Trạng thái hạn chế">
                    <div className="card-head">
                      <h2>Lý do tạm khóa / hạn chế</h2>
                    </div>
                    {restrictions.length === 0 ? (
                      <div className="empty-box" style={{ padding: '20px 14px' }}>
                        <div className="empty-title">Không có hạn chế nào</div>
                        <p className="empty-desc">
                          Tài khoản không có cờ khóa thanh toán, quản trị hay vượt gói.
                        </p>
                      </div>
                    ) : (
                      <div className="kv-list">
                        {restrictions.map((r) => {
                          const info = accountRestriction(r);
                          return (
                            <div key={r} className="restriction-row">
                              <div>
                                <div className="cell-primary">{info.title}</div>
                                <p className="cell-sub">{info.detail}</p>
                              </div>
                              <StatusPill text="Đang áp dụng" tone="warn" />
                            </div>
                          );
                        })}
                      </div>
                    )}
                  </section>
                  <section className="card" aria-label="Thông tin phiên truy cập">
                    <div className="card-head"><h2>Phiên truy cập</h2><StatusPill text="Chỉ đọc" tone="neu" /></div>
                    <dl className="kv-list">
                      <div className="kv-row"><dt className="kv-key">Tài khoản</dt><dd className="kv-val">{hosting.username}</dd></div>
                      <div className="kv-row"><dt className="kv-key">Trạng thái hosting</dt><dd className="kv-val">{badge.text}</dd></div>
                      <div className="kv-row"><dt className="kv-key">Quyền truy cập</dt><dd className="kv-val">Chỉ các công cụ được cấp quyền mới hiển thị trong danh mục.</dd></div>
                    </dl>
                  </section>
                </> : null}
              </>}
            </>
          )}
        </div>

      </div>
    </>
  );
}
