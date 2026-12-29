async (page) => {
  await page.unrouteAll({ behavior: 'wait' });
  const base = 'http://127.0.0.1:5244';
  const date = '2026-12-05T00:00:00Z';
  const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 100, disk_bytes: 1073741824, inodes: 10000 };
  const account = { id: 'host_' + 'a'.repeat(24), username: 'tenant', hostname: 'example.test', email: 'owner@example.test', lifecycle: 'ready', restrictions: [], created_at: date, plan_name: plan.name, plan_version: 1, plan };
  const state = { role: 'user', active: false, badLogin: true, ambiguous: true, mutations: [], logout: 0, enabled: true, revision: 1, errors: [] };
  page.on('pageerror', error => state.errors.push(error.message));
  const metadata = () => ({ enabled: state.enabled, revision: state.revision, updated_at: date, capabilities: { user_password_login: true, admin_password_login: false, mfa: false, self_service_recovery: false } });
  const session = () => ({ role: state.role, scopes: state.role === 'user' ? ['hosting.read', 'hosting.files.read', 'hosting.files.write'] : ['hosting.read', 'hosting.panel_passwords'], csrf_token: 'a'.repeat(64), ...(state.role === 'user' ? { hosting: account } : {}) });
  await page.route('**/*', async route => {
    const req = route.request(), url = new URL(req.url());
    if (url.origin !== base) return route.abort();
    const reply = (json, status = 200) => route.fulfill({ status, json });
    if (url.pathname === '/fixture-control') {
      if (url.searchParams.has('role')) { state.role = url.searchParams.get('role'); state.active = url.searchParams.get('active') === 'true'; }
      return reply(state);
    }
    if (url.pathname === '/healthz') return reply({ status: 'ok', role: state.role });
    if (!url.pathname.startsWith('/api/')) return route.continue();
    if (url.pathname.endsWith('/browser/password-login')) {
      if (state.badLogin) { state.badLogin = false; return reply({ error: 'SYNTHETIC_SECRET_MUST_NOT_RENDER' }, 401); }
      state.active = true; return reply(session());
    }
    if (url.pathname.endsWith('/browser/session')) return state.active ? reply(session()) : reply({ error: 'unauthorized' }, 401);
    if (url.pathname === '/api/v1/session' && req.method() === 'DELETE') { state.logout++; state.active = false; return route.fulfill({ status: 204 }); }
    if (url.pathname.endsWith('/browser/password')) {
      state.mutations.push({ body: req.postData(), csrf: req.headers()['x-csrf-token'] });
      state.active = false; state.revision++; return route.fulfill({ status: 204 });
    }
    if (url.pathname.endsWith('/panel-password')) {
      if (req.method() === 'GET') return reply(metadata());
      state.mutations.push({ body: req.postData(), key: req.headers()['idempotency-key'], method: req.method() });
      if (state.ambiguous) { state.ambiguous = false; return reply({ error: 'SYNTHETIC_SECRET_MUST_NOT_RENDER' }, 503); }
      state.enabled = req.method() === 'POST'; state.revision++; return reply(metadata());
    }
    if (url.pathname.endsWith('/hosting-accounts')) return reply({ data: [account] });
    if (url.pathname.endsWith('/' + account.id)) return reply(account);
    if (url.pathname.endsWith('/plans')) return reply({ data: [plan] });
    if (url.pathname.endsWith('/jobs')) return reply({ data: [], limit: 100 });
    return reply({ error: 'fixture_unavailable' }, 503);
  });
  await page.goto(base);
}
