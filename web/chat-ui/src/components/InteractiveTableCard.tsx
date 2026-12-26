/** A query result: search, sorting, column choice, totals, export and a full-window view. */
import { For, Show, createSignal, createMemo } from 'solid-js';
import { CaretLeft, CaretRight } from '../icons';
import type { RenderTableData } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { useDataTable, type DataTableOptions } from '../hooks/useDataTable';
import { formatNumber } from '../utils/format';
import { TableExportButton } from './TableExportButton';
import { DataTableHeader, ROW_NUMBER_WIDTH } from './DataTableHeader';
import { DataTableCell } from './DataTableCell';
import { DataTableToolbar } from './DataTableToolbar';
import { DataTableFooter } from './DataTableFooter';
import { Expandable } from './Expandable';
/** External container control. When provided, the card runs in embedded mode. */
export interface TableCardHost {
    onToggleFullscreen: () => void;
    isFullscreen: boolean;
}
interface InteractiveTableCardProps {
    table: RenderTableData;
    onSendMessage?: (content: string) => void;
    sendDisabled?: boolean;
    options?: DataTableOptions;
    /** When provided, the card runs in embedded mode — strips outer chrome, hides the title, delegates fullscreen to the host. */
    host?: TableCardHost;
}
function downloadUrl(table: RenderTableData): string | undefined {
    if (!table.export?.url)
        return undefined;
    try {
        const { protocol } = new URL(table.export.url, window.location.origin);
        return ['http:', 'https:', 'blob:'].includes(protocol) ? table.export.url : undefined;
    }
    catch {
        return undefined;
    }
}
export function InteractiveTableCard(props: InteractiveTableCardProps) {
    const { t, locale } = useTranslation();
    const dt = useDataTable(() => props.table, { ...props.options, format: { locale, yes: t('BiChat.DataTable.Yes'), no: t('BiChat.DataTable.No') } });
    const [expanded, setExpanded] = createSignal(false);
    const [totals, setTotals] = createSignal(false);
    const fullscreen = () => props.host ? props.host.isFullscreen : expanded();
    const title = () => props.table.title || t('BiChat.Table.QueryResults');
    const loaded = () => props.table.rows.length;
    const reported = () => Math.max(props.table.totalRows || 0, loaded());
    // Row numbers help to talk about a long table; in a short one they are noise.
    const numbered = () => loaded() > 10;
    const smallestPage = createMemo(() => dt.pageSizeOptions[0]);
    const count = (value: number) => formatNumber(value, locale);
    const rowCount = () => {
        const searching = dt.searchQuery.trim() !== '';
        if (searching || loaded() !== reported())
            return t('BiChat.DataTable.FilteredRows', { filtered: count(dt.totalFilteredRows), total: count(searching ? loaded() : reported()) });
        return t('BiChat.Table.RowCount', { count: count(loaded()) });
    };
    const exportDisabled = () => !downloadUrl(props.table) && (!props.onSendMessage || !props.table.exportPrompt || Boolean(props.sendDisabled));
    const exportTable = () => {
        const url = downloadUrl(props.table);
        if (!url) {
            props.onSendMessage?.(props.table.exportPrompt!);
            return;
        }
        const link = document.createElement('a');
        link.href = url;
        link.download = props.table.export?.filename || 'table_export.xlsx';
        link.rel = 'noopener noreferrer';
        document.body.appendChild(link);
        link.click();
        link.remove();
    };
    const copy = (text: string) => navigator.clipboard.writeText(text);
    return (<Expandable expanded={!props.host && expanded()} title={title()} onCollapse={() => setExpanded(false)}>
      <section class={`flex w-full min-w-0 flex-col ${fullscreen() ? 'min-h-0 flex-1' : ''} ${props.host || fullscreen() ? '' : 'bichat-card overflow-hidden'}`} data-testid="bichat-table-card" aria-label={title()}>
        <header class="bichat-card-head">
          <div class="min-w-0 flex-1 basis-40">
            <Show when={!props.host && !fullscreen()}><h4 class="bichat-card-title">{title()}</h4></Show>
            <p class="bichat-meta m-0" aria-live="polite">{rowCount()}</p>
          </div>
          <DataTableToolbar columns={dt.columns} searchQuery={dt.searchQuery} onSearchChange={dt.setSearchQuery} onToggleColumnVisibility={dt.toggleColumnVisibility} onResetColumnVisibility={dt.resetColumnVisibility} onCopyTable={() => copy(dt.getTableAsTSV())} onToggleTotals={dt.columnStats.size > 0 ? () => setTotals((value) => !value) : undefined} totalsVisible={totals()} onExpand={fullscreen() ? undefined : () => props.host ? props.host.onToggleFullscreen() : setExpanded(true)}>
            <TableExportButton onClick={exportTable} disabled={exportDisabled()} label={t('BiChat.Table.ExportToExcel')} disabledTooltip={props.sendDisabled ? t('BiChat.Table.PleaseWait') : t('BiChat.Table.ExportUnavailable')}/>
          </DataTableToolbar>
        </header>
        <div class={`min-w-0 overflow-auto ${fullscreen() ? 'min-h-0 flex-1' : 'max-h-[26rem]'}`} tabIndex={0} role="group" aria-label={title()}>
          <table class="bichat-table">
            <DataTableHeader columns={dt.visibleColumns} sort={dt.sort} onToggleSort={dt.toggleSort} onColumnResize={dt.setColumnWidth} onToggleVisibility={dt.toggleColumnVisibility} onSendMessage={props.onSendMessage} sendDisabled={props.sendDisabled} showRowNumbers={numbered()}/>
            <tbody>
              <For each={dt.pageRows} fallback={<tr><td colSpan={dt.visibleColumns.length + 1} class="bichat-table-empty">
                    <Show when={dt.searchQuery} fallback={t('BiChat.Table.NoRows')}>
                      {t('BiChat.DataTable.NoMatchingRows')}{' '}
                      <button type="button" onClick={() => dt.setSearchQuery('')} class="bichat-link">{t('BiChat.DataTable.ClearSearchAction')}</button>
                    </Show>
                  </td></tr>}>{(row, rowIndex) => (<tr>
                  <Show when={numbered()}><td class="bichat-num bichat-text-3" data-sticky style={{ left: '0' }}>{count((dt.page - 1) * dt.pageSize + rowIndex() + 1)}</td></Show>
                  <For each={dt.visibleColumns}>{(column, index) => <DataTableCell formatted={dt.formatCell(row[column.index], column.index)} alignment={dt.getCellAlignment(column.index)} width={column.width} onCopy={copy} isSticky={index() === 0} stickyOffset={numbered() ? ROW_NUMBER_WIDTH : '0'}/>}</For>
                </tr>)}</For>
            </tbody>
            <Show when={totals() && dt.columnStats.size > 0}><DataTableFooter visibleColumns={dt.visibleColumns} stats={dt.columnStats} showRowNumbers={numbered()}/></Show>
          </table>
        </div>
        <Show when={props.table.truncated}>
          <p class="bichat-note bichat-line-subtle m-0 border-t px-3 py-2"><span class="bichat-dot bichat-dot--warning" aria-hidden="true"/>{t('BiChat.Table.TruncatedNotice')}</p>
        </Show>
        <Show when={dt.totalFilteredRows > smallestPage()}>
          <footer class="bichat-card-foot">
            <label class="flex items-center gap-2">
              {t('BiChat.Table.RowsLabel')}
              <select value={dt.pageSize} onChange={(event) => dt.setPageSize(Number(event.currentTarget.value))} class="bichat-input bichat-select">
                <For each={dt.pageSizeOptions}>{(option) => <option value={option} selected={option === dt.pageSize}>{option}</option>}</For>
              </select>
            </label>
            <nav class="flex items-center gap-1" aria-label={t('BiChat.DataTable.Pages')}>
              <button type="button" onClick={() => dt.setPage(dt.page - 1)} disabled={dt.page <= 1} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Table.Prev')} title={t('BiChat.Table.Prev')}><CaretLeft size={14}/></button>
              <span class="px-1" aria-live="polite">{t('BiChat.Table.PageOf', { page: count(dt.page), total: count(dt.totalPages) })}</span>
              <button type="button" onClick={() => dt.setPage(dt.page + 1)} disabled={dt.page >= dt.totalPages} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Table.Next')} title={t('BiChat.Table.Next')}><CaretRight size={14}/></button>
            </nav>
          </footer>
        </Show>
      </section>
    </Expandable>);
}
