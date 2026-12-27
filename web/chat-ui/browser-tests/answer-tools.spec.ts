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

 test('the copy of a table follows what is on screen: hidden columns, search and missing rows', async ({ page }) => {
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

 test('the copy of an answer follows its table: hidden, sorted and filtered', async ({ page }) => {
  // False green: the loaded table holds the same cells, so the order of rows and what is absent are compared as well.
  await page.goto('/gallery.html?screen=chat&mode=tables');
  const answer = page.locator('[data-turn-id=t2]');
  const card = answer.getByTestId('bichat-table-card').filter({ hasText: 'Убыточность' });
  await card.getByRole('button', { name: 'Выбрать столбцы' }).click();
  await page.getByRole('menuitemcheckbox', { name: 'ID филиала' }).click();
  await page.getByRole('menuitemcheckbox', { name: 'Выплаты, сум' }).click();
  await card.getByRole('button', { name: 'Выбрать столбцы' }).click();
  await card.getByRole('columnheader', { name: /Договоры/ }).getByRole('button').first().click();
  await card.getByTestId('bichat-table-search').fill('ан');
  await expect(card.locator('tbody tr')).toHaveCount(3);
  await answer.getByRole('button', { name: 'Копировать сообщение' }).last().click();
  await expect(answer.locator('[data-copied]')).toBeVisible();
  const { html, text } = await clipboard(page);
  const lines = text!.split('\n');
  const at = lines.indexOf('Филиал\tДоговоры\tПремии, сум\tУбыточность, %');
  expect(lines.slice(at + 1, at + 4)).toEqual(['Андижан\t402\t488 150 000,00\t61,7', 'Фергана\t655\t842 115 900,00\t35,4', 'Самарканд\t917\t1 384 220 000,00\t51,4']);
  const rows = await page.evaluate((source) => [...new DOMParser().parseFromString(source, 'text/html').querySelectorAll('table')[1].querySelectorAll('tr')].map((row) => [...row.children].slice(0, 2).map((cell) => cell.textContent)), html!);
  expect(rows).toEqual([['Филиал', 'Договоры'], ['Андижан', '402'], ['Фергана', '655'], ['Самарканд', '917']]);
  for (const part of [html, text]) {
   for (const absent of ['ID филиала', '70003', 'Выплаты, сум', 'Бухара'])
    expect(part).not.toContain(absent);
  }
 });

 test('an answer with tables in tabs is copied with all of them', async ({ page }) => {
  // False green: only the open tab is on screen, so the other table is searched and left, and must keep that search.
  await page.goto('/gallery.html?screen=chat&mode=tables');
  const answer = page.locator('[data-turn-id=t2]');
  await answer.getByRole('tab', { name: 'Продажи по месяцам' }).click();
  await expect(answer.getByTestId('bichat-table-card').filter({ hasText: 'ID филиала' })).toBeHidden();
  await answer.getByRole('button', { name: 'Копировать сообщение' }).last().click();
  await expect(answer.locator('[data-copied]')).toBeVisible();
  const { html, text } = await clipboard(page);
  for (const part of [html, text]) {
   for (const present of ['Премии и выплаты по филиалам', 'Самарканд', 'Продажи по месяцам', 'Договоры ОСАГО'])
    expect(part).toContain(present);
  }
 });

 test('a missing chart value is copied and shown as missing, a zero as a zero', async ({ page }) => {
  // False green: the zero next to the gap must stay, or a chart of dashes would pass.
  await page.goto('/gallery.html?only=chart-gaps');
  await page.getByRole('button', { name: 'Показать таблицей' }).click();
  await expect(page.locator('tbody tr')).toHaveText([/Июль\s*812/, /Август\s*—/, /Сентябрь\s*0/]);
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
 await expect(measure.locator('option:checked')).toHaveText('Договоры');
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

/** Where the menu of the hovered row lies on the figure in the last cell that can be seen. */
const coveredFigures = (page: Page) => page.getByTestId('bichat-row-menu').evaluateAll(buttons => buttons.filter(button => getComputedStyle(button).opacity === '1').flatMap(button => {
 const row = button.closest('tr')!;
 const area = row.closest('[role=group]')!.getBoundingClientRect();
 const menu = button.getBoundingClientRect();
 const texts = [...row.querySelectorAll('.bichat-cell')].map(cell => { const range = document.createRange(); range.selectNodeContents(cell); return { text: cell.textContent, box: range.getBoundingClientRect() }; });
 return texts.filter(({ box }) => box.left < area.right && box.left < menu.right && menu.left < box.right).map(({ text }) => text);
}));

for (const [name, url] of [['a card', '/gallery.html?only=table-names'], ['an answer', '/gallery.html?screen=chat&mode=tables']])
 test(`the row menu never lies on a figure in ${name}`, async ({ page }) => {
  // False green: a menu that never appears covers nothing, so at the end of the table it must be shown inside the card.
  await page.setViewportSize({ width: 1366, height: 768 });
  await page.goto(url);
  const card = page.getByTestId('bichat-table-card').filter({ hasText: 'Убыточность' });
  const area = card.getByRole('group');
  const row = card.getByRole('row').filter({ hasText: 'Самарканд' });
  const button = row.getByTestId('bichat-row-menu');
  for (const end of [false, true]) {
   await area.evaluate((element, end) => { element.scrollLeft = end ? element.scrollWidth : 0; }, end);
   await row.getByText('Самарканд').hover();
   await expect(button).toHaveCSS('opacity', '1');
   expect(await coveredFigures(page), `scrolled: ${end}`).toEqual([]);
  }
  const box = (await button.boundingBox())!;
  const edge = (await area.boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(edge.x + edge.width);
  const right = (text: string, role: 'cell' | 'columnheader') => card.getByRole(role).filter({ hasText: text }).evaluate((cell, text) => {
   const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
   while (walker.nextNode()) if (walker.currentNode.textContent!.includes(text)) { const range = document.createRange(); range.selectNodeContents(walker.currentNode); return Math.round(range.getBoundingClientRect().right); }
  }, text);
  expect(Math.abs((await right('Убыточность, %', 'columnheader'))! - (await right('51,4', 'cell'))!)).toBeLessThanOrEqual(1);
 });

test('Escape closes the list of columns after a choice', async ({ page }) => {
 // False green: a list that a choice closes needs no Escape, so it must still be open before the key.
 await page.goto('/gallery.html?only=table-names');
 await branches(page).getByRole('button', { name: 'Выбрать столбцы' }).click();
 const item = page.getByRole('menuitemcheckbox', { name: 'ID филиала' });
 await item.click();
 await expect(item).toHaveAttribute('aria-checked', 'false');
 await expect(item).toBeFocused();
 await page.keyboard.press('Escape');
 await expect(item).toHaveCount(0);
});

test('Escape closes the list of columns after all of them are shown again', async ({ page }) => {
 // False green: the button must be gone after the click, or the focus was never lost.
 await page.goto('/gallery.html?only=table-names');
 await branches(page).getByRole('button', { name: 'Выбрать столбцы' }).click();
 const item = page.getByRole('menuitemcheckbox', { name: 'ID филиала' });
 await item.click();
 const all = page.getByRole('menuitem', { name: 'Показать все столбцы' });
 await all.click();
 await expect(all).toHaveCount(0);
 await expect(item).toHaveAttribute('aria-checked', 'true');
 await page.keyboard.press('Escape');
 await expect(item).toHaveCount(0);
 await expect(branches(page).getByRole('button', { name: 'Выбрать столбцы' })).toBeFocused();
});

for (const type of ['bar', 'line', 'donut']) test(`names in a ${type} chart are written as text`, async ({ page }) => {
 // False green: without the tooltip nothing is inserted, so its text with the markup in it is required.
 await page.goto(`/gallery.html?only=chart-markup&markup=${type}`);
 const chart = page.locator('.apexcharts-canvas');
 await expect(chart.locator('.apexcharts-legend-text').first()).toContainText('<img src=x');
 const target = type === 'line' ? chart.locator('.apexcharts-grid') : chart.locator(type === 'bar' ? '.apexcharts-bar-area' : '.apexcharts-pie-area').first();
 const box = (await target.boundingBox())!;
 // The first point of a line is at its left end, and the ring of a donut at the right end of the first slice.
 const x = box.x + (type === 'bar' ? box.width / 2 : type === 'line' ? 6 : box.width - 8);
 await page.mouse.move(x - 2, box.y + box.height / 2);
 await page.mouse.move(x, box.y + box.height / 2);
 const tooltip = chart.locator('.apexcharts-tooltip.apexcharts-active');
 await expect(tooltip).toContainText(type === 'donut' ? 'Июль<img src=x' : 'A<img src=x');
 if (type !== 'donut') await expect(tooltip.locator('.apexcharts-tooltip-title')).toContainText('Июль<img src=x');
 await expect(chart.locator('img')).toHaveCount(0);
 expect(await page.evaluate(() => (window as unknown as { injected?: boolean }).injected)).toBeUndefined();
});

test('columns with one header are told apart, and a hidden one does not come back by itself', async ({ page }) => {
 // False green: any two options differ in value, so the drawn title must follow the second one.
 await page.goto('/gallery.html?only=table-results');
 const card = page.getByTestId('bichat-table-card');
 await card.getByTestId('bichat-table-chart-toggle').click();
 const measure = card.getByTestId('bichat-table-chart-measure');
 const title = card.getByTestId('bichat-table-chart').locator('.apexcharts-yaxis-title, .apexcharts-xaxis-title').filter({ hasText: /\S/ });
 await measure.selectOption({ label: 'Премия, сум (2)' });
 await expect(title).toHaveText('Премия, сум (2)');
 const last = async () => {
  await card.getByRole('button', { name: 'Выбрать столбцы' }).click();
  await page.getByRole('menuitemcheckbox', { name: 'Премия, сум' }).nth(1).click();
  await card.getByRole('button', { name: 'Выбрать столбцы' }).click();
 };
 await last();
 await expect(measure.locator('option:checked')).not.toHaveText('Премия, сум (2)');
 await last();
 await expect(measure.locator('option', { hasText: /^Премия, сум \(2\)$/ })).toHaveCount(1);
 await expect(measure.locator('option:checked')).not.toHaveText('Премия, сум (2)');
});

test('Uzbek charts shorten numbers in Uzbek', async ({ page }) => {
 // False green: a chart without labels has no English letters either, so the Uzbek words must be there.
 await page.goto('/gallery.html?only=table-names&lang=uz');
 const card = branches(page);
 await card.getByTestId('bichat-table-chart-toggle').click();
 await card.getByTestId('bichat-table-chart-measure').selectOption({ label: 'Премии, сум' });
 const texts = await card.locator('.apexcharts-datalabels text, .apexcharts-yaxis-label').allTextContents();
 expect(texts.join('|').replace(/\s/g, ' ')).toContain('4,2 mlrd');
 expect(texts.join('|')).toContain('mln');
 expect(texts.filter(text => /\d\s?[GMK]|\d\.\d/.test(text))).toEqual([]);
});

for (const [name, viewport] of [['a desktop', { width: 1366, height: 768 }], ['a phone', { width: 390, height: 844 }]] as const)
 test(`the text of a chart never overlaps on ${name}`, async ({ page }) => {
  // False green: with no labels there is nothing to overlap, so every chart must have an axis and labels at some measure.
  await page.setViewportSize(viewport);
  let labelled = 0;
  for (const [part, search] of [['table', 'Отделение'], ['table-names', ''], ['table-results', ''], ['table-products', '']]) {
   await page.goto(`/gallery.html?only=${part}`);
   const card = page.getByTestId('bichat-table-card');
   if (search) await card.getByTestId('bichat-table-search').fill(search);
   await card.getByTestId('bichat-table-chart-toggle').click();
   const chart = card.getByTestId('bichat-table-chart');
   const measure = card.getByTestId('bichat-table-chart-measure');
   for (const value of await measure.locator('option').evaluateAll(options => options.map(option => (option as HTMLOptionElement).value))) {
    await measure.selectOption(value);
    await expect(chart.locator('.apexcharts-svg')).toBeVisible();
    await page.waitForTimeout(150);
    const { problems, labels, axis } = await chart.evaluate(element => {
     const boxes = (selector: string) => [...element.querySelectorAll(selector)].filter(node => node.textContent?.trim()).map(node => ({ node, text: node.querySelector('title')?.textContent ?? node.textContent!, box: node.getBoundingClientRect() })).filter(({ box }) => box.width > 0);
     const labels = boxes('.apexcharts-datalabels text');
     const axis = [...boxes('.apexcharts-xaxis-texts-g text'), ...boxes('.apexcharts-yaxis-texts-g text')];
     const meets = (a: DOMRect, b: DOMRect, gap: number) => a.left < b.right + gap && b.left < a.right + gap && a.top < b.bottom - 2 && b.top < a.bottom - 2;
     const problems: string[] = [];
     const texts = [...labels, ...axis];
     // The box of a slanted name is wider than its text, so slanted names are left out.
     const straight = texts.filter(({ node }) => !/rotate\((?!0[ )])/.test(node.getAttribute('transform') ?? ''));
     straight.forEach((one, index) => straight.slice(index + 1).forEach(two => { if (meets(one.box, two.box, 1)) problems.push(`${one.text} × ${two.text}`); }));
     for (const bar of element.querySelectorAll('.apexcharts-bar-area'))
      for (const label of labels) if (meets(label.box, bar.getBoundingClientRect(), -2)) problems.push(`${label.text} on a bar`);
     const svg = element.querySelector('.apexcharts-svg')!.getBoundingClientRect();
     for (const { text, box } of labels) if (box.left < svg.left - 1 || box.right > svg.right + 1) problems.push(`${text} is cut`);
     return { problems, labels: labels.length, axis: axis.length };
    });
    expect(problems, `${part} ${value}`).toEqual([]);
    expect(axis).toBeGreaterThan(2);
    labelled += labels;
   }
  }
  expect(labelled).toBeGreaterThan(20);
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
 test('figures are on the first screen and the menu is a column of its own', async ({ page }) => {
  // False green: a covered figure is still «visible», so the element drawn there is asked for, also at the edge of the card.
  await page.goto('/gallery.html?only=table-names');
  const row = branches(page).getByRole('row').filter({ hasText: 'Самарканд' });
  const seen = (text: string) => row.getByText(text, { exact: true }).evaluate(element => { const box = element.getBoundingClientRect(); return element.contains(document.elementFromPoint(box.right - 6, box.top + box.height / 2)); });
  expect(await seen('70002')).toBe(true);
  const atEdge = () => row.evaluate(element => {
   const area = element.closest('[role=group]')!.getBoundingClientRect();
   return Boolean(document.elementFromPoint(area.right - 12, element.getBoundingClientRect().top + 12)?.closest('.bichat-row-tools'));
  });
  expect(await atEdge()).toBe(false);
  await branches(page).getByRole('group').evaluate(element => { element.scrollLeft = element.scrollWidth; });
  expect(await seen('51,4')).toBe(true);
  expect(await atEdge()).toBe(true);
 });
 test('search and «Развернуть» share the first line of the tools', async ({ page }) => {
  // False green: with the button gone nothing is on a third line, so its box is measured.
  await page.goto('/gallery.html?only=table-names');
  const card = branches(page);
  const search = (await card.getByTestId('bichat-table-search').boundingBox())!;
  const expand = (await card.getByRole('button', { name: 'Развернуть' }).boundingBox())!;
  expect(Math.abs(search.y + search.height / 2 - expand.y - expand.height / 2)).toBeLessThan(6);
 });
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

test('/clear asks before it deletes and refuses extra words', async ({ page }) => {
 // False green: a command that does nothing deletes nothing, so the confirmed one must reach the server once.
 const ran = () => page.evaluate(() => (window as unknown as { commands: string[] }).commands);
 await page.goto('/gallery.html?screen=chat');
 const input = page.getByTestId('bichat-message-input');
 for (const command of ['/clear extra', '/compact extra args']) {
  await input.fill(command);
  await expect(page.getByTestId('bichat-command-clear')).toHaveCount(0);
  await input.press('Enter');
  await expect(page.getByRole('alert')).toContainText('не принимает текст');
  await expect(page.getByRole('dialog')).toHaveCount(0);
 }
 const dialog = page.getByRole('dialog');
 await input.fill('/clear');
 await input.press('Enter');
 await expect(dialog).toContainText('без возможности восстановления');
 await dialog.getByRole('button', { name: 'Отмена' }).click();
 await expect(dialog).toHaveCount(0);
 await input.fill('/');
 await page.getByTestId('bichat-command-clear').click();
 await expect(dialog).toBeVisible();
 await page.keyboard.press('Escape');
 await expect(dialog).toHaveCount(0);
 expect(await ran()).toEqual([]);
 await expect(page.locator('[data-turn-id=t2]')).toBeVisible();
 await input.fill('/clear');
 await input.press('Enter');
 await dialog.getByRole('button', { name: 'Очистить чат' }).click();
 await expect(dialog).toHaveCount(0);
 await expect.poll(ran).toEqual(['clear']);
});

test('/compact asks before it replaces the chat', async ({ page }) => {
 // False green: a command that does nothing deletes nothing, so the confirmed one must reach the server once.
 const ran = () => page.evaluate(() => (window as unknown as { commands: string[] }).commands);
 await page.goto('/gallery.html?screen=chat');
 const input = page.getByTestId('bichat-message-input');
 const dialog = page.getByRole('dialog');
 await input.fill('/');
 await page.getByTestId('bichat-command-compact').click();
 await expect(dialog).toContainText('Сократить историю чата?');
 await expect(dialog).toContainText('Вернуть их будет нельзя');
 await dialog.getByRole('button', { name: 'Отмена' }).click();
 await expect(dialog).toHaveCount(0);
 expect(await ran()).toEqual([]);
 await input.fill('/compact');
 await input.press('Enter');
 await dialog.getByRole('button', { name: 'Сократить историю чата' }).click();
 await expect.poll(ran).toEqual(['compact']);
});

test('/clear says that unsent messages are deleted too', async ({ page }) => {
 // False green: a text that is always there says nothing, so /compact and an empty queue must not show it.
 await page.goto('/gallery.html?screen=chat');
 const input = page.getByTestId('bichat-message-input');
 const dialog = page.getByRole('dialog');
 const ask = async (command: string, named: boolean) => {
  await input.fill(command);
  await input.press('Enter');
  await expect(dialog).toContainText(command === '/clear' ? 'без возможности восстановления' : 'Вернуть их будет нельзя');
  await expect(dialog.getByText('Неотправленные сообщения из очереди тоже удалятся')).toHaveCount(named ? 1 : 0);
  await dialog.getByRole('button', { name: 'Отмена' }).click();
  await expect(dialog).toHaveCount(0);
 };
 await ask('/clear', false);
 await page.evaluate(() => sessionStorage.setItem('bichat.queue.s1', JSON.stringify([{ content: 'Старое сообщение', attachments: [] }])));
 await page.reload();
 await expect(page.getByText('Старое сообщение')).toBeVisible();
 await ask('/clear', true);
 await ask('/compact', false);
 await expect(page.getByText('Старое сообщение')).toBeVisible();
});

test('/clear and /compact wait for an answer from another tab', async ({ page }) => {
 // False green: the commands could be broken everywhere, so the tests above open the same dialog in a free chat.
 await page.goto('/gallery.html?screen=chat&mode=working');
 await expect(page.getByTestId('bichat-row-menu').first()).toBeVisible();
 const input = page.getByTestId('bichat-message-input');
 for (const command of ['/clear', '/compact']) {
  await input.fill(command);
  await input.press('Enter');
  await expect(page.getByRole('alert')).toContainText('Дождитесь конца ответа');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(input).toHaveValue(command);
 }
 expect(await page.evaluate(() => (window as unknown as { commands: string[] }).commands)).toEqual([]);
});

test('rows ask nothing while an answer runs in another tab or a question is open', async ({ page }) => {
 // False green: the menu may be closed for any reason, so in a free chat the same item is enabled.
 for (const [mode, enabled] of [['ok', true], ['working', false], ['question', false]] as const) {
  await page.goto(`/gallery.html?screen=chat&mode=${mode}`);
  const button = page.getByTestId('bichat-row-menu').first();
  if (mode === 'question') await expect(page.getByText('За какой период посчитать продажи?')).toBeVisible();
  await button.click({ force: true });
  const item = page.getByTestId('bichat-row-why');
  if (enabled) await expect(item).toBeEnabled(); else await expect(item).toBeDisabled();
 }
});
