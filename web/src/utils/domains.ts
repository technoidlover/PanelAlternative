import type { Account, DomainsResponse, HostingDomain } from '../api/types';

export function domainActions(account: Account, response: DomainsResponse, busy: boolean) {
  const aliases = response.data.filter((domain) => domain.kind === 'alias');
  return {
    create: !busy && account.lifecycle === 'ready' && account.restrictions.length === 0
      && aliases.length < response.limits.max_records
      && aliases.filter((domain) => domain.state === 'present').length < response.limits.max_aliases,
    delete: !busy && (account.lifecycle === 'ready' || account.lifecycle === 'failed'),
  };
}

export function domainHostnameError(hostname: string, domains: HostingDomain[]): string | null {
  const labels = hostname.split('.');
  if (hostname.length > 253 || labels.length < 2 || !labels.every((label) =>
    label.length <= 63 && /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(label))
    || !/[a-z]/.test(labels[labels.length - 1])) {
    return 'Nhập hostname DNS ASCII chữ thường, tối đa 253 ký tự và 63 ký tự mỗi nhãn; TLD phải chứa chữ. Có thể dùng punycode. Không dùng URL, IP, wildcard, cổng, khoảng trắng hoặc dấu chấm cuối.';
  }
  if (domains.some((domain) => domain.hostname === hostname)) {
    return 'Hostname này đã được giữ chỗ; tên đã xóa cũng không thể tái sử dụng.';
  }
  return null;
}

export function domainDeleteConfirmed(typed: string, domain: HostingDomain): boolean {
  return domain.kind === 'alias' && domain.state === 'present' && typed === domain.hostname;
}
