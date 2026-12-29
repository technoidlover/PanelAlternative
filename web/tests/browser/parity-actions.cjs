async page => {
  const check = (value, message) => { if (!value) throw Error(message); };
  const settle = () => page.evaluate(async () => {
    await document.fonts.ready;
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    await Promise.all(document.getAnimations().map(animation => animation.finished.catch(() => {})));
  });
  for (const role of ['admin', 'user']) {
    await page.evaluate(role => fetch('/fixture-role?role=' + role), role);
    await page.reload();
    await page.getByLabel('Giao diện', { exact: true }).waitFor();
    for (const theme of ['meridian', 'jupiter']) {
      await page.getByLabel('Giao diện', { exact: true }).selectOption(theme);
      for (const width of [1440, 900, 390]) {
        await page.setViewportSize({ width, height: 1000 });
        await settle();
        check(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'Overflow: ' + role + theme + width);
        await page.screenshot({ path: 'D:/HostingPlatformNative/output/playwright/parity-' + role + '-' + theme + '-' + width + '.png', fullPage: true });
      }
      const menu = page.getByRole('button', { name: 'Menu', exact: true });
      await menu.click();
      await page.keyboard.press('Escape');
      await settle();
      check(await menu.evaluate(element => document.activeElement === element), 'Drawer focus was not restored');
    }
    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.keyboard.press('Control+k');
    check(await page.getByRole('searchbox', { name: 'Tìm công cụ', exact: true }).evaluate(element => document.activeElement === element), 'Command shortcut failed');
    await page.keyboard.press('Escape');
    await page.reload();
    check(await page.getByLabel('Giao diện', { exact: true }).inputValue() === 'jupiter', 'Theme preference lost');
  }
  await page.evaluate(() => fetch('/fixture-role?role=admin'));
  await page.reload();
  await page.getByRole('button', { name: 'File Manager Tải lên, sửa tệp và thư mục', exact: true }).click();
  await page.getByRole('button', { name: 'Đọc UTF-8 index.txt', exact: true }).click();
  const editor = page.getByRole('textbox', { name: 'Nội dung UTF-8 (tối đa 256 KiB theo byte)', exact: true });
  await editor.fill('unsaved edit');
  let count = 0, accept = false;
  const dialog = async event => { count++; if (accept) await event.accept(); else await event.dismiss(); };
  page.on('dialog', dialog);
  try {
    await page.getByRole('button', { name: 'Bảo mật', exact: true }).click();
    check(count === 1 && await editor.inputValue() === 'unsaved edit', 'Dirty editor tab cancel failed');
    await page.getByLabel('Giao diện', { exact: true }).selectOption('meridian');
    check(await editor.inputValue() === 'unsaved edit', 'Theme switch discarded edits');
    accept = true;
    await page.getByRole('button', { name: 'Quay lại danh sách', exact: true }).click();
    await page.getByRole('heading', { name: 'Tài khoản hosting', exact: true }).waitFor();
    check(count === 2, 'Back navigation prompted more than once');
  } finally { page.removeListener('dialog', dialog); }
  return 'PASS dual themes/admin-user/three widths/focus/search/persistence/account shortcuts/dirty editor guards';
}
