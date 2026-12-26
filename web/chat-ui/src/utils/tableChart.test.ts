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
  it('notices missing dates', () => {
    // False green: months differ in length, and that alone must not count as a gap.
    const at = (...dates: string[]) => plan(['Дата', 'Полисы'], dates.map((date, index) => [date, index * 3]))!;
    expect(hasDateGaps(at('2026-01-31', '2026-02-28', '2026-03-31', '2026-04-30'))).toBe(false);
    expect(hasDateGaps(at('2026-01-01', '2026-02-01', '2026-03-01', '2026-09-01'))).toBe(true);
  });
});
