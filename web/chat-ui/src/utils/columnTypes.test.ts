import { describe, expect, it } from 'vitest';
import { columnDecimals, formatCellValue, inferColumnType } from './columnTypes';

const plain = (text: string) => text.replace(/[\u00a0\u202f]/g, ' ');

describe('column types', () => {
  it('keeps identifiers as text and amounts as numbers', () => {
    expect(inferColumnType(['0012', '0045'], undefined, 'Код')).toBe('string');
    expect(inferColumnType([1200, 4500], undefined, 'Премия, сум')).toBe('number');
  });

  it('gives one column one number of decimals', () => {
    expect(columnDecimals([1842, 917])).toBe(0);
    expect(columnDecimals([4218450300.5, 1384220000])).toBe(2);
    expect(columnDecimals([4.2, 11.8])).toBe(1);
  });

  it('formats numbers and flags in the language of the interface', () => {
    expect(plain(formatCellValue(4218450300.5, 'number', { locale: 'ru', decimals: 2 }).display)).toBe('4 218 450 300,50');
    expect(formatCellValue(true, 'boolean', { yes: 'Да', no: 'Нет' }).display).toBe('Да');
    expect(formatCellValue(null, 'number').display).toBe('—');
  });

  it('does not move a midnight date to another day', () => {
    expect(formatCellValue('2026-09-22T00:00:00Z', 'date', { locale: 'ru' }).display).toBe('22.09.2026');
    expect(formatCellValue('2026-09-22', 'date', { locale: 'ru' }).display).toBe('22.09.2026');
  });
});
