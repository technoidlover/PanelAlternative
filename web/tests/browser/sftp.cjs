// Local mocked frontend verification; no native SFTP/SSH enforcement is tested.
async (page) => {
  const check = (condition, message) => { if (!condition) throw new Error(message); };
  const pub = 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcH';
  const account = { id: 'sftp-fixture', username: 'tenant', hostname: 'sftp.example.test', email: 'fixture@example.test', plan_name: 'basic', lifecycle: 'ready', restrictions: [], created_at: '2026-12-03T00:00:00Z' };
  let role = 'admin';
  let scopes = ['hosting.read', 'hosting.sftp', 'hosting.files.read', 'hosting.files.write'];
  let sftp = { enabled: false, port: 0, username: 'hp_tenant', listen_host: '127.0.0.1', transport: 'ssh_tunnel', directories: ['public_html','app','private','tmp'], keys: [], limits: { max_keys: 10, max_records: 20 }, capabilities: { shell: false, password_auth: false, public_listener: false, per_tenant_cgroup: true }, status_error: 'MOCK: agent unavailable' };
  let holdJob = true;
  let sftpFail = false;
  let mutations = [];
  let contentReads = [];
  let deleteCalls = [];
  let version = 'a'.repeat(64);
  let conflict = true;
  let entries = [
    { name: 'large.bin', path: 'large.bin', type: 'file', size: 12 * 1048576, modified_at: account.created_at, version },
    { name: 'small.txt', path: 'small.txt', type: 'file', size: 3, modified_at: account.created_at, version },
  ];
  const errors = [];
  page.on('pageerror', err => errors.push(err.message));
  await page.route('**/healthz', route => route.fulfill({ json: { role, status: 'ok' } }));
  await page.route('**/api/v1/**', async route => {
    const req = route.request();
    const url = new URL(req.url());
    const respond = json => route.fulfill({ json });
    if (url.pathname.endsWith('/browser/session')) return respond({ role, scopes, csrf_token: 'fixture-csrf', ...(role === 'user' ? { hosting: account } : {}) });
    if (url.pathname.endsWith('/sftp') && req.method() === 'GET') {
      await new Promise(resolve => setTimeout(resolve, 100));
      if (sftpFail) return route.fulfill({ status: 503, json: { code: 'mock_unavailable', error: 'MOCK SFTP GET unavailable' } });
      return respond(sftp);
    }
    if (/\/sftp(?:\/keys(?:\/[^/]+)?)?$/.test(url.pathname)) {
      check(req.headers()['x-csrf-token'] === 'fixture-csrf', 'Missing SFTP CSRF');
      check(Boolean(req.headers()['idempotency-key']), 'Missing SFTP idempotency');
      const body = req.postData() ? req.postDataJSON() : undefined;
      mutations.push({ method: req.method(), path: url.pathname, body });
      if (req.method() === 'DELETE') { sftp.keys[0].state = 'absent'; sftp.enabled = false; }
      else if (url.pathname.endsWith('/keys')) sftp.keys.push({ id: 'key1', ...body, fingerprint: 'SHA256:MOCK-client', state: 'present', created_at: account.created_at });
      else { sftp.enabled = body.enabled; if (body.enabled) sftp.port = 30041; }
      return route.fulfill({ status: 202, json: { job_id: `sftp-${mutations.length}`, account_id: account.id, status: 'queued' } });
    }
    if (url.pathname.endsWith('/files/content')) {
      contentReads.push(url.searchParams.get('path'));
      return respond({ area: url.searchParams.get('area'), path: url.searchParams.get('path'), size: 3, content_base64: 'YWJj', sha256: 'c'.repeat(64) });
    }
    if (url.pathname.endsWith('/files')) {
      if (req.method() === 'DELETE') {
        deleteCalls.push(Object.fromEntries(url.searchParams));
        check(req.headers()['x-csrf-token'] === 'fixture-csrf', 'Missing delete CSRF');
        if (url.searchParams.get('path') === 'large.bin' && conflict) {
          conflict = false; version = 'b'.repeat(64); entries[0].version = version;
          return route.fulfill({ status: 409, json: { code: 'conflict', error: 'MOCK metadata changed' } });
        }
        entries = entries.filter(entry => entry.path !== url.searchParams.get('path'));
        return respond({ status: 'deleted' });
      }
      return respond({ area: url.searchParams.get('area'), path: '', data: entries, limits: { max_file_bytes: 8388608, max_edit_bytes: 262144, max_account_bytes: 33554432, max_entries: 4000, filesystem_quota: true } });
    }
    if (url.pathname === '/api/v1/hosting-accounts') return respond({ data: [account] });
    if (url.pathname.endsWith('/jobs')) return respond({ data: [] });
    if (/\/jobs\/sftp-/.test(url.pathname)) return respond({ id: url.pathname.split('/').pop(), account_id: account.id, operation: 'apply', attempts: 1, error: '', status: holdJob ? 'running' : 'succeeded', created_at: account.created_at });
    if (url.pathname.endsWith('/sftp-fixture')) return respond(account);
    return route.fulfill({ status: 503, json: { code: 'mock_unrelated', error: 'MOCK: unrelated section unavailable' } });
  });
  const openAdmin = async () => { await page.goto('http://127.0.0.1:5202'); await page.getByRole('button', { name: 'Chi tiết', exact: true }).click(); };
  const s = page.getByRole('region', { name: 'SFTP', exact: true });
  const refresh = async () => { await s.getByRole('button', { name: 'Làm mới SFTP', exact: true }).click(); await s.getByRole('heading', { name: 'Public keys', exact: true }).waitFor(); };
  await page.setViewportSize({ width: 1280, height: 1000 });
  await openAdmin();
  await s.getByText('Chưa có public key.', { exact: false }).waitFor();
  check((await s.innerText()).includes('MOCK: agent unavailable'), 'Missing status_error');
  check(await s.getByRole('button', { name: 'Bật SFTP', exact: true }).isDisabled(), 'Enabled without keys');
  await s.getByLabel('Tên public key (1..64 byte)').fill('operator');
  await s.getByLabel('Public key ssh-ed25519', { exact: true }).fill('-----BEGIN OPENSSH PRIVATE KEY-----');
  check(await s.getByRole('button', { name: 'Thêm public key', exact: true }).isDisabled(), 'Private key accepted');
  await s.getByLabel('Public key ssh-ed25519', { exact: true }).fill(pub);
  await s.getByRole('button', { name: 'Thêm public key', exact: true }).click();
  await s.getByText('SHA256:MOCK-client', { exact: true }).waitFor();
  check(!sftp.enabled, 'Adding key implicitly enabled SFTP');
  check(await s.getByRole('button', { name: 'Bật SFTP', exact: true }).isDisabled(), 'Controls active during queued job');
  holdJob = false;
  await s.getByRole('button', { name: 'Bật SFTP', exact: true }).waitFor();
  await page.waitForFunction(() => Array.from(document.querySelectorAll('button')).some(b => b.textContent === 'Bật SFTP' && !b.disabled));
  await s.getByRole('button', { name: 'Bật SFTP', exact: true }).click();
  sftp = { ...sftp, status_error: undefined, applied: { available: true, running: false, host_public_key: pub, host_fingerprint: 'SHA256:MOCK-host' } };
  await s.getByText('SHA256:MOCK-host', { exact: true }).waitFor();
  check((await s.innerText()).includes('Đã dừng'), 'Desired enable fabricated running');
  check((await s.innerText()).includes('<ssh-operator>@<server>'), 'Missing operator tunnel placeholder');
  await page.waitForFunction(() => Array.from(document.querySelectorAll('button')).some(b => b.textContent === 'Tắt SFTP' && !b.disabled));
  await s.screenshot({ path: 'output/playwright/sftp-admin-desktop-mock.png' });
  await s.getByRole('button', { name: 'Tắt SFTP', exact: true }).click();
  await s.getByLabel('Tên xác nhận').fill('tenant ');
  check(await s.getByRole('button', { name: 'Xác nhận', exact: true }).isDisabled(), 'Disable accepted wrong label');
  await s.getByLabel('Tên xác nhận').fill('tenant');
  await s.getByRole('button', { name: 'Xác nhận', exact: true }).click();
  await page.waitForFunction(() => Array.from(document.querySelectorAll('button')).some(b => b.textContent === 'Bật SFTP' && !b.disabled));
  check(sftp.port === 30041, 'Disable lost reserved port');
  sftp.enabled = true;
  account.restrictions = ['disk_over_limit']; account.lifecycle = 'failed';
  await openAdmin();
  await s.getByText('SHA256:MOCK-host', { exact: true }).waitFor();
  check(await s.getByRole('button', { name: 'Thêm public key', exact: true }).isDisabled(), 'Quota/failed allowed add');
  await s.getByRole('button', { name: 'Thu hồi operator', exact: true }).click();
  await s.getByLabel('Tên xác nhận').fill('operator');
  await s.getByRole('button', { name: 'Xác nhận', exact: true }).click();
  await s.getByText('Mục tiêu: absent (đã thu hồi)', { exact: true }).waitFor();
  check(!sftp.enabled && sftp.port === 30041, 'Last-key revoke failed to disable/retain port');
  sftpFail = true; await s.getByRole('button', { name: 'Làm mới SFTP', exact: true }).click();
  await s.getByText('MOCK SFTP GET unavailable', { exact: false }).waitFor();
  check(await s.getByText('SHA256:MOCK-host', { exact: true }).count() === 0, 'Stale host key shown after GET error');
  sftpFail = false;
  await s.getByRole('button', { name: 'Thử lại SFTP' }).click();
  await s.getByText('SHA256:MOCK-host', { exact: true }).waitFor();
  scopes = ['hosting.read']; account.lifecycle = 'ready'; account.restrictions = [];
  await openAdmin(); await s.getByText('SHA256:MOCK-host', { exact: true }).waitFor();
  check(await s.locator('form').count() === 0, 'Admin without dedicated SFTP scope got forms');
  role = 'user'; scopes = ['*']; account.restrictions = ['disk_over_limit'];
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('http://127.0.0.1:5202');
  await s.getByText('SHA256:MOCK-host', { exact: true }).waitFor();
  check(await s.locator('form').count() === 0, 'User wildcard scope got SFTP mutation forms');
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'Mobile horizontal overflow');
  await s.screenshot({ path: 'output/playwright/sftp-user-mobile-mock.png' });
  const files = page.getByRole('region', { name: 'Quản lý tệp' });
  await files.getByRole('button', { name: 'Xóa large.bin', exact: true }).click();
  await files.getByText('Kiểm tra optimistic version', { exact: false }).waitFor();
  check(contentReads.length === 0, 'Large-file deletion read content');
  await files.getByLabel('Đường dẫn xác nhận').fill('large.bin');
  await files.getByRole('button', { name: 'Xóa vĩnh viễn' }).click();
  await files.getByText('MOCK metadata changed', { exact: false }).waitFor();
  check(await files.getByRole('button', { name: 'Xóa vĩnh viễn' }).isDisabled(), 'Conflict allowed repeat delete');
  await files.getByRole('button', { name: 'Hủy xóa' }).click();
  await files.getByRole('button', { name: 'Làm mới danh sách' }).click();
  await files.getByRole('button', { name: 'Xóa large.bin', exact: true }).click();
  await files.getByLabel('Đường dẫn xác nhận').fill('large.bin');
  await files.getByRole('button', { name: 'Xóa vĩnh viễn' }).click();
  await files.getByText('Đã xóa large.bin.', { exact: true }).waitFor();
  check(deleteCalls[0].expected_version === 'a'.repeat(64) && deleteCalls[1].expected_version === 'b'.repeat(64), 'Did not use refreshed metadata version');
  check(deleteCalls.every(call => !('expected_sha256' in call)), 'Version delete also sent hash');
  await files.getByRole('button', { name: 'Xóa small.txt', exact: true }).click();
  await files.getByLabel('Đường dẫn xác nhận').fill('small.txt');
  await files.getByRole('button', { name: 'Xóa vĩnh viễn' }).click();
  await files.getByText('Đã xóa small.txt.', { exact: true }).waitFor();
  check(contentReads.length === 1 && contentReads[0] === 'small.txt', 'Small-file hash read changed');
  check(deleteCalls[2].expected_sha256 === 'c'.repeat(64) && !deleteCalls[2].expected_version, 'Small-file hash guard changed');
  check(errors.length === 0, `Page errors: ${errors.join(', ')}`);
  return { result: 'PASS (MOCK FRONTEND ONLY)', mutations, deleteCalls, contentReads, pageErrors: errors, checks: 'setup, key validation, queued-job gating, enable, disable typed confirmation, native desired separation, failed quota revoke, last-key auto-disable, GET retry, dedicated scope, user readonly, mobile, optimistic version conflict/refresh, legacy small hash' };
}
