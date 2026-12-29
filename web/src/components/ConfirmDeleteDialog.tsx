import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import type { Account } from '../api/types';

interface ConfirmDeleteDialogProps {
  account: Account | null;
  submitting: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmDeleteDialog({
  account,
  submitting,
  onConfirm,
  onCancel,
}: ConfirmDeleteDialogProps) {
  const [typedName, setTypedName] = useState('');
  const titleId = useId();
  const descId = useId();
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    setTypedName('');
    if (!account) return;

    const prevActive = document.activeElement as HTMLElement | null;
    const focusTimer = window.setTimeout(() => {
      inputRef.current?.focus();
    }, 0);

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !submitting) {
        e.preventDefault();
        onCancel();
        return;
      }
      if (e.key === 'Tab' && panelRef.current) {
        const focusables = panelRef.current.querySelectorAll<HTMLElement>(
          'button:not(:disabled), input:not(:disabled), [href], [tabindex]:not([tabindex="-1"])',
        );
        if (focusables.length === 0) return;
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first.focus();
        }
      }
    };

    document.addEventListener('keydown', onKeyDown);
    return () => {
      window.clearTimeout(focusTimer);
      document.removeEventListener('keydown', onKeyDown);
      prevActive?.focus?.();
    };
  }, [account, submitting, onCancel]);

  if (!account) return null;

  const matches = typedName.trim() === account.username;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!matches || submitting) return;
    onConfirm();
  };

  return (
    <div
      className="modal-backdrop"
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget && !submitting) {
          onCancel();
        }
      }}
    >
      <div
        ref={panelRef}
        className="modal-panel"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={descId}
      >
        <h2 id={titleId}>Xác nhận xóa tài khoản hosting</h2>
        <p id={descId} className="section-desc">
          Hành động này sẽ thu hồi toàn bộ phiên đăng nhập, token và khóa gắn tài khoản{' '}
          <span className="mono">{account.username}</span>, đồng thời xóa tài khoản Linux, thư mục
          dữ liệu, systemd slice và cấu hình Nginx tương ứng trên nút. Tất cả tệp sao lưu cơ sở
          dữ liệu cục bộ của hosting cũng bị xóa vĩnh viễn; không được giữ để khôi phục hosting
          sau khi xóa.
        </p>

        <form onSubmit={handleSubmit} className="field">
          <label htmlFor={inputId}>
            Nhập chính xác <span className="mono">{account.username}</span> để xác nhận
          </label>
          <input
            ref={inputRef}
            id={inputId}
            className="input mono"
            type="text"
            value={typedName}
            onChange={(e) => setTypedName(e.target.value)}
            autoComplete="off"
            spellCheck={false}
            placeholder={account.username}
            disabled={submitting}
          />
          <div className="form-actions" style={{ marginTop: 12, justifyContent: 'flex-end' }}>
            <button
              type="button"
              className="btn"
              onClick={onCancel}
              disabled={submitting}
            >
              Hủy
            </button>
            <button
              type="submit"
              className="btn btn-danger-solid"
              disabled={!matches || submitting}
            >
              {submitting ? 'Đang gửi yêu cầu...' : 'Xác nhận xóa tài khoản'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
