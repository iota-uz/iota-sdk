import { expect, test, type Page } from '@playwright/test';

// The gallery mounts every public component and the whole chat on realistic Russian data.
async function open(page: Page, query: string) {
 const errors: string[] = [];
 page.on('pageerror', error => errors.push(error.message));
 await page.goto(`/gallery.html?${query}`);
 return errors;
}

for (const theme of ['light', 'dark']) {
 test(`every component renders in ${theme} mode without raw keys`, async ({ page }) => {
  const errors = await open(page, `theme=${theme}`);
  await expect(page.locator('[data-gallery=markdown] table')).toBeVisible();
  // The chart in the closed tab is drawn when the tab opens.
  await expect(page.locator('.apexcharts-svg')).toHaveCount(3);
  await expect(page.getByText(/BiChat\./)).toHaveCount(0);
  expect(errors).toEqual([]);
 });
}

test('a phone never scrolls sideways', async ({ page }) => {
 await page.setViewportSize({ width: 390, height: 844 });
 for (const query of ['screen=welcome&models=1', 'screen=chat', 'screen=chat&mode=hitl', 'screen=chat&mode=archived', 'screen=archived-list']) {
  await open(page, query);
  await expect(page.locator('main header').first()).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth), query).toBeLessThanOrEqual(390);
  // Falsely green without this: the message list clips what sticks out of it.
  const files = page.locator('.bichat-user-files li');
  if (await files.count() > 0)
   expect((await files.first().boundingBox())!.x, query).toBeGreaterThanOrEqual(0);
 }
});

test('a chat is renamed in place from its menu', async ({ page }) => {
 await open(page, 'screen=chat');
 const row = page.getByTestId('sidebar-session-s1');
 await row.hover();
 await page.getByTestId('sidebar-session-options-s1').click();
 await expect(page.getByRole('menu')).toHaveCount(1);
 await page.getByTestId('sidebar-session-rename-s1').click();
 const field = page.getByRole('textbox', { name: 'Переименовать чат' });
 await expect(field).toBeFocused();
 await page.keyboard.press('Escape');
 await expect(row).toBeVisible();
});

test('a table is searched and shows its totals on request', async ({ page }) => {
 await open(page, 'only=table');
 const card = page.getByTestId('bichat-table-card');
 await expect(card.locator('tfoot')).toHaveCount(0);
 await card.getByRole('button', { name: 'Итоги' }).click();
 await expect(card.locator('tfoot')).toBeVisible();
 await card.getByTestId('bichat-table-search').fill('Самарканд');
 await expect(card.locator('tbody tr')).toHaveCount(1);
});

test('a chart can be read as a table', async ({ page }) => {
 await open(page, 'only=chart-bar');
 const card = page.getByTestId('bichat-chart-card');
 await card.getByRole('button', { name: 'Показать таблицей' }).click();
 await expect(card.locator('tbody tr')).toHaveCount(6);
 await card.getByRole('button', { name: 'Показать графиком' }).click();
 await expect(card.locator('.apexcharts-svg')).toBeVisible();
});

test('the second chart of a group fills its width', async ({ page }) => {
 await open(page, 'only=tabbed-charts');
 await page.getByRole('tab', { name: 'Премии по месяцам, млн сум' }).click();
 await expect.poll(async () => (await page.locator('.apexcharts-svg:visible').boundingBox())?.width ?? 0).toBeGreaterThan(500);
});

test('dialogs start on the field that matters and close with Escape', async ({ page }) => {
 await open(page, 'screen=chat');
 await page.getByRole('button', { name: 'Поделиться' }).click();
 const dialog = page.getByRole('dialog', { name: 'Доступ к чату' });
 await expect(dialog.getByRole('combobox', { name: /Добавить/ })).toBeFocused();
 await page.keyboard.press('Escape');
 await expect(dialog).toHaveCount(0);
});

test('a chat menu opens above the phone drawer', async ({ page }) => {
 await page.setViewportSize({ width: 390, height: 844 });
 await open(page, 'screen=chat');
 await page.getByRole('button', { name: /меню|панель/i }).first().click();
 const drawer = page.getByRole('dialog');
 await drawer.getByTestId('sidebar-session-s1').hover();
 await drawer.getByTestId('sidebar-session-options-s1').click();
 await page.getByTestId('sidebar-session-rename-s1').click({ timeout: 3000 });
 await expect(drawer.getByRole('textbox', { name: 'Переименовать чат' })).toBeFocused();
});

test('files without a question are not sent and the composer says why', async ({ page }) => {
 await open(page, 'screen=chat');
 await page.locator('input[type=file]').first().setInputFiles({ name: 'реестр.csv', mimeType: 'text/csv', buffer: Buffer.from('a,b') });
 await page.getByRole('button', { name: 'Отправить сообщение' }).click();
 await expect(page.getByRole('alert')).toContainText('Напишите, что сделать с файлами');
 await expect(page.getByTestId('bichat-message-input')).toBeFocused();
});
