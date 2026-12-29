import type { Account, Plan } from './types';
export interface GuardedChangePlanInput { plan_name: string; expected_plan_name: string; expected_plan_version: number; expected_quota_revision: number; expected_target_version: number }
export type BulkPhase = 'waiting' | 'sending' | 'polling' | 'succeeded' | 'failed' | 'uncertain' | 'skipped';
export interface BulkAccountRow { account: Account; plan: Plan; key: string; phase: BulkPhase; jobId?: string; message?: string }
