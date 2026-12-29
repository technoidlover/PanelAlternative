export type Role = 'admin' | 'user';

export type ServerMetric<T> = { status: 'available'; value: T } | { status: 'unavailable'; value: null };

export interface ServerStatus {
  collected_at: string;
  host: {
    hostname: ServerMetric<string>;
    os: string;
    architecture: string;
    logical_cpus: number;
    uptime_seconds: ServerMetric<number>;
    load_average: ServerMetric<[number, number, number]>;
    memory: ServerMetric<{ total_bytes: number; available_bytes: number }>;
    root_filesystem: ServerMetric<{ path: string; total_bytes: number; free_bytes: number; available_bytes: number }>;
  };
  process: { go_heap_alloc_bytes: number; go_heap_sys_bytes: number; goroutines: number };
  database: {
    status: 'available' | 'unavailable';
    connections: { open: number; in_use: number; idle: number; max_open: number; wait_count: number } | null;
  };
  accounts: ServerMetric<{ active: number; deleted: number; suspended: number }>;
  jobs: ServerMetric<{ queued: number; running: number; failed: number }>;
  agent: { status: 'available' | 'unavailable' | 'unconfigured' };
}

export interface PanelPasswordMetadata {
  enabled: boolean;
  revision: number;
  updated_at: string | null;
  capabilities: {
    user_password_login: true;
    admin_password_login: boolean;
    mfa: false;
    self_service_recovery: false;
  };
}

export interface HealthResponse {
  status: string;
  role: Role;
  milestone?: string;
}

export type AccountLifecycle =
  | 'provisioning'
  | 'ready'
  | 'deleting'
  | 'deleted'
  | 'failed';

export interface Account {
  disk_quota_override_bytes?: number | null;
  quota_revision?: number;
  id: string;
  username: string;
  email: string;
  hostname: string;
  plan_name: string;
  plan_version: number;
  plan: Omit<Plan, 'active'>;
  lifecycle: AccountLifecycle;
  restrictions: string[];
  created_at: string;
  runtime?: string;
  runtime_version?: string;
  entrypoint?: string;
  node_port?: number;
}

export interface AccountContact {
  account_id: string;
  email: string;
}

export interface RuntimeOption {
  id: string;
  version: string;
  installed: boolean;
}

export interface ConfigureRuntimeInput {
  runtime: string;
  runtime_version?: string;
  entrypoint?: string;
}

export type DatabaseEngine = 'postgresql' | 'mariadb';

export interface DatabaseEngineOption {
  id: DatabaseEngine;
  installed: boolean;
}

export interface TenantDatabase {
  id: string;
  engine: DatabaseEngine;
  name: string;
  database_name: string;
  db_user: string;
  state: 'present' | 'absent';
  created_at: string;
}

export interface DatabasesResponse {
  data: TenantDatabase[];
  connection: {
    authentication: 'unix_socket';
    postgresql_socket: string;
    postgresql_port: number;
    mariadb_socket: string;
  };
  limits: {
    per_tenant_database_cgroup: boolean;
    password_auth: boolean;
  };
  lifecycle: AccountLifecycle;
  restrictions: string[];
}

export interface CreateDatabaseInput {
  engine: DatabaseEngine;
  name: string;
}

export interface DatabaseBackup {
  id: string;
  source_database_id: string;
  engine: DatabaseEngine;
  source_database_name: string;
  label: string;
  status: 'queued' | 'ready' | 'failed' | 'deleting' | 'absent';
  size_bytes: number;
  sha256: string;
  created_at: string;
}

export interface DatabaseBackupsResponse {
  data: DatabaseBackup[];
  limits: { max_present: 10; max_records: 40; max_archive_bytes: 67108864 };
  capabilities: { postgresql: true; mariadb: true; local_only: true; restore_to_new_database: true; overwrite_restore: false; download: false };
}

export interface DatabaseUser {
  id: string;
  database_id: string;
  engine: DatabaseEngine;
  name: string;
  db_user: string;
  database_name: string;
  state: 'present' | 'absent';
  revision: number;
  created_at: string;
}

export interface DatabaseUsersResponse {
  data: DatabaseUser[];
  connection: { authentication: 'scram-sha-256'; postgresql_socket: '/var/run/postgresql'; postgresql_port: 5433; public_listener: false; mariadb_socket?: '/run/mysqld/mysqld.sock'; mariadb_authentication?: 'mysql_native_password' };
  limits: { max_present: 10; max_records: 40 };
  capabilities: { postgresql: true; mariadb: boolean; per_user_grants: false; read_write: true };
}

export interface HostingDomain {
  id: string;
  hostname: string;
  kind: 'primary' | 'alias';
  state: 'present' | 'absent';
  created_at: string;
}

export interface DomainsResponse {
  data: HostingDomain[];
  limits: { max_aliases: number; max_records: number };
  capabilities: { dns_management: false; website_tls: false; ownership_verification: false };
}

export interface CreateDomainInput {
  hostname: string;
}

export interface MailDomain {
  id: string;
  hostname: string;
  domain_id: string;
  state: 'pending' | 'verified' | 'revoked';
  revision: number;
  ownership_verified: boolean;
  domain_present: boolean;
  challenge_valid: boolean;
  challenge: { name: string; value: string; expires_at: string } | null;
  verified_at: string | null;
  verification_expires_at: string | null;
  created_at: string;
}

export interface MailDomainsResponse {
  data: MailDomain[];
  limits: { max_domains: 20; max_records: 40; challenge_hours: 24; proof_days: 7 };
  capabilities: { domain_ownership_verification: true; mailboxes: false; delivery: false; sending: false };
}

export type TenantFeatures = Record<'file_manager' | 'databases' | 'database_backups' | 'domains' | 'mail' | 'sftp', boolean>;

export interface BrowserSession {
  role: Role;
  scopes: string[];
  csrf_token: string;
  hosting?: Account;
  features?: TenantFeatures;
  admin?: { username: string };
}

export interface AdminPasswordMetadata {
  username: string;
  enabled: boolean;
  revision: number;
  updated_at: string;
}

export interface Plan {
  name: string;
  version: number;
  active: boolean;
  cpu_percent: number;
  memory_bytes: number;
  tasks_max: number;
  disk_bytes: number;
  inodes: number;
}

export type PlanLimits = Pick<Plan, 'cpu_percent' | 'memory_bytes' | 'tasks_max' | 'disk_bytes' | 'inodes'>;
export type CreatePlanInput = PlanLimits & { name: string };
export type PublishPlanInput = PlanLimits & { expected_version: number };

export interface PlanEnforcement {
  static_nginx_per_account_cpu?: boolean;
  disk_quota?: boolean;
  filesystem_quota?: boolean;
  quota_scope?: 'account_volume';
  db_accounting?: boolean;
  mail_accounting?: boolean;
  runtime_slice_limits?: boolean;
}

export interface PlansResponse {
  data: Plan[];
  enforcement?: PlanEnforcement;
}

export interface AccountListQuery {
  q?: string;
  status?: 'all' | 'ready' | 'provisioning' | 'suspended' | 'failed' | 'deleted';
  page?: number;
  per_page?: number;
}

export interface AccountsResponse {
  data: Account[];
  limit?: number;
  pagination: { page: number; per_page: number; total: number; total_pages: number };
}

export type JobStatus = 'queued' | 'running' | 'succeeded' | 'failed';

export interface Job {
  id: string;
  account_id: string;
  operation: 'apply' | 'delete' | 'database_backup' | 'database_restore' | 'database_backup_delete';
  status: JobStatus;
  attempts: number;
  error: string;
  created_at: string;
}

export interface JobsResponse {
  data: Job[];
  limit: number;
}

export interface MutationAccepted {
  job_id: string;
  account_id?: string;
  status: string;
  replayed?: string;
}

export interface Mailbox {
  id: string;
  mail_domain_id: string;
  local_part: string;
  address: string;
  state: 'present' | 'absent';
  revision: number;
  ownership_verified: boolean;
  domain_present: boolean;
  verification_expires_at: string | null;
  created_at: string;
}

export interface MailboxesResponse {
  data: Mailbox[];
  port: number;
  listen_host: '127.0.0.1';
  transport: 'ssh_tunnel';
  applied?: { available: boolean; running: boolean; port: number };
  status_error?: string;
  limits: { max_mailboxes: 20; max_records: 40 };
  capabilities: { imap: true; lmtp_local: true; public_listener: false; sending: false; mail_storage_in_account_quota: true; per_mailbox_quota: false };
}

export interface LoginLinkResponse {
  login_token: string;
  expires_in: number;
  exchange_path: string;
  port: number;
  role: Role;
  login_url: string;
}

export interface CreateAccountInput {
  password?: string;
  username: string;
  email: string;
  hostname: string;
  plan_name: string;
}

export type SuspensionReason = 'admin_suspended' | 'billing_suspended';

export interface ProblemBody {
  code?: string;
  error?: string;
}

export interface AccountUsage {
  quota_scope: 'account_volume';
  filesystem_quota: true;
  disk_used_bytes: number;
  disk_limit_bytes: number;
  inodes_used: number;
  inodes_limit: number;
  plan_disk_limit_bytes: number;
  plan_inodes_limit: number;
  over_limit: boolean;
  sampled_at: string;
  db_accounting: false;
  mail_accounting: false;
}

export type FileArea = 'public_html' | 'app' | 'private' | 'tmp';
export interface SFTPKey {
  id: string;
  name: string;
  public_key: string;
  fingerprint: string;
  state: 'present' | 'absent';
  created_at: string;
}
export interface SFTPResponse {
  enabled: boolean;
  port: number;
  username: string;
  listen_host: '127.0.0.1';
  transport: 'ssh_tunnel';
  directories: FileArea[];
  keys: SFTPKey[];
  limits: { max_keys: number; max_records: number };
  capabilities: { shell: false; password_auth: false; public_listener: false; per_tenant_cgroup: true };
  applied?: { available: boolean; running: boolean; host_public_key: string; host_fingerprint: string };
  status_error?: string;
}
export interface AddSFTPKeyInput { name: string; public_key: string }
export type FileDeleteGuard = { expected_sha256: string; expected_version?: never } | { expected_version: string; expected_sha256?: never };
export interface FileEntry {
  mode?: string;
  name: string;
  path: string;
  type: 'file' | 'directory' | 'blocked';
  size: number;
  modified_at: string;
  version?: string;
}
export interface ArchivePreview {
  area: FileArea;
  path: string;
  version: string;
  format: 'zip';
  entries: { path: string; type: 'file' | 'directory'; size: number }[];
  total_bytes: number;
}
export interface ArchiveSource { path: string; expected_version: string }
export interface FilesResponse {
  area: FileArea;
  path: string;
  data: FileEntry[];
  limits: {
    max_file_bytes: number;
    max_edit_bytes: number;
    max_account_bytes: number;
    max_entries: number;
    filesystem_quota: boolean;
  };
}
export interface FileContent {
  area: FileArea;
  path: string;
  content_base64: string;
  sha256: string;
  size: number;
}
export interface FileWriteInput {
  area: FileArea;
  path: string;
  content_base64: string;
  expected_sha256: string;
}
export interface FileWritten {
  status: 'written';
  sha256: string;
  size: number;
}
