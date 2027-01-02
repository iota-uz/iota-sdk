import { expect, test, type Page } from '@playwright/test';

const figure = (page: Page, row: number) => page.getByTestId('bichat-table-card').first().locator('tbody tr').nth(row).getByTestId('bichat-figure').first();
const drawer = (page: Page) => page.getByTestId('bichat-figure-records');

test('a cell that names a record is a link and its id is not shown', async ({ page }) => {
 await page.goto('/gallery.html?screen=chat&mode=records');
 const card = page.getByTestId('bichat-table-card').nth(1);
 // False green if only the first row were read: a record without access, a foreign address and a blank name stay text.
 await expect(card.getByTestId('bichat-record-link')).toHaveCount(3);
 await expect(card.getByRole('link', { name: 'EAI 0004512' })).toHaveAttribute('href', '/portfolio/policies/p-1');
 await expect(card.getByText('EAI 0003977')).toBeVisible();
 await expect(card.locator('tbody tr').nth(3).locator('td').first()).toHaveText('—');
 await expect(card.getByText('p-1')).toHaveCount(0);
 await expect(card.locator('thead')).not.toContainText('policy_id');
 // The exact amount next to the localized text; the page formats with a no-break space.
 await expect(card.locator('td[data-value="9700500.5"]')).toHaveText(/^9\s700\s500,50$/);
 await card.locator('thead').getByRole('button', { name: /^Премия, сум/ }).first().click();
 await expect(card.getByRole('link', { name: 'EAI 0004498' })).toHaveAttribute('href', '/portfolio/policies/p-2');
});

test('a figure opens its records from the keyboard and gives the focus back', async ({ page }) => {
 await page.goto('/gallery.html?screen=chat&mode=records');
 await figure(page, 0).focus();
 await page.keyboard.press('Enter');
 await expect(drawer(page).getByTestId('bichat-figure-records-summary')).toHaveAttribute('data-count', '3');
 await expect(drawer(page).getByRole('link', { name: 'EAI 0004512' })).toBeVisible();
 // False green if every opened figure carried a warning.
 await expect(drawer(page).getByTestId('bichat-figure-records-mismatch')).toHaveCount(0);
 await expect(drawer(page).getByTestId('bichat-figure-records-capped')).toHaveCount(0);
 await expect(drawer(page).getByRole('button', { name: 'Итоги' })).toBeVisible();
 await page.keyboard.press('Escape');
 await expect(drawer(page)).toHaveCount(0);
 await expect(figure(page, 0)).toBeFocused();
});

test('changed data, a capped list, a refusal and a failure are said plainly', async ({ page }) => {
 await page.goto('/gallery.html?screen=chat&mode=records');
 await figure(page, 1).click();
 await expect(drawer(page).getByTestId('bichat-figure-records-mismatch')).toContainText('данные изменились');
 await expect(drawer(page).getByTestId('bichat-figure-records-capped')).toContainText('500');
 // The totals of 500 loaded rows would contradict the total of 1 236 above them.
 await expect(drawer(page).getByRole('button', { name: 'Итоги' })).toHaveCount(0);
 await page.getByTestId('bichat-figure-records-close').click();
 await figure(page, 2).click();
 await expect(drawer(page).getByTestId('bichat-figure-records-refused')).toContainText('нет доступа');
 await expect(drawer(page).locator('table')).toHaveCount(0);
 await page.keyboard.press('Escape');
 await figure(page, 3).click();
 await expect(drawer(page).getByTestId('bichat-figure-records-error')).toBeVisible();
 await page.getByTestId('bichat-figure-records-retry').click();
 await expect(drawer(page).getByTestId('bichat-figure-records-summary')).toContainText('40\u00a0250\u00a0500,00');
 // False green with an amount that has cents: whole sums are where the cell and the summary used to differ.
 await expect(drawer(page).locator('tbody tr').first()).toContainText('18\u00a0400\u00a0000,00');
 // The button that was pressed is gone; Escape still has to reach the dialog.
 await page.keyboard.press('Escape');
 await expect(drawer(page)).toHaveCount(0);
 // Refused before the handler: the same words as any refusal and nothing to retry.
 await figure(page, 4).click();
 await expect(drawer(page).getByTestId('bichat-figure-records-refused')).toContainText('нет доступа');
 await expect(drawer(page).getByTestId('bichat-figure-records-retry')).toHaveCount(0);
});

test('copying the answer leaves out the opened records', async ({ page, context }) => {
 await context.grantPermissions(['clipboard-read', 'clipboard-write']);
 await page.goto('/gallery.html?screen=chat&mode=records');
 await figure(page, 0).click();
 await expect(drawer(page).getByText('Саидова Нигора').first()).toBeVisible();
 // The dialog covers the answer, so the button is pressed past it.
 const answer = page.locator('[data-turn-id=t1]');
 await answer.getByRole('button', { name: 'Копировать сообщение', includeHidden: true }).last().evaluate((button: HTMLElement) => button.click());
 // False green if nothing were copied: the report itself has to be there.
 await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toContain('сентябрь 2026');
 expect(await page.evaluate(() => navigator.clipboard.readText())).not.toContain('Саидова Нигора');
});

test('a month is named as a month in the answer, over its records and in the clipboard', async ({ page, context }) => {
 await context.grantPermissions(['clipboard-read', 'clipboard-write']);
 await page.goto('/gallery.html?screen=chat&mode=records');
 const card = page.getByTestId('bichat-table-card').first();
 // False green if only one of the three places were read: each shows the same first day of the month.
 await expect(card.locator('tbody tr').first()).toContainText('сентябрь 2026');
 await expect(card).not.toContainText('01.09.2026');
 await card.locator('tbody td').filter({ hasText: 'сентябрь 2026' }).hover();
 await card.locator('.bichat-cell-copy').click();
 expect(await page.evaluate(() => navigator.clipboard.readText())).toBe('сентябрь 2026');
 await figure(page, 0).click();
 await expect(drawer(page)).toContainText('Месяц: сентябрь 2026');
});

test('the records fit a phone', async ({ page }) => {
 await page.setViewportSize({ width: 390, height: 844 });
 await page.goto('/gallery.html?screen=chat&mode=records');
 await figure(page, 1).click();
 await expect(drawer(page).getByTestId('bichat-figure-records-summary')).toBeVisible();
 expect((await drawer(page).boundingBox())!.width).toBe(390);
 // False green if the fixture were narrow: the amount is next to the record, the rest is to the right of the screen.
 const place = async (header: string) => { const box = (await drawer(page).locator('thead th').filter({ hasText: header }).boundingBox())!; return box.x + box.width; };
 expect(await place('Премия')).toBeLessThanOrEqual(390);
 expect(await place('Продукт')).toBeGreaterThan(390);
 expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});
