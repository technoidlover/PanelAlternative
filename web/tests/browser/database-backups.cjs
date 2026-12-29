// Local contract fixtures only; run with playwright-cli run-code --filename.
async (page) => {
  await page.unrouteAll({ behavior: 'wait' });
  const check = (condition, message) => { if (!condition) throw new Error(message); };
  const base = 'http://127.0.0.1:5231';
  const date = '2026-12-05T00:00:00Z';
  const plan = { name: 'basic', version: 1, active: true, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 100, disk_bytes: 1073741824, inodes: 10000 };
  const account = { id: 'host_' + 'a'.repeat(24), username: 'tenant', hostname: 'example.test', email: 'owner@example.test', lifecycle: 'ready', restrictions: [], created_at: date, plan_name: plan.name, plan_version: 1, plan };
  const db = (engine, suffix) => ({ id: 'db_' + suffix.repeat(24), engine, name: 'app', database_name: 'hn_tenant_' + engine, db_user: 'hp_tenant', state: 'present', created_at: date });
  let databases = [db('postgresql', 'b'), db('mariadb', 'c')];
  const record = (index, status, engine = 'postgresql') => ({ id: 'bkp_' + index.toString(16).padStart(24, '0'), source_database_id: db(engine, engine === 'postgresql' ? 'b' : 'c').id, engine, source_database_name: db(engine, 'b').database_name, label: 'backup_' + index, status, size_bytes: status === 'ready' ? 1048576 : 0, sha256: status === 'ready' ? 'd'.repeat(64) : '', created_at: date });
  let records = [record(1, 'ready'), record(2, 'ready', 'mariadb'), record(3, 'failed'), record(4, 'queued'), record(5, 'deleting'), record(6, 'absent')];
  let role = 'admin', scopes = ['hosting.read', 'hosting.database_backups'];
  let holdJob = true, ambiguous = true, brokenBackups = false, brokenHistory = false;
  let lastJob = null;
  let failNext = false;
  const mutations = [], errors = [], completed = new Map();
  const response = () => ({ data: records, limits: { max_present: 10, max_records: 40, max_archive_bytes: 67108864 }, capabilities: { postgresql: true, mariadb: true, local_only: true, restore_to_new_database: true, overwrite_restore: false, download: false } });
  const databaseResponse = () => ({ data: databases, lifecycle: account.lifecycle, restrictions: account.restrictions, connection: { authentication: 'unix_socket', postgresql_socket: '/var/run/postgresql', postgresql_port: 5433, mariadb_socket: '/run/mysqld/mysqld.sock' }, limits: { per_tenant_database_cgroup: false, password_auth: false } });
  page.on('pageerror', error => errors.push(error.message));
  await page.route('**/*', async route => {
    const req = route.request(), url = new URL(req.url());
    check(url.origin === base, 'Unexpected external request: ' + url.origin);
    const respond = json => route.fulfill({ json });
    if (url.pathname === '/healthz') return respond({ status: 'ok', role });
    if (!url.pathname.startsWith('/api/')) return route.continue();
    if (url.pathname.endsWith('/browser/session')) return respond({ role, scopes, csrf_token: 'mock-csrf', ...(role === 'user' ? { hosting: account } : {}) });
    if (/\/database-backups(?:\/[^/]+(?:\/restore)?)?$/.test(url.pathname)) {
      if (req.method() === 'GET') return brokenBackups ? respond({ data: [] }) : respond(response());
      check(role === 'admin' && scopes.includes('hosting.database_backups'), 'Wrong role/scope mutated backups');
      check(req.headers()['x-csrf-token'] === 'mock-csrf', 'Missing CSRF');
      check(req.headers().origin === base, 'Missing browser Origin');
      const key = req.headers()['idempotency-key'];
      check(!!key, 'Missing idempotency key');
      const captured = { method: req.method(), path: url.pathname, body: req.postData(), key };
      mutations.push(captured);
      if (ambiguous) { ambiguous = false; return route.fulfill({ status: 503, json: { code: 'unavailable', error: 'RAW_SQL_MUST_NOT_RENDER' } }); }
      if (completed.has(key)) return route.fulfill({ status: 202, json: completed.get(key) });
      const restore = url.pathname.endsWith('/restore');
      const backupId = url.pathname.split('/').at(restore ? -2 : -1);
      let pendingBackup = records.find(item => item.id === backupId);
      if (req.method() === 'DELETE') {
        check(req.postData() === null, 'DELETE must have no body');
        check(['ready', 'failed'].includes(pendingBackup.status), 'Invalid delete target');
        pendingBackup.status = 'deleting';
      } else if (restore) {
        const input = req.postDataJSON();
        check(Object.keys(input).join() === 'name', 'Restore added credentials or target ID');
        check(pendingBackup.status === 'ready', 'Restore backup not ready');
        databases.push({ ...db(pendingBackup.engine, 'e'), id: 'db_' + mutations.length.toString(16).padStart(24, '0'), name: input.name, database_name: 'hn_tenant_clone_' + mutations.length });
      } else {
        const input = req.postDataJSON();
        check(Object.keys(input).sort().join() === 'database_id,label', 'Create payload changed');
        const source = databases.find(item => item.id === input.database_id && item.state === 'present');
        check(!!source, 'Create source missing');
        pendingBackup = { ...record(10 + mutations.length, 'queued', source.engine), label: input.label, source_database_id: source.id, source_database_name: source.database_name };
        records.push(pendingBackup);
      }
      const ack = { job_id: 'backup-job-' + mutations.length, account_id: account.id, status: 'queued' };
      const failed = failNext; failNext = false;
      lastJob = { id: ack.job_id, account_id: account.id, operation: req.method() === 'DELETE' ? 'database_backup_delete' : restore ? 'database_restore' : 'database_backup', status: 'queued', attempts: 1, error: '', created_at: date, failed, finish: () => {
        if (failed) { if (restore) account.lifecycle = 'failed'; else pendingBackup.status = 'failed'; return; }
        if (req.method() === 'DELETE') pendingBackup.status = 'absent';
        else if (!restore) { pendingBackup.status = 'ready'; pendingBackup.size_bytes = 2097152; pendingBackup.sha256 = 'f'.repeat(64); }
      } };
      completed.set(key, ack);
      return route.fulfill({ status: 202, json: ack });
    }
    if (url.pathname === '/api/v1/hosting-accounts') return respond({ data: [account] });
    if (url.pathname.endsWith('/' + account.id)) return respond(account);
    if (url.pathname.endsWith('/jobs')) return respond({ data: lastJob ? [lastJob] : [], limit: 100 });
    if (/\/jobs\//.test(url.pathname)) {
      if (!holdJob) { lastJob.status = lastJob.failed ? 'failed' : 'succeeded'; lastJob.finish(); }
      return respond({ ...lastJob, status: holdJob ? 'running' : lastJob.status });
    }
    if (url.pathname.endsWith('/plans')) return respond({ data: [plan] });
    if (url.pathname.endsWith('/databases')) return brokenHistory ? route.fulfill({ status: 503, json: { code: 'unavailable' } }) : respond(databaseResponse());
    if (url.pathname.endsWith('/database-users')) return respond({ data: [], connection: { authentication: 'scram-sha-256', postgresql_socket: '/var/run/postgresql', postgresql_port: 5433, public_listener: false, mariadb_socket: '/run/mysqld/mysqld.sock', mariadb_authentication: 'mysql_native_password' }, limits: { max_present: 10, max_records: 40 }, capabilities: { postgresql: true, mariadb: true, per_user_grants: false, read_write: true } });
    if (url.pathname.endsWith('/runtimes')) return respond({ data: [{ id: 'static', version: '', installed: true }] });
    return route.fulfill({ status: 503, json: { code: 'mock_unavailable', error: 'Local fixture unavailable' } });
  });
  const openAdmin = async () => {
    await page.goto(base);
    await page.getByRole('button', { name: 'Tài khoản hosting', exact: true }).first().click();
    await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  };
  const section = page.getByRole('region', { name: 'Sao lưu cơ sở dữ liệu', exact: true });
  const ready = label => section.getByRole('button', { name: 'Khôi phục ' + label, exact: true });
  const remove = label => section.getByRole('button', { name: 'Xóa sao lưu ' + label, exact: true });
  const capture = async (path, target = section) => {
    await target.evaluate(element => window.scrollTo(0, window.scrollY + element.getBoundingClientRect().top - 140));
    await page.screenshot({ path: 'D:/HostingPlatformNative/web/tests/browser/' + path, animations: 'disabled' });
  };
  const settle = async () => {
    await section.getByText('Đã nhận job, chưa xác nhận hoàn tất.', { exact: false }).waitFor();
    holdJob = false;
    await section.getByText('Đã nhận job, chưa xác nhận hoàn tất.', { exact: false }).waitFor({ state: 'hidden' });
    await section.getByLabel('Nhãn sao lưu', { exact: true }).waitFor();
    await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
    await section.getByLabel('Nhãn sao lưu', { exact: true }).waitFor();
  };
  await page.setViewportSize({ width: 1440, height: 1000 });
  await openAdmin();
  await ready('backup_1').waitFor();
  const identifiers = section.locator('details').first();
  await identifiers.locator('summary').click();
  check(await identifiers.getAttribute('open') !== null, 'Identifiers did not expand');
  check((await identifiers.textContent()).includes(records[0].source_database_id), 'Source ID missing');
  await identifiers.locator('summary').click();
  check(await ready('backup_1').isEnabled(), 'Backup-only scope cannot restore');
  check(await section.getByRole('button', { name: 'Khôi phục backup_3', exact: true }).count() === 0, 'Failed backup offered restore');
  for (const label of ['backup_4', 'backup_5', 'backup_6']) check(await remove(label).count() === 0 && await ready(label).count() === 0, 'Non-actionable record offered actions');
  await section.getByLabel('DB nguồn', { exact: true }).selectOption(databases[0].id);
  await section.getByLabel('Nhãn sao lưu', { exact: true }).fill('before_update');
  await section.getByRole('button', { name: 'Tạo bản sao lưu', exact: true }).click();
  await section.getByRole('button', { name: 'Thử lại cùng yêu cầu' }).waitFor();
  check(!(await section.textContent()).includes('RAW_SQL_MUST_NOT_RENDER'), 'Raw API error leaked');
  await section.getByRole('button', { name: 'Thử lại cùng yêu cầu' }).click();
  await section.getByText('Đã nhận job, chưa xác nhận hoàn tất.', { exact: false }).waitFor();
  check(mutations[0].key === mutations[1].key && mutations[0].body === mutations[1].body, 'Retry changed key or payload');
  check(await section.getByRole('button', { name: 'Tạo bản sao lưu', exact: true }).isDisabled(), 'Queued job allowed duplicate create');
  check(await ready('backup_1').isDisabled() && await remove('backup_3').isDisabled(), 'Parent job did not block backup actions');
  await settle();
  check(await ready('before_update').isEnabled(), 'Settled job did not reload backup state');
  await section.getByLabel('DB nguồn', { exact: true }).selectOption(databases[1].id);
  await section.getByLabel('Nhãn sao lưu', { exact: true }).fill('maria_before');
  await section.getByRole('button', { name: 'Tạo bản sao lưu', exact: true }).click();
  await settle();
  check(JSON.parse(mutations[2].body).database_id === databases[1].id, 'MariaDB create did not use selected source');

  databases.forEach(item => { item.state = 'absent'; });
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await ready('backup_1').click();
  const newName = section.getByLabel('Nhãn DB mới', { exact: true });
  check(await newName.evaluate(element => document.activeElement === element), 'Restore did not focus new name');
  await newName.fill('app');
  const restoreSubmit = section.getByRole('button', { name: 'Khôi phục vào DB mới', exact: true });
  check(await restoreSubmit.isDisabled(), 'Deleted same-engine name reused');
  await newName.fill('pg_recovered');
  check(await restoreSubmit.isEnabled(), 'Missing source blocked ready backup restore');
  await restoreSubmit.click();
  await settle();
  check(JSON.stringify(JSON.parse(mutations[3].body)) === JSON.stringify({ name: 'pg_recovered' }), 'Restore body changed');
  await ready('backup_2').click();
  await newName.fill('pg_recovered');
  check(await restoreSubmit.isEnabled(), 'Different-engine label incorrectly blocked');
  await restoreSubmit.click();
  await settle();

  account.restrictions = ['admin_suspended', 'disk_over_limit'];
  await page.getByRole('button', { name: 'Làm mới', exact: true }).click();
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  check(await ready('backup_1').isDisabled(), 'Suspended/quota hosting allowed restore');
  await remove('backup_3').click();
  const typed = section.getByLabel('Nhập chính xác backup_3 để xác nhận');
  const confirm = section.getByRole('button', { name: 'Xác nhận xóa sao lưu', exact: true });
  await typed.fill('backup_3 ');
  check(await confirm.isDisabled(), 'Delete accepted extra whitespace');
  await typed.fill('backup_3');
  check(await confirm.isEnabled(), 'Suspended/quota hosting blocked recovery delete');
  await section.getByRole('button', { name: 'Hủy', exact: true }).click();
  await remove('backup_3').click();
  check(await typed.inputValue() === '', 'Cancel retained delete confirmation');
  await typed.fill('backup_3');
  await confirm.click();
  await settle();
  check(mutations[5].method === 'DELETE' && mutations[5].body === null, 'Delete included body');
  check(await remove('backup_3').count() === 0, 'Deleted tombstone retained action');
  await remove('backup_1').click();
  await section.getByLabel('Nhập chính xác backup_1 để xác nhận').fill('backup_1');
  await confirm.click();
  await settle();
  account.restrictions = [];
  account.lifecycle = 'failed';
  await page.getByRole('button', { name: 'Làm mới', exact: true }).click();
  await page.waitForFunction(() => document.querySelector('[aria-label="Xóa sao lưu backup_2"]')?.disabled === false);
  check(await ready('backup_2').isDisabled(), 'Failed account allowed restore');
  check(await remove('backup_2').isEnabled(), 'Failed account blocked delete');
  account.lifecycle = 'ready';
  await page.getByRole('button', { name: 'Làm mới', exact: true }).click();
  await page.waitForFunction(() => document.querySelector('[aria-label="Khôi phục backup_2"]')?.disabled === false);

  brokenHistory = true;
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await section.getByText('Không tải được lịch sử DB', { exact: false }).waitFor();
  check(await ready('backup_2').isDisabled() && await remove('backup_2').isEnabled(), 'History failure did not isolate write/delete');
  brokenHistory = false; brokenBackups = true;
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await section.getByText('Không tải được bản sao lưu.', { exact: false }).waitFor();
  check(await section.getByRole('listitem').count() === 0, 'Invalid response retained stale backups');
  brokenBackups = false;
  failNext = true;
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await section.getByLabel('DB nguồn', { exact: true }).selectOption(databases.find(item => item.state === 'present').id);
  await section.getByLabel('Nhãn sao lưu', { exact: true }).fill('failed_dump');
  await section.getByRole('button', { name: 'Tạo bản sao lưu', exact: true }).click();
  await settle();
  check(await remove('failed_dump').isEnabled() && await ready('failed_dump').count() === 0, 'Failed create got wrong actions');
  check(account.lifecycle === 'ready' && await ready('backup_2').isEnabled(), 'Backup failure changed hosting lifecycle');
  failNext = true;
  await ready('backup_2').click();
  await newName.fill('partial_clone');
  await restoreSubmit.click();
  await settle();
  check(account.lifecycle === 'failed' && databases.some(item => item.name === 'partial_clone' && item.state === 'present'), 'Restore failure did not retain fresh DB');
  check(await ready('backup_2').isDisabled() && await remove('backup_2').isEnabled(), 'Restore failure ignored backend account state');
  await section.getByText('Hosting đang lỗi:', { exact: false }).waitFor();
  check((await section.textContent()).includes('nhãn khác, không chạy lại lượt nhập dang dở'), 'Interrupted restore recovery instructions missing');
  account.lifecycle = 'ready';
  await page.getByRole('button', { name: 'Làm mới', exact: true }).click();
  await page.waitForFunction(() => document.querySelector('[aria-label="Khôi phục backup_2"]')?.disabled === false);
  records = Array.from({ length: 10 }, (_, i) => record(i + 20, 'ready'));
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await section.getByLabel('Nhãn sao lưu', { exact: true }).fill('new_label');
  await section.getByLabel('DB nguồn', { exact: true }).selectOption(databases.find(item => item.state === 'present').id);
  check(await section.getByRole('button', { name: 'Tạo bản sao lưu', exact: true }).isDisabled(), '10 backups did not block create');
  check(await remove('backup_20').isEnabled(), 'Full capacity blocked delete');
  records = Array.from({ length: 40 }, (_, i) => record(i + 20, 'absent'));
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await section.getByLabel('Nhãn sao lưu', { exact: true }).waitFor();
  check(await section.getByRole('button', { name: 'Tạo bản sao lưu', exact: true }).isDisabled(), '40 history did not block create');

  records = [record(1, 'ready'), record(2, 'ready', 'mariadb'), record(3, 'failed')];
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await ready('backup_1').waitFor();
  await ready('backup_1').click();
  await newName.fill('fresh_clone');
  await capture('database-backups-admin-desktop.png');
  await capture('database-backups-restore-desktop.png', section.getByRole('form', { name: 'Khôi phục vào DB mới', exact: true }));
  await page.setViewportSize({ width: 390, height: 844 });
  check(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'Admin mobile overflow');
  check(await section.locator('summary').first().evaluate(element => element.getBoundingClientRect().height >= 44), 'Small mobile identifiers target');
  await capture('database-backups-admin-mobile.png');
  await capture('database-backups-restore-mobile.png', section.getByRole('form', { name: 'Khôi phục vào DB mới', exact: true }));
  await section.getByRole('button', { name: 'Hủy', exact: true }).click();
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).focus();
  await page.keyboard.press('Tab'); await page.keyboard.press('Shift+Tab');
  check(await section.getByRole('button', { name: 'Làm mới sao lưu' }).evaluate(element => element.matches(':focus-visible')), 'Keyboard focus invisible');

  scopes = ['hosting.read', 'hosting.databases', 'hosting.database_users'];
  await page.setViewportSize({ width: 1440, height: 1000 });
  await openAdmin();
  await section.getByText('backup_1', { exact: true }).waitFor();
  check(await section.locator('form,input,select').count() === 0 && await section.getByRole('button').count() === 1, 'Other database scopes granted backup mutations');
  role = 'user'; scopes = ['*'];
  await page.goto(base);
  await page.getByRole('button', { name: 'Cơ sở dữ liệu', exact: true }).last().click();
  await section.getByText('backup_1', { exact: true }).waitFor();
  check(await section.locator('form,input,select').count() === 0 && await section.getByRole('button').count() === 1, 'Wildcard user got admin backup actions');
  check(await section.locator('a[download],input[type=file]').count() === 0, 'Download or import control exists');
  const widths = [390, 900, 1440];
  for (const width of widths) {
    await page.setViewportSize({ width, height: 1000 });
    check(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'User overflow at ' + width);
  }
  await capture('database-backups-user-desktop.png');
  await page.setViewportSize({ width: 390, height: 844 });
  await capture('database-backups-user-mobile.png');
  records = [];
  await section.getByRole('button', { name: 'Làm mới sao lưu' }).click();
  await section.getByText('Tài khoản chưa có bản sao lưu', { exact: false }).waitFor();
  check(errors.length === 0, 'Browser errors: ' + errors.join(', '));
  return { result: 'PASS (local API mocks only)', mutations: mutations.length, widths, checks: ['independent scope', 'stable retries and CSRF/Origin', 'both engines create/restore', 'source absent restore', 'same-engine history', 'parent busy/polling', 'suspended/quota delete', 'failed lifecycle recovery', 'exact label deletion', 'bodyless DELETE', 'invalid GET clears stale data', 'history failure isolation', 'backup failure preserves hosting', 'restore failure preserves fresh DB', '10 present/40 history', 'wildcard user read-only', 'keyboard focus', 'empty state', 'no overflow'], pageErrors: errors };
}
