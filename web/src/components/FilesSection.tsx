import { useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent } from 'react';
import { api, ApiError } from '../api/client';
import type { Account, FileArea, FileDeleteGuard, FileEntry, FilesResponse } from '../api/types';
import { bytesToBase64, canLeaveFiles, childFilePath, contentBytes, editableText, fileDeleteConfirmed, filePathError, filePermissions, fileSize, MAX_FILE_BYTES, prepareFileDelete, sortFiles } from '../utils/files';
import { editorTextStatus, saveTextFile, type FileEditor } from '../utils/fileEditor';
import { formatDateTime } from '../utils/format';
import { useFileNavigation } from './FileNavigationGuard';
import { FileDirectoryTree, FileToolbar, FileTransferDialog } from './FileWorkspace';
import { FilePermissionsDialog } from './FilePermissionsDialog';
import { validPermissionMode } from '../utils/filePermissions';
import { FileArchiveDialog, type ArchiveAction } from './FileArchiveDialog';
import { archiveDestinationError, archiveSourcesError } from '../utils/archives';
import { FileCodeEditor } from './FileCodeEditor';
import { FileSettingsDialog } from './FileSettingsDialog';
import { FileCreateDialog } from './FileCreateDialog';
import { createEmptyDirectory, createEmptyFile, newFilePath } from '../utils/fileCreation';
import { hasHiddenPath, readShowHidden, saveShowHidden, visibleAncestor, visibleFileEntries } from '../utils/fileVisibility';

interface FilesSectionProps {
  account: Account;
  scopes: string[];
  csrfToken: string;
  busy?: boolean;
  refreshSignal?: number;
  onBusyChange?: (busy: boolean) => void;
}

function message(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 409) return 'Tệp hoặc thư mục đã thay đổi, hoặc đích đã tồn tại. Làm mới danh sách rồi chọn lại.';
    if (error.status === 413) return 'Thao tác vượt giới hạn xử lý tệp. Kiểm tra kích thước, số mục và ngân sách API rồi thử lại.';
    if (error.status === 403) return 'Không có quyền thao tác với mục này. Liên kết và tệp không thuộc tài khoản bị chặn.';
  }
  return error instanceof ApiError
    ? `${error.message} (${error.code}${error.requestId ? `, ${error.requestId}` : ''})`
    : error instanceof Error ? error.message : 'Yêu cầu tệp thất bại. Vui lòng thử lại.';
}

export function FileList({ entries, disabled, writeDisabled = disabled, canWrite, onOpen, onDownload, onDelete, onOrganize, selectedPath, selectedPaths, onSelect, onPermissions }: {
  entries: FileEntry[];
  disabled: boolean;
  writeDisabled?: boolean;
  canWrite: boolean;
  onOpen: (entry: FileEntry) => void;
  onDownload: (entry: FileEntry) => void;
  onDelete: (entry: FileEntry) => void;
  onOrganize?: (entry: FileEntry, operation:'rename'|'move'|'copy') => void;
  selectedPath?: string | null;
  selectedPaths?: readonly string[];
  onSelect?: (entry: FileEntry) => void;
  onPermissions?: (entry: FileEntry) => void;
}) {
  const actions = (entry: FileEntry) => entry.type === 'blocked' ? <span>Không được thao tác</span> : (
    <div className="header-actions">
      <button type="button" className="btn btn-sm" disabled={disabled || (entry.type === 'file' && entry.size > MAX_FILE_BYTES)} onClick={() => onOpen(entry)} aria-label={`${entry.type === 'directory' ? 'Mở thư mục' : 'Đọc UTF-8'} ${entry.path}`}>{entry.type === 'directory' ? 'Mở thư mục' : 'Đọc / sửa UTF-8'}</button>
      {entry.type === 'file' ? <button type="button" className="btn btn-sm" disabled={disabled || entry.size > MAX_FILE_BYTES} onClick={() => onDownload(entry)} aria-label={`Tải xuống ${entry.path}`}>Tải xuống</button> : null}
      {entry.type === 'file' && entry.size > MAX_FILE_BYTES ? <span className="field-hint">Tệp lớn hơn 8 MiB: có thể đổi tên, di chuyển hoặc xóa; không đọc và sao chép qua panel.</span> : null}
      {canWrite ? <button type="button" className="btn btn-sm btn-danger" disabled={writeDisabled} onClick={() => onDelete(entry)} aria-label={`Xóa ${entry.path}`}>Xóa</button> : null}
      {canWrite && onOrganize ? <details className="file-organize-menu"><summary>Thao tác khác</summary><div className="header-actions">{(['rename','copy','move'] as const).map(operation=><button type="button" key={operation} className="btn btn-sm" disabled={writeDisabled || !entry.version} onClick={()=>onOrganize(entry,operation)} aria-label={`${{rename:'Đổi tên',copy:'Sao chép',move:'Di chuyển'}[operation]} ${entry.path}`}>{{rename:'Đổi tên',copy:'Sao chép',move:'Di chuyển'}[operation]}</button>)}</div></details>:null}
    </div>
  );
  const isSelected = (entry:FileEntry) => selectedPaths ? selectedPaths.includes(entry.path) : selectedPath===entry.path;
  const type = (entry: FileEntry) => entry.type === 'directory' ? 'Thư mục' : entry.type === 'blocked' ? 'Bị chặn' : 'Tệp';
  const mode = (entry: FileEntry) => entry.mode && entry.type !== 'blocked' ? canWrite && onPermissions ? <button type="button" className="file-mode-button mono" disabled={writeDisabled || !entry.version} onClick={() => onPermissions(entry)} aria-label={`Đổi quyền ${entry.path}`}>{entry.mode}</button> : <span className="mono">{entry.mode}</span> : <span aria-label="Quyền chưa có dữ liệu">—</span>;
  return <>
    <div className="table-wrap desktop-table-wrap"><table className="data-table files-table">
      <caption className="sr-only">Tệp và thư mục, thời gian UTC+7</caption>
      <thead><tr><th>Tên</th><th>Kích thước</th><th>Sửa lần cuối (UTC+7)</th><th>Loại</th><th>Quyền</th><th>Thao tác</th></tr></thead>
      <tbody>{sortFiles(entries).map((entry) => <tr key={entry.path} className={isSelected(entry) ? 'file-selected' : undefined}>
        <td className="mono">{onSelect ? <span className="file-select"><input type="checkbox" aria-label={`Chọn ${entry.path}`} checked={isSelected(entry)} disabled={disabled || entry.type === 'blocked'} onChange={() => onSelect(entry)}/><button type="button" className="file-name-button" disabled={disabled || entry.type === 'blocked'} onClick={() => onSelect(entry)} onDoubleClick={() => onOpen(entry)}>{entry.name}</button></span> : entry.name}</td><td>{entry.type === 'file' ? fileSize(entry.size) : '-'}</td><td>{formatDateTime(entry.modified_at)}</td><td>{type(entry)}</td><td>{mode(entry)}</td><td>{onSelect ? entry.type === 'blocked' ? 'Bị chặn' : <button type="button" className="btn btn-sm" disabled={disabled || (entry.type === 'file' && entry.size > MAX_FILE_BYTES)} onClick={() => onOpen(entry)} aria-label={`${entry.type === 'directory' ? 'Mở thư mục' : 'Đọc UTF-8'} ${entry.path}`}>{entry.type === 'directory' ? 'Mở' : 'Xem'}</button> : actions(entry)}</td>
      </tr>)}</tbody>
    </table></div>
    <div className="mobile-card-list" role="list" aria-label="Tệp và thư mục">{sortFiles(entries).map((entry) => <div className={`mobile-row-card${isSelected(entry) ? ' file-selected' : ''}`} role="listitem" key={entry.path}>
      <div className="mono file-name">{onSelect ? <label className="file-select"><input type="checkbox" aria-label={`Chọn ${entry.path}`} checked={isSelected(entry)} disabled={disabled || entry.type === 'blocked'} onChange={() => onSelect(entry)}/>{entry.name}</label> : entry.name}</div><div className="mobile-row-meta">{type(entry)} · {entry.type === 'file' ? `${fileSize(entry.size)} · ` : ''}{formatDateTime(entry.modified_at)} (UTC+7) · Quyền: {mode(entry)}</div>{onSelect ? entry.type === 'blocked' ? 'Bị chặn' : <button type="button" className="btn btn-sm" disabled={disabled || (entry.type === 'file' && entry.size > MAX_FILE_BYTES)} onClick={() => onOpen(entry)} aria-label={`${entry.type === 'directory' ? 'Mở thư mục' : 'Đọc UTF-8'} ${entry.path}`}>{entry.type === 'directory' ? 'Mở thư mục' : 'Xem'}</button> : actions(entry)}
    </div>)}</div>
  </>;
}

export function FilesSection({ account, scopes, csrfToken, busy = false, refreshSignal = 0, onBusyChange }: FilesSectionProps) {
  const [area, setArea] = useState<FileArea>('public_html');
  const [path, setPath] = useState('');
  const [pathInput, setPathInput] = useState('');
  const [response, setResponse] = useState<FilesResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState('');
  const [revision, setRevision] = useState(0);
  const [pending, setPending] = useState(false);
  const inFlight = useRef(false);
  const [editor, setEditor] = useState<FileEditor | null>(null);
  const [showHidden, setShowHidden] = useState(readShowHidden);
  const [settings, setSettings] = useState<boolean | null>(null);
  const [creation, setCreation] = useState<{ kind: 'file' | 'directory'; name: string; directory: string } | null>(null);
  const [conflict, setConflict] = useState(false);
  const [upload, setUpload] = useState<File | null>(null);
  const uploadInput = useRef<HTMLInputElement>(null);
  const [target, setTarget] = useState<{ entry: FileEntry; guard: FileDeleteGuard } | null>(null);
  const [typedPath, setTypedPath] = useState('');
  const [organize,setOrganize]=useState<{entry:FileEntry;operation:'rename'|'move'|'copy'}|null>(null);
  const [destination,setDestination]=useState('');
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [permissionEntry, setPermissionEntry] = useState<FileEntry | null>(null);
  const [permissionMode, setPermissionMode] = useState('');
  const [archive, setArchive] = useState<{entry:FileEntry;operation:ArchiveAction;sources?:FileEntry[]}|null>(null);
  const [archiveDestination, setArchiveDestination] = useState('');
  const heading = useRef<HTMLHeadingElement>(null);
  const confirmInput = useRef<HTMLInputElement>(null);
  const ids = useId();
  const { register } = useFileNavigation();
  const permissions = filePermissions(account, scopes, busy || pending);
  const writeScope = scopes.includes('*') || scopes.includes('hosting.files.write');
  const dirty = Boolean(editor && editor.text !== editor.original);
  const editorStatus = editor ? editorTextStatus(editor.text, response?.limits.max_edit_bytes) : null;
  const latest = useRef({ dirty, pending });
  latest.current = { dirty, pending };
  const discard = () => window.confirm('Bỏ các thay đổi tệp chưa lưu?');
  const allowLeave = () => canLeaveFiles(latest.current.dirty, inFlight.current, discard);

  useLayoutEffect(() => register(() => canLeaveFiles(latest.current.dirty, inFlight.current, discard)), [register]);
  useEffect(() => {
    const beforeUnload = (event: BeforeUnloadEvent) => {
      if (latest.current.dirty || inFlight.current) { event.preventDefault(); event.returnValue = ''; }
    };
    window.addEventListener('beforeunload', beforeUnload);
    return () => window.removeEventListener('beforeunload', beforeUnload);
  }, []);
  useEffect(() => { if (target) confirmInput.current?.focus(); }, [target]);

  useEffect(() => {
    if (!permissions.read) { setResponse(null); setLoading(false); return; }
    const controller = new AbortController();
    setLoading(true);
    setSelectedPaths([]);
    setResponse(null);
    setLoadError(null);
    void api.listFiles(account.id, area, path, controller.signal).then((result) => {
      if (!controller.signal.aborted) setResponse(result);
    }).catch((err: unknown) => {
      if (!controller.signal.aborted) setLoadError(message(err));
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [account.id, area, path, permissions.read, revision, refreshSignal]);

  const run = async (work: () => Promise<void>, mutation = false) => {
    if (inFlight.current || (mutation && (!permissions.write || !csrfToken))) return;
    inFlight.current = true;
    setPending(true);
    onBusyChange?.(true);
    setError(null);
    setNotice('');
    try { await work(); }
    catch (err) {
      setError(message(err));
      if (err instanceof ApiError && err.status === 409) setConflict(true);
    } finally {
      inFlight.current = false;
      setPending(false);
      onBusyChange?.(false);
    }
  };

  const navigate = (nextArea: FileArea, nextPath: string) => {
    const invalid = filePathError(nextPath, true);
    if (invalid) { setError(invalid); return; }
    if (!showHidden && hasHiddenPath(nextPath)) { setError('Đường dẫn nằm trong thư mục ẩn. Bật Hiện tệp ẩn trong Thiết lập trước khi mở.'); return; }
    if (!allowLeave()) return;
    setEditor(null); setTarget(null); setOrganize(null); setPermissionEntry(null); setArchive(null); setSelectedPaths([]); setTypedPath(''); setConflict(false); setError(null); setNotice('');
    setArea(nextArea); setPath(nextPath); setPathInput(nextPath); setUpload(null);
    if (uploadInput.current) uploadInput.current.value = '';
  };

  const read = async (filePath: string) => {
    const content = await api.readFile(account.id, area, filePath);
    const bytes = contentBytes(content);
    return { content, bytes };
  };
  const open = (entry: FileEntry) => {
    if (entry.type === 'directory') { navigate(area, entry.path); return; }
    if (entry.type !== 'file' || entry.size > MAX_FILE_BYTES || !allowLeave()) return;
    void run(async () => {
      const { content, bytes } = await read(entry.path);
      const text = editableText(bytes, response?.limits.max_edit_bytes);
      if (text === null) { setNotice('Tệp nhị phân, chứa NUL, UTF-8 không hợp lệ hoặc quá giới hạn sửa. Chỉ tải xuống.'); return; }
      setEditor({ content, original: text, text }); setConflict(false);
    });
  };
  const download = (entry: FileEntry) => {
    if (entry.type !== 'file' || entry.size > MAX_FILE_BYTES) return;
    void run(async () => {
      const { bytes } = await read(entry.path);
      const url = URL.createObjectURL(new Blob([bytes], { type: 'application/octet-stream' }));
      const anchor = document.createElement('a');
      anchor.href = url; anchor.download = entry.name; document.body.appendChild(anchor);
      try { anchor.click(); } finally { anchor.remove(); window.setTimeout(() => URL.revokeObjectURL(url), 1000); }
    });
  };
  const save = () => {
    if (!editor || !dirty) return;
    void run(async () => {
      setEditor(await saveTextFile(csrfToken, account.id, editor, response?.limits.max_edit_bytes));
      setConflict(false); setNotice('Đã lưu tệp bằng API ghi nguyên tử.'); setRevision((value) => value + 1);
    }, true);
  };
  const createItem = (event: FormEvent) => {
    event.preventDefault();
    if (!creation) return;
    try { newFilePath(creation.directory, creation.name); } catch { return; }
    void run(async () => {
      const created = await (creation.kind === 'directory' ? createEmptyDirectory : createEmptyFile)(csrfToken, account.id, area, creation.directory, creation.name);
      setCreation(null); setConflict(false); setSelectedPaths([]); setRevision(value => value + 1);
      setNotice(`Đã tạo ${creation.kind === 'directory' ? 'thư mục' : 'tệp'} ${created}.${!showHidden && hasHiddenPath(created) ? ` Bật Hiện tệp ẩn trong Thiết lập để xem ${creation.kind === 'directory' ? 'thư mục' : 'tệp'} này.` : ''}`);
    }, true);
  };
  const uploadFile = (event: FormEvent) => {
    event.preventDefault();
    if (!upload || !allowLeave()) return;
    void run(async () => {
      if (upload.size > Math.min(MAX_FILE_BYTES, response?.limits.max_file_bytes ?? MAX_FILE_BYTES)) throw new Error('Tệp tải lên vượt giới hạn 8 MiB.');
      const next = childFilePath(path, upload.name);
      const bytes = new Uint8Array(await upload.arrayBuffer());
      // Empty expected hash makes uploads exclusive; stale listings cannot overwrite a file.
      await api.writeFile(csrfToken, account.id, { area, path: next, content_base64: bytesToBase64(bytes), expected_sha256: '' });
      setEditor(null); setConflict(false); setUpload(null);
      if (uploadInput.current) uploadInput.current.value = '';
      setNotice(`Đã tải lên ${next}.`); setRevision((value) => value + 1);
    }, true);
  };
  const prepareDelete = (entry: FileEntry) => {
    if (entry.type === 'blocked' || !permissions.write || !csrfToken || !allowLeave()) return;
    void run(async () => {
      const guard = await prepareFileDelete(entry, async (filePath) => (await read(filePath)).content);
      setTarget({ entry, guard }); setTypedPath(''); setEditor(null); setConflict(false);
    });
  };
  const remove = (event: FormEvent) => {
    event.preventDefault();
    if (!target || !fileDeleteConfirmed(typedPath, target.entry, target.guard.expected_sha256 ?? '', target.guard.expected_version)) return;
    void run(async () => {
      await api.deleteFile(csrfToken, account.id, area, target.entry.path, target.guard);
      setTarget(null); setNotice(`Đã xóa ${target.entry.path}.`); setConflict(false); setRevision((value) => value + 1);
    }, true);
  };
  const beginOrganize=(entry:FileEntry,operation:'rename'|'move'|'copy')=>{
    if(!permissions.write || !entry.version || !allowLeave())return;
    setEditor(null);setTarget(null);setPermissionEntry(null);setConflict(false);setOrganize({entry,operation});setDestination(operation==='rename'?entry.name:entry.path);setError(null);setNotice('');
  };
  const organizeDestination=organize?.operation==='rename'?(organize.entry.path.includes('/')?organize.entry.path.slice(0,organize.entry.path.lastIndexOf('/')+1):'')+destination:destination;
  const organizeError=organize ? (organize.operation==='rename'&&destination.includes('/')?'Tên mới không chứa dấu /.':filePathError(organizeDestination) || (organizeDestination===organize.entry.path?'Chọn tên hoặc đường dẫn mới.':organizeDestination.startsWith(organize.entry.path+'/')?'Không đặt thư mục vào bên trong chính nó.':null)):null;
  const submitOrganize=(event:FormEvent)=>{
    event.preventDefault();if(!organize || organizeError || !organize.entry.version)return;
    const attempt=organize;
    void run(async()=>{
      await api.organizeFile(csrfToken,account.id,{area,path:attempt.entry.path,operation:attempt.operation,destination:organizeDestination,expected_version:attempt.entry.version!});
      setOrganize(null);setSelectedPaths([]);setConflict(false);setNotice(`${{rename:'Đã đổi tên',move:'Đã di chuyển',copy:'Đã sao chép'}[attempt.operation]} thành ${organizeDestination}.`);setRevision(value=>value+1);
    },true);
  };

  const beginPermissions = (entry: FileEntry) => {
    if (!permissions.write || !csrfToken || !entry.version || !entry.mode || entry.type === 'blocked' || !allowLeave()) return;
    setEditor(null); setTarget(null); setOrganize(null); setConflict(false); setError(null); setNotice('');
    setPermissionEntry(entry); setPermissionMode('0' + entry.mode.slice(-3));
  };
  const submitPermissions = (event: FormEvent) => {
    event.preventDefault();
    if (!permissionEntry?.version || !validPermissionMode(permissionMode) || conflict || permissionMode === permissionEntry.mode) return;
    const entry = permissionEntry, mode = permissionMode;
    void run(async () => {
      await api.changeFilePermissions(csrfToken, account.id, {area, path: entry.path, mode, expected_version: entry.version!});
      setPermissionEntry(null); setSelectedPaths([]); setConflict(false); setNotice(`Đã đặt quyền ${mode} cho ${entry.path}.`); setRevision(value => value + 1);
    }, true);
  };
  const beginArchive = (entry:FileEntry, operation:ArchiveAction) => {
    if (!entry.version || entry.type==='blocked' || pending || !permissions.read || operation!=='preview'&&(!permissions.write||!csrfToken) || !allowLeave()) return;
    setEditor(null);setTarget(null);setOrganize(null);setPermissionEntry(null);setConflict(false);setError(null);setNotice('');
    setArchive({entry,operation});setArchiveDestination(operation==='compress'?entry.path+'.zip':entry.path.replace(/\.zip$/i,'')+'-extracted');
  };
  const submitArchive = (event:FormEvent) => {
    event.preventDefault();if(!archive || archive.operation==='preview' || !archive.entry.version || conflict) return;
    const invalid = archive.sources ? archiveSourcesError(archive.sources.map(source=>({path:source.path,expected_version:source.version!})),archiveDestination) : archiveDestinationError(archive.entry.path,archiveDestination,archive.operation);
    if(invalid)return;
    const attempt=archive;
    void run(async()=>{
      if(attempt.sources) await api.compressFiles(csrfToken,account.id,{area,destination:archiveDestination,sources:attempt.sources.map(source=>({path:source.path,expected_version:source.version!}))});
      else await api.archiveFile(csrfToken,account.id,{area,path:attempt.entry.path,destination:archiveDestination,operation:attempt.operation as 'compress'|'extract',expected_version:attempt.entry.version!});
      setArchive(null);setSelectedPaths([]);setConflict(false);setNotice(`${attempt.operation==='compress'?'Đã tạo ZIP':'Đã giải nén vào'} ${archiveDestination}.`);setRevision(value=>value+1);
    },true);
  };

  const disabled = pending || loading || !response || Boolean(loadError);
  const mutationDisabled = disabled || !permissions.write || !csrfToken;
  const visibleEntries = visibleFileEntries(response?.data ?? [], showHidden);
  const selectedEntries = visibleEntries.filter(entry=>selectedPaths.includes(entry.path));
  const selected = selectedEntries.length===1 ? selectedEntries[0] : null;
  const canCompressSelection = selectedEntries.length>0 && selectedEntries.every(entry=>entry.type!=='blocked' && /^[a-f0-9]{64}$/.test(entry.version ?? '') && (entry.type==='directory'||entry.size<=MAX_FILE_BYTES));
  const beginSelectionArchive = () => {
    if(!canCompressSelection || mutationDisabled)return;
    if(selectedEntries.length===1){beginArchive(selectedEntries[0],'compress');return;}
    if(!allowLeave())return;
    setEditor(null);setTarget(null);setOrganize(null);setPermissionEntry(null);setConflict(false);setError(null);setNotice('');
    const sources=selectedEntries.map(entry=>({...entry}));setArchive({entry:sources[0],operation:'compress',sources});setArchiveDestination(path?path+'/archive.zip':'archive.zip');
  };
  const components = path ? path.split('/') : [];
  const applySettings = (event: FormEvent) => {
    event.preventDefault();
    if (settings === null || inFlight.current) return;
    if (settings === showHidden) { setSettings(null); return; }
    const hidingContext = !settings && (hasHiddenPath(path) || Boolean(editor && hasHiddenPath(editor.content.path)));
    if (hidingContext && !allowLeave()) return;
    if (hidingContext) {
      setEditor(null);
      const parent = visibleAncestor(path); setPath(parent); setPathInput(parent);
    }
    setSelectedPaths([]); setTarget(null); setOrganize(null); setPermissionEntry(null); setArchive(null); setTypedPath(''); setConflict(false); setError(null);
    setShowHidden(settings);
    const persisted = saveShowHidden(settings);
    setNotice(persisted ? 'Đã lưu thiết lập hiển thị tệp.' : 'Đã áp dụng cho lần mở này. Trình duyệt không cho lưu thiết lập; tải lại trang sẽ dùng mặc định.');
    setSettings(null);
  };
  return <section className="card files-section" aria-label="Quản lý tệp">
    <div className="card-head"><h2 ref={heading} tabIndex={-1}>Quản lý tệp</h2>{permissions.read ? <div className="header-actions"><button type="button" className="btn btn-sm" disabled={pending || Boolean(archive || organize || permissionEntry || target || creation)} onClick={() => setSettings(showHidden)}>Thiết lập</button><button type="button" className="btn btn-sm" disabled={pending || loading} onClick={() => setRevision((value) => value + 1)}>Làm mới danh sách</button></div> : null}</div>
    {!permissions.read ? <p className="section-desc">Phiên cần quyền hosting.files.read và tài khoản chưa xóa để xem tệp. Quyền ghi được cấp riêng.</p> : <>
      {creation && writeScope ? <FileCreateDialog kind={creation.kind} area={area} name={creation.name} directory={creation.directory} pending={pending} disabled={mutationDisabled} error={error} onName={name => {setCreation(current => current ? {...current,name} : null);setError(null);setConflict(false);}} onDirectory={directory => {setCreation(current => current ? {...current,directory} : null);setError(null);setConflict(false);}} onSubmit={createItem} onCancel={() => {if (!inFlight.current) {setCreation(null);setError(null);setConflict(false);}}} onReturnFocus={() => heading.current?.focus()} /> : null}
      {settings !== null ? <FileSettingsDialog showHidden={settings} onShowHidden={setSettings} onSubmit={applySettings} onCancel={() => setSettings(null)} onReturnFocus={() => heading.current?.focus()} /> : null}
      <details className="tool-help"><summary>Giới hạn và chính sách tệp</summary><p className="section-desc">Chỉ đọc/sửa văn bản UTF-8; tệp nhị phân trong giới hạn chỉ tải xuống. Panel không đọc, sửa hoặc tải xuống tệp lớn hơn 8 MiB; có thể xóa bằng version metadata từ danh sách. Tệp nhỏ vẫn kiểm tra SHA-256 trước khi xóa. Tải lên tạo tệp mới, không ghi đè tên đã có.</p>
      <p className="section-desc">Bốn vùng: public_html, app, private, tmp. Có thể đọc và xóa khi vượt quota; ghi chỉ thành công nếu kernel còn cho phép cấp phát. Lưu nguyên tử khi đầy có thể cần xóa dữ liệu trước. Sau khi giảm dưới hạn mức, hệ thống tự gỡ disk_over_limit; khóa quản trị và thanh toán vẫn độc lập.</p></details>
        <FileToolbar selected={selected} disabled={disabled} writeDisabled={mutationDisabled} canWrite={writeScope} onOpen={open} onDownload={download} onDelete={prepareDelete} onOrganize={beginOrganize} onPermissions={beginPermissions} onArchive={beginArchive} onCompressSelection={beginSelectionArchive} canCompressSelection={canCompressSelection} onCreateFile={() => { if (!mutationDisabled) { setCreation({kind:"file",name:"",directory:path});setError(null);setConflict(false); } }} onCreate={() => {if (!mutationDisabled) {setCreation({kind:"directory",name:"",directory:path});setError(null);setConflict(false);}}} onUpload={() => uploadInput.current?.click()} onRefresh={() => {setSelectedPaths([]);setRevision(value => value + 1);}}/>
        <div className="file-selection-status"><span role="status">{selectedEntries.length ? `Đã chọn ${selectedEntries.length} mục` : 'Chọn mục để thao tác. Nhấp đúp tên để mở.'}</span><button type="button" className="btn btn-sm" disabled={disabled} onClick={()=>setSelectedPaths(visibleEntries.filter(entry=>entry.type!=='blocked').map(entry=>entry.path))}>Chọn tất cả</button><button type="button" className="btn btn-sm" disabled={pending||!selectedEntries.length} onClick={()=>setSelectedPaths([])}>Bỏ chọn tất cả</button>{selectedEntries.length>1?<span className="field-hint">Nhiều mục chỉ hỗ trợ nén chung; thao tác khác cần chọn một mục.</span>:null}{selectedEntries.length&&!canCompressSelection?<span className="field-hint">Có mục thiếu phiên bản hoặc vượt giới hạn nén.</span>:null}</div>
      <div className="file-locationbar">
      <div className="field"><label htmlFor={`${ids}-area`}>Vùng dữ liệu</label><select id={`${ids}-area`} className="input" value={area} disabled={pending} onChange={(event) => navigate(event.target.value as FileArea, '')}><option value="public_html">public_html</option><option value="app">app</option><option value="private">private</option><option value="tmp">tmp</option></select></div>
      <form className="field" onSubmit={(event) => { event.preventDefault(); navigate(area, pathInput); }}><label htmlFor={`${ids}-path`}>Đường dẫn thư mục tương đối (để trống cho gốc vùng)</label><div className="file-path-row"><input id={`${ids}-path`} className="input mono" value={pathInput} disabled={pending} onChange={(event) => setPathInput(event.target.value)} /><button type="submit" className="btn" disabled={pending}>Đi tới</button></div></form>
      </div>
      <nav aria-label="Đường dẫn thư mục" className="file-breadcrumbs"><button type="button" className="btn btn-sm" disabled={pending} onClick={() => navigate(area, '')}>{area}</button>{components.map((part, index) => <button type="button" className="btn btn-sm mono" key={index} disabled={pending} onClick={() => navigate(area, components.slice(0, index + 1).join('/'))}>{part}</button>)}</nav>
      {loading ? <p role="status">Đang tải danh sách tệp...</p> : null}
      {loadError ? <div className="banner error" role="alert"><span>{loadError}</span><button type="button" className="btn" disabled={loading || pending} onClick={() => setRevision((value) => value + 1)}>Thử lại danh sách</button></div> : null}
      {error && !organize && !permissionEntry && !archive && !creation ? <div className="banner error" role="alert">{error}</div> : null}
      {notice ? <p role="status" className="banner info">{notice}</p> : null}
      {pending ? <p role="status">Đang xử lý tệp, vui lòng đợi trước khi rời trang.</p> : null}
      <div className="file-workspace">
        <FileDirectoryTree key={account.id} accountId={account.id} currentArea={area} currentPath={path} disabled={pending} revision={revision + (refreshSignal ?? 0)} listing={response} onNavigate={navigate} showHidden={showHidden}/>
        <div className="file-browser-content">{response && !loading ? visibleEntries.length === 0 ? <p>{response.data.length === 0 ? 'Thư mục này trống.' : 'Không có mục hiển thị. Bật Hiện tệp ẩn trong Thiết lập để xem các mục đang bị ẩn.'}</p> : <FileList entries={visibleEntries} disabled={disabled} writeDisabled={mutationDisabled} canWrite={writeScope} onOpen={open} onDownload={download} onDelete={prepareDelete} onPermissions={selectedEntries.length>1?undefined:beginPermissions} selectedPaths={selectedPaths} onSelect={entry => setSelectedPaths(values=>values.includes(entry.path)?values.filter(value=>value!==entry.path):[...values,entry.path])}/> : <p>{loading ? 'Đang tải danh sách…' : 'Danh sách chưa tải được. Dùng nút Thử lại ở trên.'}</p>}</div>
      </div>
      {organize && writeScope ? <FileTransferDialog entry={organize.entry} operation={organize.operation} area={area} destination={destination} validation={organizeError} error={error} conflict={conflict} pending={pending} disabled={mutationDisabled} onDestination={setDestination} onSubmit={submitOrganize} onReturnFocus={() => heading.current?.focus()} onCancel={() => {if(inFlight.current)return;setOrganize(null);if(conflict){setSelectedPaths([]);setRevision(value => value + 1);}setConflict(false);setError(null);}}/> : null}
      {permissionEntry && writeScope ? <FilePermissionsDialog entry={permissionEntry} area={area} mode={permissionMode} pending={pending} conflict={conflict} error={error} disabled={mutationDisabled} onMode={setPermissionMode} onSubmit={submitPermissions} onReturnFocus={() => heading.current?.focus()} onCancel={() => {if(inFlight.current)return;setPermissionEntry(null);if(conflict){setSelectedPaths([]);setRevision(value => value + 1);}setConflict(false);setError(null);}}/> : null}
      {archive ? <FileArchiveDialog accountId={account.id} area={area} entry={archive.entry} sources={archive.sources} operation={archive.operation} destination={archiveDestination} pending={pending} disabled={mutationDisabled} error={error} conflict={conflict} onDestination={setArchiveDestination} onSubmit={submitArchive} onReturnFocus={()=>heading.current?.focus()} onCancel={(refresh)=>{if(inFlight.current)return;setArchive(null);if(conflict||refresh){setSelectedPaths([]);setRevision(value=>value+1);}setConflict(false);setError(null);}}/> : null}
      {writeScope ? <>
        {!permissions.write || busy ? <p className="field-hint">Ghi tệp chỉ khi tài khoản ready hoặc failed và không có tác vụ hosting đang chạy. Tạm khóa không chặn sửa tệp.</p> : null}
        <div className="form-grid">
          <form className="field" onSubmit={uploadFile}><label htmlFor={`${ids}-upload`}>Tải tệp mới lên (tối đa 8 MiB)</label><input ref={uploadInput} id={`${ids}-upload`} type="file" className="input" disabled={mutationDisabled} onChange={(event) => { const file = event.target.files?.[0] ?? null; setUpload(file); if (file && file.size > MAX_FILE_BYTES) setError('Tệp tải lên vượt giới hạn 8 MiB.'); }} /><button type="submit" className="btn" disabled={mutationDisabled || !upload || upload.size > MAX_FILE_BYTES}>Tải lên</button></form>
        </div>
      </> : <p className="field-hint">Phiên chỉ đọc tệp, không có quyền hosting.files.write.</p>}
      {editor ? <div className="field">
        <h3 className="file-name mono">{editor.content.path}</h3>
        <p className="field-hint">SHA-256: <span className="file-name mono">{editor.content.sha256}</span> · {dirty ? 'Có thay đổi chưa lưu' : 'Chưa thay đổi'}</p>
        <label htmlFor={`${ids}-text`}>Nội dung UTF-8 (tối đa 256 KiB theo byte)</label>
        <FileCodeEditor key={`${editor.content.area}/${editor.content.path}`} id={`${ids}-text`} path={editor.content.path} value={editor.text} readOnly={!permissions.write || pending} canSave={!mutationDisabled && dirty && Boolean(editorStatus?.valid)} onSave={save} onChange={text => setEditor(current => current ? { ...current, text } : null)} />
        <p className="field-hint">{editorStatus?.byteLength.toLocaleString('vi-VN')} / {(response?.limits.max_edit_bytes ?? 262144).toLocaleString('vi-VN')} byte UTF-8 · Ctrl/Cmd+S để lưu</p>
        {editorStatus && !editorStatus.valid ? <p role="alert">Nội dung vượt giới hạn sửa hoặc chứa ký tự không hợp lệ. Giảm nội dung trước khi lưu; bản sửa vẫn được giữ.</p> : null}
        {conflict ? <p role="alert">Tệp đã thay đổi hoặc thao tác xung đột. Bản sửa vẫn được giữ. Tải lại sẽ yêu cầu xác nhận bỏ bản sửa; không tự ghi đè.</p> : null}
        <div className="header-actions">{writeScope ? <button type="button" className="btn btn-primary" disabled={mutationDisabled || !dirty || !editorStatus?.valid} onClick={save}>Lưu tệp</button> : null}<button type="button" className="btn" disabled={pending} onClick={() => open({ name: '', path: editor.content.path, type: 'file', size: editor.content.size, modified_at: '' })}>Tải lại nội dung</button><button type="button" className="btn" disabled={pending} onClick={() => { if (allowLeave()) { setEditor(null); setConflict(false); } }}>Đóng nội dung</button></div>
      </div> : null}
      {target && writeScope ? <form className="field file-delete" onSubmit={remove} onKeyDown={(event) => { if (event.key === 'Escape' && !pending) setTarget(null); }}>
        <h3>Xác nhận xóa {target.entry.type === 'directory' ? 'thư mục rỗng' : 'tệp'}</h3>
        <p>Nhập đúng đường dẫn tương đối <strong className="mono file-name">{target.entry.path}</strong>. Thư mục phải rỗng; không xóa đệ quy. {target.guard.expected_version ? 'Kiểm tra optimistic version metadata từ danh sách trước khi xóa; đây không phải SHA nội dung, không đọc nội dung tệp lớn.' : target.entry.type === 'file' ? 'API sẽ kiểm tra hash vừa đọc trước khi xóa.' : ''}</p>
        <label htmlFor={`${ids}-delete`}>Đường dẫn xác nhận</label><input ref={confirmInput} id={`${ids}-delete`} className="input mono" autoComplete="off" value={typedPath} disabled={pending} onChange={(event) => setTypedPath(event.target.value)} />
        {conflict ? <p role="alert">Tệp đã đổi hoặc có xung đột. Hủy xóa và làm mới danh sách để lấy version mới trước khi xác nhận lại.</p> : null}
        <div className="header-actions"><button type="submit" className="btn btn-danger" disabled={mutationDisabled || conflict || !fileDeleteConfirmed(typedPath, target.entry, target.guard.expected_sha256 ?? '', target.guard.expected_version)}>Xóa vĩnh viễn</button>{target.entry.type === 'file' && !target.guard.expected_version ? <button type="button" className="btn" disabled={mutationDisabled} onClick={() => prepareDelete(target.entry)}>Đọc lại hash và xác nhận lại</button> : null}<button type="button" className="btn" disabled={pending} onClick={() => setTarget(null)}>Hủy xóa</button></div>
      </form> : null}
    </>}
  </section>;
}
