import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { cellWords } from '../hooks/useDataTable';
import { formatCellValue } from './columnTypes';
import { parseRenderTableDataFromMetadata } from './tableSpec';

/** The words the server sends, not a copy of them. */
const words = (locale: string) => {
  const { BiChat } = JSON.parse(readFileSync(`../../modules/bichat/presentation/locales/${locale}.json`, 'utf8'));
  return cellWords((key, params) => Object.entries(params ?? {}).reduce((text, [name, value]) => text.replace(`{{${name}}}`, String(value)), BiChat.DataTable[key.split('.').pop()!] ?? key), locale);
};
const table = (bucket?: string) => parseRenderTableDataFromMetadata({ columns: ['issued', 'premium'], column_types: ['date', 'number'], rows: [['2026-07-01T00:00:00Z', 5]], report_plan: { dimensions: [{ name: 'issued', bucket }] } }, 'a-1')!;

describe('dates that stand for a period', () => {
  // Falsely green with one month: a wrong order of names or a shifted quarter shows only away from January.
  it.each([
    ['ru', 'июль 2026', '3 квартал 2026'],
    ['uz', '2026-yil iyul', '2026-yil 3-chorak'],
    ['uz-Cyrl', '2026 йил июль', '2026 йил 3-чорак'],
    ['en', 'July 2026', 'Q3 2026'],
    ['pt-BR', 'julho de 2026', '3º trimestre de 2026'],
    ['zh', '2026年7月', '2026年第3季度'],
  ])('are named in %s', (locale, month, quarter) => {
    const shown = (bucket?: string) => formatCellValue(table(bucket).rows[0][0], 'date', { ...words(locale), period: table(bucket).columnPeriods?.issued }).display;
    expect(shown('month')).toBe(month);
    expect(shown('quarter')).toBe(quarter);
    expect(shown('year')).toBe('2026');
  });

  it('leaves a day a day and shows both ends of a week', () => {
    const shown = (bucket?: string) => formatCellValue('2026-06-29', 'date', { ...words('ru'), period: table(bucket).columnPeriods?.issued }).display;
    expect(shown()).toBe('29.06.2026');
    expect(shown('day')).toBe('29.06.2026');
    expect(shown('week')).toBe('29.06.2026 – 05.07.2026');
  });
});
