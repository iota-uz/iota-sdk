import { expect, test } from '@playwright/test';

// Falsely green if asserted against a stub: the fixture mounts the public package with the real RU locale inside an ERP-like shell.
const mobile = { width: 390, height: 844 };

test('mobile welcome screen keeps the composer at the bottom', async ({ page }) => {
 await page.setViewportSize(mobile);
 await page.goto('/erp.html');
 const composer = page.getByRole('textbox').first();
 await expect(composer).toBeVisible();
 const box = (await composer.boundingBox())!;
 expect(box.y + box.height).toBeGreaterThan(mobile.height - 140);
 await expect(page.getByRole('button', { name: 'Открыть боковую панель' })).toHaveCount(1);
});

for (const theme of ['light', 'dark'] as const) {
 test(`desktop new chat is compact and uses the host accent in ${theme} mode`, async ({ page }) => {
  await page.setViewportSize({ width: 1366, height: 768 });
  await page.goto(`/erp.html?theme=${theme}`);
  await page.addStyleTag({ content: ':root { --primary-500: 0.52 0.1358 256.87; }' });
  const chat = page.getByTestId('bichat-session');
  const header = chat.locator('header');
  await expect(header.getByRole('heading', { name: 'Новый чат' })).toBeVisible();
  await expect(header.getByRole('button', { name: 'Назад' })).toHaveCount(0);

  const welcome = page.getByTestId('bichat-welcome');
  const content = welcome.locator(':scope > div');
  expect((await content.boundingBox())!.y - (await welcome.boundingBox())!.y).toBeLessThan(48);

  const composer = page.getByTestId('bichat-message-input');
  await composer.fill('Покажи выручку за месяц');
  await expect(chat.locator('.bichat-composer-field')).toHaveCSS('border-top-color', 'oklch(0.52 0.1358 256.87)');
  await expect(chat.locator('button[type=submit]')).toHaveCSS('background-color', 'oklch(0.52 0.1358 256.87)');
 });
}

test('the standalone composer uses the configured BiChat palette', async ({ page }) => {
 await page.goto('/erp.html');
 await page.addStyleTag({ content: ':root { --bichat-color-primary-500: oklch(0.6 0.2 320); }' });
 const chat = page.getByTestId('bichat-session');
 await chat.getByTestId('bichat-message-input').fill('Покажи выручку за месяц');
 await expect(chat.locator('.bichat-composer-field')).toHaveCSS('border-top-color', 'oklch(0.6 0.2 320)');
 await expect(chat.locator('button[type=submit]')).toHaveCSS('background-color', 'oklch(0.6 0.2 320)');
});

test('an existing chat retains its back control', async ({ page }) => {
 await page.goto('/erp.html?session=1');
 const header = page.getByTestId('bichat-session').locator('header');
 await expect(header.getByRole('heading', { name: 'Выручка по филиалам' })).toBeVisible();
 await expect(header.getByRole('button', { name: 'Назад' })).toBeVisible();
});

for (const viewport of [mobile, { width: 1280, height: 900 }]) {
 test(`stream error is translated and shown with the failed message at ${viewport.width}px`, async ({ page }) => {
  await page.setViewportSize(viewport);
  await page.goto('/erp.html?session=1');
  await page.getByRole('textbox').first().fill('вопрос');
  await page.keyboard.press('Enter');
  const error = page.getByTestId('bichat-turn-error');
  await expect(error).toBeVisible();
  await expect(error).toContainText('Не удалось получить ответ');
  await expect(page.getByText('stream_failed')).toHaveCount(0);
  await expect(page.getByText('An error occurred')).toHaveCount(0);
  await expect(page.getByTestId('bichat-message-list').getByTestId('bichat-turn-error')).toHaveCount(1);
  await expect(page.getByRole('alert')).toHaveCount(1);
 });
}

test('owner without author data gets the viewer initials, never U', async ({ page }) => {
 await page.setViewportSize(mobile);
 await page.goto('/erp.html?session=1&nameless=1');
 const list = page.getByTestId('bichat-message-list');
 await expect(list.getByText('МФ', { exact: true })).toBeVisible();
 await expect(list.getByText('U', { exact: true })).toHaveCount(0);
});
