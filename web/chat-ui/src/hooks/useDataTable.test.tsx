// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { cleanup, renderHook } from '@solidjs/testing-library';
import { createSignal } from 'solid-js';
import { loadedTable, useDataTable } from './useDataTable';
import type { RenderTableData } from '../types';
afterEach(cleanup);
const table = (id: string, rows: number[]): RenderTableData => ({ id, query: '', columns: ['value'], headers: ['Value'], rows: rows.map(value => [value]), totalRows: rows.length, pageSize: 1, truncated: false });
describe('Solid table data ownership', () => {
 it('reacts to data replacement and resets state only when table identity changes', () => {
  // False green: recreating the hook would hide a captured initial table and reset every draft.
  const [data, setData] = createSignal(table('first', [3, 1]));
  const { result } = renderHook(() => useDataTable(data));
  result.toggleSort(0);
  expect(result.pageRows).toEqual([[1]]);
  result.setPage(2);
  setData(table('first', [5, 2]));
  expect(result.pageRows).toEqual([[5]]);
  expect(result.sort?.direction).toBe('asc');
  setData(table('second', [9, 7]));
  expect(result.page).toBe(1);
  expect(result.sort).toBeNull();
  expect(result.pageRows).toEqual([[9]]);
 });
});
describe('Record links in a table', () => {
 it('hides the id column everywhere and keeps the place of a sorted row', () => {
  // False green: an unsorted table would hide a link that moved to another row.
  const linked: RenderTableData = { ...table('linked', []), columns: ['number', 'id'], headers: ['Number', 'id'], rows: [['B', 'secret-1'], ['A', 'secret-2']], recordLinks: [{ column: 'number', idColumn: 'id' }], pageSize: 25 };
  const { result } = renderHook(() => useDataTable(linked));
  expect(result.columns.map(column => column.name)).toEqual(['number']);
  result.toggleSort(0);
  expect(result.pageRows.map(row => result.rowPlace(row))).toEqual([1, 0]);
  expect(result.getTableAsTSV()).toBe('Number\nA\nB');
  result.setSearchQuery('secret');
  expect(result.pageRows).toEqual([]);
 });
 it('copies the record page of a cell and never an address from elsewhere', () => {
  // False green: with one good link only, a foreign address on the clipboard would go unnoticed.
  const linked: RenderTableData = { ...table('copied', []), columns: ['number', 'id'], headers: ['Number', 'id'], rows: [['A', '1'], ['B', '2'], ['C', '3']], recordLinks: [{ column: 'number', idColumn: 'id' }], recordUrls: { number: ['/p/1', '//evil.example/2', null] }, pageSize: 25 };
  expect(loadedTable(linked, key => key, 'ru').rows).toEqual([[{ text: 'A', href: '/p/1' }], [{ text: 'B', href: undefined }], [{ text: 'C', href: undefined }]]);
 });
});
