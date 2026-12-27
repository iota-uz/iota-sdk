// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { answerClipboard, readableMath, tableHtml, type CopyWords } from './answerClipboard';
import type { CopiedTable } from './tableCopy';
const words: CopyWords = { locale: 'ru', sources: 'Источники', source: (n) => `Источник ${n}`, chart: 'График', otherSlices: 'Прочее' };
const parse = (html = '') => new DOMParser().parseFromString(html, 'text/html');
const table: CopiedTable = {
  title: 'Премии по филиалам',
  columns: [{ header: 'Филиал', numeric: false }, { header: 'Премия, сум', numeric: true }],
  rows: [[{ text: 'Ташкент', href: '/branches/1' }, { text: '1\u00a0200,50' }], [{ text: '<b>Бухара</b>' }, { text: '' }]],
  notes: ['Таблица неполная: загружено строк — 2 из 120.'],
};
describe('answer on the clipboard', () => {
  it('drops Markdown marks from the text and keeps the structure in the HTML', () => {
    // False green: an empty text has no marks either, so the wording itself is compared.
    const { text, html } = answerClipboard({ content: '## Итог\n\nПремия **выросла** на _5 %_:\n\n- ОСАГО\n- КАСКО\n  1. новые\n  2. продление\n\n> Без учёта `возвратов`\n\n---\n\n- [x] проверено' }, words);
    expect(text).toBe('Итог\n\nПремия выросла на 5 %:\n\n• ОСАГО\n• КАСКО\n  1. новые\n  2. продление\n\nБез учёта возвратов\n\n☑ проверено');
    const page = parse(html);
    expect(page.querySelector('h2')?.textContent).toBe('Итог');
    expect(page.querySelector('strong')?.textContent).toBe('выросла');
    expect(page.querySelectorAll('ul > li')).toHaveLength(3);
    expect(html).not.toContain('class=');
  });
  it('puts charts, tables, text and sources in the shown order', () => {
    // False green: checking only presence would miss a table that jumped below the text.
    const { text, html } = answerClipboard({
      charts: [{ chartType: 'bar', title: 'Выплаты', labels: ['Июль', 'Август'], series: [{ name: 'Выплаты, сум', data: [1500000, 2300000.5] }] }],
      tables: [table],
      content: 'Итого по стране.',
      citations: [{ id: '1', type: 'url_citation', title: 'Отчёт', url: '/reports/7', startIndex: 0, endIndex: 0 }],
    }, words);
    expect(text.split('\n\n')).toEqual([
      'Выплаты', '\tВыплаты, сум\nИюль\t1 500 000\nАвгуст\t2 300 000,5',
      'Премии по филиалам', 'Филиал\tПремия, сум\nТашкент\t1 200,50\n<b>Бухара</b>\t—', 'Таблица неполная: загружено строк — 2 из 120.',
      'Итого по стране.', 'Источники', `1. Отчёт (${location.origin}/reports/7)`,
    ]);
    expect(parse(html).querySelectorAll('table')).toHaveLength(2);
  });
  it('keeps cell links with a full address and never lets cell text become markup', () => {
    // False green: a parser hides escaping mistakes in text, so the element count is checked too.
    const page = parse(tableHtml(table));
    expect(page.querySelector('td a')?.getAttribute('href')).toBe(`${location.origin}/branches/1`);
    expect(page.querySelector('td b')).toBeNull();
    expect(page.body.textContent).toContain('<b>Бухара</b>');
    expect(page.querySelectorAll('td')[1].getAttribute('style')).toContain('text-align:right');
  });
  it('tells Excel to keep digits of a text column', () => {
    // False green: every cell could carry the format, so a real number must not have it.
    const html = tableHtml({ columns: [{ header: 'ИНН', numeric: false }, { header: 'Полисы', numeric: true }], rows: [[{ text: '00123456789012' }, { text: '15' }]], notes: [] });
    const styles = [...parse(html).querySelectorAll('td')].map((cell) => cell.getAttribute('style'));
    expect(styles[0]).toContain('mso-number-format:"\\@"');
    expect(styles[1]).not.toContain('mso-number-format');
  });
  it('makes links work outside the page and refuses unsafe ones', () => {
    // False green: a missing link and a refused link look the same, so a good one stands next to them.
    const { text, html } = answerClipboard({ content: '[полис](/policies/5) [плохо](javascript:alert(1)) [сюда](#раздел) <https://example.uz/a>\n\n<script>alert(1)</script>\n\n![схема](https://example.uz/a.png)' }, words);
    expect([...parse(html).querySelectorAll('a')].map((link) => link.getAttribute('href'))).toEqual([`${location.origin}/policies/5`, 'https://example.uz/a', 'https://example.uz/a.png']);
    expect(text).toBe(`полис (${location.origin}/policies/5) плохо сюда https://example.uz/a\n\nсхема (https://example.uz/a.png)`);
    expect(html).not.toMatch(/script|onerror|<img/);
  });
  it('turns a chart block into a table and keeps other code as written', () => {
    // False green: a chart that failed to parse would stay as JSON text, which also contains the title.
    const { text, html } = answerClipboard({ content: '```chart\n{"chart":{"type":"line"},"title":"Динамика","series":[{"name":"Полисы","data":[3,4]}],"labels":["2026-07-01","2026-08-01"]}\n```\n\n```sql\nselect  1\n  from a\n```' }, words);
    expect(text).toBe('Динамика\n\n\tПолисы\n01.07.2026\t3\n01.08.2026\t4\n\nselect  1\n  from a');
    expect(parse(html).querySelector('pre')?.textContent).toBe('select  1\n  from a');
  });
  it('writes Markdown tables, footnotes and formulas in words', () => {
    // False green: the source has the same numbers, so pipes and backslashes are searched for as well.
    const { text } = answerClipboard({ content: '| A | B |\n| --- | ---: |\n| x | 1 |\n\nДоля $\\frac{a}{b}$[^1]\n\n[^1]: Сноска' }, words);
    expect(text).toBe('A\tB\nx\t1\n\nДоля a / b[1]\n\n1. Сноска');
    expect(readableMath('\\text{Убыточность} = \\frac{\\text{Выплаты} + 1}{P} \\times 100\\,\\%')).toBe('Убыточность = (Выплаты + 1) / P × 100 %');
  });
  it('keeps a whole exponent in both formats', () => {
    // False green: a single digit was always right, so longer exponents and what follows them are compared.
    const { text, html } = answerClipboard({ content: 'Итого $x^{20}$' }, words);
    expect(text).toBe('Итого x²⁰');
    expect(html).toContain('x²⁰');
    expect(['x^2', 'x^{3}y', 'x^{30}', 'x^20', '10^{-6}', 'x^{2n}', 'x^{2}0', 'e^{a + b}', 'x^{kt}', 'x^k', '\\frac{x^{20}}{y}', 'x^{y^{2}}', 'x_{ij}'].map(readableMath))
      .toEqual(['x²', 'x³y', 'x³⁰', 'x²0', '10⁻⁶', 'x²ⁿ', 'x²0', 'e^(a + b)', 'x^(kt)', 'x^k', 'x²⁰ / y', 'x^(y²)', 'x_ij']);
  });
  it('copies a missing chart value as missing and a zero as a zero', () => {
    // False green: with the gap alone, a table that prints every value as a dash would pass.
    const { text, html } = answerClipboard({ charts: [{ chartType: 'bar', title: 'Выплаты', labels: ['Июль', 'Август', 'Сентябрь'], series: [{ name: 'Сумма', data: [5, null, 0] as number[] }] }] }, words);
    expect(text).toContain('Июль\t5\nАвгуст\t—\nСентябрь\t0');
    expect([...parse(html).querySelectorAll('tbody td:last-child')].map((cell) => cell.textContent)).toEqual(['5', '', '0']);
  });
});
