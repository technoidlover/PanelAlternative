export type AdminJobStatus = 'queued' | 'running' | 'succeeded' | 'failed';

export interface AdminJob {
  id: string;
  account_id: string;
  username: string | null;
  hostname: string | null;
  operation: string;
  status: AdminJobStatus;
  attempts: number;
  error: string;
  created_at: string;
  generation: number;
  updated_at: string;
  run_after: string;
  lease_until: string | null;
}

export interface AdminJobsParams {
  q?: string;
  status?: AdminJobStatus | 'all';
  operation?: string;
  page?: number;
  per_page?: number;
}

export interface AdminJobsResponse {
  data: AdminJob[];
  pagination: { page: number; per_page: number; total: number; total_pages: number };
}
