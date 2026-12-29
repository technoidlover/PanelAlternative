import type { Account, DatabasesResponse, DatabaseEngine, TenantDatabase } from '../api/types';

export function databaseActions(account: Account, response: DatabasesResponse, busy: boolean) {
  const deleting = [account.lifecycle, response.lifecycle].some((state) => state === 'deleting' || state === 'deleted');
  return {
    create: !busy && account.lifecycle === 'ready' && response.lifecycle === 'ready'
      && account.restrictions.length === 0 && response.restrictions.length === 0
      && response.data.length < 40
      && response.data.filter((database) => database.state === 'present').length < 20,
    delete: !busy && !deleting,
  };
}

export function databaseNameError(name: string, engine: DatabaseEngine, databases: TenantDatabase[]): string | null {
  if (!/^[a-z][a-z0-9_]{0,23}$/.test(name)) {
    return 'Tên gồm 1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường.';
  }
  if (databases.some((database) => database.engine === engine && database.name === name)) {
    return 'Tên này đã được dùng cho engine đã chọn; tên có bản ghi xóa chưa được tái sử dụng.';
  }
  return null;
}

export function databaseDeleteConfirmed(typed: string, database: TenantDatabase): boolean {
  return typed === database.database_name && database.state === 'present';
}
