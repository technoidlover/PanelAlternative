// Local browser fixture for playwright-cli run-code --filename, with no live backend writes.
async (page) => {
  const account = { id: 'quota-browser', username: 'quotatest', hostname: 'quota.test', email: 'test@example.test', plan_name: 'basic', lifecycle: 'ready', restrictions: ['disk_over_limit', 'admin_suspended'], created_at: '2026-12-03T00:00:00Z' };
  const usage = { quota_scope: 'account_volume', filesystem_quota: true, disk_used_bytes: 9437184, disk_limit_bytes: 33554432, inodes_used: 129, inodes_limit: 1024, plan_disk_limit_bytes: 8388608, plan_inodes_limit: 128, over_limit: true, sampled_at: '2026-12-03T00:00:00Z', db_accounting: false, mail_accounting: false };
  let samples = 0;
  let removed = false;
  const hash = 'a'.repeat(64);
  await page.route('**/healthz', route => route.fulfill({ json: { role: 'user', status: 'ok' } }));
  await page.route('**/api/v1/**', async route => {
    const request = route.request();
    const url = new URL(request.url());
    const respond = json => route.fulfill({ json });
    if (url.pathname.endsWith('/browser/session')) return respond({ role: 'user', scopes: ['hosting.read', 'hosting.files.read', 'hosting.files.write'], csrf_token: 'test-csrf', hosting: account });
    if (url.pathname.endsWith('/usage')) {
      samples++;
      await new Promise(resolve => setTimeout(resolve, 700));
      if (samples === 1 || samples === 3) return route.fulfill({ status: 503, headers: { 'X-Request-ID': 'browser-quota-503' }, json: { code: 'unavailable', error: 'filesystem quota unavailable' } });
      return respond(removed ? { ...usage, disk_used_bytes: 4096, inodes_used: 12, over_limit: false } : usage);
    }
    if (url.pathname.endsWith('/databases')) return respond({ data: [], connection: { authentication: 'unix_socket', postgresql_socket: '/run/postgresql', postgresql_port: 5432, mariadb_socket: '/run/mysqld/mysqld.sock' }, limits: { per_tenant_database_cgroup: false, password_auth: false }, lifecycle: 'ready', restrictions: account.restrictions });
    if (url.pathname.endsWith('/files/content')) return respond({ area: url.searchParams.get('area'), path: 'recover.txt', content_base64: 'YWJj', sha256: hash, size: 3 });
    if (url.pathname.endsWith('/files') && request.method() === 'DELETE') {
      if (url.searchParams.get('area') !== 'tmp' || url.searchParams.get('expected_sha256') !== hash || request.headers()['x-csrf-token'] !== 'test-csrf') throw new Error('Invalid recovery deletion');
      removed = true;
      return respond({ status: 'deleted' });
    }
    if (url.pathname.endsWith('/files')) return respond({ area: url.searchParams.get('area'), path: '', data: removed ? [] : [{ name: 'recover.txt', path: 'recover.txt', type: 'file', size: 3, modified_at: '2026-12-03T00:00:00Z' }], limits: { max_file_bytes: 8388608, max_edit_bytes: 262144, max_account_bytes: 33554432, max_entries: 4000, filesystem_quota: true } });
    if (url.pathname.endsWith('/quota-browser')) return respond(account);
    return route.fulfill({ status: 404, json: { code: 'test_unexpected_route', error: url.pathname } });
  });
  await page.goto('http://127.0.0.1:5199');
}
