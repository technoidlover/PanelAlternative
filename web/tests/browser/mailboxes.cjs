// Mocked frontend checks; this does not test native mail services.
async (page) => {
  await page.unrouteAll({ behavior: 'wait' });
  const check = (value, message) => { if (!value) throw new Error(message); };
  const base = 'http://127.0.0.1:5213';
  let role = 'admin', holdJob = true, ambiguous = true, calls = 0;
  const requests = [];
  const errors = [];
  const created = '2026-12-04T00:00:00Z';
  const future = new Date(Date.now() + 86400000).toISOString();
  const plan = { name: 'basic', version: 1, cpu_percent: 100, memory_bytes: 268435456, tasks_max: 100, disk_bytes: 1073741824, inodes: 10000, active: true };
  const account = { id: 'mail-fixture', username: 'tenant', hostname: 'example.test', email: 'owner@example.test', plan_name: 'basic', plan_version: 1, plan, lifecycle: 'ready', restrictions: [], created_at: created };
  const domain = { id: 'md-a', domain_id: 'd-a', hostname: 'example.test', state: 'verified', revision: 1, ownership_verified: true, domain_present: true, challenge_valid: true, verified_at: created, verification_expires_at: future, created_at: created, challenge: { name: '_hosting-native-mail.example.test', value: 'hosting-native-mail=' + 'a'.repeat(64), expires_at: future } };
  const mailbox = { id: 'mb-a', mail_domain_id: domain.id, local_part: 'info', address: 'info@example.test', state: 'present', revision: 1, ownership_verified: true, domain_present: true, verification_expires_at: future, created_at: created };
  const mail = { data: [mailbox], port: 40123, listen_host: '127.0.0.1', transport: 'ssh_tunnel', applied: { available: true, running: false, port: 40123 }, limits: { max_mailboxes: 20, max_records: 40 }, capabilities: { imap: true, lmtp_local: true, public_listener: false, sending: false, mail_storage_in_account_quota: true, per_mailbox_quota: false } };
  page.on('pageerror', error => errors.push(error.message));
  await page.route('**/healthz', route => route.fulfill({ json: { role, status: 'ok' } }));
  await page.route('**/api/v1/**', async route => {
    const req = route.request(), url = new URL(req.url());
    const respond = json => route.fulfill({ json });
    if (url.pathname.endsWith('/browser/session')) return respond({ role, scopes: ['*'], csrf_token: 'fixture-csrf', ...(role === 'user' ? { hosting: account } : {}) });
    if (url.pathname.endsWith('/mailboxes') && req.method() === 'GET') return respond(mail);
    if (/\/mailboxes(?:\/[^/]+(?:\/password)?)?$/.test(url.pathname)) {
      check(req.headers()['x-csrf-token'] === 'fixture-csrf', 'Missing CSRF');
      check(!!req.headers()['idempotency-key'], 'Missing idempotency key');
      requests.push({ key: req.headers()['idempotency-key'], body: req.postData() });
      calls++;
      if (ambiguous) { ambiguous = false; return route.fulfill({ status: 503, json: { code: 'unavailable', error: 'Synthetic123! must never be rendered' } }); }
      if (req.method() === 'POST' && url.pathname.endsWith('/mailboxes')) mail.data.push({ ...mailbox, id: 'mb-new', local_part: 'new', address: 'new@example.test' });
      if (req.method() === 'DELETE') { mailbox.state = 'absent'; mailbox.revision++; }
      return route.fulfill({ status: 202, json: { job_id: 'mail-job-' + calls, account_id: account.id, status: 'queued' } });
    }
    if (/\/mail-domains(?:\/[^/]+(?:\/(?:verify|challenge))?)?$/.test(url.pathname)) {
      if (req.method() !== 'GET') return respond({ mail_domain: domain, job_id: 'proof-job' });
      return respond({ data: [domain], limits: { max_domains: 20, max_records: 40, challenge_hours: 24, proof_days: 7 }, capabilities: { domain_ownership_verification: true, mailboxes: false, delivery: false, sending: false } });
    }
    if (url.pathname === '/api/v1/hosting-accounts') return respond({ data: [account] });
    if (url.pathname.endsWith('/jobs')) return respond({ data: [] });
    if (/\/jobs\//.test(url.pathname)) return respond({ id: url.pathname.split('/').pop(), account_id: account.id, status: holdJob ? 'running' : 'succeeded', operation: 'apply', attempts: 1, error: '', created_at: created });
    if (url.pathname.endsWith('/plans')) return respond({ data: [plan] });
    if (url.pathname.endsWith('/runtimes')) return respond({ data: [{ id: 'static', version: '', installed: true }] });
    if (url.pathname.endsWith('/domains')) return respond({ data: [{ id: 'd-a', hostname: domain.hostname, state: 'present', kind: 'primary' }], limits: { max_aliases: 20, max_records: 40 } });
    if (url.pathname.endsWith('/databases')) return respond({ data: [], connection: {}, limits: {} });
    if (url.pathname.endsWith('/database-engines')) return respond({ data: [] });
    if (url.pathname.endsWith('/usage') || url.pathname.endsWith('/sftp')) return route.fulfill({ status: 503, json: { code: 'fixture_unavailable', error: 'Fixture: unavailable' } });
    return respond({ data: account });
  });
  // Account GET has a bare record envelope.
  await page.route('**/api/v1/hosting-accounts/mail-fixture', route => route.fulfill({ json: account }));
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(base);
  await page.getByRole('button', { name: 'Tài khoản hosting', exact: true }).first().click();
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  const section = page.getByRole('region', { name: 'Hộp thư', exact: true });
  const create = section.getByRole('button', { name: 'Tạo hộp thư', exact: true });
  await section.getByLabel('Tên miền đã xác minh').selectOption(domain.id);
  await section.getByLabel('Tên hộp thư trước @').fill('new');
  const password = section.getByLabel('Mật khẩu mới', { exact: true });
  await password.fill('Synthetic123 ');
  check(await create.isDisabled(), 'Space in password was accepted');
  await password.fill('Synthetic123!');
  await create.click();
  await section.getByRole('button', { name: 'Thử lại cùng yêu cầu' }).waitFor();
  check(!(await section.textContent()).includes('Synthetic123!'), 'Server echoed secret into UI');
  await section.getByRole('button', { name: 'Thử lại cùng yêu cầu' }).click();
  await section.getByText('Đã nhận job, chưa xác nhận áp dụng.', { exact: false }).waitFor();
  check(requests[0].key === requests[1].key && requests[0].body === requests[1].body, 'Retry changed exact request');
  check(await password.inputValue() === '', 'Accepted password remained in field');
  check(await create.isDisabled(), 'Queued job allowed create');
  holdJob = false;
  await create.waitFor({ state: 'visible' });
  await page.waitForFunction(() => !document.querySelector('[aria-label="Hộp thư"]').textContent.includes('Đã nhận job, chưa xác nhận áp dụng.'));
  await section.getByRole('button', { name: 'Xóa hộp thư info@example.test', exact: true }).click();
  const confirm = section.getByRole('button', { name: 'Xác nhận xóa hộp thư' });
  await section.getByLabel('Nhập chính xác info@example.test để xác nhận').fill('info@example.test ');
  check(await confirm.isDisabled(), 'Delete confirmation accepted whitespace');
  await section.getByLabel('Nhập chính xác info@example.test để xác nhận').fill('info@example.test');
  check(await confirm.isEnabled(), 'Exact confirmation did not enable delete');
  await section.getByRole('button', { name: 'Hủy', exact: true }).click();
  await section.getByRole('button', { name: 'Đổi mật khẩu info@example.test', exact: true }).click();
  await password.fill('Synthetic456!');
  await section.getByRole('button', { name: 'Đổi mật khẩu', exact: true }).click();
  await section.getByText('Đã nhận job, chưa xác nhận áp dụng.', { exact: false }).waitFor();
  await page.waitForFunction(() => !document.querySelector('[aria-label="Hộp thư"]').textContent.includes('Đã nhận job, chưa xác nhận áp dụng.'));
  check(await password.inputValue() === '', 'Reset password remained after acceptance');
  await section.getByRole('button', { name: 'Xóa hộp thư info@example.test', exact: true }).click();
  await section.getByLabel('Nhập chính xác info@example.test để xác nhận').fill('info@example.test');
  await confirm.click();
  await section.getByText('xóa hộp thư (absent)', { exact: false }).waitFor();
  check(await section.getByRole('button', { name: 'Đổi mật khẩu info@example.test', exact: true }).count() === 0, 'Tombstone still had reset action');
  await page.waitForFunction(() => !document.querySelector('[aria-label="Hộp thư"]').textContent.includes('Đã nhận job, chưa xác nhận áp dụng.'));
  const proof = page.getByRole('region', { name: 'Xác minh tên miền email', exact: true });
  holdJob = true;
  await proof.getByRole('button', { name: 'Kiểm tra DNS TXT example.test', exact: true }).click();
  await proof.getByText('Đã lưu trạng thái mục tiêu và nhận job áp dụng.', { exact: false }).waitFor();
  check(await proof.getByRole('button', { name: 'Kiểm tra DNS TXT example.test', exact: true }).isDisabled(), 'Proof apply job did not gate actions');
  role = 'user';
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(base);
  await page.getByRole('button', { name: 'Hộp thư', exact: true }).last().click();
  await section.getByText(mailbox.address, { exact: true }).waitFor();
  check(await section.locator('form,input,select').count() === 0, 'User received mailbox mutation controls');
  check(await section.getByRole('button').count() === 1, 'User received mailbox mutation actions');
  check(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'Mobile horizontal overflow');
  check(await page.evaluate(() => !Object.keys(localStorage).some(key => /password|mailbox/i.test(key))), 'Mailbox secret persisted');
  check(errors.length === 0, 'Page errors: ' + errors.join(', '));
  return { result: 'PASS (mocked frontend)', checks: ['admin create/reset/delete', 'ASCII password', 'same-request retry', 'secret clearing', 'queued-job gating', 'typed delete', 'tombstone actions', 'optional proof apply job', 'user read-only with wildcard scope', 'mobile overflow'], mutations: calls, pageErrors: errors };
}
