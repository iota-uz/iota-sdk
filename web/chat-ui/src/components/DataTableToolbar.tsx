import { type JSX, Index, Show } from 'solid-js';
import { ArrowsOut, ChartBar, Check, Columns, MagnifyingGlass, Table as TableIcon, X } from '../icons';
import { Popover, PopoverButton, PopoverPanel } from './Menu';
import type { ColumnMeta } from '../hooks/useDataTable';
import { useTranslation } from '../hooks/useTranslation';
import { CopyButton } from './CopyButton';
interface DataTableToolbarProps {
    columns: ColumnMeta[];
    searchQuery: string;
    onSearchChange: (query: string) => void;
    onToggleColumnVisibility: (columnIndex: number) => void;
    onResetColumnVisibility: () => void;
    onCopyTable: () => Promise<void>;
    /** Shows the totals button when the table has numbers to total. */
    onToggleTotals?: () => void;
    totalsVisible?: boolean;
    /** Shows the switch between the table and its chart. */
    onToggleChart?: () => void;
    chartVisible?: boolean;
    onExpand?: () => void;
    children?: JSX.Element;
}
export function DataTableToolbar(props: DataTableToolbarProps) {
    const { t } = useTranslation();
    const hidden = () => props.columns.filter((column) => !column.visible).length;
    const chartLabel = () => t(props.chartVisible ? 'BiChat.Chart.ShowTable' : 'BiChat.Chart.ShowChart');
    return (<div class="bichat-table-tools">
      <div class="bichat-table-search">
        <MagnifyingGlass size={14}/>
        <input type="text" data-testid="bichat-table-search" value={props.searchQuery} onInput={(event) => props.onSearchChange(event.currentTarget.value)} onKeyDown={(event) => {
            if (event.key === 'Escape' && props.searchQuery) {
                event.stopPropagation();
                props.onSearchChange('');
            }
        }} placeholder={t('BiChat.DataTable.Search')} aria-label={t('BiChat.DataTable.SearchRows')} class="bichat-input"/>
        <Show when={props.searchQuery}>
          <button type="button" onClick={() => props.onSearchChange('')} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.DataTable.ClearSearch')} title={t('BiChat.DataTable.ClearSearch')}><X size={12}/></button>
        </Show>
      </div>
      <Show when={props.onToggleTotals}>
        <button type="button" onClick={() => props.onToggleTotals?.()} aria-pressed={Boolean(props.totalsVisible)} class="bichat-btn bichat-btn--toolbar bichat-btn--quiet">{t('BiChat.DataTable.SummaryRow')}</button>
      </Show>
      <Show when={props.onToggleChart}>
        <button type="button" data-testid="bichat-table-chart-toggle" onClick={() => props.onToggleChart?.()} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={chartLabel()} title={chartLabel()}><Show when={props.chartVisible} fallback={<ChartBar size={16}/>}><TableIcon size={16}/></Show></button>
      </Show>
      {props.children}
      <Show when={props.columns.length > 1}>
        <Popover>
          <PopoverButton class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.DataTable.ToggleColumns')} title={t('BiChat.DataTable.ToggleColumns')}><Columns size={16}/><Show when={hidden() > 0}><span class="bichat-badge" aria-hidden="true">{hidden()}</span></Show></PopoverButton>
          <PopoverPanel anchor="bottom end" class="bichat-menu bichat-menu--scroll">
            {/* Index keeps the buttons, and with them the focus, when a choice gives new column objects. */}
            <Index each={props.columns}>{(column) => (<button type="button" role="menuitemcheckbox" aria-checked={column().visible} class="bichat-menu-item" onClick={() => props.onToggleColumnVisibility(column().index)}>
                <span class="inline-flex w-4 shrink-0"><Show when={column().visible}><Check size={14}/></Show></span>
                <span class="truncate">{column().header}</span>
              </button>)}</Index>
            <Show when={hidden() > 0}>
              <div class="bichat-menu-sep"/>
              <button type="button" role="menuitem" class="bichat-menu-item" onClick={(event) => {
                    // The button goes away with the last hidden column; focus left on it would leave the menu, and Escape with it.
                    Array.from(event.currentTarget.parentElement?.querySelectorAll<HTMLElement>('[role="menuitemcheckbox"]') ?? []).at(-1)?.focus();
                    props.onResetColumnVisibility();
                }}><span class="w-4 shrink-0"/>{t('BiChat.DataTable.ShowAllColumns')}</button>
            </Show>
          </PopoverPanel>
        </Popover>
      </Show>
      <CopyButton onCopy={props.onCopyTable} label={t('BiChat.DataTable.CopyTable')}/>
      <Show when={props.onExpand}>
        <button type="button" onClick={() => props.onExpand?.()} class="bichat-icon-btn bichat-icon-btn--sm bichat-table-expand" aria-label={t('BiChat.DataTable.Expand')} title={t('BiChat.DataTable.Expand')}><ArrowsOut size={16}/></button>
      </Show>
    </div>);
}
