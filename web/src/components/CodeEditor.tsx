import { useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { basicSetup } from 'codemirror';
import { Compartment, EditorState } from '@codemirror/state';
import { EditorView, type Command } from '@codemirror/view';
import { undo, redo, undoDepth, redoDepth } from '@codemirror/commands';
import { openSearchPanel } from '@codemirror/search';
import { lineSeparatorForText, resolveEditorLanguage } from '../utils/editorLanguage';
import './CodeEditor.css';

export interface CodeEditorProps {
  id: string;
  value: string;
  path: string;
  readOnly: boolean;
  onChange: (value: string) => void;
  onSave: () => void;
  canSave: boolean;
}

function contentAttributes(id: string, readOnly: boolean) {
  return { id, role: 'textbox', 'aria-label': 'Nội dung tệp', 'aria-multiline': 'true',
    'aria-readonly': String(readOnly), tabindex: '0', spellcheck: 'false', autocapitalize: 'off', autocorrect: 'off' };
}

function editorStatus(state: EditorState) {
  const head = state.selection.main.head;
  const line = state.doc.lineAt(head);
  return { line: line.number, column: head - line.from + 1, lines: state.doc.lines,
    undo: undoDepth(state) > 0, redo: redoDepth(state) > 0 };
}

export function CodeEditor(props: CodeEditorProps) {
  const { id, value, path, readOnly } = props;
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView | null>(null);
  const latest = useRef(props);
  const createState = useRef<((text: string) => EditorState) | null>(null);
  const [wrapping, setWrapping] = useState(false);
  const wrap = useRef(wrapping);
  const [compartments] = useState(() => ({ language: new Compartment(), permission: new Compartment(),
    attributes: new Compartment(), wrapping: new Compartment() }));
  const language = useMemo(() => resolveEditorLanguage(path), [path]);
  const [status, setStatus] = useState({ line: 1, column: 1, lines: 1, undo: false, redo: false });

  // Layout effects publish committed callbacks before the view can process input.
  useLayoutEffect(() => { latest.current = props; wrap.current = wrapping; });

  useLayoutEffect(() => {
    if (!host.current) return;
    createState.current = (text) => EditorState.create({
      doc: text,
      extensions: [
        basicSetup,
        EditorView.cspNonce.of(document.querySelector<HTMLMetaElement>('meta[name="hosting-style-nonce"]')?.content ?? ''),
        EditorState.phrases.of({
          'Find': 'Tìm kiếm', 'Replace': 'Thay bằng', 'next': 'Tiếp', 'previous': 'Trước',
          'all': 'Chọn kết quả', 'match case': 'Phân biệt hoa thường', 'regexp': 'Biểu thức chính quy',
          'by word': 'Nguyên từ', 'replace': 'Thay thế', 'replace all': 'Thay tất cả', 'close': 'Đóng tìm kiếm',
          'Go to line': 'Đi tới dòng', 'go': 'Đi', 'current match': 'Kết quả hiện tại', 'on line': 'ở dòng',
          'replaced match on line $': 'Đã thay kết quả ở dòng $', 'replaced $ matches': 'Đã thay $ kết quả',
        }),
        EditorState.lineSeparator.of(lineSeparatorForText(text)),
        compartments.language.of(resolveEditorLanguage(latest.current.path).extension),
        compartments.permission.of([
          EditorState.readOnly.of(latest.current.readOnly),
          EditorView.editable.of(!latest.current.readOnly),
        ]),
        compartments.attributes.of(EditorView.contentAttributes.of(
          contentAttributes(latest.current.id, latest.current.readOnly),
        )),
        compartments.wrapping.of(wrap.current ? EditorView.lineWrapping : []),
        // Covers every document-changing command, including an already-open replace panel.
        // External reloads use setState, so they do not need a write bypass.
        EditorState.transactionFilter.of(transaction =>
          transaction.docChanged && (transaction.startState.readOnly || latest.current.readOnly)
            ? [] : transaction),
        EditorView.updateListener.of(update => {
          if (update.docChanged || update.selectionSet || update.startState !== update.state) {
            setStatus(editorStatus(update.state));
          }
          if (update.docChanged) latest.current.onChange(update.state.sliceDoc());
        }),
      ],
    });
    const editor = new EditorView({ state: createState.current(latest.current.value), parent: host.current });
    view.current = editor;
    setStatus(editorStatus(editor.state));
    return () => {
      view.current = null;
      createState.current = null;
      editor.destroy();
    };
  }, [compartments]);

  useLayoutEffect(() => {
    const editor = view.current;
    // A prop echo must preserve selection, scroll, and history. A genuine reload must
    // discard history rather than letting undo resurrect a stale server revision.
    if (editor && createState.current && editor.state.sliceDoc() !== value) {
      editor.setState(createState.current(value));
      setStatus(editorStatus(editor.state));
    }
  }, [value]);

  useLayoutEffect(() => {
    view.current?.dispatch({ effects: compartments.language.reconfigure(language.extension) });
  }, [compartments, language]);

  useLayoutEffect(() => {
    view.current?.dispatch({ effects: [
      compartments.permission.reconfigure([EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly)]),
      compartments.attributes.reconfigure(EditorView.contentAttributes.of(contentAttributes(id, readOnly))),
    ] });
  }, [compartments, id, readOnly]);

  useLayoutEffect(() => {
    view.current?.dispatch({ effects: compartments.wrapping.reconfigure(wrapping ? EditorView.lineWrapping : []) });
  }, [compartments, wrapping]);

  function run(command: Command, editsDocument = false) {
    const editor = view.current;
    if (!editor || (editsDocument && (latest.current.readOnly || editor.state.readOnly))) return;
    command(editor);
    // Search owns focus in its panel; undo/redo return focus to the document.
    if (editsDocument) editor.focus();
  }

  function saveShortcut(event: KeyboardEvent<HTMLDivElement>) {
    if (!(event.ctrlKey || event.metaKey) || event.altKey || event.key.toLowerCase() !== 's') return;
    // Capture also handles the toolbar and search inputs, including read-only mode.
    event.preventDefault();
    event.stopPropagation();
    if (!event.repeat && latest.current.canSave && !latest.current.readOnly && !view.current?.state.readOnly) {
      latest.current.onSave();
    }
  }

  return <div className="code-editor" onKeyDownCapture={saveShortcut}>
    <div className="code-editor-toolbar" role="group" aria-label="Công cụ soạn thảo">
      <button type="button" className="btn btn-sm" onClick={() => run(openSearchPanel)}>Tìm / thay thế</button>
      <button type="button" className="btn btn-sm" disabled={readOnly || !status.undo} onClick={() => run(undo, true)}>Hoàn tác</button>
      <button type="button" className="btn btn-sm" disabled={readOnly || !status.redo} onClick={() => run(redo, true)}>Làm lại</button>
      <label className="code-editor-wrap"><input type="checkbox" checked={wrapping}
        onChange={event => setWrapping(event.target.checked)} />Ngắt dòng</label>
    </div>
    <div className="code-editor-host" ref={host} />
    <div className="code-editor-status" role="group" aria-label="Trạng thái soạn thảo">
      <span>{language.label} · {readOnly ? 'Chỉ đọc' : 'Có thể sửa'}</span>
      <span>Dòng {status.line}, cột {status.column} · {status.lines} dòng</span>
      <span>Ctrl / ⌘ S: lưu · Tab: chuyển điều khiển</span>
    </div>
  </div>;
}
