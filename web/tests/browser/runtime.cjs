// Local mocked integration check for playwright-cli run-code --filename.
async (page) => {
  const check = (condition, message) => { if (!condition) throw new Error(message); };
  let account = { id: 'runtime-browser', username: 'runtimetest', hostname: 'runtime.test', email: 'test@example.test', plan_name: 'basic', runtime: 'node', runtime_version: '24', entrypoint: 'src/server.mjs', node_port: 20012, lifecycle: 'ready', restrictions: [], created_at: '2026-12-03T00:00:00Z' };
  let role = 'admin';
  let scopes = ['hosting.read', 'hosting.runtime'];
  let catalogFails = true;
  let catalogEmpty = false;
  let catalogRequests = 0;
  const bodies = [];
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.route('**/healthz', route => route.fulfill({ json: { role, status: 'ok' } }));
  await page.route('**/api/v1/**', async route => {
    const request = route.request();
    const url = new URL(request.url());
    const respond = json => route.fulfill({ json });
    if (url.pathname.endsWith('/browser/session')) return respond({ role, scopes, csrf_token: 'runtime-csrf', ...(role === 'user' ? { hosting: account } : {}) });
    if (url.pathname.endsWith('/runtimes')) {
      catalogRequests++;
      await new Promise(resolve => setTimeout(resolve, 200));
      if (catalogFails) return route.fulfill({ status: 503, json: { code: 'catalog_unavailable', error: 'Fixture catalog unavailable' } });
      return respond({ data: catalogEmpty ? [] : [
        { id: 'static', version: '', installed: true }, { id: 'php', version: '8.3', installed: true },
        { id: 'node', version: '24', installed: true }, { id: 'java', version: '21', installed: true },
        { id: 'dotnet', version: '10.0', installed: true }, { id: 'java', version: '17', installed: false },
      ] });
    }
    if (url.pathname.endsWith('/runtime') && request.method() === 'POST') {
      check(request.headers()['x-csrf-token'] === 'runtime-csrf', 'Missing CSRF');
      check(Boolean(request.headers()['idempotency-key']), 'Missing idempotency key');
      const body = request.postDataJSON();
      bodies.push(body);
      account = { ...account, runtime: body.runtime, runtime_version: body.runtime_version || '', entrypoint: body.entrypoint || '' };
      return route.fulfill({ status: 202, json: { job_id: `runtime-${bodies.length}`, account_id: account.id, status: 'queued' } });
    }
    if (url.pathname === '/api/v1/hosting-accounts') return respond({ data: [account] });
    if (url.pathname.endsWith('/jobs')) return respond({ data: [] });
    if (/\/jobs\/runtime-/.test(url.pathname)) return respond({ id: url.pathname.split('/').pop(), account_id: account.id, status: 'succeeded', type: 'runtime', created_at: account.created_at });
    if (url.pathname.endsWith('/runtime-browser')) return respond(account);
    // Unrelated data sections are deliberately unavailable in this runtime fixture.
    return route.fulfill({ status: 503, json: { code: 'fixture_unavailable', error: 'Section outside runtime fixture' } });
  });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('http://127.0.0.1:5201');
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  const section = page.getByRole('region', { name: 'Cấu hình runtime' });
  await section.getByText('Không tải được danh mục runtime', { exact: true }).waitFor();
  catalogFails = false;
  await section.getByRole('button', { name: 'Thử lại', exact: true }).click();
  await section.getByText('Đang tải danh mục runtime...', { exact: true }).waitFor();
  const select = section.getByLabel('Runtime đã cài đặt');
  await select.waitFor();
  check(await select.locator('option').count() === 6, 'Catalog must hide unavailable Java 17');
  const input = section.getByLabel('Entrypoint trong app/');
  const apply = section.getByRole('button', { name: 'Áp dụng runtime', exact: true });
  check(await input.inputValue() === 'src/server.mjs', 'Existing Node entrypoint lost');
  await select.selectOption(JSON.stringify(['java', '21']));
  check(await input.inputValue() === 'app.jar', 'Java default');
  await input.fill('lib/a..b.jar');
  check(await input.getAttribute('aria-invalid') === 'true' && await apply.isDisabled(), 'Unsafe Java path enabled');
  await input.fill('app.JAR');
  check(await apply.isDisabled(), 'Uppercase extension enabled');
  await input.fill('release/app.jar');
  await input.focus();
  await page.keyboard.press('Tab');
  check(await apply.evaluate(element => element === document.activeElement), 'Keyboard cannot reach apply');
  await section.screenshot({ path: 'output/playwright/runtime-admin-desktop.png', animations: 'disabled' });
  await apply.click();
  await section.getByText('release/app.jar', { exact: true }).waitFor();
  check(bodies[0].runtime_version === '21' && bodies[0].entrypoint === 'release/app.jar', 'Java payload');
  await page.reload();
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  await select.selectOption(JSON.stringify(['dotnet', '10.0']));
  check(await input.inputValue() === 'App.dll', '.NET default inherited Java path');
  check((await section.innerText()).includes('runtimeconfig.json, deps.json'), 'Missing published companions guidance');
  await select.selectOption(JSON.stringify(['node', '24']));
  check(await input.inputValue() === 'server.js', 'Node default inherited DLL path');
  await select.selectOption(JSON.stringify(['dotnet', '10.0']));
  await page.setViewportSize({ width: 390, height: 844 });
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'Admin mobile overflow');
  await page.screenshot({ path: 'output/playwright/runtime-admin-mobile.png', fullPage: true, animations: 'disabled' });
  await page.setViewportSize({ width: 1280, height: 900 });
  await input.fill('');
  await apply.click();
  await section.getByText('App.dll', { exact: true }).waitFor();
  check(bodies[1].runtime === 'dotnet' && bodies[1].runtime_version === '10.0' && bodies[1].entrypoint === 'App.dll', '.NET payload default');
  await page.reload();
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  await select.selectOption(JSON.stringify(['static', '']));
  check(await input.count() === 0, 'Static entrypoint should be hidden');
  await apply.click();
  await section.getByText('20012 (giữ đến khi xóa tài khoản)', { exact: true }).waitFor();
  check(JSON.stringify(bodies[2]) === JSON.stringify({ runtime: 'static' }), 'Static leaked entrypoint/version/port');
  catalogEmpty = true;
  await page.reload();
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  await section.getByText('Không có runtime đã cài đặt trong danh mục.').waitFor();
  check(await select.count() === 0, 'Empty catalog offered a runtime');
  const requestsBefore = catalogRequests;
  scopes = ['hosting.read'];
  await page.reload();
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  check(await select.count() === 0 && catalogRequests === requestsBefore, 'Read-only admin loaded configuration');
  role = 'user';
  account = { ...account, runtime: 'dotnet', runtime_version: '10.0', entrypoint: 'App.dll' };
  await page.setViewportSize({ width: 390, height: 844 });
  await page.reload();
  await page.getByText('dotnet 10.0', { exact: true }).waitFor();
  check(await page.getByRole('combobox').count() === 0 && await page.getByRole('button', { name: 'Áp dụng runtime', exact: true }).count() === 0, 'User can configure runtime');
  check(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'Mobile overflow');
  await page.screenshot({ path: 'output/playwright/runtime-user-mobile.png', fullPage: true });
  check(errors.length === 0, `Browser errors: ${errors.join(', ')}`);
  console.log(JSON.stringify({ checked: 'catalog retry/empty/installed, defaults, validation, Java/.NET/static submits, reserved port, permissions, read-only mobile, no page errors', bodies }));
}
