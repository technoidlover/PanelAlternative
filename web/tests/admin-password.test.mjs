import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.admin-password-'));
const output = path.join(temp, 'test.cjs');
const hooks = `
let states=[],cursor=0,effects=[];
export function reset(){states=[];cursor=0;effects=[]}
export function render(component,props){cursor=0;return component(props)}
export function flushEffects(){const run=effects;effects=[];for(const effect of run)effect()}
export function useState(initial){const i=cursor++;if(!(i in states))states[i]=typeof initial==='function'?initial():initial;return [states[i],value=>states[i]=typeof value==='function'?value(states[i]):value]}
export function useRef(initial){return useState(()=>({current:initial}))[0]}
export function useId(){return useState('test-id-'+cursor)[0]}
export function useEffect(effect,deps){const old=useState(null);if(!old[0]||deps.some((v,i)=>v!==old[0][i])){old[1](deps);effects.push(effect)}}
`;
await esbuild.build({
  stdin: { contents: `export * from './src/utils/adminPassword';export * from './src/utils/panelPassword';export {api,ApiError} from './src/api/client';export {LoginView} from './src/pages/LoginView';export {SessionPage} from './src/pages/SessionPage';export {AdminPasswordSection,adminPasswordOutcomeUnknown} from './src/components/AdminPasswordSection';export {reset,render,flushEffects} from 'react';`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: output, define: { 'process.env.NODE_ENV': '"production"' },
  plugins: [{ name: 'hooks', setup(build) {
    build.onResolve({ filter: /^react$/ }, () => ({ path: 'hooks', namespace: 'test' }));
    build.onLoad({ filter: /.*/, namespace: 'test' }, () => ({ contents: hooks }));
  } }],
});
const m = await import(pathToFileURL(output).href);
test.after(() => fs.rmSync(temp, { recursive: true, force: true }));
const session = { role: 'admin', csrf_token: 'a'.repeat(64), scopes: ['*'], admin: { username: 'operator' } };
const metadata = { username: 'operator', enabled: true, revision: 1, updated_at: '2026-12-06T00:00:00Z' };
const password = 'Exact-Password!12345';
const walk = tree => !tree || typeof tree !== 'object' ? [] : Array.isArray(tree)
  ? tree.flatMap(walk) : [tree, ...walk(tree.props?.children)];
const find = (tree, type) => walk(tree).filter(node => node.type === type);
const event = { preventDefault() {} };
const settle = () => new Promise(resolve => setImmediate(resolve));
const loginProps = role => ({ health: { role, status: 'ok' }, healthLoading: false, healthError: null,
  exchangingBootToken: false, bootExchangeError: null, onRetryHealth() {}, onAuthenticated() {} });

test('strict admin metadata and login envelopes reject invalid identities, roles, csrf, scopes and secret fields', () => {
  assert.equal(m.validAdminPasswordSession(session), true);
  for (const value of [null, {}, { ...session, role: 'user' }, { ...session, admin: null },
    { ...session, admin: { username: ' ' } }, { ...session, csrf_token: 'bad' },
    { ...session, scopes: '*' }, { ...session, scopes: [7] }]) assert.equal(m.validAdminPasswordSession(value), false);
  assert.equal(m.validAdminPasswordMetadata(metadata), true);
  assert.equal(m.validAdminPasswordMetadata({ ...metadata, enabled: false }), true);
  for (const value of [{ ...metadata, password }, { ...metadata, username: '' }, { ...metadata, enabled: 1 },
    { ...metadata, revision: -1 }, { ...metadata, revision: 1.5 }, { ...metadata, revision: 2147483647 },
    { ...metadata, updated_at: 'bad' }, { ...metadata, updated_at: null }, { ...metadata, revision: 0 }]) assert.equal(m.validAdminPasswordMetadata(value), false);
  for (const value of ['!'.repeat(16), '~'.repeat(128)]) assert.equal(m.validPanelPassword(value), true);
  for (const value of ['!'.repeat(15), '!'.repeat(129), password + ' ', password + '\n', 'é'.repeat(16)]) assert.equal(m.validPanelPassword(value), false);
  for (const admin_password_login of [true, false]) assert.equal(m.validPanelPasswordMetadata({
    enabled: true, revision: 1, updated_at: metadata.updated_at,
    capabilities: { user_password_login: true, admin_password_login, mfa: false, self_service_recovery: false },
  }), true);
});

test('admin APIs send exact sensitive payloads, same-origin cookies, csrf and abort signal without retry keys', async () => {
  const original = globalThis.fetch, calls = [];
  const ctrl = new AbortController();
  globalThis.fetch = async (url, options) => {
    calls.push({ url, options });
    return options.method === 'POST' && url.endsWith('/admin-password') ? new Response(null, { status: 204 })
      : new Response(JSON.stringify(url.endsWith('-login') ? session : metadata), { status: 200 });
  };
  try {
    await m.api.loginAdminPassword('operator', password);
    await m.api.getAdminPassword(ctrl.signal);
    await m.api.changeAdminPassword('csrf', password, 'Next-Password!12345');
    assert.equal(calls[0].url, '/api/v1/browser/admin-password-login');
    assert.deepEqual(JSON.parse(calls[0].options.body), { username: 'operator', password });
    assert.equal(calls[1].url, '/api/v1/browser/admin-password');
    assert.equal(calls[1].options.method, 'GET');
    assert.equal(calls[1].options.signal, ctrl.signal);
    assert.equal(calls[2].options.headers['X-CSRF-Token'], 'csrf');
    assert.deepEqual(JSON.parse(calls[2].options.body), { current_password: password, new_password: 'Next-Password!12345' });
    for (const { options } of calls) {
      assert.equal(options.credentials, 'same-origin');
      assert.equal(options.headers['Idempotency-Key'], undefined);
    }
  } finally { globalThis.fetch = original; }
});

test('all admin API failures sanitize backend bodies and request IDs; malformed and asynchronous success is rejected', async () => {
  const original = globalThis.fetch;
  const operations = [() => m.api.loginAdminPassword('operator', password), () => m.api.getAdminPassword(), () => m.api.changeAdminPassword('csrf', password, password)];
  try {
    for (const status of [401, 403, 429, 500, 202]) {
      globalThis.fetch = async () => new Response(JSON.stringify({ error: password, code: password }), { status, headers: { 'X-Request-ID': password } });
      for (const operation of operations) await assert.rejects(operation(), error => error instanceof m.ApiError &&
        ![error.message, error.code, error.requestId].some(value => value.includes(password)));
    }
    globalThis.fetch = async () => new Response('{}', { status: 200 });
    for (const operation of operations) await assert.rejects(operation(), error => error.code === 'invalid_response');
    globalThis.fetch = async () => new Response(null, { status: 204 });
    await assert.rejects(operations[0](), error => error.code === 'invalid_response');
    await assert.rejects(operations[1](), error => error.code === 'invalid_response');
    for (const status of [408, 429, 500, 200]) assert.equal(m.adminPasswordOutcomeUnknown(new m.ApiError(status, '', '', '')), true);
    assert.equal(m.adminPasswordOutcomeUnknown(new Error('offline')), true);
    assert.equal(m.adminPasswordOutcomeUnknown(new m.ApiError(401, '', '', '')), false);
  } finally { globalThis.fetch = original; }
});

test('primary form serves both roles, selects only its endpoint, clears on every submit and hides advanced forms', async () => {
  const original = globalThis.fetch;
  try {
    for (const role of ['admin', 'user']) {
      m.reset();
      const props = loginProps(role), calls = [];
      globalThis.fetch = async (url, options) => { calls.push({ url, options }); return new Response('{}', { status: 401 }); };
      let tree = m.render(m.LoginView, props);
      const details = find(tree, 'details');
      assert.equal(details.length, role === 'admin' ? 2 : 1);
      assert.ok(details.every(node => !node.props.open));
      let form = find(tree, 'form')[0];
      let inputs = find(form, 'input');
      assert.equal(inputs[0].props.autoComplete, 'username');
      assert.equal(inputs[1].props.autoComplete, 'current-password');
      inputs[0].props.onChange({ target: { value: 'operator' } });
      inputs[1].props.onChange({ target: { value: password } });
      tree = m.render(m.LoginView, props);
      const pending = find(tree, 'form')[0].props.onSubmit(event);
      tree = m.render(m.LoginView, props);
      assert.equal(find(find(tree, 'form')[0], 'input')[1].props.value, '');
      await pending;
      assert.equal(calls.length, 1);
      assert.equal(calls[0].url, role === 'admin' ? '/api/v1/browser/admin-password-login' : '/api/v1/browser/password-login');
      tree = m.render(m.LoginView, props);
      find(find(tree, 'form')[0], 'input')[1].props.onChange({ target: { value: 'invalid' } });
      tree = m.render(m.LoginView, props);
      await find(tree, 'form')[0].props.onSubmit(event);
      assert.equal(find(find(m.render(m.LoginView, props), 'form')[0], 'input')[1].props.value, '');
      assert.equal(calls.length, 1);
    }
    for (const overrides of [{ health: null }, { healthLoading: true }, { healthError: 'offline' }]) {
      m.reset();
      const tree = m.render(m.LoginView, { ...loginProps('admin'), ...overrides });
      assert.equal(walk(tree).some(node => node.type === 'input' && node.props.autoComplete === 'current-password'), false);
    }
  } finally { globalThis.fetch = original; }
});

test('session settings exist only for admin password identities; 204 clears session without logout, ambiguous results never retry', async () => {
  for (const value of [session, { ...session, admin: undefined }, { ...session, role: 'user' }]) {
    const tree = m.SessionPage({ session: value, onLogout() {}, loggingOut: false, onSessionCleared() {} });
    assert.equal(walk(tree).some(node => node.type === m.AdminPasswordSection), value.role === 'admin' && !!value.admin);
  }
  const original = globalThis.fetch;
  try {
    for (const status of [204, 200, 500, 401]) {
      m.reset();
      let cleared = 0;
      const calls = [];
      const props = { username: 'operator', csrfToken: 'csrf', onSessionCleared() { cleared++; } };
      globalThis.fetch = async (url, options) => {
        calls.push({ url, options });
        return options.method === 'GET' ? new Response(JSON.stringify(metadata), { status: 200 })
          : new Response(status === 204 ? null : JSON.stringify({ error: password }), { status });
      };
      m.render(m.AdminPasswordSection, props); m.flushEffects(); await settle();
      let tree = m.render(m.AdminPasswordSection, props);
      assert.ok(find(tree, 'input').every(node => !node.props.disabled));
      for (const input of find(tree, 'input')) input.props.onChange({ target: { value: password } });
      tree = m.render(m.AdminPasswordSection, props);
      const pending = find(tree, 'form')[0].props.onSubmit(event);
      tree = m.render(m.AdminPasswordSection, props);
      assert.ok(find(tree, 'input').every(node => node.props.value === ''));
      await pending;
      await settle();
      assert.equal(cleared, status === 204 ? 1 : 0);
      assert.equal(calls.length, 2);
      assert.ok(calls.every(call => call.url === '/api/v1/browser/admin-password'));
      if ([200, 500].includes(status)) {
        tree = m.render(m.AdminPasswordSection, props);
        assert.ok(find(tree, 'input').every(node => node.props.disabled));
        await find(tree, 'form')[0].props.onSubmit(event);
        await settle();
        assert.equal(calls.length, 2);
        const back = find(tree, 'button').find(node => node.props.children === 'Về đăng nhập với mật khẩu mới');
        back.props.onClick(); assert.equal(cleared, 1);
      }
    }
  } finally { globalThis.fetch = original; }
});
