import { expect, test, type Page } from '@playwright/test';

const branches = (page: Page) => page.locator('[data-gallery=table-names]').getByTestId('bichat-table-card');
const clipboard = (page: Page) => page.evaluate(async () => {
 const [item] = await navigator.clipboard.read();
 const read = async (type: string) => item.types.includes(type) ? (await item.getType(type)).text() : null;
 return { html: await read('text/html'), text: await read('text/plain') };
});
const sent = (page: Page) => page.evaluate(() => (window as unknown as { sent: string[] }).sent);
/** A page outside the chat, with an editor like Word and a plain field like a messenger. */
async function paste(page: Page) {
 const other = await page.context().newPage();
 await other.setContent('<div id="editor" contenteditable></div><textarea id="field"></textarea>');
 await other.bringToFront();
 for (const field of ['#editor', '#field']) {
  await other.locator(field).click();
  await other.keyboard.press('Control+V');
 }
 return other;
}

test.describe('copying', () => {
 test.use({ permissions: ['clipboard-read', 'clipboard-write'] });

 test('an answer pastes as formatted text with its tables, and as clean text into a plain field', async ({ page }) => {
  // False green: the clipboard may keep an earlier copy, so each pasted value is looked for in this answer only.
  await page.goto('/gallery.html?screen=chat');
  const answer = page.locator('[data-turn-id=t2]');
  await answer.getByRole('button', { name: 'Копировать сообщение' }).last().click();
  await expect(answer.locator('[data-copied]')).toBeVisible();
  const other = await paste(page);
  const editor = other.locator('#editor');
  await expect(editor.locator('table')).toHaveCount(2);
  await expect(editor.locator('table').first()).toContainText('Апр');
  await expect(editor.locator('table').last().locator('tr')).toHaveCount(33);
  await expect(editor).toContainText('Готово: таблица по всем филиалам');
  const text = await other.locator('#field').inputValue();
  expect(text).toContain('Филиал\tДоговоры\tПремия, сум\tПоследний платёж\tАктивен');
  expect(text).toContain('Бухара\t431\t508 400 000,00\t22.09.2026\tДа');
  expect(text.indexOf('Премии по месяцам')).toBeLessThan(text.indexOf('Премии по филиалам'));
 });

 test('Markdown marks do not reach a plain field', async ({ page }) => {
  // False green: an answer without marks would pass, so the source is checked to be drawn with them.
  await page.goto('/gallery.html?screen=chat');
  const answer = page.locator('[data-turn-id=t1]');
  await expect(answer.locator('strong').first()).toHaveText('12,4 %');
  await answer.getByRole('button', { name: 'Копировать сообщение' }).last().click();
  await expect(answer.locator('[data-copied]')).toBeVisible();
  const { html, text } = await clipboard(page);
  expect(text).toContain('выросли на 12,4 % и составили');
  expect(text).toContain('отчёте по филиалам (https://example.com/report)');
  expect(text).not.toMatch(/\*\*|###|\|---|```/);
  expect(html).toContain('<strong');
 });

 test('the copy of an answer follows its table: hidden columns, search and missing rows', async ({ page }) => {
  // False green: the plain rows exist anyway, so what must be absent is checked next to what must be there.
  await page.goto('/gallery.html?only=table-names');
  const card = branches(page);
  await card.getByRole('button', { name: 'Выбрать столбцы' }).click();
  await page.getByRole('menuitemcheckbox', { name: 'ID филиала' }).click();
  await page.keyboard.press('Escape');
  await card.getByTestId('bichat-table-search').fill('Бухара');
  await card.getByRole('button', { name: 'Копировать таблицу' }).click();
  await expect(card.locator('[data-copied]')).toBeVisible();
  const { html, text } = await clipboard(page);
  expect(text!.split('\n').slice(0, 2)).toEqual(['Филиал\tДоговоры\tПремии, сум\tВыплаты, сум\tУбыточность, %', 'Бухара\t431\t508400000\t97300000\t19,1']);
  expect(text).toContain('Таблица неполная: загружено строк — 7 из 14.');
  for (const part of [html, text]) {
   expect(part).not.toContain('70004');
   expect(part).not.toContain('Самарканд');
  }
 });

 test('a question of the reader stays plain text', async ({ page }) => {
  // False green: an empty clipboard has no HTML either, so the text is compared in full.
  await page.goto('/gallery.html?screen=chat');
  const question = page.locator('[data-turn-id=t2]');
  await question.getByText('Дай таблицу и график').hover();
  await question.getByRole('button', { name: 'Копировать сообщение' }).first().click();
  await expect(question.locator('[data-copied]')).toBeVisible();
  expect(await clipboard(page)).toEqual({ html: null, text: 'Дай таблицу и график' });
 });

 test('a browser without rich copying still gets the clean text', async ({ page }) => {
  // False green: with ClipboardItem present the fallback never runs, so it is removed before the page loads.
  await page.addInitScript(() => { Reflect.deleteProperty(window, 'ClipboardItem'); });
  await page.goto('/gallery.html?screen=chat');
  const answer = page.locator('[data-turn-id=t0]');
  await answer.getByRole('button', { name: 'Копировать сообщение' }).last().click();
  await expect(answer.locator('[data-copied]')).toBeVisible();
  expect(await clipboard(page)).toEqual({ html: null, text: 'В августе оформили 12 408 договоров ОСАГО — на 640 больше, чем в июле.' });
 });
});

test('a refused copy is not reported as done', async ({ page }) => {
 // False green: a missing check mark could be a slow one, so the failure text itself is awaited.
 await page.addInitScript(() => {
  const refuse = () => Promise.reject(new Error('denied'));
  Object.defineProperty(navigator, 'clipboard', { value: { write: refuse, writeText: refuse } });
 });
 await page.goto('/gallery.html?screen=chat');
 const turn = page.locator('[data-turn-id=t0]');
 await turn.getByText('Сколько договоров').hover();
 for (const button of [turn.getByRole('button', { name: 'Копировать сообщение' }).first(), turn.getByRole('button', { name: 'Копировать сообщение' }).last()]) {
  await button.click();
  await expect(button).toHaveAttribute('title', 'Не удалось скопировать');
 }
});

test('a table becomes a chart of its loaded rows and back', async ({ page }) => {
 // False green: any chart has an SVG, so the bars are counted against the rows without the total.
 const errors: string[] = [];
 page.on('pageerror', error => errors.push(error.message));
 await page.goto('/gallery.html?only=table-names');
 const card = branches(page);
 const toggle = card.getByTestId('bichat-table-chart-toggle');
 await toggle.click();
 const chart = card.getByTestId('bichat-table-chart');
 await expect(chart.locator('.apexcharts-xaxis-texts-g text title')).toHaveText(['Ташкент', 'Самарканд', 'Фергана', 'Бухара', 'Андижан', 'Нукус']);
 await expect(chart.getByTestId('bichat-chart-note')).toHaveText(['Таблица неполная: загружено строк — 7 из 14.', 'Итоговые строки не показаны на графике: 1.']);
 const measure = card.getByTestId('bichat-table-chart-measure');
 await expect(measure.locator('option')).toHaveText(['Премии, сум · Выплаты, сум', 'Договоры', 'Премии, сум', 'Выплаты, сум', 'Убыточность, %']);
 await expect(chart.locator('.apexcharts-yaxis')).toHaveCount(1);
 await measure.selectOption('Договоры');
 await expect(chart.locator('.apexcharts-yaxis-title')).toHaveText('Договоры');

 await card.getByTestId('bichat-table-search').fill('а');
 await expect(chart.locator('.apexcharts-xaxis-texts-g text title')).toHaveCount(5);
 await expect(measure).toHaveValue('Договоры');
 await card.getByTestId('bichat-table-search').fill('Бухара');
 await expect(card.getByTestId('bichat-table-chart-unavailable')).toBeVisible();
 await toggle.click();
 await expect(card.locator('tbody tr')).toHaveCount(1);
 expect(errors).toEqual([]);
});

test('months become a line in time order', async ({ page }) => {
 // False green: the rows come newest first, so an unsorted line would start with December.
 await page.goto('/gallery.html?only=table-months');
 const card = page.getByTestId('bichat-table-card');
 await card.getByTestId('bichat-table-chart-toggle').click();
 await expect(card.locator('.apexcharts-line-series')).toBeVisible();
 await expect(card.locator('.apexcharts-xaxis-texts-g text title').first()).toHaveText('01.01.2026');
 await expect(card.getByTestId('bichat-table-chart-measure')).toHaveCount(0);
});

test('a table with too many rows offers no chart until a search narrows it', async ({ page }) => {
 // False green: a hidden button would pass a visibility check on a broken selector, so the same one must appear later.
 await page.goto('/gallery.html?only=table');
 const card = page.getByTestId('bichat-table-card');
 await expect(card.locator('tbody tr').first()).toBeVisible();
 await expect(card.getByTestId('bichat-table-chart-toggle')).toHaveCount(0);
 await card.getByTestId('bichat-table-search').fill('Отделение');
 await expect(card.getByTestId('bichat-table-chart-toggle')).toBeVisible();
});

test('long names stay apart on a phone', async ({ page }) => {
 // False green: the full name is kept in a tooltip, so the drawn text itself is read.
 await page.setViewportSize({ width: 390, height: 844 });
 await page.goto('/gallery.html?only=table');
 const card = page.getByTestId('bichat-table-card');
 await card.getByTestId('bichat-table-search').fill('Отделение');
 await card.getByTestId('bichat-table-chart-toggle').click();
 await expect(card.locator('.apexcharts-yaxis-texts-g text tspan')).toHaveCount(27);
 const names = await card.locator('.apexcharts-yaxis-texts-g text tspan').allTextContents();
 expect(new Set(names).size).toBe(27);
});

test('a question about a row names it by what is on screen', async ({ page }) => {
 // False green: a message with extra parts would also contain these, so it is compared in full.
 await page.goto('/gallery.html?only=table-names');
 const card = branches(page);
 await card.getByRole('button', { name: 'Выбрать столбцы' }).click();
 await page.getByRole('menuitemcheckbox', { name: 'Договоры' }).click();
 await page.keyboard.press('Escape');
 const row = card.getByRole('row').filter({ hasText: 'Бухара' });
 const button = row.getByTestId('bichat-row-menu');
 await expect(button).toHaveCSS('opacity', '0');
 await row.hover();
 await expect(button).toHaveCSS('opacity', '1');
 await button.click();
 await page.getByTestId('bichat-row-why').click();
 expect(await sent(page)).toEqual(['Таблица «Премии и выплаты по филиалам», строка: Филиал: Бухара; Премии, сум: 508 400 000,00; Выплаты, сум: 97 300 000; Убыточность, %: 19,1. Объясни, откуда взялись эти цифры и из чего они складываются.']);
});

test('the pinned row menu shows that columns continue under it', async ({ page }) => {
 // False green: a line that is always there says nothing, so it must go at the end of the scroll.
 await page.setViewportSize({ width: 390, height: 844 });
 await page.goto('/gallery.html?only=table-names');
 const area = branches(page).getByRole('group');
 const cell = area.locator('td.bichat-row-tools').first();
 await expect(cell).toHaveCSS('box-shadow', /inset/);
 await area.evaluate(element => { element.scrollLeft = element.scrollWidth; });
 await expect(cell).toHaveCSS('box-shadow', 'none');
});

test('a row question works from the keyboard and waits for a running answer', async ({ page }) => {
 // False green: a disabled menu also sends nothing, so the enabled one is used first.
 await page.goto('/gallery.html?only=table-names');
 const button = branches(page).getByTestId('bichat-row-menu').first();
 await button.focus();
 await expect(button).toHaveCSS('opacity', '1');
 await page.keyboard.press('ArrowDown');
 await expect(page.getByTestId('bichat-row-why')).toBeFocused();
 await page.keyboard.press('ArrowDown');
 await page.keyboard.press('Enter');
 await expect(page.getByRole('menu')).toHaveCount(0);
 expect((await sent(page))[0]).toContain('Расшифруй эту строку');

 await page.goto('/gallery.html?only=table-names&busy=1');
 await button.click({ force: true });
 await expect(page.getByTestId('bichat-row-why')).toBeDisabled();
 await expect(page.getByTestId('bichat-row-details')).toBeDisabled();
});

test.describe('on a touch screen', () => {
 test.use({ hasTouch: true, isMobile: true, viewport: { width: 390, height: 844 } });
 test('the row menu is visible without hovering', async ({ page }) => {
  // False green: the button always exists, so its opacity and its place on the screen are checked.
  await page.goto('/gallery.html?only=table-names');
  const button = branches(page).getByTestId('bichat-row-menu').first();
  await expect(button).toHaveCSS('opacity', '1');
  await button.scrollIntoViewIfNeeded();
  const box = (await button.boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
  await button.tap();
  await page.getByTestId('bichat-row-details').tap();
  expect(await sent(page)).toHaveLength(1);
 });
});

test('a chat opened for reading offers no questions from its table', async ({ page }) => {
 // False green: the table itself must be there, otherwise nothing could offer a question.
 await page.goto('/gallery.html?screen=chat&mode=archived');
 await expect(page.getByTestId('bichat-table-card').locator('tbody tr').first()).toBeVisible();
 await expect(page.getByTestId('bichat-row-menu')).toHaveCount(0);
 await expect(page.getByRole('button', { name: /Действия со столбцом/ })).toHaveCount(0);
});

test('commands are named in words and debugging needs a right', async ({ page }) => {
 // False green: the list is also empty before it opens, so the other commands are awaited first.
 await page.goto('/gallery.html?screen=chat');
 const input = page.getByTestId('bichat-message-input');
 await input.fill('/');
 await expect(page.getByTestId('bichat-command-compact')).toContainText('Сократить историю чата');
 await expect(page.getByTestId('bichat-command-clear')).toContainText('без возможности восстановления');
 await expect(page.getByTestId('bichat-command-debug')).toHaveCount(0);
 await input.fill('/очис');
 await expect(page.locator('[data-testid^=bichat-command-]')).toHaveCount(1);
 await input.fill('/debug');
 await input.press('Enter');
 await expect(page.getByRole('alert')).toContainText('Неизвестная команда');

 await page.goto('/gallery.html?screen=chat&debug=1');
 await input.fill('/debug');
 await page.getByTestId('bichat-command-debug').click();
 await expect(page.getByTestId('bichat-debug-stats')).toBeVisible();
 await expect(input).toHaveValue('');
});
