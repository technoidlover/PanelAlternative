import type { ActiveJobEntry } from '../hooks/useJobPoller';
import { jobStatusLabel } from '../utils/format';
import { StatusPill } from './StatusPill';

interface JobTrackerBannerProps {
  jobs: ActiveJobEntry[];
  onDismiss: (jobId: string) => void;
  onOpenAccount?: (accountId: string) => void;
}

export function JobTrackerBanner({
  jobs,
  onDismiss,
  onOpenAccount,
}: JobTrackerBannerProps) {
  if (jobs.length === 0) return null;

  return (
    <section aria-label="Tác vụ đang theo dõi" aria-live="polite" className="loading-rows">
      {jobs.map((entry) => {
        const status = entry.job?.status ?? 'queued';
        const badge = jobStatusLabel(status);
        const settled = status === 'succeeded' || status === 'failed';
        const bannerTone =
          status === 'failed'
            ? 'error'
            : status === 'succeeded'
              ? 'success'
              : 'info';

        return (
          <div key={entry.jobId} className={`banner ${bannerTone}`}>
            <div className="banner-body">
              <div className="pill-list" style={{ alignItems: 'center' }}>
                <span className="banner-title">{entry.label}</span>
                <StatusPill text={badge.text} tone={badge.tone} />
              </div>
              <div className="banner-meta">
                {status === 'queued' || status === 'running'
                  ? 'Yêu cầu đã được tiếp nhận. Bạn có thể tiếp tục làm việc trong khi hệ thống xử lý.'
                  : status === 'succeeded'
                    ? 'Thao tác đã hoàn tất.'
                    : 'Chưa hoàn tất thao tác. Xem chi tiết và kiểm tra tài khoản trước khi thử lại.'}
                {entry.pollError ? ' Chưa cập nhật được tiến trình. Hệ thống sẽ tiếp tục kiểm tra.' : ''}
              </div>
              <details className="operation-details"><summary>Chi tiết thao tác</summary><dl className="kv-list">
                <div className="kv-row"><dt>Mã thao tác</dt><dd className="mono">{entry.jobId}</dd></div>
                <div className="kv-row"><dt>Số lần thực hiện</dt><dd>{entry.job?.attempts ?? 0}</dd></div>
                {entry.job?.error ? <div className="kv-row"><dt>Thông tin lỗi</dt><dd>{entry.job.error}</dd></div> : null}
                {entry.pollError ? <div className="kv-row"><dt>Kiểm tra tiến trình</dt><dd>{entry.pollError}</dd></div> : null}
              </dl></details>
            </div>
            <div className="header-actions">
              {onOpenAccount && entry.accountId ? (
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => onOpenAccount(entry.accountId)}
                >
                  Xem tài khoản
                </button>
              ) : null}
              {settled ? (
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => onDismiss(entry.jobId)}
                >
                  Đóng
                </button>
              ) : null}
            </div>
          </div>
        );
      })}
    </section>
  );
}
