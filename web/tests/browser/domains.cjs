// Local mock fixture for playwright-cli run-code --filename. No live backend requests.
async (page) => {
  await page.unrouteAll({ behavior: 'ignoreErrors' });
  const check = (condition, message) => { if (!condition) throw new Error(message); };
  let account = { id: 'domains-fixture', username: 'domainsfixture', hostname: 'primary.example.test', email: 'fixture@example.test', plan_name: 'basic', lifecycle: 'ready', restrictions: [], created_at: '2026-12-03T00:00:00Z' };
  const primary = { id: 'primary', hostname: account.hostname, kind: 'primary', state: 'present', created_at: account.created_at };
  let domains = [primary, { ...primary, id: 'old', hostname: 'old.example.test', kind: 'alias', state: 'absent' },
    { ...primary, id: 'long', hostname: `${'a'.repeat(63)}.${'b'.repeat(63)}.${'c'.repeat(63)}.${'d'.repeat(61)}`, kind: 'alias', state: 'absent' }];
  let role = 'admin';
  let scopes = ['hosting.read', 'hosting.domains'];
  let listFails = true;
  let conflict = false;
  let jobs = [];
  let active = false;
  let mutations = 0;
  let listCalls = 0;
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.route('**/healthz', route => route.fulfill({ json: { role, status: 'ok' } }));
  await page.route('**/api/v1/**', async route => {
    const request = route.request();
    const url = new URL(request.url());
    const respond = json => route.fulfill({ json });
    if (url.pathname.endsWith('/browser/session')) return respond({ role, scopes, csrf_token: 'domains-fixture-csrf', ...(role === 'user' ? { hosting: account } : {}) });
    if (url.pathname.endsWith('/domains') && request.method() === 'GET') {
      listCalls++;
      await new Promise(resolve => setTimeout(resolve, 100));
      if (listFails) return route.fulfill({ status: 503, headers: { 'X-Request-ID': 'fixture-request' }, json: { code: 'unavailable', error: 'Mock domain list unavailable' } });
      return respond({ data: domains, limits: { max_aliases: 20, max_records: 40 }, capabilities: { dns_management: false, website_tls: false, ownership_verification: false } });
    }
    if (url.pathname.endsWith('/domains') || url.pathname.includes('/domains/')) {
      check(scopes.includes('hosting.domains') && role === 'admin', 'Unauthorized mutation');
      check(request.headers()['x-csrf-token'] === 'domains-fixture-csrf' && request.headers()['idempotency-key'], 'Mutation protection');
      if (conflict) return route.fulfill({ status: 409, json: { code: 'conflict', error: 'Mock hostname reserved' } });
      mutations++;
      if (request.method() === 'POST') domains.push({ ...primary, id: `alias-${mutations}`, kind: 'alias', hostname: request.postDataJSON().hostname });
      else {
        const target = domains.find(domain => domain.id === url.pathname.split('/').pop());
        check(target?.kind === 'alias', 'Primary removal requested');
        target.state = 'absent';
      }
      jobs = [{ id: `domain-job-${mutations}`, account_id: account.id, operation: 'apply', status: 'queued', attempts: 0, error: '', created_at: account.created_at }];
      active = true;
      return route.fulfill({ status: 202, json: { job_id: jobs[0].id, account_id: account.id, status: 'queued' } });
    }
    if (url.pathname === '/api/v1/hosting-accounts') return respond({ data: [account] });
    if (url.pathname.endsWith('/jobs')) return respond({ data: jobs });
    if (url.pathname.includes('/jobs/domain-job-')) {
      jobs[0].status = active ? 'running' : 'succeeded';
      return respond(jobs[0]);
    }
    if (url.pathname.endsWith('/domains-fixture')) return respond(account);
    if (url.pathname.endsWith('/runtimes')) return respond({ data: [{ id: 'static', version: '', installed: true }] });
    return route.fulfill({ status: 503, json: { code: 'fixture_only', error: 'Outside labeled domain mock fixture' } });
  });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('http://127.0.0.1:5217');
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  const section = page.getByRole('region', { name: 'Tên miền', exact: true });
  await section.getByText(/Mock domain list unavailable/).waitFor();
  listFails = false;
  await section.getByRole('button', { name: 'Thử lại', exact: true }).click();
  await section.getByText(primary.hostname, { exact: true }).waitFor();
  const input = section.getByLabel('Hostname alias', { exact: true });
  const add = section.getByRole('button', { name: 'Thêm alias', exact: true });
  await input.fill('Bad.example.test');
  await add.click();
  check(await input.getAttribute('aria-invalid') === 'true' && mutations === 0, 'Invalid hostname sent');
  await input.fill('old.example.test');
  await add.click();
  await section.getByText(/Hostname này đã được giữ chỗ/).waitFor();
  conflict = true;
  await input.fill('new.example.test');
  await add.click();
  await section.getByText(/Mock hostname reserved/).waitFor();
  check(await input.inputValue() === 'new.example.test', 'Conflict discarded input');
  conflict = false;
  await add.click();
  await section.getByText('new.example.test', { exact: true }).waitFor();
  check(await input.isDisabled(), 'Active job did not block mutation');
  active = false;
  await page.waitForFunction(() => {
    const region = document.querySelector('section[aria-label="Tên miền"]');
    return region && !region.querySelector('input').disabled;
  });
  check(mutations === 1, 'Duplicate create');
  await section.getByRole('button', { name: 'Xóa alias new.example.test', exact: true }).click();
  const confirm = section.getByRole('button', { name: 'Xác nhận xóa alias', exact: true });
  const typed = section.getByLabel('Nhập chính xác new.example.test để xác nhận');
  await typed.fill('NEW.example.test');
  check(await confirm.isDisabled(), 'Non-exact confirmation enabled');
  await typed.fill('new.example.test ');
  check(await confirm.isDisabled(), 'Trimmed confirmation enabled');
  await section.getByRole('button', { name: 'Hủy', exact: true }).click();
  check(await confirm.count() === 0, 'Cancel failed');
  await section.getByRole('button', { name: 'Xóa alias new.example.test', exact: true }).click();
  await typed.fill('new.example.test');
  await typed.focus();
  await page.keyboard.press('Tab');
  check(await section.getByRole('button', { name: 'Hủy', exact: true }).evaluate(el => el === document.activeElement), 'Keyboard cannot reach cancel');
  await confirm.click();
  active = false;
  await section.getByRole('button', { name: 'Xóa alias new.example.test', exact: true }).waitFor({ state: 'detached' });
  check((await section.innerText()).includes('new.example.test'), 'Tombstone disappeared');
  check(mutations === 2, 'Delete not sent');
  await page.waitForFunction(() => !document.querySelector('section[aria-label="Tên miền"] input').disabled);
  const beforeRefresh = listCalls;
  const refreshed = page.waitForResponse(response => response.url().endsWith('/domains') && response.status() === 200);
  await section.getByRole('button', { name: 'Làm mới tên miền', exact: true }).click();
  await refreshed;
  await section.getByRole('status').waitFor({ state: 'hidden' });
  check(listCalls > beforeRefresh, 'Refresh missed GET');
  await section.screenshot({ path: 'output/playwright/domains-admin-mock.png', animations: 'disabled' });
  await page.setViewportSize({ width: 390, height: 844 });
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'Admin mobile overflow with maximum hostname');
  await section.screenshot({ path: 'output/playwright/domains-admin-mobile-mock.png', animations: 'disabled' });
  await page.setViewportSize({ width: 1280, height: 900 });
  scopes = ['hosting.read'];
  jobs = [];
  await page.reload();
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  await section.getByText(primary.hostname, { exact: true }).waitFor();
  check(await section.locator('input').count() === 0, 'Read-only admin has mutation form');
  role = 'user';
  scopes = ['hosting.read', 'hosting.domains'];
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await section.getByText(primary.hostname, { exact: true }).waitFor();
  check(await section.locator('input').count() === 0, 'User has mutation form despite role boundary');
  check(await section.getByRole('button').count() === 1, 'Read-only user has remove control');
  const beforePortalRefresh = listCalls;
  await page.getByRole('button', { name: 'Làm mới', exact: true }).click();
  await page.waitForTimeout(250);
  check(listCalls > beforePortalRefresh, 'Portal refresh did not reach domain GET');
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'Mobile overflow');
  await section.screenshot({ path: 'output/playwright/domains-user-mobile-mock.png', animations: 'disabled' });
  check(errors.length === 0, `Browser errors: ${errors.join('; ')}`);
  return { fixture: 'LOCAL MOCK ONLY', mutations, listCalls, checked: ['retry', 'validation', 'reservation conflict', 'create', 'job blocking and settle refresh', 'exact removal', 'cancel', 'refresh', 'read-only admin', 'read-only user', 'portal refresh', 'mobile with 253-character hostname', 'keyboard'], pageErrors: errors };
}
