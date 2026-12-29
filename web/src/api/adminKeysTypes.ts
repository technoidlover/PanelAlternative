export type AdminKeyStatus = 'active' | 'expired' | 'revoked';
export interface AdminKey {
  id: string; name: string; scopes: string[]; cidrs: string[]; account_id: string | null;
  expires_at: string | null; revoked_at: string | null; created_at: string; status: AdminKeyStatus; version: string;
}
export interface AdminKeysParams { page?: number; per_page?: number; q?: string; status?: AdminKeyStatus | 'all' }
export interface AdminKeysResponse { data: AdminKey[]; pagination: { page: number; per_page: number; total: number; total_pages: number } }
export interface CreateAdminKeyInput { name: string; scopes: string[]; cidrs: string[]; expires_at: string | null; account_id?: string }
export interface UpdateAdminKeyInput extends Omit<CreateAdminKeyInput, 'account_id'> { expected_version: string }
export interface CreateAdminKeyResponse { id: string; secret: string }
