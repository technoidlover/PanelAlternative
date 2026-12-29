import { useId, type FormEvent } from 'react';
import { X } from 'lucide-react';
import type { FileArea } from '../api/types';
import { useFileDialog } from '../hooks/useFileDialog';
import { newFilePath } from '../utils/fileCreation';

export function FileCreateDialog({ kind = 'file', area, name, directory, pending, disabled, error, onName, onDirectory, onSubmit, onCancel, onReturnFocus }: {
  kind?: 'file' | 'directory';
  area: FileArea; name: string; directory: string; pending: boolean; disabled: boolean; error: string | null;
  onName: (name: string) => void; onDirectory: (directory: string) => void;
  onSubmit: (event: FormEvent) => void; onCancel: () => void; onReturnFocus: () => void;
}) {
  const id = useId();
  const noun = kind === 'directory' ? 'thư mục' : 'tệp';
  const title = `Tạo ${noun} mới`;
  const { dialog, input, onKeyDown } = useFileDialog(pending, error, onReturnFocus);
  let validation = '', destination = '';
  try { destination = newFilePath(directory, name); } catch (err) { validation = err instanceof Error ? err.message : 'Đường dẫn không hợp lệ.'; }
  return <dialog ref={dialog} className="file-transfer-dialog" tabIndex={-1} aria-labelledby={`${id}-title`} onKeyDown={onKeyDown}
    onCancel={event => { event.preventDefault(); if (!pending) onCancel(); }}>
    <form onSubmit={onSubmit}>
      <header><h2 id={`${id}-title`}>{title}</h2><button type="button" disabled={pending} onClick={onCancel} aria-label={`Đóng tạo ${noun}`}><X size={20} /></button></header>
      <div className="file-dialog-content">
        <label htmlFor={`${id}-name`}>Tên {noun} mới</label>
        <input ref={input} id={`${id}-name`} className="input mono" autoComplete="off" spellCheck={false} value={name} disabled={pending} onChange={event => onName(event.target.value)} aria-invalid={Boolean(name && validation)} aria-describedby={`${id}-help`} />
        <label htmlFor={`${id}-directory`}>Thư mục tạo {noun} trong {area}/</label>
        <input id={`${id}-directory`} className="input mono" autoComplete="off" spellCheck={false} value={directory} disabled={pending} onChange={event => onDirectory(event.target.value)} aria-describedby={`${id}-help`} />
        <p id={`${id}-help`} className="field-hint">Để trống thư mục để tạo ở gốc vùng. Thư mục cha phải có sẵn; tên {noun} không chứa dấu gạch chéo. {kind === 'directory' ? 'Thư mục' : 'Tệp'} mới rỗng, không ghi đè mục đã có.</p>
        <p className="field-hint">Nếu mất kết nối, hủy hộp thoại và làm mới danh sách để kiểm tra. {kind === 'directory' ? 'Thư mục' : 'Tệp'} có thể đã được tạo; panel không tự gửi lại yêu cầu.</p>
        {name && validation ? <p role="alert">{validation}</p> : destination ? <p className="file-name mono">{area}/{destination}</p> : null}
        {error ? <p className="banner error" role="alert">{error}</p> : null}
        {pending ? <p role="status">Đang tạo {noun}…</p> : null}
      </div>
      <footer><button type="button" className="btn" disabled={pending} onClick={onCancel}>Hủy</button><button type="submit" className="btn btn-primary" disabled={disabled || pending || Boolean(validation)}>{pending ? 'Đang tạo…' : title}</button></footer>
    </form>
  </dialog>;
}
