import type { Extension } from '@codemirror/state';
import { javascript } from '@codemirror/lang-javascript';
import { html } from '@codemirror/lang-html';
import { css } from '@codemirror/lang-css';
import { json } from '@codemirror/lang-json';
import { php } from '@codemirror/lang-php';
import { java } from '@codemirror/lang-java';
import { python } from '@codemirror/lang-python';

/** Explicit splitting preserves every byte of mixed newline text, including literal CRs. */
export function lineSeparatorForText(text: string): '\n' | '\r\n' | '\r' {
  const separators = text.match(/\r\n|\r|\n/g);
  const first = separators?.[0];
  return first && separators.every(separator => separator === first)
    ? first as '\n' | '\r\n' | '\r'
    : '\n';
}

export function resolveEditorLanguage(path: string): { label: string; extension: Extension } {
  const name = path.replace(/\\/g, '/').split('/').pop()?.toLowerCase() ?? '';
  const extension = name.includes('.') ? name.slice(name.lastIndexOf('.') + 1) : '';
  switch (extension) {
    case 'js': case 'mjs': case 'cjs':
      return { label: 'JavaScript', extension: javascript() };
    case 'jsx':
      return { label: 'JSX', extension: javascript({ jsx: true }) };
    case 'ts': case 'mts': case 'cts':
      return { label: 'TypeScript', extension: javascript({ typescript: true }) };
    case 'tsx':
      return { label: 'TSX', extension: javascript({ typescript: true, jsx: true }) };
    case 'html': case 'htm':
      return { label: 'HTML', extension: html() };
    case 'css':
      return { label: 'CSS', extension: css() };
    case 'json':
      return { label: 'JSON', extension: json() };
    case 'php': case 'phtml':
      return { label: 'PHP', extension: php() };
    case 'java':
      return { label: 'Java', extension: java() };
    case 'py': case 'pyw':
      return { label: 'Python', extension: python() };
    default:
      return { label: 'Văn bản', extension: [] };
  }
}
