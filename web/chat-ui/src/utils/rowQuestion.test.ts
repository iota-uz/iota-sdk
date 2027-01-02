import { describe, expect, it } from 'vitest';
import type { ColumnMeta } from '../hooks/useDataTable';
import { formatCellValue } from './columnTypes';
import { describeRow } from './rowQuestion';
const column = (index: number, name: string, header: string, type: ColumnMeta['type'] = 'string', visible = true): ColumnMeta => ({ index, name, header, type, decimals: 0, width: null, visible });
const describeWith = (columns: ColumnMeta[], row: unknown[]) => describeRow(columns, row, (value, index) => formatCellValue(value, columns[index].type, { locale: 'ru' }));
describe('a row in words', () => {
  it('names visible values and never hidden or internal ones', () => {
    // False green: every left-out value is distinct, so a leak from any column shows up in the text.
    const row = describeWith([
      column(0, 'policy_id', 'Полис ID', 'number'), column(1, 'uuid', 'Ключ'), column(2, 'number', 'Номер полиса'), column(3, 'premium', 'Премия, сум', 'number'),
      column(4, 'secret', 'Скрытое', 'string', false), column(5, 'date', 'Дата', 'date'), column(6, 'note', 'Примечание'), column(7, 'link', 'Ссылка', 'url'),
    ], [777, '0b7e4c1e-9d1f-4c57-8f0e-3f3a6a0f1a11', 'EAI-15', 1234567, 'секрет', '2026-09-22', null, 'https://example.uz/x']);
    expect(row).toEqual({ text: 'Номер полиса: EAI-15; Премия, сум: 1\u00a0234\u00a0567; Дата: 22.09.2026'.replace(/\u00a0/g, ' '), hasNumber: true });
  });
  it('has nothing to ask about a row without readable values', () => {
    // False green: an empty string would still open a menu, so null itself is required.
    expect(describeWith([column(0, 'id', 'ID')], [5])).toBeNull();
    expect(describeWith([column(0, 'name', 'Клиент')], ['Иванов'])).toEqual({ text: 'Клиент: Иванов', hasNumber: false });
  });
  it('knows ids by their name or header and keeps business columns that only look like them', () => {
    // False green: each id carries its own value, and every business value must be in the text as well.
    const kept: Array<[string, string]> = [['paid', 'Выплачено'], ['claims_paid', 'Paid'], ['unpaid', 'Unpaid'], ['is_valid', 'Valid'], ['kind', 'Вид']];
    const dropped: Array<[string, string]> = [['id_filiala', 'Подразделение'], ['branch', 'ID подразделения'], ['b2', 'Филиал (ID)'], ['b3', 'Filial identifikatori'], ['b4', 'Филиал идентификатори'], ['branchId', 'Branch'], ['b5', 'policyID']];
    const names = [...kept, ...dropped];
    const row = describeWith(names.map(([name, header], index) => column(index, name, header, 'number')), names.map((_, index) => 900 + index))!;
    expect(row.text).toBe(kept.map(([, header], index) => `${header}: ${900 + index}`).join('; '));
    expect(row.hasNumber).toBe(true);
  });
});
