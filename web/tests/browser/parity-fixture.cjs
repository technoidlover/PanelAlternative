async page => {
  await page.unrouteAll({ behavior: 'wait' });
  const base = 'http://127.0.0.1:5245';
  const date = '2026-12-06T00:00:00Z';
  let role = 'admin';
  const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 64, disk_bytes: 134217728, inodes: 8192 };
  const account = { id: 'host_' + 'a'.repeat(24), username: 'tenant', hostname: 'example.test', email: 'owner@example.test', lifecycle: 'ready', restrictions: [], created_at: date, plan_name: plan.name, plan_version: 1, plan, runtime: 'static', runtime_version: '', entrypoint: '', node_port: 0 };
  const metric = value => ({ status: 'available', value });
  const status = { collected_at: date, host: { hostname: metric('native-node'), os: 'linux', architecture: 'amd64', logical_cpus: 4, uptime_seconds: metric(86400), load_average: metric([.2, .3, .15]), memory: metric({ total_bytes: 4294967296, available_bytes: 2147483648 }), root_filesystem: metric({ path: '/', total_bytes: 107374182400, free_bytes: 53687091200, available_bytes: 53687091200 }) }, process: { go_heap_alloc_bytes: 8388608, go_heap_sys_bytes: 16777216, goroutines: 22 }, database: { status: 'available', connections: { open: 3, in_use: 1, idle: 2, max_open: 12, wait_count: 0 } }, accounts: metric({ active: 1, deleted: 0, suspended: 0 }), jobs: metric({ queued: 0, running: 0, failed: 0 }), agent: { status: 'available' } };
  await page.route('**/*', async route => {
    const request = route.request(), url = new URL(request.url());
    if (url.origin !== base) return route.abort();
    const reply = json => route.fulfill({ json });
    if (url.pathname === '/fixture-role') { role = url.searchParams.get('role') || role; return reply({ role }); }
    if (url.pathname === '/healthz') return reply({ status: 'ok', role });
    if (!url.pathname.startsWith('/api/')) return route.continue();
    if (url.pathname.endsWith('/browser/session')) return reply({ role, csrf_token: 'a'.repeat(64), scopes: role === 'admin' ? ['*'] : ['hosting.read', 'hosting.files.read', 'hosting.files.write'], ...(role === 'user' ? { hosting: account } : {}) });
    if (url.pathname === '/api/v1/server/status') return reply(status);
    if (url.pathname === '/api/v1/hosting-accounts') return reply({ data: [account], limit: 200 });
    if (url.pathname.endsWith('/' + account.id)) return reply(account);
    if (url.pathname.endsWith('/plans')) return reply({ data: [plan] });
    if (url.pathname.endsWith('/jobs')) return reply({ data: [], limit: 100 });
    if (url.pathname.endsWith('/runtimes')) return reply({ data: [{ id: 'static', version: '', installed: true }] });
    if (url.pathname.endsWith('/panel-password')) return reply({ enabled: true, revision: 1, updated_at: date, capabilities: { user_password_login: true, admin_password_login: false, mfa: false, self_service_recovery: false } });
    if (url.pathname.endsWith('/files/content')) return reply({ area: 'public_html', path: 'index.txt', content_base64: 'aGVsbG8=', sha256: 'b'.repeat(64), size: 5 });
    if (url.pathname.endsWith('/files')) return reply({ area: 'public_html', path: '', data: [{ name: 'index.txt', path: 'index.txt', type: 'file', size: 5, modified_at: date }], limits: { max_file_bytes: 8388608, max_edit_bytes: 262144, max_account_bytes: 33554432, max_entries: 100, filesystem_quota: true } });
    return route.fulfill({ status: 503, json: { code: 'fixture_unavailable', error: 'Dữ liệu thử chưa cấu hình' } });
  });
  await page.goto(base);
}
