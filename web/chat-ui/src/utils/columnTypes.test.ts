import { describe, expect, it } from 'vitest';
import { columnDecimals, formatCellValue, inferColumnType, parseCellDate, readNumber } from './columnTypes';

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

  it('shows a blank string as no value, not as zero', () => {
    expect(formatCellValue(' ', 'number').display).toBe('—');
    expect(formatCellValue('', 'date').display).toBe('—');
    // Text too: an empty name is nothing to read, link or group by.
    expect(formatCellValue('', 'string')).toMatchObject({ display: '—', isNull: true });
    expect(formatCellValue('0', 'string')).toMatchObject({ display: '0', isNull: false });
    expect(columnDecimals(['', 1.25])).toBe(2);
  });

  it('reads the type of a column past its blank cells', () => {
    expect(inferColumnType([1200, '', 4500], undefined, 'Премия, сум')).toBe('number');
    expect(inferColumnType(['2026-09-22', ' '])).toBe('date');
    expect(inferColumnType(['', null])).toBe('null');
  });

  it('shows the zero time of Go as no value', () => {
    expect(formatCellValue('0001-01-01T00:00:00Z', 'date', { locale: 'ru' }).display).toBe('—');
  });

  it('keeps small rates and coefficients readable', () => {
    expect(columnDecimals([0.0125, 1.05])).toBe(4);
    expect(columnDecimals([1250.123, 99.5])).toBe(2);
  });

  it('writes years without separators, and sums under a year header with them', () => {
    expect(inferColumnType([2025, 2026], undefined, 'Год')).toBe('string');
    expect(inferColumnType([4218450300, 1384220000], undefined, 'Премия за год')).toBe('number');
  });

  it('reads a named UTC zone as UTC', () => {
    expect(parseCellDate('2026-09-22 10:30:00 UTC')?.date.toISOString()).toBe('2026-09-22T10:30:00.000Z');
  });

  it('does not move a midnight date to another day', () => {
    expect(formatCellValue('2026-09-22T00:00:00Z', 'date', { locale: 'ru' }).display).toBe('22.09.2026');
    expect(formatCellValue('2026-09-22', 'date', { locale: 'ru' }).display).toBe('22.09.2026');
  });

  it('tells a numbered thing from a count of things', () => {
    // False green: refusing every «number» would pass the first list, so real counts stand next to it.
    for (const header of ['Policy Number', 'policy_number', 'contractNumber', 'Claim number', 'Series number', 'Договор\ncontract_number', 'policyId', 'branchID', 'ID филиала', 'Филиал (ID)', 'id_branch'])
      expect(inferColumnType([10234, 10235], undefined, header), header).toBe('string');
    for (const header of ['Number of policies', 'Claims number', 'Total number', 'number_of_policies', 'Полисы\nnumber', 'premium_paid', 'claims_paid', 'is_valid', 'Paid', 'PAID'])
      expect(inferColumnType([10234, 10235], undefined, header), header).toBe('number');
  });

  it('reads written numbers and never guesses', () => {
    // False green: NaN is not equal to null, so an unreadable value must be null itself.
    for (const [written, value] of [['1 234,56', 1234.56], ['1\u00a0234\u202f567', 1234567], ['12,4%', 12.4], ['1,234.56', 1234.56], ['1,234,567', 1234567], ['−5', -5], ['0', 0], [7.5, 7.5]] as const)
      expect(readNumber(written), String(written)).toBe(value);
    for (const unknown of ['1,234', '—', 'N/A', '', '5–7', '12 шт', null, undefined, NaN, Infinity, true])
      expect(readNumber(unknown), String(unknown)).toBeNull();
    // Too large for a number: the reader would get an infinite bar.
    for (const huge of ['1e309', '-1e309', '9'.repeat(400), `1${' 000'.repeat(110)}`, `1${',000'.repeat(110)}`])
      expect(readNumber(huge), huge.slice(0, 12)).toBeNull();
    expect(readNumber('1e308')).toBe(1e308);
  });
});
