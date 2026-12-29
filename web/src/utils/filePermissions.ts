export const permissionGroups = [{ label: 'Chủ sở hữu', shift: 6 }, { label: 'Nhóm', shift: 3 }, { label: 'Mọi người', shift: 0 }] as const;
export const permissionRights = [{ label: 'Đọc', bit: 4 }, { label: 'Ghi', bit: 2 }, { label: 'Thực thi', bit: 1 }] as const;
export const validPermissionMode = (value: string): boolean => /^0[0-7]{3}$/.test(value);
export function togglePermission(mode: string, bit: number, checked: boolean): string {
  if (!validPermissionMode(mode)) throw new Error('Nhập quyền hợp lệ từ 0000 đến 0777.');
  const value = parseInt(mode, 8);
  return (checked ? value | bit : value & ~bit).toString(8).padStart(4, '0');
}
