import { useId, type FormEvent } from 'react';
import { X } from 'lucide-react';
import { useFileDialog } from '../hooks/useFileDialog';

export function FileSettingsDialog({ showHidden, onShowHidden, onSubmit, onCancel, onReturnFocus }: {
  showHidden: boolean; onShowHidden: (value: boolean) => void;
  onSubmit: (event: FormEvent) => void; onCancel: () => void; onReturnFocus: () => void;
}) {
  const id = useId();
  const { dialog, input, onKeyDown } = useFileDialog(false, null, onReturnFocus);
  return <dialog ref={dialog} className="file-transfer-dialog" aria-labelledby={`${id}-title`} tabIndex={-1} onKeyDown={onKeyDown}
    onCancel={event => { event.preventDefault(); onCancel(); }}>
    <form onSubmit={onSubmit}>
      <header><h2 id={`${id}-title`}>Thiết lập File Manager</h2><button type="button" onClick={onCancel} aria-label="Đóng thiết lập"><X size={20} /></button></header>
      <div className="file-dialog-content">
        <label className="file-hidden-choice"><input ref={input} type="checkbox" checked={showHidden} onChange={event => onShowHidden(event.target.checked)} />Hiện tệp ẩn (dotfiles)</label>
        <p className="field-hint">Hiện các tệp và thư mục có tên bắt đầu bằng dấu chấm, ví dụ .htaccess và .well-known.</p>
        <p className="field-hint">Áp dụng cho danh sách và cây thư mục trong bốn vùng. Lựa chọn được ghi nhớ trên trình duyệt này; không thay đổi quyền hoặc nội dung tệp.</p>
        <p className="field-hint">Khi ẩn thư mục đang mở, bạn sẽ trở về thư mục cha hiển thị được. Bản sửa chưa lưu sẽ cần xác nhận trước khi đóng.</p>
      </div>
      <footer><button type="button" className="btn" onClick={onCancel}>Hủy</button><button type="submit" className="btn btn-primary">Lưu thiết lập</button></footer>
    </form>
  </dialog>;
}
