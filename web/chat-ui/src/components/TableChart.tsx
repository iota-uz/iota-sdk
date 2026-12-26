/** The rows of a result table as a chart, drawn here from what is loaded; the assistant is not asked. */
import { For, Show, createComputed, createMemo, createSignal } from 'solid-js';
import type { UseDataTableReturn } from '../hooks/useDataTable';
import type { RenderTableData } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { formatNumber } from '../utils/format';
import { type TableChartPlan, choiceKey, choiceName, hasDateGaps, tableChartData } from '../utils/tableChart';
import { tableNotes } from '../utils/tableCopy';
import { ChartCard } from './ChartCard';
interface TableChartProps {
    plan: TableChartPlan | null;
    table: RenderTableData;
    view: UseDataTableReturn;
    title: string;
    isFullscreen: boolean;
}
export function TableChart(props: TableChartProps) {
    const { t, locale } = useTranslation();
    const [picked, setPicked] = createSignal('');
    // A search may take the picked measure away for a while; hiding its column drops the choice.
    createComputed(() => {
        if (picked().split('-').some((index) => props.view.columns.some((column) => String(column.index) === index && !column.visible)))
            setPicked('');
    });
    return (<Show when={props.plan} fallback={<p class="bichat-label bichat-text-2 m-0 px-3 pb-3" role="status" data-testid="bichat-table-chart-unavailable">{t('BiChat.DataTable.ChartUnavailable')}</p>}>{(plan) => {
            const choice = createMemo(() => plan().choices.find((columns) => choiceKey(columns) === picked()) ?? plan().choices[0]);
            const data = createMemo(() => tableChartData(plan(), choice(), props.title, props.view.formatCell));
            const notes = createMemo(() => [
                ...tableNotes(props.table, props.view, t, locale),
                ...(plan().totalsLeftOut ? [t('BiChat.DataTable.ChartWithoutTotals', { count: formatNumber(plan().totalsLeftOut, locale) })] : []),
                ...(hasDateGaps(plan()) ? [t('BiChat.DataTable.ChartDateGaps')] : []),
            ]);
            return (<div class={`min-w-0 ${props.isFullscreen ? 'flex min-h-0 flex-1 flex-col' : ''}`} data-testid="bichat-table-chart">
              <ChartCard chartData={data()} host={{ isFullscreen: props.isFullscreen }} notes={notes()} hideTableSwitch leading={<Show when={plan().choices.length > 1}>
                  <label class="bichat-meta flex min-w-0 flex-1 basis-40 items-center gap-2">
                    {t('BiChat.DataTable.ChartMeasure')}
                    <select data-testid="bichat-table-chart-measure" class="bichat-input bichat-select min-w-0" onChange={(event) => setPicked(event.currentTarget.value)}>
                      <For each={plan().choices}>{(columns) => <option value={choiceKey(columns)} selected={columns === choice()}>{choiceName(columns)}</option>}</For>
                    </select>
                  </label>
                </Show>}/>
            </div>);
        }}</Show>);
}
