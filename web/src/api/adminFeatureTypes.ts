export const ADMIN_FEATURE_KEYS = ['file_manager', 'databases', 'database_backups', 'domains', 'mail', 'sftp'] as const;
export type AdminFeatureKey = typeof ADMIN_FEATURE_KEYS[number];
export type AdminFeatureFlags = Record<AdminFeatureKey, boolean>;
export interface AdminFeatureDefinition { key: AdminFeatureKey; label: string }
export interface AdminFeatureList { id: string; name: string; features: AdminFeatureFlags; version: string }
export interface AdminFeatureListsResponse { definitions: AdminFeatureDefinition[]; data: AdminFeatureList[] }
export interface CreateAdminFeatureListInput { name: string; features: AdminFeatureFlags }
export interface UpdateAdminFeatureListInput extends CreateAdminFeatureListInput { expected_version: string }
export interface DeleteAdminFeatureListInput { expected_version: string; confirmation: string }
export interface AdminFeatureBinding { plan_id: string; plan_version: number; plan_name: string; feature_list_id: string | null }
export interface AdminFeatureBindingsResponse { revision: string; data: AdminFeatureBinding[] }
export interface SetAdminFeatureBindingInput { plan_id: string; plan_version: number; feature_list_id: string | null; expected_revision: string }
