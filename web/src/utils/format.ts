import type { Account, AccountLifecycle, CreateAccountInput, JobStatus } from '../api/types';

export function accountFilterState(account: Pick<Account, 'lifecycle' | 'restrictions'>): 'ready' | 'provisioning' | 'failed' | 'deleted' | 'suspended' {
  if (account.lifecycle === 'deleted') return 'deleted';
  if (account.lifecycle === 'provisioning' || account.lifecycle === 'deleting') return 'provisioning';
  if (account.lifecycle === 'failed') return 'failed';
  return account.restrictions.length > 0 ? 'suspended' : 'ready';
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-';
  const gib = 1024 * 1024 * 1024;
  const mib = 1024 * 1024;
  if (bytes >= gib && bytes % gib === 0) {
    return `${bytes / gib} GiB`;
  }
  if (bytes >= gib) {
    return `${(bytes / gib).toFixed(1)} GiB`;
  }
  return `${Math.round(bytes / mib)} MiB`;
}

export function formatDateTime(iso: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return new Intl.DateTimeFormat('vi-VN', {
    timeZone: 'Asia/Ho_Chi_Minh',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  }).format(d);
}

export type PillTone = 'pos' | 'neg' | 'warn' | 'info' | 'neu';

export function lifecycleLabel(lifecycle: AccountLifecycle, restrictions: readonly string[] = []): { text: string; tone: PillTone } {
  if (lifecycle === 'ready' && restrictions.length > 0) return { text: 'Đang khóa', tone: 'warn' };
  switch (lifecycle) {
    case 'ready':
      return { text: 'Sẵn sàng', tone: 'pos' };
    case 'provisioning':
      return { text: 'Đang cấu hình', tone: 'info' };
    case 'deleting':
      return { text: 'Đang xóa', tone: 'warn' };
    case 'deleted':
      return { text: 'Đã xóa', tone: 'neu' };
    case 'failed':
      return { text: 'Lỗi', tone: 'neg' };
  }
}

export function jobStatusLabel(status: JobStatus): { text: string; tone: PillTone } {
  switch (status) {
    case 'queued':
      return { text: 'Đang chờ', tone: 'neu' };
    case 'running':
      return { text: 'Đang thực thi', tone: 'info' };
    case 'succeeded':
      return { text: 'Thành công', tone: 'pos' };
    case 'failed':
      return { text: 'Thất bại', tone: 'neg' };
  }
}

export function restrictionLabel(reason: string): { title: string; detail: string } {
  switch (reason) {
    case 'disk_over_limit':
      return {
        title: 'Đạt hoặc vượt hạn mức đĩa / inode (disk_over_limit)',
        detail: 'Xóa tệp để giảm dung lượng hoặc số inode dưới hạn mức gói. Hệ thống tự gỡ lý do này sau khi kiểm tra lại; khóa quản trị và thanh toán vẫn độc lập.',
      };
    case 'billing_suspended':
      return {
        title: 'Khóa thanh toán (billing_suspended)',
        detail: 'Tạm ngừng truy cập web do trạng thái thanh toán. Có thể mở lại độc lập khi thanh toán hợp lệ.',
      };
    case 'admin_suspended':
      return {
        title: 'Khóa quản trị (admin_suspended)',
        detail: 'Tạm ngừng bởi quản trị viên. Yêu cầu quyền hosting.admin_suspend để thay đổi.',
      };
    case 'plan_over_limit':
      return {
        title: 'Vượt hạn mức gói (plan_over_limit)',
        detail: 'Tài khoản đang vượt giới hạn của gói hiện tại.',
      };
    case 'abuse_blocked':
      return {
        title: 'Chặn lạm dụng (abuse_blocked)',
        detail: 'Tài khoản bị hạn chế do chính sách an toàn hệ thống.',
      };
    default:
      return {
        title: reason,
        detail: 'Hạn chế đang áp dụng trên tài khoản.',
      };
  }
}

const USERNAME_RE = /^[a-z][a-z0-9]{2,23}$/;
const LABEL_RE = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;

export function isValidDnsHostname(raw: string): boolean {
  const value = raw.trim().toLowerCase();
  if (!value || value.length > 253 || value.includes('*')) return false;
  if (value.startsWith('.') || value.endsWith('.')) return false;
  const labels = value.split('.');
  if (labels.length < 2) return false;
  for (const label of labels) {
    if (!LABEL_RE.test(label)) return false;
  }
  const tld = labels[labels.length - 1];
  return /[a-z]/.test(tld);
}

export function validateCreateAccount(
  input: CreateAccountInput,
): Partial<Record<keyof CreateAccountInput, string>> {
  const errors: Partial<Record<keyof CreateAccountInput, string>> = {};
  if (!USERNAME_RE.test(input.username.trim())) {
    errors.username =
      'Username phải gồm 3 đến 24 ký tự thường [a-z0-9] và bắt đầu bằng chữ cái.';
  }
  const email = input.email.trim();
  if (!email || email.length > 254 || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) {
    errors.email = 'Email liên hệ không hợp lệ.';
  }
  if (!isValidDnsHostname(input.hostname)) {
    errors.hostname =
      'Tên miền phải là DNS nhiều nhãn hợp lệ, không chứa wildcard (*) hoặc địa chỉ IP.';
  }
  if (!input.plan_name.trim()) {
    errors.plan_name = 'Vui lòng chọn gói hosting.';
  }
  return errors;
}
