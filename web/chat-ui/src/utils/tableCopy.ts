/** A result table as it goes to the clipboard: the columns, order and matches the reader has on screen. */
import type { RenderTableData } from '../types';
import type { ColumnMeta, UseDataTableReturn } from '../hooks/useDataTable';
import type { TranslateParams } from '../hooks/useTranslation';
import { formatNumber } from './format';
import { recordUrl, safeUrl } from './safeUrl';
export interface CopiedCell {
    text: string;
    href?: string;
}
export interface CopiedTable {
    title?: string;
    columns: Array<{ header: string; numeric: boolean }>;
    rows: CopiedCell[][];
    /** Said in words next to the table, for example that only part of the rows is in it. */
    notes: string[];
}
type Translate = (key: string, params?: TranslateParams) => string;
type TableView = Pick<UseDataTableReturn, 'visibleColumns' | 'rows' | 'formatCell' | 'searchQuery' | 'rowPlace'>;
/** Rows the reader does not have: cut by the server, or filtered out by the search in the card. */
export function tableNotes(table: RenderTableData, view: Pick<TableView, 'rows' | 'searchQuery'>, t: Translate, locale: string): string[] {
    const loaded = table.rows.length;
    const total = table.totalRows || 0;
    const count = (value: number) => formatNumber(value, locale);
    const notes: string[] = [];
    if (total > loaded)
        notes.push(t('BiChat.Table.PartOfRows', { loaded: count(loaded), total: count(total) }));
    else if (table.truncated)
        notes.push(t('BiChat.Table.PartOfRowsUnknown', { loaded: count(loaded) }));
    if (view.searchQuery.trim())
        notes.push(t('BiChat.Table.FilteredBySearch', { query: view.searchQuery.trim(), shown: count(view.rows.length), total: count(loaded) }));
    return notes;
}
export function copiedTable(table: RenderTableData, view: TableView, t: Translate, locale: string): CopiedTable {
    const cell = (row: unknown[], column: ColumnMeta): CopiedCell => {
        const formatted = view.formatCell(row[column.index], column.index);
        if (formatted.isNull)
            return { text: '' };
        return { text: formatted.display, href: recordUrl(table.recordUrls?.[column.name]?.[view.rowPlace(row)]) ?? (formatted.type === 'url' ? safeUrl(formatted.display) : undefined) };
    };
    return {
        title: table.title,
        columns: view.visibleColumns.map((column) => ({ header: column.header, numeric: column.type === 'number' })),
        rows: view.rows.map((row) => view.visibleColumns.map((column) => cell(row, column))),
        notes: tableNotes(table, view, t, locale),
    };
}
