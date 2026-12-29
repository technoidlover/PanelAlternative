import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'hn-code-editor-'));
const output = path.join(temp, 'editor.cjs');
await esbuild.build({ stdin: {
  contents: `export {EditorState} from '@codemirror/state'; export {syntaxTree} from '@codemirror/language'; export * from './src/utils/editorLanguage';`,
  resolveDir: fileURLToPath(new URL('..', import.meta.url)),
}, bundle: true, platform: 'node', format: 'cjs', outfile: output });
const { EditorState, syntaxTree, lineSeparatorForText, resolveEditorLanguage } = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));

test('editor round-trips uniform and mixed newlines, Unicode and empty source without silent normalization', () => {
  for (const source of ['', 'Xin chào', 'a\nb\n', 'a\r\nb\r\n', 'a\rb\r', 'a\r\nb\nc\r', '\ufeffhello\r\n']) {
    const state = EditorState.create({ doc: source, extensions: [EditorState.lineSeparator.of(lineSeparatorForText(source))] });
    assert.equal(state.sliceDoc(), source);
    assert.equal(state.update({ changes: { from: state.doc.length, insert: '!' } }).state.sliceDoc(), source + '!');
  }
});

test('filename resolution selects actual language parsers; unrecognized files remain plain text', () => {
  const samples = [
    ['INDEX.PHP', 'PHP', '<?php echo "hello";'], ['app.ts', 'TypeScript', 'let count: number = 1;'],
    ['app.tsx', 'TSX', 'const view = <div />;'], ['app.jsx', 'JSX', 'const view = <div />;'],
    ['index.html', 'HTML', '<p>Hello</p>'], ['site.css', 'CSS', 'p { color: red; }'],
    ['data.json', 'JSON', '{"ok":true}'], ['Main.java', 'Java', 'class Main {}'],
    ['main.py', 'Python', 'print("hello")'], ['app.cjs', 'JavaScript', 'let ok = true;'],
  ];
  for (const [filename, label, source] of samples) {
    const language = resolveEditorLanguage('folder/' + filename);
    assert.equal(language.label, label);
    const state = EditorState.create({ doc: source, extensions: [language.extension] });
    assert.ok(syntaxTree(state).length > 0, filename);
  }
  for (const name of ['.env', 'README', 'data.unknown', 'app.cs', 'plain.txt']) {
    const language = resolveEditorLanguage(name);
    assert.equal(language.label, 'Văn bản');
    const state = EditorState.create({ doc: '<script>alert(1)</script>', extensions: [language.extension] });
    assert.equal(syntaxTree(state).length, 0);
    assert.equal(state.sliceDoc(), '<script>alert(1)</script>');
  }
});
