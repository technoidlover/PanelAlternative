import assert from 'node:assert/strict';
import test from 'node:test';
import esbuild from 'esbuild';

const result = await esbuild.build({entryPoints:[new URL('../src/utils/format.ts', import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,format:'esm',platform:'node',write:false});
const {lifecycleLabel, formatDateTime, accountFilterState} = await import('data:text/javascript;base64,' + Buffer.from(result.outputFiles[0].text).toString('base64'));

test('ready with a remaining restriction is visibly suspended, not ready', () => {
  assert.equal(lifecycleLabel('ready', ['admin_suspended']).text, 'Đang khóa');
  assert.equal(lifecycleLabel('ready', []).text, 'Sẵn sàng');
  assert.equal(lifecycleLabel('deleting', ['admin_suspended']).text, 'Đang xóa');
  assert.equal(accountFilterState({lifecycle:'ready',restrictions:['admin_suspended']}), 'suspended');
  assert.equal(accountFilterState({lifecycle:'deleted',restrictions:['admin_suspended']}), 'deleted');
});

test('timestamps use the declared Vietnam timezone', () => {
  assert.match(formatDateTime('2026-12-02T00:00:00Z'), /07:00:00/);
});
