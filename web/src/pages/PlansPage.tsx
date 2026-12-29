import { useState } from 'react';
import type { Plan, PlanEnforcement } from '../api/types';
import { hasScope } from '../api/client';
import { PlanEditor, PlanHistory, type PlanEdit } from '../components/PlanManagement';
import { StatusPill } from '../components/StatusPill';
import { formatBytes } from '../utils/format';

interface PlansPageProps {
  plans: Plan[];
  enforcement: PlanEnforcement | null;
  loading: boolean;
  error: string | null;
  requestId: string | null;
  onRefresh: () => void;
  scopes?: string[];
  csrfToken?: string;
  onSaved?: (plan: Plan) => void;
}

function enforcementBadge(value: boolean | undefined): { text: string; tone: 'pos' | 'warn' | 'neu' } {
  if (value === true) return { text: 'Đang thực thi', tone: 'pos' };
  if (value === false) return { text: 'Chưa thực thi', tone: 'warn' };
  return { text: 'Không có dữ liệu', tone: 'neu' };
}

export function PlansPage({
  plans,
  enforcement,
  loading,
  error,
  requestId,
  onRefresh,
  scopes = [],
  csrfToken = '',
  onSaved,
}: PlansPageProps) {
  const [edit, setEdit] = useState<PlanEdit | null>(null);
  const [history, setHistory] = useState<string | null>(null);
  const [historyRevision, setHistoryRevision] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const canManage = hasScope(scopes, 'plans.manage');
  const planActions = (plan: Plan) => <div className="form-actions">
    <button type="button" className="btn btn-sm" onClick={() => setHistory(plan.name)} aria-label={`Lịch sử ${plan.name}`}>Lịch sử</button>
    {canManage ? <>
      <button type="button" className="btn btn-sm" disabled={loading || !!error || !!edit} onClick={() => { setNotice(null); setEdit({ kind: 'publish', plan }); }} aria-label={`Phiên bản mới ${plan.name}`}>Phiên bản mới</button>
      <button type="button" className="btn btn-sm" disabled={loading || !!error || !!edit} onClick={() => { setNotice(null); setEdit({ kind: 'status', plan }); }} aria-label={`${plan.active ? 'Ngừng cung cấp' : 'Kích hoạt lại'} ${plan.name}`}>{plan.active ? 'Ngừng cung cấp' : 'Kích hoạt lại'}</button>
    </> : null}
  </div>;
  const sliceBadge = enforcementBadge(enforcement?.runtime_slice_limits);
  const nginxCpuBadge = enforcementBadge(enforcement?.static_nginx_per_account_cpu);
  const diskQuotaBadge = enforcementBadge(enforcement?.filesystem_quota ?? enforcement?.disk_quota);

  return (
    <>
      <div className="page-header">
        <div>
          <h1>Gói hosting</h1>
          <p className="page-sub">
            Cấu hình tài nguyên từng gói và trạng thái thực thi thực tế từ backend.
          </p>
        </div>
        <div className="header-actions">
          {canManage ? <button type="button" className="btn btn-primary" disabled={loading || !!error || !!edit} onClick={() => { setNotice(null); setEdit({ kind: 'create' }); }}>Tạo gói</button> : null}
          <button
            type="button"
            className="btn"
            onClick={onRefresh}
            disabled={loading}
          >
            {loading ? 'Đang tải...' : 'Làm mới'}
          </button>
        </div>
      </div>

      {error ? (
        <div className="banner error" role="alert">
          <div className="banner-body">
            <div className="banner-title">Không thể tải danh sách gói hosting</div>
            <div className="banner-meta">
              {error}
              {requestId ? ` (Request: ${requestId})` : ''}
            </div>
          </div>
          <button type="button" className="btn btn-sm" onClick={onRefresh}>
            Thử lại
          </button>
        </div>
      ) : null}

      {notice ? <div className="banner" role="status">{notice}</div> : null}
      {edit && canManage ? <PlanEditor edit={edit} csrfToken={csrfToken} onClose={() => setEdit(null)}
        onConflict={onRefresh} onSaved={plan => {
          setEdit(null);
          setNotice(`Đã lưu gói ${plan.name} v${plan.version}: ${plan.active ? 'đang cung cấp' : 'ngừng cung cấp'}. Tài khoản hiện có giữ phiên bản đã gán.`);
          setHistoryRevision(v => v + 1);
          if (onSaved) onSaved(plan); else onRefresh();
        }} /> : null}
      {history ? <PlanHistory key={`${history}-${historyRevision}`} name={history} onClose={() => setHistory(null)} /> : null}

      <section className="card" aria-label="Bảng giới hạn gói hosting">
        <div className="card-head">
          <h2>Giới hạn cấu hình theo gói</h2>
          <span className="field-hint">{plans.length} gói · {plans.filter(p => p.active).length} đang cung cấp</span>
        </div>

        {loading && plans.length === 0 ? (
          <div className="loading-rows" aria-label="Đang tải gói hosting">
            {[1, 2].map((idx) => (
              <div key={idx} className="loading-row">
                <div className="loading-bar" />
                <div className="loading-bar" />
                <div className="loading-bar" />
                <div className="loading-bar" />
              </div>
            ))}
          </div>
        ) : null}

        {!loading && !error && plans.length === 0 ? (
          <div className="empty-box">
            <div className="empty-title">Chưa có gói hosting nào</div>
            <p className="empty-desc">
              Cơ sở dữ liệu hiện chưa có gói hosting nào được cấu hình.
            </p>
          </div>
        ) : null}

        {plans.length > 0 ? (
          <>
            <div className="table-wrap desktop-table-wrap plans-catalog-table">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Tên gói</th>
                    <th className="n">Phiên bản</th>
                    <th className="n">CPU (%)</th>
                    <th className="n">RAM tối đa</th>
                    <th className="n">Tasks tối đa</th>
                    <th className="n">Đĩa</th>
                    <th className="n">Inode</th>
                    <th>Danh mục</th>
                    <th>Thao tác</th>
                  </tr>
                </thead>
                <tbody>
                  {plans.map((p) => (
                    <tr key={p.name}>
                      <td className="cell-primary mono">{p.name}</td>
                      <td className="n">v{p.version}</td>
                      <td className="n">{p.cpu_percent}%</td>
                      <td className="n">{formatBytes(p.memory_bytes)}</td>
                      <td className="n">{p.tasks_max}</td>
                      <td className="n">{formatBytes(p.disk_bytes)}</td>
                      <td className="n">{p.inodes?.toLocaleString('vi-VN') ?? '-'}</td>
                      <td>{p.active ? 'Đang cung cấp' : 'Ngừng cung cấp'}</td>
                      <td>{planActions(p)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <ul className="mobile-card-list plans-catalog-cards" aria-label="Danh sách gói hosting">
              {plans.map((p) => (
                <li key={p.name} className="mobile-row-card">
                  <div className="mobile-row-top">
                    <span className="cell-primary mono">{p.name}</span>
                    <span className="pill neu">v{p.version}</span>
                  </div>
                  <div className="mobile-row-meta">
                    <span>CPU: {p.cpu_percent}%</span>
                    <span>RAM: {formatBytes(p.memory_bytes)}</span>
                    <span>Tasks: {p.tasks_max}</span>
                    <span>Đĩa: {formatBytes(p.disk_bytes)}</span>
                    <span>Inode: {p.inodes?.toLocaleString('vi-VN') ?? '-'}</span>
                    <span>{p.active ? 'Đang cung cấp' : 'Ngừng cung cấp'}</span>
                  </div>
                  {planActions(p)}
                </li>
              ))}
            </ul>
          </>
        ) : null}
      </section>

      <section className="card" aria-label="Trạng thái thực thi của backend">
        <div className="card-head">
          <h2>Phạm vi thực thi giới hạn trên máy chủ</h2>
          <span className="field-hint">Dữ liệu trực tiếp từ GET /api/v1/plans</span>
        </div>

        <div className="restriction-row">
          <div>
            <div className="cell-primary">Giới hạn systemd slice (cgroups v2)</div>
            <p className="cell-sub">
              Áp dụng CPUQuota, MemoryMax và TasksMax cho systemd slice riêng của từng tài khoản.
            </p>
          </div>
          <StatusPill text={sliceBadge.text} tone={sliceBadge.tone} />
        </div>

        <div className="restriction-row">
          <div>
            <div className="cell-primary">Tính CPU lưu lượng tĩnh trên Nginx theo từng tenant</div>
            <p className="cell-sub">
              Website tĩnh đi qua tiến trình Nginx dùng chung nên chưa tách cgroup CPU theo từng tài khoản.
            </p>
          </div>
          <StatusPill text={nginxCpuBadge.text} tone={nginxCpuBadge.tone} />
        </div>

        <div className="restriction-row">
          <div>
            <div className="cell-primary">Hạn mức dung lượng đĩa (Disk quota)</div>
            <p className="cell-sub">
              Giới hạn đĩa và inode trên volume tài khoản. Trạng thái thực thi do backend kiểm tra; xem mục Dung lượng và inode của từng tài khoản để lấy mẫu kernel. Maildir được quản lý dùng chung quota filesystem theo UID của hosting; chưa có số liệu dung lượng riêng hoặc quota cho từng hộp thư. Database nằm ngoài quota.
            </p>
          </div>
          <StatusPill text={diskQuotaBadge.text} tone={diskQuotaBadge.tone} />
        </div>
      </section>
    </>
  );
}
