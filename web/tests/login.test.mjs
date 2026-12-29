import assert from 'node:assert/strict';
import test from 'node:test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import esbuild from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
const temp = fs.mkdtempSync(path.join(root, 'node_modules/.login-ui-'));
const output = path.join(temp, 'test.cjs');
await esbuild.build({
  stdin: { contents: `export {LoginView} from './src/pages/LoginView';
    export {api,ApiError} from './src/api/client';export {reset,render} from 'react';`, resolveDir: root },
  bundle: true, platform: 'node', format: 'cjs', outfile: output,
  define: { 'process.env.NODE_ENV': '"production"' },
  plugins: [{ name: 'login-hooks', setup(build) {
    build.onResolve({ filter: /^react$/ }, () => ({ path: 'hooks', namespace: 'test' }));
    build.onLoad({ filter: /.*/, namespace: 'test' }, () => ({ contents: `
      let states=[],cursor=0;
      export function reset(){states=[];cursor=0}
      export function render(component,props){cursor=0;return component(props)}
      export function useState(initial){const i=cursor++;if(!(i in states))states[i]=typeof initial==='function'?initial():initial;return [states[i],value=>states[i]=value]}
      export function useId(){return useState('login-test-'+cursor)[0]}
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
const propsFor = role => ({ health: { status: 'ok', role }, healthLoading: false, healthError: null,
  exchangingBootToken: false, bootExchangeError: null, onRetryHealth() {}, onAuthenticated() {} });
const event = { preventDefault() {} };

test('login language is persisted without credentials and only supported locales are accepted',()=>{
 const prior=globalThis.window, stored=new Map();
 globalThis.window={localStorage:{getItem:k=>stored.get(k)??null,setItem:(k,v)=>stored.set(k,v)}};
 try{
  m.reset();let tree=m.render(m.LoginView,propsFor('admin'));
  find(tree,'button').find(b=>text(b)==='English').props.onClick();
  tree=m.render(m.LoginView,propsFor('admin'));
  assert.match(text(tree),/Server Administration/);assert.ok(find(tree,'label').some(l=>text(l)==='Username'));
  assert.deepEqual([...stored.entries()],[['hosting-native.login-locale','en']]);
  m.reset();tree=m.render(m.LoginView,propsFor('user'));assert.match(text(tree),/Hosting Control Panel/);
  stored.set('hosting-native.login-locale','unsupported');m.reset();tree=m.render(m.LoginView,propsFor('user'));assert.match(text(tree),/Đăng nhập người dùng/);
 }finally{if(prior===undefined)delete globalThis.window;else globalThis.window=prior;}
});

test('login waits for role detection and then exposes the matching identity and labeled password form', () => {
  m.reset();
  const pending = m.render(m.LoginView, { ...propsFor('admin'), health: null, healthLoading: true });
  assert.equal(text(find(pending, 'h1')[0]), 'Đăng nhập');
  assert.equal(find(pending, 'input').some(node => node.props.autoComplete === 'current-password'), false);
  assert.ok(walk(pending).some(node => node.props?.role === 'status' && /Đang kết nối/.test(text(node))));
  for (const role of ['admin', 'user']) {
    const tree = m.render(m.LoginView, propsFor(role));
    assert.match(text(find(tree, 'h1')[0]), role === 'admin' ? /quản trị/ : /người dùng/);
    const form = find(tree, 'form')[0];
    const inputs = find(form, 'input');
    for (const input of inputs) assert.ok(find(form, 'label').some(label => label.props.htmlFor === input.props.id));
    assert.equal(inputs[0].props.autoComplete, 'username');
    assert.equal(inputs[1].props.autoComplete, 'current-password');
    assert.equal(inputs[1].props.type, 'password');
    const alternatives = find(tree, 'details');
    assert.equal(alternatives.length, role === 'admin' ? 2 : 1);
    assert.ok(alternatives.every(node => !node.props.open));
    assert.equal(find(tree, 'a').length, 0);
  }
});

test('boot exchange locks every credential control while health and expired-link errors offer safe recovery', () => {
  m.reset();
  const tree = m.render(m.LoginView, { ...propsFor('admin'), exchangingBootToken: true });
  assert.ok(find(tree, 'input').every(node => node.props.disabled));
  assert.ok(find(tree, 'form').flatMap(form=>find(form,'button')).every(node => node.props.disabled));
  assert.ok(walk(tree).some(node => node.props?.role === 'status' && /Đang xác thực liên kết/.test(text(node))));
  let retries = 0;
  const failure = m.render(m.LoginView, { ...propsFor('user'), health: null,
    healthError: 'HTTP 503 secret-server-detail', bootExchangeError: 'secret-token-detail', onRetryHealth() { retries++; } });
  assert.equal(walk(failure).filter(node => node.props?.role === 'alert').length, 2);
  assert.doesNotMatch(text(failure), /secret-|HTTP 503/);
  assert.match(text(failure), /mật khẩu hoặc yêu cầu liên kết mới/);
  find(failure, 'button').find(node => text(node) === 'Thử lại').props.onClick();
  assert.equal(retries, 1);
});

test('password submission clears immediately, announces loading, and associates a safe inline error with the form', async () => {
  const original = m.api.loginPassword;
  let rejectLogin;
  const calls = [];
  m.api.loginPassword = (...args) => { calls.push(args); return new Promise((_, reject) => { rejectLogin = reject; }); };
  try {
    m.reset();
    const props = propsFor('user');
    let tree = m.render(m.LoginView, props);
    const inputs = find(find(tree, 'form')[0], 'input');
    inputs[0].props.onChange({ target: { value: 'tenant' } });
    inputs[1].props.onChange({ target: { value: 'Exact-Password!12345' } });
    tree = m.render(m.LoginView, props);
    const request = find(tree, 'form')[0].props.onSubmit(event);
    tree = m.render(m.LoginView, props);
    assert.deepEqual(calls, [['tenant', 'Exact-Password!12345']]);
    assert.equal(find(find(tree, 'form')[0], 'input')[1].props.value, '');
    assert.equal(find(tree, 'form')[0].props['aria-busy'], true);
    assert.ok(find(tree, 'input').every(node => node.props.disabled));
    assert.match(text(find(find(tree, 'form')[0], 'button')[0]), /Đang đăng nhập/);
    rejectLogin(new m.ApiError(401, 'private-backend-message', 'unauthorized', 'private-request'));
    await request;
    tree = m.render(m.LoginView, props);
    const form = find(tree, 'form')[0];
    const alert = walk(tree).find(node => node.props?.role === 'alert');
    assert.equal(form.props['aria-describedby'], alert.props.id);
    assert.match(text(alert), /Tên đăng nhập hoặc mật khẩu không hợp lệ/);
    assert.doesNotMatch(text(tree), /private-|Exact-Password/);
    assert.equal(form.props['aria-busy'], false);
    assert.ok(find(form, 'input').every(node => !node.props.disabled));
  } finally { m.api.loginPassword = original; }
});

test('advanced API-key and one-use-token forms retain authentication and clear secrets on submit', async () => {
  for (const [method, label] of [['loginAdmin', /API key/], ['exchangeToken', /mã một lần/]]) {
    const original = m.api[method];
    const session = { role: 'admin', scopes: ['*'], csrf_token: 'test-csrf' };
    const calls = [], authenticated = [];
    m.api[method] = async value => { calls.push(value); return session; };
    try {
      m.reset();
      const props = { ...propsFor('admin'), onAuthenticated(value) { authenticated.push(value); } };
      let tree = m.render(m.LoginView, props);
      const disclosure = find(tree, 'details').find(node => label.test(text(find(node, 'summary')[0])));
      find(disclosure, 'input')[0].props.onChange({ target: { value: '  secret-value  ' } });
      tree = m.render(m.LoginView, props);
      const form = find(find(tree, 'details').find(node => label.test(text(find(node, 'summary')[0]))), 'form')[0];
      const request = form.props.onSubmit(event);
      tree = m.render(m.LoginView, props);
      assert.ok(find(tree, 'input').every(node => node.props.value !== '  secret-value  '));
      await request;
      assert.deepEqual(calls, ['secret-value']);
      assert.deepEqual(authenticated, [session]);
    } finally { m.api[method] = original; }
  }
});
