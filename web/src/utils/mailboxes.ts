import type { Account, Mailbox, MailDomain, MailboxesResponse } from '../api/types';

export function mailboxPolicy(account: Account, scopes: readonly string[], admin: boolean, busy: boolean) {
  const has = (scope: string) => scopes.includes('*') || scopes.includes(scope);
  const maintain = admin && has('hosting.read') && has('hosting.mailboxes') && !busy && ['ready', 'failed'].includes(account.lifecycle);
  return { create: maintain && account.lifecycle === 'ready' && account.restrictions.length === 0, maintain };
}

export function mailboxDomainUsable(domain: MailDomain, now = Date.now()): boolean {
  return domain.state === 'verified' && domain.ownership_verified && domain.domain_present &&
    domain.verification_expires_at !== null && Date.parse(domain.verification_expires_at) > now;
}

export function mailboxPasswordError(password: string): string | null {
  return /^[\x21-\x7e]{12,128}$/.test(password) ? null : 'Mật khẩu cần 12–128 ký tự ASCII in được (33–126), không có dấu cách.';
}

export function mailboxLocalPartError(local: string): string | null {
  return /^[a-z0-9][a-z0-9._-]{0,63}$/.test(local) && !local.includes('..') && !local.endsWith('.')
    ? null : 'Tên hộp thư: 1–64 ký tự a–z, 0–9, dấu chấm, _ hoặc -; bắt đầu bằng chữ hoặc số, không có hai dấu chấm liên tiếp hay dấu chấm cuối.';
}

export function mailboxCreateError(domain: MailDomain, local: string, response: MailboxesResponse, now = Date.now()): string | null {
  if (!mailboxDomainUsable(domain, now)) return 'Tên miền cần bằng chứng quyền sở hữu còn hiệu lực và đang được gán.';
  if (response.data.length >= response.limits.max_records || response.data.filter(item => item.state === 'present').length >= response.limits.max_mailboxes) return 'Đã đạt giới hạn bản ghi hoặc hộp thư.';
  const error = mailboxLocalPartError(local);
  if (error) return error;
  if (new TextEncoder().encode(`${local}@${domain.hostname}`).length > 254) return 'Địa chỉ hộp thư không được vượt quá 254 byte.';
  if (response.data.some(item => item.address.toLowerCase() === `${local}@${domain.hostname}`.toLowerCase())) return 'Địa chỉ đã có bản ghi; địa chỉ đã xóa không thể tạo lại hoặc khôi phục.';
  return null;
}

export const mailboxDeleteConfirmed = (typed: string, mailbox: Mailbox) => typed === mailbox.address;

export function validMailboxesResponse(value: unknown): value is MailboxesResponse {
  if (!value || typeof value !== 'object') return false;
  const result = value as MailboxesResponse;
  const date = (input: unknown) => typeof input === 'string' && Number.isFinite(Date.parse(input));
  const port = (input: unknown) => Number.isInteger(input) && (input === 0 || ((input as number) >= 40000 && (input as number) <= 49999));
  const caps = result.capabilities;
  return Array.isArray(result.data) && result.data.length <= 40 && result.data.every(item => item &&
    ['id', 'mail_domain_id', 'local_part', 'address'].every(key => typeof item[key as keyof Mailbox] === 'string' && !!item[key as keyof Mailbox]) &&
    !mailboxLocalPartError(item.local_part) && new TextEncoder().encode(item.address).length <= 254 &&
    item.address.startsWith(`${item.local_part}@`) && item.address.length > item.local_part.length + 1 &&
    ['present', 'absent'].includes(item.state) && Number.isSafeInteger(item.revision) && item.revision > 0 &&
    typeof item.ownership_verified === 'boolean' && typeof item.domain_present === 'boolean' &&
    (item.verification_expires_at === null || date(item.verification_expires_at)) && date(item.created_at)) &&
    new Set(result.data.map(item => item.id)).size === result.data.length &&
    new Set(result.data.map(item => item.address.toLowerCase())).size === result.data.length &&
    result.data.filter(item => item.state === 'present').length <= 20 &&
    port(result.port) && result.listen_host === '127.0.0.1' && result.transport === 'ssh_tunnel' &&
    (result.applied === undefined || (!!result.applied && typeof result.applied.available === 'boolean' && typeof result.applied.running === 'boolean' && port(result.applied.port) && (!result.applied.running || (result.applied.available && result.applied.port !== 0)))) &&
    (result.status_error === undefined || typeof result.status_error === 'string') &&
    result.limits?.max_mailboxes === 20 && result.limits.max_records === 40 &&
    caps?.imap === true && caps.lmtp_local === true && caps.public_listener === false && caps.sending === false && caps.mail_storage_in_account_quota === true && caps.per_mailbox_quota === false;
}
