async (page) => {
  const check = (value, message) => { if (!value) throw new Error(message); };
  const state = () => page.evaluate(() => fetch('/fixture-control').then(response => response.json()));
  const login = async () => {
    await page.getByLabel('Tên đăng nhập hosting', { exact: true }).fill('tenant');
    await page.getByLabel('Mật khẩu hosting', { exact: true }).fill('SyntheticPassword!123');
    await page.getByRole('button', { name: 'Đăng nhập bằng mật khẩu', exact: true }).click();
  };
  await page.setViewportSize({ width: 1440, height: 1000 });
  await login();
  await page.getByRole('alert').waitFor();
  check(!(await page.locator('body').innerText()).includes('SYNTHETIC_SECRET'), 'Raw login error exposed');
  check(!(await page.getByLabel('Mật khẩu hosting', { exact: true }).inputValue()), 'Password retained');
  await login();
  await page.getByRole('button', { name: 'Phiên làm việc', exact: true }).click();
  await page.getByLabel('Mật khẩu hiện tại', { exact: true }).waitFor();
  for (const width of [1440, 900, 390]) {
    await page.setViewportSize({ width, height: 1000 });
    await page.evaluate(async () => {
      await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
      await Promise.all(document.getAnimations().map(animation => animation.finished.catch(() => {})));
    });
    check(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'Horizontal overflow: ' + width);
    await page.screenshot({ path: 'D:/HostingPlatformNative/output/playwright/panel-password-user-' + width + '.png', fullPage: true });
  }
  await page.getByLabel('Mật khẩu hiện tại', { exact: true }).fill('SyntheticPassword!123');
  await page.getByLabel('Mật khẩu panel mới', { exact: true }).fill('SyntheticChanged!123');
  await page.getByRole('button', { name: 'Đổi mật khẩu panel', exact: true }).click();
  await page.getByRole('heading', { name: 'Đăng nhập người dùng', exact: true }).waitFor();
  let result = await state();
  check(result.logout === 0 && result.mutations.length === 1 && result.mutations[0].csrf === 'a'.repeat(64), 'User change contract');
  check(await page.evaluate(() => localStorage.length + sessionStorage.length) === 0, 'Credentials stored');
  await page.evaluate(() => fetch('/fixture-control?role=admin&active=true'));
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.reload();
  await page.getByRole('button', { name: 'Tài khoản hosting', exact: true }).click();
  await page.getByRole('button', { name: 'Chi tiết', exact: true }).click();
  const section = page.getByRole('region', { name: 'Mật khẩu panel hosting', exact: true });
  await section.getByLabel('Mật khẩu panel mới', { exact: true }).fill('SyntheticAdmin!12345');
  await section.getByRole('button', { name: 'Đặt lại mật khẩu panel', exact: true }).click();
  await section.getByRole('button', { name: 'Thử lại cùng yêu cầu', exact: true }).waitFor();
  check(!(await section.getByLabel('Mật khẩu panel mới', { exact: true }).inputValue()), 'Admin field retained');
  check(!(await section.innerText()).includes('SYNTHETIC_SECRET'), 'Raw reset error exposed');
  await section.getByRole('button', { name: 'Thử lại cùng yêu cầu', exact: true }).click();
  await section.getByRole('status').waitFor();
  result = await state();
  check(result.mutations[1].key === result.mutations[2].key && result.mutations[1].body === result.mutations[2].body, 'Retry changed key or body');
  await section.getByRole('button', { name: 'Tắt mật khẩu panel', exact: true }).click();
  await section.getByText('Chưa bật', { exact: true }).waitFor();
  result = await state();
  check(!result.enabled && result.errors.length === 0, 'Disable or runtime error');
  await section.screenshot({ path: 'D:/HostingPlatformNative/output/playwright/panel-password-admin.png' });
  await page.evaluate(() => fetch('/fixture-control?role=admin&active=false'));
  await page.reload();
  await page.getByLabel('Khóa API quản trị', { exact: true }).waitFor();
  check(await page.getByLabel('Tên đăng nhập hosting', { exact: true }).count() === 0, 'Admin password form exposed');
  return 'PASS browser password login/change/admin retry/disable; widths390/900/1440; no storage/runtime errors';
}
