import { useEffect, useId, useState, type FormEvent } from 'react';
import { X } from 'lucide-react';
import { api, ApiError } from '../api/client';
import type { ArchivePreview, FileArea, FileEntry } from '../api/types';
import { useFileDialog } from '../hooks/useFileDialog';
import { archiveDestinationError, archiveSourcesError } from '../utils/archives';
import { fileSize } from '../utils/files';

export type ArchiveAction = 'compress' | 'extract' | 'preview';
export function FileArchiveDialog({ accountId, area, entry, sources, operation, destination, pending, disabled, error, conflict, onDestination, onSubmit, onCancel, onReturnFocus }: {
  accountId: string; area: FileArea; entry: FileEntry; operation: ArchiveAction; destination: string;
  sources?: FileEntry[];
  pending: boolean; disabled: boolean; error: string | null; conflict: boolean;
  onDestination: (value: string) => void; onSubmit: (event: FormEvent) => void;
  onCancel: (refresh?: boolean) => void; onReturnFocus: () => void;
}) {
  const id = useId(); const [preview, setPreview] = useState<ArchivePreview | null>(null);
  const [loading, setLoading] = useState(operation !== 'compress');
  const [failure, setFailure] = useState<{message:string; stale:boolean} | null>(null);
  const [retry, setRetry] = useState(0);
  const {dialog,input,onKeyDown} = useFileDialog(pending, error || failure?.message || null, onReturnFocus);
  const validation = operation === 'preview' ? null : sources && operation==='compress' ? archiveSourcesError(sources.map(source=>({path:source.path,expected_version:source.version!})),destination) : archiveDestinationError(entry.path,destination,operation);
  const label = operation === 'compress' ? 'Nén ZIP' : operation === 'extract' ? 'Giải nén ZIP' : 'Xem nội dung ZIP';
  useEffect(() => {
    if (operation === 'compress') return;
    const controller = new AbortController();setLoading(true);setPreview(null);setFailure(null);
    void api.previewArchive(accountId,area,entry.path,entry.version!,controller.signal).then(value => {if(!controller.signal.aborted)setPreview(value);}).catch((reason:unknown) => {
      if (!controller.signal.aborted) setFailure({message:reason instanceof ApiError ? reason.status === 409 ? 'ZIP đã thay đổi. Đóng và tải lại danh sách.' : `Không đọc được ZIP hợp lệ trong giới hạn xử lý (${reason.code}).` : 'Không đọc được ZIP. Kiểm tra kết nối rồi thử lại.',stale:reason instanceof ApiError && reason.status === 409});
    }).finally(() => {if(!controller.signal.aborted)setLoading(false);});
    return () => controller.abort();
  }, [accountId,area,entry.path,entry.version,operation,retry]);
  const cancel = () => onCancel(failure?.stale);
  return <dialog ref={dialog} className="file-transfer-dialog file-archive-dialog" tabIndex={-1} aria-labelledby={`${id}-title`} aria-describedby={`${id}-source`} aria-busy={pending} onKeyDown={onKeyDown} onCancel={event => {event.preventDefault();if(!pending)cancel();}}>
    <form onSubmit={event => {if(operation==='preview'||loading||failure||operation==='extract'&&!preview){event.preventDefault();return;}onSubmit(event);}}>
      <header><h2 id={`${id}-title`}>{label}</h2><button type="button" aria-label="Đóng hộp thoại" disabled={pending} onClick={cancel}><X size={18}/></button></header>
      <div className="file-dialog-content">
        <p id={`${id}-source`}>Nguồn: {sources ? <strong>{sources.length} mục trong cùng thư mục</strong> : <strong className="mono file-name">{area}/{entry.path}</strong>}</p>
        {sources?<div className="archive-preview" tabIndex={0} role="region" aria-label="Nguồn ZIP được chọn"><ul>{sources.map(source=><li key={source.path} className="mono file-name">{area}/{source.path}</li>)}</ul></div>:null}
        <p className="field-hint">Định dạng: ZIP. Tối đa 1.000 mục, 8 MiB/tệp, tổng dữ liệu giải nén 32 MiB; archive tối đa 8 MiB. Ngân sách API và quota hosting vẫn áp dụng.</p>
        {operation !== 'preview' ? <>
          <label htmlFor={`${id}-destination`}>{operation==='compress'?'Đường dẫn tệp ZIP mới':'Thư mục giải nén mới'} trong {area}/</label>
          <input ref={input} id={`${id}-destination`} className="input mono" autoFocus autoComplete="off" spellCheck={false} value={destination} disabled={pending||conflict} aria-invalid={Boolean(validation)} aria-describedby={`${id}-help`} onChange={event=>onDestination(event.target.value)}/>
          <p id={`${id}-help`} className="field-hint">{validation || 'Thư mục cha phải có sẵn, đích phải chưa tồn tại. Không ghi đè hoặc gộp dữ liệu.'}</p>
          {operation==='extract'?<p className="field-hint">Tạo thư mục mới chứa nội dung bên dưới. Tệp nhận quyền 0644, thư mục 0755. Archive chứa liên kết, tệp đặc biệt hoặc bit SUID/SGID/sticky bị từ chối.</p>:null}
        </>:null}
        {loading ? <p role="status">Đang kiểm tra ZIP và nội dung…</p>:null}
        {failure ? <div role="alert" className="banner error">{failure.message}{!failure.stale ? <button type="button" className="btn btn-sm" disabled={pending||loading} onClick={()=>setRetry(value=>value+1)}>Thử lại xem trước</button>:null}</div>:null}
        {preview ? <><p>{preview.entries.length} mục · {fileSize(preview.total_bytes)} sau giải nén</p><div className="archive-preview" tabIndex={0} role="region" aria-label="Danh sách nội dung ZIP"><table><caption className="sr-only">Nội dung ZIP đã kiểm tra</caption><thead><tr><th>Đường dẫn</th><th>Loại</th><th>Kích thước</th></tr></thead><tbody>{preview.entries.map(item=><tr key={item.path}><td className="mono">{item.path}</td><td>{item.type==='directory'?'Thư mục':'Tệp'}</td><td>{fileSize(item.size)}</td></tr>)}</tbody></table></div></>:null}
        {error ? <p role="alert" className="banner error">{error}</p>:null}
        {conflict?<p role="alert">Nguồn đã thay đổi hoặc đích tồn tại. Hủy để tải lại trạng thái; không tự gửi lại thao tác.</p>:null}
        {pending?<p role="status">Đang xử lý ZIP…</p>:null}
      </div>
      <footer><button type="button" className="btn" disabled={pending} onClick={cancel}>{operation==='preview'?'Đóng':'Hủy'}</button>{operation!=='preview'?<button type="submit" className="btn btn-primary" disabled={disabled||pending||conflict||Boolean(validation)||loading||Boolean(failure)||operation==='extract'&&!preview}>{label}</button>:null}</footer>
    </form>
  </dialog>;
}
