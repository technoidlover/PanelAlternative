import type { Account, DatabaseUser, DatabaseUsersResponse, DatabasesResponse, TenantDatabase } from '../api/types';

export function databaseUserPolicy(account: Account, scopes: readonly string[], admin: boolean, busy: boolean) {
  const has = (scope: string) => scopes.includes('*') || scopes.includes(scope);
  const maintain = admin && has('hosting.read') && has('hosting.database_users') && !busy && ['ready', 'failed'].includes(account.lifecycle);
  return { create: maintain && account.lifecycle === 'ready' && account.restrictions.length === 0, maintain };
}

const validName = (name: string) => name.length >= 1 && name.length <= 24 && /^[a-z]/.test(name) && !/[^a-z0-9_]/.test(name);

export const databaseUserPasswordError = (password: string): string | null => password.length >= 16 && password.length <= 128 && !/[^\x21-\x7e]/.test(password)
  ? null : 'Mật khẩu cần 16–128 ký tự ASCII in được (33–126), không có dấu cách.';

export function databaseUserNameError(name: string, response: DatabaseUsersResponse): string | null {
  if (!validName(name)) return 'Tên gồm 1–24 ký tự a–z, 0–9 hoặc _, bắt đầu bằng chữ thường.';
  if (response.data.some(user => user.name === name)) return 'Tên đã được dùng trong tài khoản; không tái sử dụng tên đã xóa.';
  return null;
}

export function databaseUserDatabaseUsable(database: TenantDatabase, response?: DatabaseUsersResponse): boolean {
  return database.state === 'present' && (database.engine === 'postgresql' || (database.engine === 'mariadb' && response?.capabilities.mariadb === true));
}

export function databaseUserCreateError(name: string, database: TenantDatabase, databases: DatabasesResponse, response: DatabaseUsersResponse): string | null {
  if (!databases.data.some(item => item.id === database.id && databaseUserDatabaseUsable(item, response))) return 'Chọn cơ sở dữ liệu present của tài khoản có hỗ trợ DB user bằng mật khẩu.';
  if (response.data.length >= response.limits.max_records || response.data.filter(user => user.state === 'present').length >= response.limits.max_present) return 'Đã đạt giới hạn DB user hoặc tổng bản ghi của tài khoản.';
  return databaseUserNameError(name, response);
}

export const databaseUserDeleteConfirmed = (typed: string, user: DatabaseUser): boolean => user.state === 'present' && typed === user.db_user;

export function validDatabaseUsersResponse(value: unknown): value is DatabaseUsersResponse {
  if (!value || typeof value !== 'object') return false;
  const result = value as DatabaseUsersResponse;
  return Array.isArray(result.data) && result.data.length <= 40 && result.data.every(user => user &&
    typeof user.id === 'string' && user.id.length === 28 && /^dbu_[a-f0-9]{24}$/.test(user.id) && user.db_user === `hnu_${user.id.slice(4)}` &&
    typeof user.database_id === 'string' && !!user.database_id && (user.engine === 'postgresql' || (user.engine === 'mariadb' && result.capabilities?.mariadb === true)) &&
    typeof user.name === 'string' && validName(user.name) &&
    typeof user.database_name === 'string' && !!user.database_name && ['present', 'absent'].includes(user.state) &&
    Number.isSafeInteger(user.revision) && user.revision > 0 && typeof user.created_at === 'string' && Number.isFinite(Date.parse(user.created_at))) &&
    new Set(result.data.map(user => user.id)).size === result.data.length && new Set(result.data.map(user => user.name)).size === result.data.length &&
    result.data.filter(user => user.state === 'present').length <= 10 &&
    result.connection?.authentication === 'scram-sha-256' && result.connection.postgresql_socket === '/var/run/postgresql' && result.connection.postgresql_port === 5433 && result.connection.public_listener === false &&
    (result.connection.mariadb_socket === undefined || result.connection.mariadb_socket === '/run/mysqld/mysqld.sock') &&
    (result.connection.mariadb_authentication === undefined || result.connection.mariadb_authentication === 'mysql_native_password') &&
    (result.capabilities?.mariadb !== true || (result.connection.mariadb_socket === '/run/mysqld/mysqld.sock' && result.connection.mariadb_authentication === 'mysql_native_password')) &&
    result.limits?.max_present === 10 && result.limits.max_records === 40 &&
    result.capabilities?.postgresql === true && typeof result.capabilities.mariadb === 'boolean' && result.capabilities.per_user_grants === false && result.capabilities.read_write === true;
}
