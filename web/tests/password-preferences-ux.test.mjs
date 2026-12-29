import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.password-preferences-ux-'));
const output = path.join(temp, 'test.cjs');
await esbuild.build({
  stdin: { contents: `export {LoginView} from './src/pages/LoginView';
    export {SessionPage} from './src/pages/SessionPage';
    export {AdminPasswordSection} from './src/components/AdminPasswordSection';
    export {PanelPasswordSection} from './src/components/PanelPasswordSection';
    export {reset,render,flushEffects} from 'react';`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: output,
  define: { 'process.env.NODE_ENV': '"production"' },
  plugins: [{ name: 'hooks', setup(build) {
    build.onResolve({ filter: /^react$/ }, () => ({ path: 'hooks', namespace: 'test' }));
    build.onLoad({ filter: /.*/, namespace: 'test' }, () => ({ contents: `
      let states=[],cursor=0,effects=[];
      export function reset(){states=[];cursor=0;effects=[]}
      export function render(component,props){cursor=0;return component(props)}
      export function flushEffects(){const run=effects;effects=[];for(const effect of run)effect()}
      export function useState(initial){const i=cursor++;if(!(i in states))states[i]=typeof initial==='function'?initial():initial;return [states[i],value=>states[i]=typeof value==='function'?value(states[i]):value]}
      export function useRef(initial){return useState(()=>({current:initial}))[0]}
      export function useId(){return useState('test-id-'+cursor)[0]}
      export function useEffect(effect,deps){const old=useState(null);if(!old[0]||deps.some((v,i)=>v!==old[0][i])){old[1](deps);effects.push(effect)}}
    ` }));
  } }],
});
const m = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const walk = tree => !tree || typeof tree !== 'object' ? [] : Array.isArray(tree)
  ? tree.flatMap(walk) : [tree, ...walk(tree.props?.children)];
const find = (tree, type) => walk(tree).filter(node => node.type === type);
const text = tree => tree == null || typeof tree === 'boolean' ? '' : typeof tree !== 'object'
  ? String(tree) : Array.isArray(tree) ? tree.map(text).join('') : text(tree.props?.children);
const event = { preventDefault() {} };
const settle = () => new Promise(resolve => setImmediate(resolve));
const password = 'Exact-Password!12345';
const account = { id: 'host_a', username: 'tenant', lifecycle: 'ready' };
const metadata = { enabled: true, revision: 1, updated_at: '2026-12-05T00:00:00Z',
  capabilities: { user_password_login: true, admin_password_login: false, mfa: false, self_service_recovery: false } };

test('password is primary for both roles; alternate sign-ins are collapsed without default security warnings', () => {
  for (const role of ['admin', 'user']) {
    m.reset();
    const tree = m.render(m.LoginView, { health: { role }, healthLoading: false,
      healthError: null, exchangingBootToken: false, bootExchangeError: null });
    assert.equal(find(tree, 'details').length, role === 'admin' ? 2 : 1);
    assert.ok(find(tree, 'details').every(node => !node.props.open));
    assert.equal(find(find(tree, 'form')[0], 'input')[1].props.autoComplete, 'current-password');
    assert.match(text(find(tree, 'h1')[0]), role === 'admin' ? /quản trị/ : /người dùng/);
    assert.doesNotMatch(text(tree), /MFA|khôi phục|\/healthz|Request:|208[37]|bootstrap/);
    assert.equal(find(tree, 'a').length, 0);
  }
});

test('session diagnostics are collapsed after passwords and never render the csrf secret', () => {
  for (const role of ['admin', 'user']) {
    const tree = m.SessionPage({ session: { role, csrf_token: 'secret-csrf-value',
      scopes: ['hosting.read'], admin: { username: 'operator' }, hosting: account },
      onLogout() {}, loggingOut: false, onSessionCleared() {} });
    assert.equal(text(find(tree, 'h1')[0]), 'Mật khẩu & bảo mật');
    const details = find(tree, 'details')[0];
    assert.equal(details.props.open, undefined);
    assert.equal(text(find(details, 'summary')[0]), 'Chi tiết phiên');
    assert.match(text(details), /CSRF.*bộ nhớ.*không lưu.*localStorage.*sessionStorage/);
    assert.doesNotMatch(text(tree), /secret-csrf-value/);
    const children = tree.props.children.filter(Boolean);
    assert.ok(children.findIndex(node => typeof node.type === 'function') < children.indexOf(details));
  }
});

test('login connection failures offer a real retry without exposing technical backend messages', () => {
  m.reset();
  let retries = 0;
  const tree = m.render(m.LoginView, { health: null, healthLoading: false,
    healthError: 'HTTP 503 /healthz', bootExchangeError: 'HTTP 401 internal token failure',
    exchangingBootToken: false, onRetryHealth() { retries++; } });
  assert.doesNotMatch(text(tree), /HTTP|\/healthz|internal token failure/);
  assert.match(text(tree), /yêu cầu liên kết mới/);
  find(tree, 'button').find(node => text(node) === 'Thử lại').props.onClick();
  assert.equal(retries, 1);
});

test('admin password metadata keeps username and update date without revision or default recovery warnings', async () => {
  const original = globalThis.fetch;
  try {
    m.reset();
    globalThis.fetch = async () => new Response(JSON.stringify({ username: 'operator', enabled: true,
      revision: 18, updated_at: metadata.updated_at }), { status: 200 });
    const props = { username: 'operator', csrfToken: 'csrf', onSessionCleared() {} };
    m.render(m.AdminPasswordSection, props); m.flushEffects(); await settle();
    const tree = m.render(m.AdminPasswordSection, props);
    assert.match(text(tree), /Tên đăng nhậpoperator/);
    assert.match(text(tree), /Cập nhật lần cuối/);
    assert.doesNotMatch(text(tree), /Revision|MFA|khôi phục|2087/);
    assert.ok(find(tree, 'input').every(node => !node.props.disabled));
  } finally { globalThis.fetch = original; }
});

test('own-password change still clears fields, prevents duplicate submits and locks uncertain outcomes without retries', async () => {
  const original = globalThis.fetch;
  try {
    for (const status of [204, 401, 429, 500, 200]) {
      m.reset();
      let cleared = 0, resolveChange;
      const calls = [];
      const props = { account, scopes: ['hosting.read'], csrfToken: 'csrf', onSessionCleared() { cleared++; } };
      globalThis.fetch = async (url, options) => {
        calls.push({ url, options });
        if (options.method === 'GET') return new Response(JSON.stringify(metadata), { status: 200 });
        return new Promise(resolve => { resolveChange = () => resolve(new Response(status === 204 ? null : '{}', { status })); });
      };
      m.render(m.PanelPasswordSection, props); m.flushEffects(); await settle();
      let tree = m.render(m.PanelPasswordSection, props);
      assert.doesNotMatch(text(tree), /Revision|MFA|hosting\.panel_passwords/);
      for (const input of find(tree, 'input')) input.props.onChange({ target: { value: password } });
      tree = m.render(m.PanelPasswordSection, props);
      const submit = find(tree, 'form')[0].props.onSubmit;
      const pending = submit(event);
      await submit(event);
      tree = m.render(m.PanelPasswordSection, props);
      assert.ok(find(tree, 'input').every(node => node.props.value === '' && node.props.disabled));
      assert.equal(calls.length, 2);
      assert.deepEqual(JSON.parse(calls[1].options.body), { current_password: password, new_password: password });
      resolveChange(); await pending; await settle();
      assert.equal(cleared, status === 204 ? 1 : 0);
      tree = m.render(m.PanelPasswordSection, props);
      if ([429, 500, 200].includes(status)) {
        assert.ok(find(tree, 'input').every(node => node.props.disabled));
        await find(tree, 'form')[0].props.onSubmit(event);
        assert.equal(calls.length, 2);
        find(tree, 'button').find(node => text(node) === 'Về đăng nhập với mật khẩu mới').props.onClick();
        assert.equal(cleared, 1);
      } else if (status === 401) {
        assert.ok(find(tree, 'input').every(node => !node.props.disabled));
      }
    }
  } finally { globalThis.fetch = original; }
});

test('admin reset retry retains the original idempotency key and payload', async () => {
  const original = globalThis.fetch;
  try {
    m.reset();
    const calls = [];
    const props = { account, scopes: ['hosting.read', 'hosting.panel_passwords'], csrfToken: 'csrf' };
    globalThis.fetch = async (url, options) => {
      calls.push({ url, options });
      if (options.method === 'GET') return new Response(JSON.stringify(metadata), { status: 200 });
      return calls.length === 2 ? new Response('{}', { status: 500 })
        : new Response(JSON.stringify(metadata), { status: 200 });
    };
    m.render(m.PanelPasswordSection, props); m.flushEffects(); await settle();
    let tree = m.render(m.PanelPasswordSection, props);
    find(tree, 'input')[0].props.onChange({ target: { value: password } });
    tree = m.render(m.PanelPasswordSection, props);
    await find(tree, 'form')[0].props.onSubmit(event); await settle();
    tree = m.render(m.PanelPasswordSection, props);
    find(tree, 'button').find(node => text(node) === 'Thử lại cùng yêu cầu').props.onClick();
    await settle();
    assert.equal(calls.length, 3);
    assert.equal(calls[1].options.headers['Idempotency-Key'], calls[2].options.headers['Idempotency-Key']);
    assert.equal(calls[1].options.body, calls[2].options.body);
    assert.deepEqual(JSON.parse(calls[1].options.body), { expected_revision: 1, password });
  } finally { globalThis.fetch = original; }
});
