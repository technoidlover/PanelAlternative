import type { Account, SFTPKey, SFTPResponse } from '../api/types';

export function publicKeyError(value: string): string | null {
  const parts = value.split(' ');
  if (parts.length !== 2 || parts[0] !== 'ssh-ed25519' || !/^[A-Za-z0-9+/]{68}$/.test(parts[1])) return 'Chỉ nhập một public key ssh-ed25519 chuẩn, không comment, tùy chọn hoặc private key.';
  try {
    const bytes = Uint8Array.from(atob(parts[1]), char => char.charCodeAt(0));
    const view = new DataView(bytes.buffer);
    if (bytes.length === 51 && view.getUint32(0) === 11 && new TextDecoder().decode(bytes.slice(4, 15)) === 'ssh-ed25519' && view.getUint32(15) === 32) return null;
  } catch { /* Reject invalid SSH wire encoding. */ }
  return 'Public key ssh-ed25519 không hợp lệ.';
}

export function sftpNameError(value: string): string | null {
  const length = new TextEncoder().encode(value).length;
  return length < 1 || length > 64 || value.trim() !== value || /[\x00-\x1f\x7f-\x9f]/u.test(value)
    ? 'Tên key phải dài 1..64 byte, không ký tự điều khiển hoặc khoảng trắng đầu/cuối.' : null;
}

export function validSFTPResponse(value: unknown): value is SFTPResponse {
  if (!value || typeof value !== 'object') return false;
  const r = value as SFTPResponse;
  return typeof r.enabled === 'boolean' && Number.isInteger(r.port) && (r.port === 0 || (r.port >= 30000 && r.port <= 39999)) &&
    typeof r.username === 'string' && /^hp_[a-z][a-z0-9]{2,23}$/.test(r.username) && r.listen_host === '127.0.0.1' && r.transport === 'ssh_tunnel' &&
    Array.isArray(r.directories) && r.directories.length === 4 && ['public_html', 'app', 'private', 'tmp'].every(dir => r.directories.includes(dir as typeof r.directories[number])) &&
    Array.isArray(r.keys) && r.keys.every(key => key && typeof key.id === 'string' && key.id.length > 0 && typeof key.name === 'string' && typeof key.public_key === 'string' && !publicKeyError(key.public_key) && typeof key.fingerprint === 'string' && key.fingerprint.length > 0 && ['present', 'absent'].includes(key.state) && typeof key.created_at === 'string') &&
    Number.isInteger(r.limits?.max_keys) && r.limits.max_keys > 0 && Number.isInteger(r.limits.max_records) && r.limits.max_records > 0 &&
    r.capabilities?.shell === false && r.capabilities.password_auth === false && r.capabilities.public_listener === false && r.capabilities.per_tenant_cgroup === true &&
    (r.status_error === undefined || typeof r.status_error === 'string') &&
    (r.applied === undefined || (typeof r.applied?.available === 'boolean' && typeof r.applied.running === 'boolean' && typeof r.applied.host_public_key === 'string' && typeof r.applied.host_fingerprint === 'string'));
}

export function sftpActions(account: Account, response: SFTPResponse, busy: boolean) {
  const idle = !busy && ['ready', 'failed'].includes(account.lifecycle);
  const ready = idle && account.lifecycle === 'ready' && account.restrictions.length === 0;
  const present = response.keys.filter(key => key.state === 'present').length;
  return {
    add: ready && present < response.limits.max_keys && response.keys.length < response.limits.max_records,
    enable: ready && !response.enabled && present > 0,
    disable: idle && response.enabled,
    revoke: idle,
  };
}

export function sftpKeyConfirmed(typed: string, key: SFTPKey): boolean {
  return key.state === 'present' && typed === key.name;
}
