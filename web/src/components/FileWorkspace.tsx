import { useCallback, useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { Copy, Download, FilePenLine, FilePlus2, Folder, FolderOpen, Move, Pencil, Plus, RefreshCw, Trash2, Upload, X, KeyRound, Archive, FileArchive } from 'lucide-react';
import { api } from '../api/client';
import type { FileArea, FileEntry, FilesResponse } from '../api/types';
import { MAX_FILE_BYTES } from '../utils/files';
import './FileWorkspace.css';
import { useFileDialog } from '../hooks/useFileDialog';
import { visibleFileEntries } from '../utils/fileVisibility';

export type FileOperation = 'rename' | 'copy' | 'move';
export const operationLabel = { rename: 'Đổi tên', copy: 'Sao chép', move: 'Di chuyển' };

export function FileToolbar({ selected, disabled, writeDisabled, canWrite, onOpen, onDownload, onDelete, onOrganize, onCreate, onCreateFile, onUpload, onRefresh, onPermissions, onArchive, onCompressSelection, canCompressSelection }: {
  selected: FileEntry | null; disabled: boolean; writeDisabled: boolean; canWrite: boolean;
  onOpen: (entry: FileEntry) => void; onDownload: (entry: FileEntry) => void;
  onDelete: (entry: FileEntry) => void;
  onPermissions?: (entry: FileEntry) => void;
  onArchive?: (entry: FileEntry, operation:'compress'|'extract'|'preview') => void;
  onCompressSelection?: () => void;
  canCompressSelection?: boolean;
  onOrganize: (entry: FileEntry, operation: FileOperation) => void;
  onCreate: () => void; onUpload: () => void; onRefresh: () => void;
  onCreateFile?: () => void;
}) {
  const usable = selected && selected.type !== 'blocked' && !disabled;
  const transfer = usable && selected.version && !writeDisabled;
  return <div className="file-toolbar" role="group" aria-label="Thanh công cụ tệp">
    {canWrite ? <>
      {onCreateFile ? <button type="button" disabled={disabled || writeDisabled} onClick={onCreateFile}><FilePlus2 size={16}/>Tệp</button> : null}
      <button type="button" disabled={disabled || writeDisabled} onClick={onCreate}><Plus size={16}/>Thư mục</button>
      <button type="button" disabled={!transfer || (selected?.type === 'file' && selected.size > MAX_FILE_BYTES)} onClick={() => selected && onOrganize(selected, 'copy')}><Copy size={16}/>Sao chép</button>
      <button type="button" disabled={disabled || !transfer} onClick={() => selected && onOrganize(selected, 'move')}><Move size={16}/>Di chuyển</button>
      <button type="button" disabled={disabled || writeDisabled} onClick={onUpload}><Upload size={16}/>Tải lên</button>
    </> : null}
    <button type="button" disabled={!usable || selected.type !== 'file' || selected.size > MAX_FILE_BYTES} onClick={() => selected && onDownload(selected)}><Download size={16}/>Tải xuống</button>
    {canWrite ? <button type="button" disabled={!transfer} onClick={() => selected && onOrganize(selected, 'rename')}><Pencil size={16}/>Đổi tên</button> : null}
    {canWrite ? <button type="button" disabled={!usable || writeDisabled} onClick={() => selected && onDelete(selected)}><Trash2 size={16}/>Xóa vĩnh viễn</button> : null}
    {canWrite && onPermissions ? <button type="button" disabled={!transfer || !selected?.mode} onClick={() => selected && onPermissions(selected)}><KeyRound size={16}/>Quyền truy cập</button> : null}
    {onArchive ? <>
      {canWrite?<><button type="button" disabled={disabled||writeDisabled||(onCompressSelection?!canCompressSelection:!transfer || selected?.type==='file'&&selected.size>MAX_FILE_BYTES)} onClick={()=>onCompressSelection?onCompressSelection():selected&&onArchive(selected,'compress')}><Archive size={16}/>Nén ZIP</button><button type="button" disabled={!transfer||selected?.type!=='file'||!selected.name.toLowerCase().endsWith('.zip')||selected.size>MAX_FILE_BYTES} onClick={()=>selected&&onArchive(selected,'extract')}><FileArchive size={16}/>Giải nén ZIP</button></>:null}
      <button type="button" disabled={!usable||!selected.version||selected.type!=='file'||!selected.name.toLowerCase().endsWith('.zip')||selected.size>MAX_FILE_BYTES} onClick={()=>selected&&onArchive(selected,'preview')}><FileArchive size={16}/>Xem ZIP</button>
    </>:null}
    <button type="button" disabled={!usable || (selected.type === 'file' && selected.size > MAX_FILE_BYTES)} onClick={() => selected && onOpen(selected)}><FilePenLine size={16}/>{selected?.type === 'directory' ? 'Mở thư mục' : canWrite ? 'Đọc / sửa' : 'Xem'}</button>
    <button type="button" disabled={disabled} onClick={onRefresh}><RefreshCw size={16}/>Tải lại</button>
  </div>;
}

type DirectoryProps = {
  accountId: string; area: FileArea; currentArea: FileArea; currentPath: string;
  path: string; name: string; disabled: boolean; revision: number; listing: FilesResponse | null;
  onNavigate: (area: FileArea, path: string) => void;
  loadDirectory?: (area: FileArea, path: string, signal: AbortSignal) => Promise<FilesResponse>;
  showHidden?: boolean;
};
function DirectoryNode(props: DirectoryProps) {
  const { accountId, area, currentArea, currentPath, path, name, disabled, revision, listing, onNavigate, loadDirectory } = props;
  const ancestor = area === currentArea && (!path || currentPath === path || currentPath.startsWith(path + '/'));
  const [expanded, setExpanded] = useState(ancestor);
  const [children, setChildren] = useState<FileEntry[] | null>(null);
  const [error, setError] = useState(false);
  const [retry, setRetry] = useState(0);
  const shared = listing?.area === area && listing.path === path ? listing : null;
  const childId = useId();
  useEffect(() => { if (ancestor) setExpanded(true); }, [ancestor]);
  useEffect(() => {
    if (!expanded) return;
    if (shared) { setChildren(shared.data.filter(entry => entry.type === 'directory')); setError(false); return; }
    const controller = new AbortController(); setChildren(null); setError(false);
    void (loadDirectory ? loadDirectory(area, path, controller.signal) : api.listFiles(accountId, area, path, controller.signal)).then(result => {
      if (!controller.signal.aborted) setChildren(result.data.filter(entry => entry.type === 'directory'));
    }).catch(() => { if (!controller.signal.aborted) setError(true); });
    return () => controller.abort();
  }, [accountId, area, path, expanded, shared, revision, retry, loadDirectory]);
  return <li>
    <div className="file-directory-node">
      <button type="button" className="file-tree-toggle" disabled={disabled} aria-label={`${expanded ? 'Thu gọn' : 'Mở rộng'} ${area}/${path}`} aria-expanded={expanded} aria-controls={childId} onClick={() => setExpanded(value => !value)}>{expanded ? '−' : '+'}</button>
      <button type="button" className="file-directory-link" disabled={disabled} aria-current={area === currentArea && path === currentPath ? 'location' : undefined} onClick={() => onNavigate(area, path)}>{expanded ? <FolderOpen size={16}/> : <Folder size={16}/>}<span>{name}</span></button>
    </div>
    {expanded ? <ul id={childId}>
      {error ? <li><span role="status">Không tải được thư mục.</span> <button type="button" disabled={disabled} onClick={() => setRetry(value => value + 1)}>Thử lại</button></li> : children === null ? <li role="status">Đang tải…</li> : visibleFileEntries(children, props.showHidden ?? false).map(entry => <DirectoryNode {...props} key={entry.path} path={entry.path} name={entry.name}/>)}
    </ul> : null}
  </li>;
}

export function FileDirectoryTree(props: Omit<DirectoryProps, 'path' | 'name' | 'area'>) {
  const queue = useRef(Promise.resolve());
  const loadDirectory = useCallback((area: FileArea, path: string, signal: AbortSignal) => {
    const result = queue.current.then(() => {
      signal.throwIfAborted();
      return api.listFiles(props.accountId, area, path, signal);
    });
    queue.current = result.then(() => {}, () => {});
    return result;
  }, [props.accountId]);
  return <nav className="file-directory-tree" aria-label="Cây thư mục"><h3>Thư mục</h3><ul>{(['public_html', 'app', 'private', 'tmp'] as const).map(area => <DirectoryNode {...props} loadDirectory={loadDirectory} key={area} area={area} name={area} path=""/>)}</ul></nav>;
}

export function FileTransferDialog({ entry, operation, area, destination, validation, error, conflict, pending, disabled, onDestination, onSubmit, onCancel, onReturnFocus }: {
  entry: FileEntry; operation: FileOperation; area: FileArea; destination: string; validation: string | null;
  error: string | null; conflict: boolean; pending: boolean; disabled: boolean;
  onDestination: (value: string) => void; onSubmit: (event: FormEvent) => void; onCancel: () => void;
  onReturnFocus: () => void;
}) {
  const { dialog, input, onKeyDown } = useFileDialog(pending, error, onReturnFocus);
  const id = useId();
  return <dialog ref={dialog} className="file-transfer-dialog" tabIndex={-1} aria-labelledby={`${id}-title`} aria-describedby={`${id}-source`} aria-busy={pending} onCancel={event => { event.preventDefault(); if (!pending) onCancel(); }} onKeyDown={onKeyDown}>
    <form onSubmit={onSubmit}>
      <header><h2 id={`${id}-title`}>{operationLabel[operation]}</h2><button type="button" aria-label="Đóng hộp thoại" disabled={pending} onClick={onCancel}><X size={18}/></button></header>
      <div className="file-dialog-content">
        <p id={`${id}-source`}>{operation === 'rename' ? 'Đổi tên mục:' : operation === 'copy' ? 'Sao chép mục:' : 'Di chuyển mục:'} <strong className="mono file-name">{area}/{entry.path}</strong></p>
        <label htmlFor={`${id}-destination`}>{operation === 'rename' ? 'Tên mới' : `Đường dẫn đích trong ${area}/`}</label>
        <input ref={input} id={`${id}-destination`} className="input mono" autoFocus autoComplete="off" spellCheck={false} value={destination} disabled={pending || conflict} onChange={event => onDestination(event.target.value)} aria-invalid={Boolean(validation)} aria-describedby={`${id}-help`}/>
        <p id={`${id}-help`} className="field-hint">{validation || 'Thư mục cha phải có sẵn. Đích phải chưa tồn tại; không ghi đè hoặc gộp thư mục.'}</p>
        {operation === 'copy' ? <p className="field-hint">Sao chép cả nội dung thư mục, tối đa 8 MiB/tệp và trong ngân sách API. Không sao chép symlink hoặc hardlink.</p> : null}
        {error ? <p role="alert" className="banner error">{error}</p> : null}
        {conflict ? <p role="alert">Hủy và tải lại danh sách để lấy trạng thái mới. Không tự gửi lại thao tác.</p> : null}
        {pending ? <p role="status">Đang xử lý, vui lòng đợi…</p> : null}
      </div>
      <footer><button type="button" className="btn" disabled={pending} onClick={onCancel}>Hủy</button><button type="submit" className="btn btn-primary" disabled={disabled || Boolean(validation) || conflict}>{pending ? 'Đang xử lý…' : operationLabel[operation]}</button></footer>
    </form>
  </dialog>;
}
