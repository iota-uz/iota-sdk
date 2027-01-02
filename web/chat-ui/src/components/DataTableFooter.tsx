import { For, Show } from 'solid-js';
import type { ColumnMeta, ColumnStats } from '../hooks/useDataTable';
import { formatNumber } from '../utils/format';
import { useTranslation } from '../hooks/useTranslation';
interface DataTableFooterProps {
    visibleColumns: ColumnMeta[];
    stats: Map<number, ColumnStats>;
    showRowNumbers?: boolean;
    showRowMenu?: boolean;
}
const ROWS: Array<[
    labelKey: string,
    value: (stats: ColumnStats) => number
]> = [
    ['BiChat.DataTable.StatsSum', (stats) => stats.sum],
    ['BiChat.DataTable.StatsAvg', (stats) => stats.avg],
    ['BiChat.DataTable.StatsMin', (stats) => stats.min],
    ['BiChat.DataTable.StatsMax', (stats) => stats.max],
];
/** Totals keep the column's decimals; an average of whole numbers may still need two. */
const digits = (labelKey: string, column: ColumnMeta): Intl.NumberFormatOptions => ({ minimumFractionDigits: column.decimals, maximumFractionDigits: labelKey === 'BiChat.DataTable.StatsAvg' ? Math.max(2, column.decimals) : column.decimals });
export function DataTableFooter(props: DataTableFooterProps) {
    const { t, locale } = useTranslation();
    return (<tfoot>
      <For each={ROWS}>{([labelKey, value]) => (<tr>
          <Show when={props.showRowNumbers}><td/></Show>
          <For each={props.visibleColumns}>{(column, index) => {
                const stats = () => props.stats.get(column.index);
                return (<td class={stats() ? 'bichat-num' : 'whitespace-nowrap'}>
                <Show when={index() === 0}><span class="bichat-text-3 font-normal">{t(labelKey)} </span></Show>
                <Show when={stats()}>{(present) => formatNumber(value(present()), locale, digits(labelKey, column))}</Show>
              </td>);
            }}</For>
          <Show when={props.showRowMenu}><td class="bichat-row-tools"/></Show>
        </tr>)}</For>
    </tfoot>);
}
