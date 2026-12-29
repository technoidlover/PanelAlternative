import { useEffect, useState } from 'react';
import { api, ApiError, hasScope } from '../api/client';
import type { Account, AccountUsage } from '../api/types';
import { formatDateTime } from '../utils/format';

interface UsageSectionProps {
  account: Account;
  scopes: string[];
  refreshSignal?: number;
}

export type UsageState = { status: 'loading' } | { status: 'error'; message: string } | { status: 'loaded'; data: AccountUsage };

export function UsageDetails({ state }: { state: UsageState }) {
  if (state.status === 'loading') return <p className="section-desc" role="status">Đang tải dung lượng và inode từ máy chủ...</p>;
  if (state.status === 'error') return <div className="banner error" role="alert"><div><strong>Không thể tải dung lượng</strong><p>{state.message}</p><p>Chưa có số liệu hoặc xác nhận thực thi disk quota cho lần tải này.</p></div></div>;
  const usage = state.data;
  const bytes = (value: number) => `${value.toLocaleString('vi-VN')} byte`;
  const count = (value: number) => value.toLocaleString('vi-VN');
  return <>
    <p className="section-desc">Số liệu kernel trên volume tài khoản, gồm public_html, app, private và tmp (runtime /tmp, /var/tmp). Kernel đang thực thi hạn mức cứng theo UID. Maildir được quản lý dùng chung quota filesystem theo UID; chưa có số liệu dung lượng riêng hoặc quota cho từng hộp thư. Database nằm ngoài quota; /run dùng RAM, ngoài quota đĩa.</p>
    <dl className="kv-list">
      <div className="kv-row"><dt className="kv-key">Dung lượng đã dùng</dt><dd className="kv-val">{bytes(usage.disk_used_bytes)}</dd></div>
      <div className="kv-row"><dt className="kv-key">Hạn mức đĩa cứng đã áp dụng</dt><dd className="kv-val">{bytes(usage.disk_limit_bytes)}</dd></div>
      <div className="kv-row"><dt className="kv-key">Hạn mức đĩa gói mục tiêu</dt><dd className="kv-val">{bytes(usage.plan_disk_limit_bytes)}</dd></div>
      <div className="kv-row"><dt className="kv-key">Inode đã dùng</dt><dd className="kv-val">{count(usage.inodes_used)}</dd></div>
      <div className="kv-row"><dt className="kv-key">Hạn mức inode cứng đã áp dụng</dt><dd className="kv-val">{count(usage.inodes_limit)}</dd></div>
      <div className="kv-row"><dt className="kv-key">Hạn mức inode gói mục tiêu</dt><dd className="kv-val">{count(usage.plan_inodes_limit)}</dd></div>
      <div className="kv-row"><dt className="kv-key">So với gói mục tiêu</dt><dd className="kv-val">{usage.over_limit ? 'Đạt hoặc vượt hạn mức' : 'Dưới hạn mức'}</dd></div>
      <div className="kv-row"><dt className="kv-key">Lấy mẫu (UTC+7)</dt><dd className="kv-val">{formatDateTime(usage.sampled_at)}</dd></div>
    </dl>
    {usage.disk_limit_bytes !== usage.plan_disk_limit_bytes || usage.inodes_limit !== usage.plan_inodes_limit ? <p className="section-desc">Hạn mức đã áp dụng khác gói mục tiêu. Theo dõi job đồng bộ để biết kết quả áp dụng.</p> : null}
    {usage.over_limit ? <p className="section-desc" role="status">Có thể đọc và xóa tệp để phục hồi. Khi quota đầy, lưu nguyên tử có thể cần xóa dữ liệu trước. Hệ thống tự kiểm tra lại và gỡ disk_over_limit khi về dưới hạn mức; các lý do khóa khác vẫn giữ nguyên.</p> : null}
  </>;
}

export function UsageSection({ account, scopes, refreshSignal = 0 }: UsageSectionProps) {
  const [state, setState] = useState<UsageState>({ status: 'loading' });
  const [revision, setRevision] = useState(0);
  const canRead = hasScope(scopes, 'hosting.read');
  const unavailable = account.lifecycle === 'deleted' || account.lifecycle === 'deleting';
  useEffect(() => {
    if (!canRead || unavailable) return;
    const controller = new AbortController();
    setState({ status: 'loading' });
    void api.getUsage(account.id, controller.signal).then((data) => {
      if (!controller.signal.aborted) setState({ status: 'loaded', data });
    }).catch((error: unknown) => {
      if (!controller.signal.aborted) setState({ status: 'error', message: error instanceof ApiError ? `${error.message} (${error.code}${error.requestId ? `, ${error.requestId}` : ''})` : 'Không thể kết nối máy chủ. Hãy thử lại.' });
    });
    return () => controller.abort();
  }, [account.id, account.plan_name, account.plan_version, account.lifecycle, canRead, unavailable, refreshSignal, revision]);
  return <section className="card usage-section" aria-label="Dung lượng và inode">
    <div className="card-head"><h2>Dung lượng và inode</h2>{canRead && !unavailable ? <button type="button" className="btn btn-sm" disabled={state.status === 'loading'} onClick={() => setRevision((value) => value + 1)}>{state.status === 'error' ? 'Thử lại dung lượng' : 'Làm mới dung lượng'}</button> : null}</div>
    {!canRead ? <p className="section-desc">Cần quyền hosting.read để xem dung lượng.</p> : unavailable ? <p className="section-desc">Không lấy dung lượng khi tài khoản đang xóa hoặc đã xóa.</p> : <UsageDetails state={state} />}
  </section>;
}
