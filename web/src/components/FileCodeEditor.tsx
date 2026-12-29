import { Component, lazy, Suspense, type ReactNode } from 'react';

const CodeEditor = lazy(() => import('./CodeEditor').then(module => ({ default: module.CodeEditor })));

interface Props {
  id: string;
  value: string;
  path: string;
  readOnly: boolean;
  canSave: boolean;
  onChange: (value: string) => void;
  onSave: () => void;
}

function PlainEditor(props: Props) {
  return <textarea id={props.id} aria-label="Nội dung tệp" className="input mono file-editor" value={props.value} readOnly={props.readOnly} spellCheck={false}
    onChange={event => props.onChange(event.target.value)}
    onKeyDown={event => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') {
        event.preventDefault();
        if (!props.readOnly && props.canSave) props.onSave();
      }
    }} />;
}

class EditorBoundary extends Component<{ children: ReactNode; fallback: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  render() {
    return this.state.failed ? <><p role="status">Không tải được trình soạn thảo mã. Bạn vẫn có thể sửa và lưu bằng ô văn bản bên dưới.</p>{this.props.fallback}</> : this.props.children;
  }
}

export function FileCodeEditor(props: Props) {
  return <EditorBoundary fallback={<PlainEditor {...props} />}>
    <Suspense fallback={<><p role="status">Đang tải trình soạn thảo…</p><PlainEditor {...props} /></>}>
      <CodeEditor {...props} />
    </Suspense>
  </EditorBoundary>;
}
