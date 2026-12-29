import { useEffect, useRef, type KeyboardEvent } from 'react';

export function useFileDialog(pending: boolean, error: string | null, onReturnFocus: () => void) {
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const fallback = useRef(onReturnFocus); fallback.current = onReturnFocus;
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const node = dialog.current; node?.showModal(); input.current?.select();
    return () => {
      node?.close();
      if (previous?.isConnected && !previous.hasAttribute('disabled') && previous.getClientRects().length) previous.focus();
      else fallback.current();
    };
  }, []);
  useEffect(() => { if (pending || error) dialog.current?.focus(); }, [pending, error]);
  const onKeyDown = (event: KeyboardEvent<HTMLDialogElement>) => {
    if (event.key !== 'Tab') return;
    const fields = [...event.currentTarget.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])')].filter(node => node.getClientRects().length);
    const first = fields[0], last = fields.at(-1);
    if (!first) { event.preventDefault(); event.currentTarget.focus(); }
    else if (event.shiftKey && (document.activeElement === first || document.activeElement === event.currentTarget)) { event.preventDefault(); last?.focus(); }
    else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
  };
  return { dialog, input, onKeyDown };
}
