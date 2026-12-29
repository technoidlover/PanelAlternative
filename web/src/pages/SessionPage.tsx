import type { BrowserSession } from '../api/types';
import { StatusPill } from '../components/StatusPill';
import { PanelPasswordSection } from '../components/PanelPasswordSection';
import { AdminPasswordSection } from '../components/AdminPasswordSection';

interface SessionPageProps {
  session: BrowserSession;
  onLogout: () => void;
  loggingOut: boolean;
  onSessionCleared: () => void;
}

export function SessionPage({ session, onLogout, loggingOut, onSessionCleared }: SessionPageProps) {
  return (
    <>
      <div className="page-header">
        <div>
          <h1>Mật khẩu &amp; bảo mật</h1>
          <p className="page-sub">
            Quản lý mật khẩu đăng nhập của bạn.
          </p>
        </div>
        <div className="header-actions">
          <button
            type="button"
            className="btn btn-danger"
            onClick={onLogout}
            disabled={loggingOut}
          >
            {loggingOut ? 'Đang đăng xuất...' : 'Đăng xuất'}
          </button>
        </div>
      </div>

      {session.role === 'user' && session.hosting ? <PanelPasswordSection key={session.hosting.id} account={session.hosting}
        scopes={session.scopes} csrfToken={session.csrf_token} onSessionCleared={onSessionCleared} /> : null}

      {session.role === 'admin' && session.admin ? <AdminPasswordSection key={session.admin.username}
        username={session.admin.username} csrfToken={session.csrf_token} onSessionCleared={onSessionCleared} /> : null}

      <details className="card">
        <summary>Chi tiết phiên</summary>
        <div className="card-head">
          <h2>Thông tin phiên đăng nhập</h2>
          <StatusPill text={session.role === 'admin' ? 'Quản trị viên' : 'Người dùng'} tone="info" />
        </div>
        <dl className="kv-list">
          <div className="kv-row">
            <dt className="kv-key">Vai trò</dt>
            <dd className="kv-val">{session.role === 'admin' ? 'Quản trị viên' : 'Người dùng'}</dd>
          </div>
          <div className="kv-row">
            <dt className="kv-key">Bảo vệ CSRF</dt>
            <dd className="kv-val">
              Chỉ giữ mã CSRF trong bộ nhớ, không lưu vào localStorage hoặc sessionStorage.
            </dd>
          </div>
          <div className="kv-row">
            <dt className="kv-key">Phạm vi quyền (scopes)</dt>
            <dd className="kv-val">
              <div className="pill-list" style={{ justifyContent: 'flex-end' }}>
                {session.scopes.length > 0 ? (
                  session.scopes.map((s) => <StatusPill key={s} text={s} tone="neu" mono />)
                ) : (
                  <span>Không có quyền nào được liệt kê</span>
                )}
              </div>
            </dd>
          </div>
        </dl>
      </details>
    </>
  );
}
