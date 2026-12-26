import { describe, expect, it } from 'vitest';
import type { ColumnMeta } from '../hooks/useDataTable';
import { formatCellValue, inferColumnType } from './columnTypes';
import { choiceName, hasDateGaps, tableChartData, tableChartPlan, unitOf } from './tableChart';
const columnsOf = (headers: string[], rows: unknown[][], hidden: string[] = []): ColumnMeta[] => headers.map((header, index) => ({ index, name: header, header, type: inferColumnType(rows.map((row) => row[index]), undefined, header), decimals: 0, width: null, visible: !hidden.includes(header) }));
const plan = (headers: string[], rows: unknown[][], hidden?: string[]) => tableChartPlan(columnsOf(headers, rows, hidden), rows);
const branches = [['Ташкент', 500], ['Самарканд', 300], ['Бухара', 100]];
describe('a chart from a table', () => {
  it('draws names as bars in the shown order and dates as a line in time order', () => {
    // False green: rows already in order would pass without any sorting, so both inputs are out of order.
    expect(plan(['Филиал', 'Премия, сум'], branches)).toMatchObject({ kind: 'bar', rows: branches });
    const months = [['2026-08-01', 3], ['2026-06-01', 1], ['2026-07-01', 2]];
    const line = plan(['Месяц', 'Полисы'], months)!;
    expect(line.kind).toBe('line');
    expect(line.rows.map((row) => row[1])).toEqual([1, 2, 3]);
  });
  it('needs one unique label and a sensible number of rows', () => {
    // False green: a plan that is always null would pass every refusal, so each has an accepted neighbour.
    expect(plan(['Филиал', 'Продукт', 'Премия'], [['Ташкент', 'ОСАГО', 1], ['Ташкент', 'КАСКО', 2], ['Бухара', 'ОСАГО', 3]])).toBeNull();
    expect(plan(['Филиал', 'Город'], [['a', 'b'], ['c', 'd']])).toBeNull();
    expect(plan(['Филиал', 'Премия'], [['Ташкент', 1]])).toBeNull();
    const many = (length: number) => Array.from({ length }, (_, index) => [`Филиал ${index}`, (index * 7) % 50]);
    expect(plan(['Филиал', 'Премия'], many(30))).not.toBeNull();
    expect(plan(['Филиал', 'Премия'], many(31))).toBeNull();
  });
  it('leaves out identifiers and row numbers', () => {
    // False green: with no other number the plan is null for a different reason, so a real measure stays.
    const rows = [[1, 'Иванов', 998901112233, 10], [2, 'Петров', 998901112234, 20], [3, 'Каримов', 998901112235, 30]];
    expect(plan(['Место', 'Клиент', 'Телефон', 'Полисы'], rows)!.choices.map(choiceName)).toEqual(['Полисы']);
    expect(plan(['Клиент', 'Телефон'], rows.map((row) => [row[1], row[2]]))).toBeNull();
  });
  it('refuses rows in different units, also when the unit column is hidden', () => {
    // False green: a single currency must still be drawn, otherwise any currency column would refuse.
    const rows = (second: string) => [['Ташкент', 'UZS', 5], ['Бухара', second, 7]];
    expect(plan(['Филиал', 'Валюта', 'Сумма'], rows('USD'))).toBeNull();
    expect(plan(['Филиал', 'Валюта', 'Сумма'], rows('USD'), ['Валюта'])).toBeNull();
    expect(plan(['Филиал', 'Валюта', 'Сумма'], rows('UZS'))).not.toBeNull();
    expect(plan(['Показатель', 'Значение'], [['Премия, сум', 10], ['Убыточность, %', 20]])).toBeNull();
    expect(plan(['Строка', 'Значение'], [['Премия, сум', 10], ['Убыточность, %', 20]])).toBeNull();
    expect(plan(['Продукт', 'Срок', 'Полисы'], [['ОСАГО', '30 дней', 1], ['КАСКО', '60 дней', 2]])).not.toBeNull();
  });
  it('puts columns on one axis only when they share a unit', () => {
    // False green: single columns are always offered, so the first choice is what matters.
    const rows = [['Ташкент', 5, 4, 80], ['Бухара', 7, 1, 14]];
    expect(plan(['Филиал', 'Премии, сум', 'Выплаты, сум', 'Убыточность, %'], rows)!.choices.map(choiceName)).toEqual(['Премии, сум · Выплаты, сум', 'Премии, сум', 'Выплаты, сум', 'Убыточность, %']);
    expect(plan(['Филиал', 'Премии, млн сум', 'Выплаты, сум'], rows)!.choices.map(choiceName)).toEqual(['Премии, млн сум', 'Выплаты, сум']);
    expect(unitOf('Страховая сумма')).toBeUndefined();
  });
  it('leaves totals out and keeps empty cells empty', () => {
    // False green: Number(null) is 0, which looks like data.
    const rows = [['Ташкент', 5], ['Бухара', null], ['Итого', 5]];
    const built = plan(['Филиал', 'Премия'], rows)!;
    expect(built.totalsLeftOut).toBe(1);
    const data = tableChartData(built, built.choices[0], 'Премии', (value, index) => formatCellValue(value, index ? 'number' : 'string', { locale: 'ru' }));
    expect(data).toMatchObject({ chartType: 'bar', labels: ['Ташкент', 'Бухара'], series: [{ name: 'Премия', data: [5, null] }] });
  });
  it('keeps every scale on its own axis', () => {
    // False green: two columns of one scale must still go together.
    const rows = [['Ташкент', 5, 4], ['Бухара', 7, 1]];
    for (const scale of ['трлн', 'триллион', 'млрд', 'миллион', 'млн', 'тыс.']) {
      expect(plan(['Филиал', `Премии, ${scale} сум`, 'Выплаты, сум'], rows)!.choices[0], scale).toHaveLength(1);
      expect(plan(['Филиал', `Премии, ${scale} сум`, `Выплаты, ${scale} сум`], rows)!.choices[0], scale).toHaveLength(2);
    }
    for (const scale of ['trillion', 'trln', 'billion', 'bn', 'million'])
      expect(plan(['Branch', `Revenue, ${scale} USD`, 'Costs, USD'], rows)!.choices[0], scale).toHaveLength(1);
  });
  it('finds a named total behind an identifier', () => {
    // False green: a comment that mentions a total must keep its row, also behind an identifier.
    const total = (id: unknown) => plan(['ID филиала', 'Филиал', 'Премия'], [[101, 'Ташкент', 10], [102, 'Бухара', 20], [id, 'Итого по филиалам', 30]])!;
    for (const id of [null, '', '—'])
      expect(total(id)).toMatchObject({ totalsLeftOut: 1, label: { header: 'Филиал' } });
    const noted = plan(['ID филиала', 'Филиал', 'Комментарий', 'Премия'], [[101, 'Ташкент', 'Итого: 3 акта', 5], [102, 'Бухара', 'Всего за год 2', 7]])!;
    expect(noted.totalsLeftOut).toBe(0);
  });
  it('notices missing dates', () => {
    // False green: months differ in length, and that alone must not count as a gap.
    const at = (...dates: string[]) => plan(['Дата', 'Полисы'], dates.map((date, index) => [date, index * 3]))!;
    expect(hasDateGaps(at('2026-01-31', '2026-02-28', '2026-03-31', '2026-04-30'))).toBe(false);
    expect(hasDateGaps(at('2026-01-01', '2026-02-01', '2026-03-01', '2026-09-01'))).toBe(true);
  });
  it('sees units in row names, unknown currencies and a bare scale', () => {
    // False green: each refusal has a neighbour that differs only in the unit and must be drawn.
    expect(plan(['Строка', 'Значение'], [['Премия, сум', 5e9], ['Договоры', 1200]])).toBeNull();
    expect(plan(['Строка', 'Значение'], [['Премия, сум', 5e9], ['Выплаты, сум', 1e9]])).not.toBeNull();
    expect(plan(['Просрочка', 'Полисы'], [['до 30 дней', 5], ['31–60 дней', 7], ['Прочее', 1]])).not.toBeNull();
    const money = (header: string, second: string) => plan(['Филиал', header, 'Сумма'], [['Ташкент', 'USD', 5], ['Бухара', second, 7]]);
    for (const other of ['GBP', 'CNY', 'TRY', 'UZS'])
      expect(money('Код', other), other).toBeNull();
    expect(money('Код', 'USD')).not.toBeNull();
    expect(money('Валюта', '')).toBeNull();
    const rows = [['Ташкент', 'USD', 5], ['Бухара', 'XYZ', 7]];
    expect(tableChartPlan(columnsOf(['Филиал', 'Деньги', 'Сумма'], rows).map((column) => column.index === 1 ? { ...column, name: 'currency_code' } : column), rows)).toBeNull();
    expect(plan(['Филиал', 'Договоры, тыс.', 'Выплаты, тыс.'], [['Ташкент', 5, 6], ['Бухара', 7, 8]])!.choices.map(choiceName)).toEqual(['Договоры, тыс.', 'Выплаты, тыс.']);
    expect(plan(['Филиал', 'Business unit', 'Полисы'], [['Ташкент', 'Розница', 5], ['Бухара', 'Опт', 7]])).not.toBeNull();
  });
  it('orders moments by time, not by text', () => {
    // False green: the texts sort the other way round, so sorting them would be caught.
    const line = plan(['Время', 'Полисы'], [['2026-08-01T01:00:00+05:00', 2], ['2026-07-31 23:30:00Z', 3], ['2026-07-31T10:00:00Z', 1]])!;
    expect(line.rows.map((row) => row[1])).toEqual([1, 2, 3]);
  });
  it('finds a gap between three points and none in a night', () => {
    // False green: the same three points without the gap must stay quiet.
    const at = (...dates: string[]) => hasDateGaps(plan(['Дата', 'Полисы'], dates.map((date, index) => [date, index * 3]))!);
    expect(at('2026-01-01', '2026-02-01', '2026-08-01')).toBe(true);
    expect(at('2026-01-01', '2026-02-01', '2026-03-01')).toBe(false);
    expect(at('2026-01-01', '2026-02-01', '2026-03-01', '2026-05-01')).toBe(true);
    expect(at('2026-08-03T16:00:00', '2026-08-03T17:00:00', '2026-08-03T18:00:00', '2026-08-04T09:00:00')).toBe(false);
    expect(at('2026-07-30', '2026-07-31', '2026-08-03', '2026-08-04')).toBe(false);
  });
  it('leaves out totals and never a real row', () => {
    // False green: the number of rows left is compared, so dropping both or neither fails.
    const left = (name: string) => plan(['Вид', 'Премия'], [['ОСАГО', 5], ['КАСКО', 7], [name, 12]])!.rows.length;
    for (const total of ['Итого', 'ИТОГО:', 'Итог', 'Общий итог', 'Подытог', 'Итого по филиалам', 'Всего за год', 'Subtotal', 'Sub-total', 'Grand Total', 'Total (UZS)', 'Jami', 'Barchasi', 'Барчаси', 'Умумий сумма', 'Filiallar bo‘yicha jami', 'Σ'])
      expect(left(total), total).toBe(2);
    for (const real of ['Умумий жавобгарлик', 'Umumiy javobgarlik', 'Total loss', 'Всего 2 документа', 'Итоговая аттестация'])
      expect(left(real), real).toBe(3);
    const noted = plan(['Филиал', 'Комментарий', 'Премия'], [['Ташкент', 'Итого 3 акта', 5], ['Бухара', 'Всего 2 документа', 7]])!;
    expect(noted.rows).toHaveLength(2);
    const dated = [['2026-06-01', 1], ['2026-07-01', 2], ['2026-08-01', 4], ['Итого', 7]];
    const typed = tableChartPlan(columnsOf(['Месяц', 'Полисы'], dated).map((column) => column.index === 0 ? { ...column, type: 'date' as const } : column), dated)!;
    expect(typed).toMatchObject({ kind: 'line', totalsLeftOut: 1 });
  });
  it('keeps ids and places out of the measures, also after a search', () => {
    // False green: the real measure stays in every case, so the plan is never null for another reason.
    const names = (headers: string[], shown: unknown[][], loaded = shown) => tableChartPlan(columnsOf(headers, loaded), shown, loaded)!.choices.map(choiceName);
    expect(names(['Филиал', 'branchId', 'Полисы'], [['Ташкент', 70001, 5], ['Бухара', 70002, 7]])).toEqual(['Полисы']);
    const placed = [[1, 'Ташкент', 50], [2, 'Бухара', 40], [3, 'Нукус', 30]];
    expect(names(['Порядок', 'Филиал', 'Полисы'], [placed[0], placed[2]], placed)).toEqual(['Полисы']);
    expect(names(['Порядок', 'Филиал', 'Полисы'], placed.slice(0, 2))).toEqual(['Полисы']);
    expect(names(['Филиал', 'Место', 'Полисы'], placed.map(([place, name, count]) => [name, place, count]))).toEqual(['Полисы']);
    const hiddenId = columnsOf(['id', 'Порядок', 'Филиал', 'Полисы'], placed.map((row) => ['x', ...row])).slice(1);
    expect(tableChartPlan(hiddenId, placed.map((row) => ['x', ...row]))!.choices.map(choiceName)).toEqual(['Полисы']);
  });
  it('draws written numbers and never NaN', () => {
    // False green: a column that is dropped has no NaN either, so its points are compared.
    const typed = (rows: unknown[][]) => tableChartPlan(columnsOf(['Филиал', 'Доля'], rows).map((column) => column.index === 1 ? { ...column, type: 'number' as const } : column), rows);
    const built = typed([['Ташкент', '1 234,56'], ['Бухара', '—'], ['Нукус', 'N/A'], ['Фергана', '7']])!;
    expect(tableChartData(built, built.choices[0], '', (value) => formatCellValue(value, 'string')).series[0].data).toEqual([1234.56, null, null, 7]);
    expect(typed([['Ташкент', '12,4%'], ['Бухара', '15%']])).not.toBeNull();
    expect(typed([['Ташкент', '12,4%'], ['Бухара', '15']])).toBeNull();
    expect(typed([['Ташкент', '1,234'], ['Бухара', '5']])).toBeNull();
    expect(typed([['Ташкент', 'около 5'], ['Бухара', '5']])).toBeNull();
  });
  it('tells columns with one header apart', () => {
    // False green: distinct headers must stay as they are.
    expect(plan(['Филиал', 'Сумма', 'Сумма', 'Полисы'], [['Ташкент', 5, 6, 1], ['Бухара', 7, 8, 4]])!.choices.map(choiceName)).toEqual(['Сумма (1)', 'Сумма (2)', 'Полисы']);
  });
});
