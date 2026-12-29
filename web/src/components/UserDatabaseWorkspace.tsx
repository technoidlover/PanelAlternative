import type { Account } from '../api/types';
import type { ActiveJobEntry } from '../hooks/useJobPoller';
import { hasScope } from '../api/client';
import { DatabasesSection, type DatabaseAdmin } from './DatabasesSection';
import { DatabaseUsersSection } from './DatabaseUsersSection';
import './UserDatabaseWorkspace.css';

interface Props {
  account: Account;
  scopes: readonly string[];
  csrfToken: string;
  refreshSignal: number;
  busy?: boolean;
  jobs?: ActiveJobEntry[];
  onBusyChange: (busy: boolean) => void;
  onJobAccepted: DatabaseAdmin['onJobCreated'];
}

/** Mounted only in the own-account user portal; admin callers retain their own context. */
export function UserDatabaseWorkspace({ account, scopes, csrfToken, refreshSignal, busy = false, jobs = [], onBusyChange, onJobAccepted }: Props) {
  if (!hasScope(scopes, 'hosting.read')) return <p role="status">Phiên hiện tại không có quyền xem cơ sở dữ liệu.</p>;
  const context: DatabaseAdmin = { csrfToken, busy, onBusyChange, onJobCreated: onJobAccepted };
  return <div className="user-database-workspace">
    <p className="section-desc">Quản lý cơ sở dữ liệu và tài khoản kết nối cho website của bạn.</p>
    {!csrfToken ? <p className="banner warn" role="status">Phiên chưa sẵn sàng để thay đổi. Đăng nhập lại để tiếp tục.</p> : null}
    {jobs.map(entry => <div key={entry.jobId} className={`banner ${entry.job?.status === 'failed' ? 'error' : ''}`} role={entry.job?.status === 'failed' ? 'alert' : 'status'}>
      <div className="banner-body"><strong>{entry.label}</strong><p>{entry.job?.status === 'succeeded' ? 'Đã hoàn tất. Danh sách đã được làm mới.' : entry.job?.status === 'failed' ? 'Tác vụ thất bại. Kiểm tra trạng thái mới và thử lại.' : 'Đang xử lý. Vui lòng chờ trước khi thực hiện thay đổi khác.'}</p>
        {entry.pollError ? <p>Chưa kiểm tra được kết quả. Hệ thống sẽ tự thử lại; không gửi lại yêu cầu.</p> : null}
      </div>
    </div>)}
    <DatabasesSection account={account} scopes={scopes} selfService={context} refreshSignal={refreshSignal} />
    <DatabaseUsersSection account={account} scopes={scopes} selfService={context} refreshSignal={refreshSignal} />
  </div>;
}
