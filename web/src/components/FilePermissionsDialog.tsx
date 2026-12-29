import { useId, type FormEvent } from 'react';
import { X } from 'lucide-react';
import type { FileArea, FileEntry } from '../api/types';
import { useFileDialog } from '../hooks/useFileDialog';
import { permissionGroups, permissionRights, togglePermission, validPermissionMode } from '../utils/filePermissions';

export function FilePermissionsDialog({ entry, area, mode, pending, conflict, error, disabled, onMode, onSubmit, onCancel, onReturnFocus }: {
  entry: FileEntry; area: FileArea; mode: string; pending: boolean; conflict: boolean; error: string | null; disabled: boolean;
  onMode: (mode: string) => void; onSubmit: (event: FormEvent) => void; onCancel: () => void; onReturnFocus: () => void;
}) {
  const id = useId();
  const { dialog, input, onKeyDown } = useFileDialog(pending, error, onReturnFocus);
  const valid = validPermissionMode(mode);
  const locked = pending || conflict;
  const number = valid ? parseInt(mode, 8) : 0;
  return <dialog ref={dialog} tabIndex={-1} className="file-transfer-dialog file-permissions-dialog" aria-labelledby={`${id}-title`} aria-describedby={`${id}-source`} aria-busy={pending} onKeyDown={onKeyDown} onCancel={event => {event.preventDefault();if(!pending)onCancel();}}>
    <form onSubmit={onSubmit}>
      <header><h2 id={`${id}-title`}>Thay đổi quyền</h2><button type="button" aria-label="Đóng hộp thoại" disabled={pending} onClick={onCancel}><X size={18}/></button></header>
      <div className="file-dialog-content">
        <p id={`${id}-source`}>Đặt quyền cho <strong className="mono file-name">{area}/{entry.path}</strong></p>
        <p className="field-hint">Quyền hiện tại: <strong className="mono">{entry.mode}</strong>. Chỉ thay đổi mục đã chọn, không áp dụng đệ quy và không đổi chủ sở hữu.</p>
        <table className="file-permissions-matrix"><caption className="sr-only">Quyền đọc, ghi và thực thi</caption><thead><tr><th>Quyền</th>{permissionGroups.map(group => <th key={group.shift}>{group.label}</th>)}</tr></thead>
          <tbody>{permissionRights.map(right => <tr key={right.bit}><th scope="row">{right.label}</th>{permissionGroups.map(group => {
            const bit = right.bit << group.shift;
            return <td key={group.shift}><label><span className="sr-only">{right.label} {group.label}</span><input type="checkbox" checked={valid && Boolean(number & bit)} disabled={locked || !valid} onChange={event => onMode(togglePermission(mode, bit, event.target.checked))}/></label></td>;
          })}</tr>)}<tr><th scope="row">Quyền số</th>{permissionGroups.map((group, index) => <td key={group.shift}><input type="text" inputMode="numeric" maxLength={1} className="input mono permission-digit" aria-label={`Quyền ${group.label}`} value={valid ? mode[index + 1] : ''} disabled={locked || !valid} onFocus={event => event.target.select()} onChange={event => {if (/^[0-7]$/.test(event.target.value)) onMode(mode.slice(0,index + 1) + event.target.value + mode.slice(index + 2));}}/></td>)}</tr></tbody>
        </table>
        <label htmlFor={`${id}-mode`}>Quyền số (octal)</label><input ref={input} id={`${id}-mode`} className="input mono" autoFocus autoComplete="off" inputMode="numeric" spellCheck={false} value={mode} disabled={locked} onChange={event => onMode(event.target.value)} aria-invalid={!valid} aria-describedby={`${id}-help`}/>
        <p id={`${id}-help`} className="field-hint">{valid ? 'Nhập bốn chữ số từ 0000 đến 0777, ví dụ 0644 cho tệp hoặc 0755 cho thư mục.' : 'Quyền phải gồm số 0 và ba chữ số từ 0 đến 7.'}</p>
        {entry.mode && entry.mode[0] !== '0' ? <p className="banner warn">Mục này có bit quyền đặc biệt. Lưu quyền mới sẽ gỡ SUID, SGID và sticky; panel không cấp các bit này.</p> : null}
        {valid && entry.type === 'directory' && !(number & 0o100) ? <p className="banner warn">Chủ sở hữu sẽ không thể đi vào thư mục. Bạn có thể khôi phục quyền của thư mục này từ thư mục cha.</p> : null}
        {error ? <p className="banner error" role="alert">{error}</p> : null}
        {conflict ? <p role="alert">Mục đã thay đổi. Hủy để tải lại danh sách, rồi chọn lại trước khi lưu.</p> : null}
        {pending ? <p role="status">Đang thay đổi quyền…</p> : null}
      </div>
      <footer><button type="button" className="btn" disabled={pending} onClick={onCancel}>Hủy</button><button type="submit" className="btn btn-primary" disabled={disabled || !valid || conflict || mode === entry.mode}>{pending ? 'Đang xử lý…' : 'Thay đổi quyền'}</button></footer>
    </form>
  </dialog>;
}
