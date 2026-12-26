/** Names a table row in words, so a question about it needs no guessing. */
import type { ColumnMeta } from '../hooks/useDataTable';
import type { FormattedCell } from './columnTypes';
import { isBlank } from './columnTypes';
const MAX_VALUES = 12;
const MAX_LENGTH = 120;
const INTERNAL_NAME = /(^|[_\s])(id|ids|uuid|guid|ид)$|[a-z]Id$/i;
const ROW_NUMBER = /^(№|#|n|no\.?|№ п\/п|п\/п|t\/r|т\/р)$/i;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
export interface RowDescription {
    /** «Филиал: Ташкент; Премия, сум: 1 200» — visible columns only. */
    text: string;
    hasNumber: boolean;
}
export function describeRow(columns: ColumnMeta[], row: unknown[], formatCell: (value: unknown, columnIndex: number) => FormattedCell): RowDescription | null {
    const named = columns.filter((column) => {
        const value = row[column.index];
        // Database keys and addresses mean nothing to the reader and do not help the assistant either.
        return column.visible && !isBlank(value) && column.type !== 'url' && typeof value !== 'object' && !UUID.test(String(value).trim())
            && !INTERNAL_NAME.test(column.header.trim()) && !INTERNAL_NAME.test(column.name) && !ROW_NUMBER.test(column.header.trim()) && !formatCell(value, column.index).isNull;
    }).slice(0, MAX_VALUES);
    if (named.length === 0)
        return null;
    const words = (column: ColumnMeta) => {
        const value = formatCell(row[column.index], column.index).display.replace(/\s+/g, ' ').trim();
        return `${column.header.trim()}: ${value.length > MAX_LENGTH ? `${value.slice(0, MAX_LENGTH - 1).trimEnd()}…` : value}`;
    };
    return { text: named.map(words).join('; '), hasNumber: named.some((column) => column.type === 'number') };
}
