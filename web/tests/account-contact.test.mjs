import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.account-contact-'));
const output = path.join(temp, 'test.cjs');
await esbuild.build({
  stdin: { contents: `export {AccountContactSection} from './src/components/AccountContactSection';
    export {api,ApiError} from './src/api/client';export {reset,render,flushEffects} from 'react';`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: output,
  define: { 'process.env.NODE_ENV': '"production"' },
  plugins: [{ name: 'hooks', setup(build) {
    build.onResolve({ filter: /^react$/ }, () => ({ path: 'hooks', namespace: 'test' }));
    build.onLoad({ filter: /.*/, namespace: 'test' }, () => ({ contents: `
      let states=[],cursor=0,effects=[],cleanups=[];
      export function reset(){for(const f of cleanups)f?.();states=[];cursor=0;effects=[];cleanups=[]}
      export function render(component,props){cursor=0;const wrapper=component(props);return wrapper.type(wrapper.props)}
      export function flushEffects(){const run=effects;effects=[];for(const f of run)f()}
      export function useState(initial){const i=cursor++;if(!(i in states))states[i]=typeof initial==='function'?initial():initial;return [states[i],v=>states[i]=typeof v==='function'?v(states[i]):v]}
      export function useRef(initial){return useState(()=>({current:initial}))[0]}
      export function useId(){return useState('contact-test-'+cursor)[0]}
      export function useEffect(effect,deps){const i=cursor++;if(!states[i]||deps.some((v,j)=>v!==states[i][j])){states[i]=deps;effects.push(()=>{cleanups[i]?.();cleanups[i]=effect()})}}
    ` }));
  } }],
});
const m = await import(pathToFileURL(output).href);
const originalFetch = globalThis.fetch;
test.afterEach(() => { m.reset(); globalThis.fetch = originalFetch; });
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const account = { id: 'host/a', email: 'old@example.com', lifecycle: 'ready', restrictions: [] };
const response = (value, status = 200) => new Response(JSON.stringify(value), { status });
const walk = tree => !tree || typeof tree !== 'object' ? [] : Array.isArray(tree)
  ? tree.flatMap(walk) : [tree, ...walk(tree.props?.children)];
const text = tree => tree == null || typeof tree === 'boolean' ? '' : typeof tree !== 'object'
  ? String(tree) : Array.isArray(tree) ? tree.map(text).join('') : text(tree.props?.children);
const nodes = (tree, type) => walk(tree).filter(node => node.type === type);
const button = (tree, label) => nodes(tree, 'button').find(node => text(node) === label);
const settle = async () => { for (let i = 0; i < 4; i++) await new Promise(resolve => setImmediate(resolve)); };
function setup(overrides = {}) {
  m.reset();
  const saved = [], props = { account, scopes: ['hosting.modify', 'hosting.read'], csrfToken: 'csrf', busy: false,
    onSaved: email => saved.push(email), onRefresh() {}, ...overrides };
  const render = () => { const tree = m.render(m.AccountContactSection, props); m.flushEffects(); return tree; };
  const click = label => { const control = button(render(), label); assert.ok(control, label); assert.equal(!!control.props.disabled, false, label); control.props.onClick(); };
  const edit = (value = 'new@example.com') => { click('Sửa email liên hệ'); nodes(render(), 'input')[0].props.onChange({ target: { value } }); };
  const submit = () => nodes(render(), 'form')[0].props.onSubmit({ preventDefault() {} });
  render();
  return { props, saved, render, click, edit, submit };
}

test('API uses explicit key, exact JSON, cookie credentials and validates only exact 200 contact replies', async () => {
  const calls = [], input = { email: 'new@localhost', expected_email: account.email };
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return response({ account_id: account.id, email: input.email }); };
  await m.api.updateAccountContact('csrf', account.id, input, 'retry-key');
  await m.api.updateAccountContact('csrf', account.id, input, 'retry-key');
  assert.equal(calls[0].url, '/api/v1/hosting-accounts/host%2Fa/contact');
  assert.equal(calls[0].options.method, 'PATCH');
  assert.equal(calls[0].options.credentials, 'same-origin');
  assert.equal(calls[0].options.headers['X-CSRF-Token'], 'csrf');
  assert.equal(calls[0].options.headers['Idempotency-Key'], 'retry-key');
  assert.equal(calls[0].options.body, calls[1].options.body);
  assert.deepEqual(JSON.parse(calls[0].options.body), input);
  for (const [payload, status] of [[{}, 200], [null, 200], [{ account_id: 'other', email: input.email }, 200],
    [{ account_id: account.id, email: 'other@localhost' }, 200], [{ account_id: account.id, email: input.email, extra: true }, 200],
    [{ account_id: account.id, email: input.email }, 201], [{}, 202]]) {
    globalThis.fetch = async () => response(payload, status);
    await assert.rejects(m.api.updateAccountContact('csrf', account.id, input, 'retry-key'), e => e.code === 'invalid_response');
  }
  globalThis.fetch = async () => new Response(null, { status: 204 });
  await assert.rejects(m.api.updateAccountContact('csrf', account.id, input, 'retry-key'), e => e.code === 'invalid_response');
});

test('cancel preserves original email and never requests; permission and lifecycle guard actions', async () => {
  let calls = 0;
  globalThis.fetch = async () => { calls++; throw new Error(); };
  const s = setup(); s.edit(); s.click('Hủy');
  assert.equal(nodes(s.render(), 'form').length, 0);
  s.click('Sửa email liên hệ'); assert.equal(nodes(s.render(), 'input')[0].props.value, account.email);
  const oldSubmit = nodes(s.render(), 'form')[0].props.onSubmit;
  s.props.scopes = ['hosting.read']; assert.equal(s.render(), null);
  oldSubmit({ preventDefault() {} }); await settle();
  assert.equal(calls, 0);
  for (const lifecycle of ['provisioning', 'deleting', 'deleted', 'suspended', 'unknown']) {
    const blocked = setup({ account: { ...account, lifecycle } });
    assert.equal(button(blocked.render(), 'Sửa email liên hệ').props.disabled, true);
  }
  for (const lifecycle of ['ready', 'failed']) {
    const allowed = setup({ account: { ...account, lifecycle, restrictions: ['admin_suspended'] } });
    assert.equal(button(allowed.render(), 'Sửa email liên hệ').props.disabled, false);
  }
  assert.equal(calls, 0);
});

test('ASCII validation rejects invalid email, accepts localhost; 400 preserves editable draft without raw error', async () => {
  const calls = [];
  globalThis.fetch = async (url, options) => { calls.push({ url, options }); return response({ code: 'invalid_contact', error: 'INTERNAL secret' }, 400); };
  const s = setup(); s.edit('mới@localhost'); s.submit(); await settle(); assert.equal(calls.length, 0);
  nodes(s.render(), 'input')[0].props.onChange({ target: { value: 'a@localhost' } });
  s.submit(); await settle();
  assert.equal(calls.length, 1);
  assert.equal(nodes(s.render(), 'input')[0].props.value, 'a@localhost');
  assert.equal(nodes(s.render(), 'input')[0].props.readOnly, false);
  assert.match(text(s.render()), /không hợp lệ/);
  assert.doesNotMatch(text(s.render()), /INTERNAL|invalid_contact|CSRF|revision/);
});

test('double submit sends once, confirms by GET, and stale props cannot erase successful email', async () => {
  let release; const calls = [];
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    if (options.method === 'PATCH') { await new Promise(resolve => { release = resolve; }); return response({ account_id: account.id, email: 'new@example.com' }); }
    return response({ ...account, email: 'new@example.com' });
  };
  const s = setup(); s.edit(); const form = nodes(s.render(), 'form')[0];
  form.props.onSubmit({ preventDefault() {} }); form.props.onSubmit({ preventDefault() {} });
  assert.equal(calls.length, 1); release(); await settle();
  assert.equal(calls.length, 2); assert.equal(calls[1].options.method, 'GET');
  assert.deepEqual(s.saved, ['new@example.com']);
  s.props.account = { ...account }; assert.match(text(s.render()), /new@example.com/);
  s.click('Sửa email liên hệ'); nodes(s.render(), 'input')[0].props.onChange({ target: { value: 'third@example.com' } });
  s.submit(); await settle();
  assert.equal(JSON.parse(calls[2].options.body).expected_email, 'new@example.com');
});

test('uncertain network, 5xx, 408, 429 and bad replies freeze exact payload and never auto-retry', async () => {
  for (const failure of ['network', 500, 408, 429, 'parse', 'shape', 202]) {
    const calls = []; let retry = false;
    globalThis.fetch = async (url, options) => {
      calls.push({ url, options });
      if (options.method !== 'PATCH') return response({ ...account, email: 'new@example.com' });
      if (retry) return response({ account_id: account.id, email: 'new@example.com' });
      if (failure === 'network') throw new Error('network');
      if (failure === 'parse') return new Response('{broken', { status: 200 });
      if (failure === 'shape') return response({ account_id: 'wrong', email: 'new@example.com' });
      return response({}, failure);
    };
    const s = setup(); s.edit(); s.submit(); await settle();
    assert.equal(calls.length, 1, String(failure));
    assert.equal(nodes(s.render(), 'input')[0].props.readOnly, true);
    assert.equal(button(s.render(), 'Hủy').props.disabled, true);
    retry = true; s.click('Kiểm tra và gửi lại'); await settle();
    assert.equal(calls.length, 3);
    assert.equal(calls[0].options.body, calls[1].options.body);
    assert.equal(calls[0].options.headers['Idempotency-Key'], calls[1].options.headers['Idempotency-Key']);
    assert.deepEqual(s.saved, ['new@example.com']);
  }
});

test('historical idempotent replay B is not published when confirmation GET shows current C', async () => {
  const calls = []; let attempts = 0;
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    if (options.method === 'PATCH') {
      if (++attempts === 1) throw new Error('lost response after A to B');
      return response({ account_id: account.id, email: 'new@example.com' });
    }
    return response({ ...account, email: 'current-c@example.com' });
  };
  const s = setup(); s.edit(); s.submit(); await settle();
  s.click('Kiểm tra và gửi lại'); await settle();
  assert.deepEqual(s.saved, []); assert.match(text(s.render()), /current-c@example.com/);
  assert.doesNotMatch(text(s.render()), /Đã lưu email/);
  assert.equal(button(s.render(), 'Kiểm tra và gửi lại'), undefined);
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, true);
  assert.equal(calls[0].options.body, calls[1].options.body);
  assert.equal(calls[0].options.headers['Idempotency-Key'], calls[1].options.headers['Idempotency-Key']);
});

test('known mutation success with failed or invalid GET requires reading again, never repeating PATCH', async () => {
  for (const result of ['network', { ...account, id: 'wrong' }, { ...account, email: null }, { ...account, lifecycle: 'unknown' }]) {
    const calls = [];
    globalThis.fetch = async (url, options) => {
      calls.push({ url, options });
      if (options.method === 'PATCH') return response({ account_id: account.id, email: 'new@example.com' });
      if (result === 'network') throw new Error();
      return response(result);
    };
    const s = setup(); s.edit(); s.submit(); await settle();
    assert.equal(calls.length, 2); assert.deepEqual(s.saved, []);
    assert.equal(button(s.render(), 'Kiểm tra và gửi lại'), undefined);
    assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, true);
    assert.ok(button(s.render(), 'Tải lại thông tin'));
    s.click('Hủy'); s.edit('another@example.com'); s.submit(); await settle();
    assert.equal(calls.length, 2);
    assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, true);
  }
});

test('409 conflicts and new props block stale comparisons until explicit reload or reopening', async () => {
  const calls = [];
  const latestAccount = { ...account, email: 'latest@example.com' };
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    return options.method === 'PATCH' ? response({ code: 'contact_conflict', error: 'RAW' }, 409) : response(latestAccount);
  };
  const s = setup({ onRefresh() { s.props.account = { ...latestAccount }; s.render(); } }); s.edit(); s.submit(); await settle();
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, true);
  s.submit(); assert.equal(calls.length, 1);
  s.click('Hủy'); s.edit('another@example.com'); s.submit();
  assert.equal(calls.length, 1);
  s.click('Tải lại thông tin'); await settle();
  nodes(s.render(), 'input')[0].props.onChange({ target: { value: 'next@example.com' } });
  s.submit(); await settle();
  assert.equal(JSON.parse(calls[2].options.body).expected_email, 'latest@example.com');
  s.props.account = { ...account, email: 'other@example.com' };
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, true);
  s.click('Hủy'); s.edit('another@example.com'); s.submit(); await settle();
  assert.equal(JSON.parse(calls[3].options.body).expected_email, 'other@example.com');
  assert.doesNotMatch(text(s.render()), /RAW|contact_conflict/);
});

test('explicit conflict reload preserves draft and unlocks after parent publishes matching contact values', async () => {
  const calls = [], fresh = { ...account, email: 'other-admin@example.test' };
  let attempts = 0;
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    if (options.method === 'PATCH') {
      if (++attempts === 1) return response({ code: 'contact_conflict' }, 409);
      return response({ account_id: account.id, email: 'conflict-draft@example.test' });
    }
    return response(attempts === 1 ? fresh : { ...fresh, email: 'conflict-draft@example.test' });
  };
  const s = setup({ onRefresh() { s.props.account = { ...fresh }; s.render(); } });
  s.edit('conflict-draft@example.test');
  s.props.account = { ...account, plan_name: 'unrelated-plan-update' };
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, false);
  s.submit(); await settle();
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, true);
  s.click('Tải lại thông tin'); await settle();
  assert.equal(nodes(s.render(), 'input')[0].props.value, 'conflict-draft@example.test');
  assert.equal(nodes(s.render(), 'input')[0].props.readOnly, false);
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, false);
  assert.match(text(s.render()), /other-admin@example.test/);
  s.props.account = { ...fresh };
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, false);
  s.submit(); await settle();
  const patches = calls.filter(call => call.options.method === 'PATCH');
  assert.deepEqual(JSON.parse(patches[1].options.body), {
    email: 'conflict-draft@example.test', expected_email: 'other-admin@example.test',
  });
  assert.deepEqual(s.saved, ['conflict-draft@example.test']);
});

test('ordinary changed contact props block the existing draft without silently rebasing its comparison', async () => {
  let calls = 0;
  globalThis.fetch = async () => { calls++; throw new Error(); };
  const s = setup(); s.edit('kept-draft@example.test');
  s.props.account = { ...account, email: 'external@example.test' };
  assert.equal(nodes(s.render(), 'input')[0].props.value, 'kept-draft@example.test');
  assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, true);
  s.submit(); await settle(); assert.equal(calls, 0);
});

test('explicit reload can repair empty and Unicode legacy emails using their exact comparison bytes', async () => {
  for (const legacyEmail of ['', 'liên-hệ@ví-dụ.test']) {
    const calls = [], fresh = { ...account, email: legacyEmail };
    let attempts = 0;
    globalThis.fetch = async (url, options) => {
      calls.push({ url, options });
      if (options.method === 'PATCH') {
        if (++attempts === 1) return response({ code: 'contact_conflict' }, 409);
        return response({ account_id: account.id, email: 'fixed@localhost' });
      }
      return response(attempts === 1 ? fresh : { ...fresh, email: 'fixed@localhost' });
    };
    const s = setup({ onRefresh() { s.props.account = { ...fresh }; s.render(); } });
    s.edit('fixed@localhost'); s.submit(); await settle();
    s.click('Tải lại thông tin'); await settle();
    assert.equal(nodes(s.render(), 'input')[0].props.value, 'fixed@localhost');
    assert.equal(button(s.render(), 'Lưu email liên hệ').props.disabled, false);
    s.submit(); await settle();
    const patches = calls.filter(call => call.options.method === 'PATCH');
    assert.deepEqual(JSON.parse(patches[1].options.body), { email: 'fixed@localhost', expected_email: legacyEmail });
    assert.deepEqual(s.saved, ['fixed@localhost']);
  }
});

test('pending discard requires a successful fresh read; failed refresh retains the exact retry', async () => {
  const calls = []; let fresh = false;
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    if (options.method === 'PATCH' || !fresh) throw new Error();
    return response({ ...account, email: 'latest@example.com', lifecycle: 'deleting' });
  };
  const s = setup(); s.edit(); s.submit(); await settle();
  assert.equal(button(s.render(), 'Bỏ yêu cầu đang chờ'), undefined);
  s.click('Tải lại thông tin'); await settle();
  assert.equal(button(s.render(), 'Bỏ yêu cầu đang chờ'), undefined);
  assert.ok(button(s.render(), 'Kiểm tra và gửi lại'));
  fresh = true; s.click('Tải lại thông tin'); await settle();
  assert.match(text(s.render()), /latest@example.com/);
  s.click('Bỏ yêu cầu đang chờ');
  assert.equal(button(s.render(), 'Kiểm tra và gửi lại'), undefined);
  assert.equal(button(s.render(), 'Sửa email liên hệ').props.disabled, true);
});

test('props or lifecycle changing during confirmation cannot publish a stale success', async () => {
  for (const mode of ['props', 'lifecycle', 'permission']) {
    let release;
    globalThis.fetch = async (_url, options) => {
      if (options.method === 'PATCH') return response({ account_id: account.id, email: 'new@example.com' });
      await new Promise(resolve => { release = resolve; });
      return response({ ...account, email: 'new@example.com', lifecycle: mode === 'lifecycle' ? 'deleting' : 'ready' });
    };
    const s = setup(); s.edit(); s.submit(); await settle();
    if (mode === 'props') s.props.account = { ...account, email: 'current@example.com' };
    if (mode === 'permission') s.props.scopes = [];
    s.render(); release(); await settle();
    assert.deepEqual(s.saved, []);
    if (mode !== 'permission') assert.doesNotMatch(text(s.render()), /Đã lưu email/);
  }
});
