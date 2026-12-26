import { createComputed, createMemo, createRoot, createSignal, on } from 'solid-js';
import type { RenderTableData } from '../types';
import { type CellFormatOptions, type ColumnType, type FormattedCell, columnDecimals, formatCellValue, inferColumnType, isBlank, parseCellDate } from '../utils/columnTypes';
import { formatDate, intlLocale } from '../utils/format';
import { type CopiedTable, copiedTable } from '../utils/tableCopy';
import type { TranslateParams } from './useTranslation';
export interface ColumnMeta {
    index: number;
    name: string;
    header: string;
    type: ColumnType;
    /** Decimal places shared by the whole numeric column. */
    decimals: number;
    width: number | null;
    visible: boolean;
}
export interface SortState {
    columnIndex: number;
    direction: 'asc' | 'desc';
}
export interface ColumnStats {
    sum: number;
    avg: number;
    min: number;
    max: number;
    count: number;
    nullCount: number;
}
export interface DataTableOptions {
    defaultPageSize?: number;
    enableSearch?: boolean;
    enableSort?: boolean;
    enableResize?: boolean;
    enableColumnVisibility?: boolean;
    /** Locale and words used to show cell values. */
    format?: Pick<CellFormatOptions, 'locale' | 'yes' | 'no' | 'periodName'>;
}
/** The words of the interface that cell values are shown with. */
export function cellWords(t: (key: string, params?: TranslateParams) => string, locale: string): NonNullable<DataTableOptions['format']> {
    return {
        locale, yes: t('BiChat.DataTable.Yes'), no: t('BiChat.DataTable.No'),
        periodName(start, period) {
            const year = String(start.getFullYear());
            switch (period) {
                case 'week': {
                    const end = new Date(start.getFullYear(), start.getMonth(), start.getDate() + 6);
                    return `${formatDate(start, locale)} – ${formatDate(end, locale)}`;
                }
                case 'month':
                    return t('BiChat.DataTable.Month', { month: t('BiChat.DataTable.MonthNames').split(',')[start.getMonth()], year });
                case 'quarter':
                    return t('BiChat.DataTable.Quarter', { quarter: Math.floor(start.getMonth() / 3) + 1, year });
                default:
                    return year;
            }
        },
    };
}
const PAGE_SIZE_OPTIONS = [10, 25, 50, 100, 200];
export interface UseDataTableReturn {
    columns: ColumnMeta[];
    visibleColumns: ColumnMeta[];
    page: number;
    pageSize: number;
    totalPages: number;
    totalFilteredRows: number;
    pageSizeOptions: number[];
    pageRows: unknown[][];
    /** Every loaded row that matches the search, in the shown order. */
    rows: unknown[][];
    setPage: (page: number) => void;
    setPageSize: (size: number) => void;
    sort: SortState | null;
    toggleSort: (columnIndex: number) => void;
    clearSort: () => void;
    searchQuery: string;
    setSearchQuery: (query: string) => void;
    columnStats: Map<number, ColumnStats>;
    toggleColumnVisibility: (columnIndex: number) => void;
    resetColumnVisibility: () => void;
    setColumnWidth: (columnIndex: number, width: number) => void;
    formatCell: (value: unknown, columnIndex: number) => FormattedCell;
    /** Index of the row in the table as it was stored. */
    rowPlace: (row: unknown[]) => number;
    getCellAlignment: (columnIndex: number) => 'left' | 'right';
    getTableAsTSV: () => string;
}
const isEmpty = (value: unknown) => value === null || value === undefined;
/** The comparable value of a cell; NaN and empty cells sort last in both directions. */
function sortKey(value: unknown, type: ColumnType): number | string | null {
    if (isEmpty(value))
        return null;
    if (type === 'string' || type === 'url' || type === 'null')
        return String(value);
    if (isBlank(value))
        return null;
    const key = type === 'boolean' ? Number(String(value).toLowerCase() === 'true') : type === 'date' ? parseCellDate(String(value))?.date.getTime() ?? NaN : Number(value);
    return Number.isNaN(key) ? null : key;
}
export function useDataTable(source: RenderTableData | (() => RenderTableData), options: DataTableOptions = {}): UseDataTableReturn {
    const table = () => typeof source === 'function' ? source() : source;
    const initialPageSize = () => Math.min(Math.max(table().pageSize || options.defaultPageSize || 25, 1), 200);
    const [page, setPageSignal] = createSignal(1);
    const [pageSize, setPageSizeSignal] = createSignal(initialPageSize());
    const [sort, setSort] = createSignal<SortState | null>(null);
    const [searchQuery, setSearch] = createSignal('');
    const [hidden, setHidden] = createSignal<ReadonlySet<number>>(new Set());
    const [widths, setWidths] = createSignal<ReadonlyMap<number, number>>(new Map());
    // A streamed update keeps the id, so sorting and search survive it.
    createComputed(on(createMemo(() => table().id), () => {
        setPageSignal(1);
        setPageSizeSignal(initialPageSize());
        setSort(null);
        setSearch('');
        setHidden(new Set<number>());
        setWidths(new Map<number, number>());
    }, { defer: true }));
    const columnBase = createMemo(() => table().columns.map((name, index) => {
        const values = table().rows.map((row) => row[index]);
        const header = table().headers[index] || name;
        const type = inferColumnType(values, table().columnTypes?.[index], header === name ? name : `${header}\n${name}`);
        return { index, name, header, type, decimals: type !== 'number' ? 0 : table().moneyColumns?.includes(name) ? 2 : columnDecimals(values) };
    }));
    // Identifiers only carry the links of their neighbours.
    const idColumns = createMemo(() => new Set(table().recordLinks?.map((link) => link.idColumn)));
    const shownBase = createMemo(() => columnBase().filter((column) => !idColumns().has(column.name)));
    const columns = createMemo<ColumnMeta[]>(() => shownBase().map(({ index, name, header, type, decimals }) => ({ index, name, header, type, decimals, width: widths().get(index) ?? null, visible: !hidden().has(index) })));
    const visibleColumns = createMemo(() => columns().filter((column) => column.visible));
    const formatCell = (value: unknown, index: number) => {
        const column = columnBase()[index];
        return formatCellValue(value, column?.type ?? 'string', { ...options.format, decimals: column?.decimals, period: column && table().columnPeriods?.[column.name] });
    };
    const matching = createMemo(() => {
        const query = searchQuery().trim().toLowerCase();
        if (!query)
            return table().rows;
        const indexes = visibleColumns().map((column) => column.index);
        // Match what is on screen as well as the raw value: «1 200» and «1200», «22.09.2026» and «2026-09-22».
        return table().rows.filter((row) => indexes.some((index) => !isEmpty(row[index]) && (String(row[index]).toLowerCase().includes(query)
            || formatCell(row[index], index).display.replace(/[\u00a0\u202f]/g, ' ').toLowerCase().includes(query))));
    });
    const rows = createMemo(() => {
        const order = sort();
        const type = order && columnBase()[order.columnIndex]?.type;
        if (!order || !type)
            return matching();
        const direction = order.direction === 'asc' ? 1 : -1;
        const collator = new Intl.Collator(intlLocale(options.format?.locale), { numeric: true });
        return matching().map((row) => ({ row, key: sortKey(row[order.columnIndex], type) })).sort((a, b) => {
            if (a.key === null || b.key === null)
                return Number(a.key === null) - Number(b.key === null);
            return direction * (typeof a.key === 'string' ? collator.compare(a.key, String(b.key)) : a.key - Number(b.key));
        }).map((entry) => entry.row);
    });
    const columnStats = createMemo(() => {
        const stats = new Map<number, ColumnStats>();
        for (const column of visibleColumns()) {
            if (column.type !== 'number')
                continue;
            const present = rows().map((row) => row[column.index]).filter((value) => !isBlank(value));
            const numbers = present.map(Number).filter((value) => !Number.isNaN(value));
            if (numbers.length === 0)
                continue;
            const sum = numbers.reduce((total, value) => total + value, 0);
            stats.set(column.index, {
                sum,
                avg: sum / numbers.length,
                min: numbers.reduce((a, b) => Math.min(a, b)),
                max: numbers.reduce((a, b) => Math.max(a, b)),
                count: numbers.length,
                nullCount: rows().length - present.length,
            });
        }
        return stats;
    });
    // Sorting and search keep the row objects, so a row still knows its place in the stored table.
    const rowPlaces = createMemo(() => new Map(table().rows.map((row, index) => [row, index])));
    const totalPages = createMemo(() => Math.max(1, Math.ceil(rows().length / pageSize())));
    const currentPage = createMemo(() => Math.min(page(), totalPages()));
    const pageRows = createMemo(() => rows().slice((currentPage() - 1) * pageSize(), currentPage() * pageSize()));
    const pageSizeOptions = createMemo(() => [...new Set([...PAGE_SIZE_OPTIONS, initialPageSize()])].sort((a, b) => a - b));
    return {
        get columns() { return columns(); },
        get visibleColumns() { return visibleColumns(); },
        get page() { return currentPage(); },
        get pageSize() { return pageSize(); },
        get totalPages() { return totalPages(); },
        get totalFilteredRows() { return rows().length; },
        get pageSizeOptions() { return pageSizeOptions(); },
        get pageRows() { return pageRows(); },
        get rows() { return rows(); },
        get sort() { return sort(); },
        get searchQuery() { return searchQuery(); },
        get columnStats() { return columnStats(); },
        setPage: (next) => setPageSignal(Math.max(1, next)),
        setPageSize(size) {
            setPageSizeSignal(size);
            setPageSignal(1);
        },
        toggleSort(columnIndex) {
            if (options.enableSort === false)
                return;
            setSort((current) => current?.columnIndex !== columnIndex ? { columnIndex, direction: 'asc' } : current.direction === 'asc' ? { columnIndex, direction: 'desc' } : null);
            setPageSignal(1);
        },
        clearSort: () => setSort(null),
        setSearchQuery(query) {
            if (options.enableSearch === false)
                return;
            setSearch(query);
            setPageSignal(1);
        },
        toggleColumnVisibility(columnIndex) {
            if (options.enableColumnVisibility === false)
                return;
            setHidden((current) => {
                const next = new Set(current);
                if (!next.delete(columnIndex) && next.size < shownBase().length - 1)
                    next.add(columnIndex);
                return next;
            });
        },
        resetColumnVisibility: () => setHidden(new Set<number>()),
        setColumnWidth(columnIndex, width) {
            if (options.enableResize !== false)
                setWidths((current) => new Map(current).set(columnIndex, Math.max(60, width)));
        },
        formatCell,
        rowPlace: (row) => rowPlaces().get(row) ?? -1,
        getCellAlignment: (columnIndex) => columnBase()[columnIndex]?.type === 'number' ? 'right' : 'left',
        getTableAsTSV() {
            const clean = (text: string) => text.replace(/[\t\r\n]/g, ' ');
            const decimalComma = !intlLocale(options.format?.locale).startsWith('en');
            const cell = (row: unknown[], column: ColumnMeta) => {
                const value = row[column.index];
                if (isEmpty(value))
                    return '';
                // Spreadsheets read an ungrouped number in the reader's own decimal notation.
                return column.type === 'number' ? clean(decimalComma ? String(value).replace('.', ',') : String(value)).trim() : clean(formatCell(value, column.index).display);
            };
            const shown = visibleColumns();
            return [shown.map((column) => clean(column.header)), ...rows().map((row) => shown.map((column) => cell(row, column)))].map((line) => line.join('\t')).join('\n');
        },
    };
}
/** A table without its card: every column, in the loaded order. */
export function loadedTable(table: RenderTableData, t: (key: string, params?: TranslateParams) => string, locale: string): CopiedTable {
    return createRoot((dispose) => {
        const view = useDataTable(table, { format: cellWords(t, locale) });
        const copied = copiedTable(table, view, t, locale);
        dispose();
        return copied;
    });
}
