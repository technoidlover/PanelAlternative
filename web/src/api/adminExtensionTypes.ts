export const ADMIN_EXTENSION_OPERATION_IDS = ['list_accounts', 'list_plans', 'get_account', 'create_account', 'change_plan', 'suspend', 'unsuspend', 'delete_account', 'create_login_link', 'get_job'] as const;
export type AdminExtensionOperationID = typeof ADMIN_EXTENSION_OPERATION_IDS[number];
export interface AdminExtensionManifest {
  id: string;
  name: string;
  version: string;
  description: string;
  operations: AdminExtensionOperationID[];
}
export interface AdminExtension {
  manifest: AdminExtensionManifest;
  enabled: boolean;
  version: string;
  created_at: string;
  updated_at: string;
}
export interface AdminExtensionOperation { id: AdminExtensionOperationID; method: string; path: string; scope: string; mutating: boolean }
export interface AdminExtensionsResponse { data: AdminExtension[]; operations: AdminExtensionOperation[] }
export interface InstallAdminExtensionInput { manifest: AdminExtensionManifest; confirmation: string }
export interface UpdateAdminExtensionInput { enabled: boolean; expected_version: string; confirmation: string }
export interface DeleteAdminExtensionInput { expected_version: string; confirmation: string }
export interface AdminExtensionResponse { plugin: AdminExtension }
export interface DeleteAdminExtensionResponse { id: string; status: 'absent' }
