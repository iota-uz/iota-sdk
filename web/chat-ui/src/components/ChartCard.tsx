/** A chart with its data as a table, PNG download and a full-window view. */
import ApexCharts, { type ApexOptions } from 'apexcharts';
import { type JSX, For, Show, createEffect, createMemo, createSignal, on, onCleanup, onMount } from 'solid-js';
import { ArrowsOut, ChartBar, DownloadSimple, Table as TableIcon } from '../icons';
import type { ChartData } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { chartModel, chartOptions, isPie, pointText, valueFormatter, type ChartTheme } from '../utils/chartOptions';
import { Expandable } from './Expandable';
/** External container control. When provided, the card runs in embedded mode. */
export interface ChartCardHost {
    isFullscreen: boolean;
    onToggleFullscreen?: () => void;
}
interface ChartCardProps {
    chartData: ChartData;
    onExportError?: (error: string) => void;
    /** When provided, the card runs in embedded mode — strips outer chrome, fills container height in fullscreen. */
    host?: ChartCardHost;
    /** Shown at the start of the header, before the buttons. */
    leading?: JSX.Element;
    /** What the reader must know about the data. It goes into the PNG as well. */
    notes?: string[];
    /** Leaves out the switch to a table for a host that has the table itself. */
    hideTableSwitch?: boolean;
}
const DEFAULT_HEIGHT = 320;
function readTheme(element: Element): ChartTheme {
    const styles = getComputedStyle(element);
    // The canvas behind a PNG does not know CSS variables, so every colour is resolved here.
    const probe = document.createElement('canvas').getContext('2d');
    const color = (name: string, fallback: string) => {
        const value = styles.getPropertyValue(name).trim() || fallback;
        if (!probe)
            return value;
        probe.clearRect(0, 0, 1, 1);
        probe.fillStyle = fallback;
        probe.fillStyle = value;
        probe.fillRect(0, 0, 1, 1);
        const [red, green, blue, alpha] = probe.getImageData(0, 0, 1, 1).data;
        return alpha === 255 ? `#${[red, green, blue].map((channel) => channel.toString(16).padStart(2, '0')).join('')}` : `rgba(${red}, ${green}, ${blue}, ${(alpha / 255).toFixed(2)})`;
    };
    return {
        palette: Array.from({ length: 8 }, (_, index) => color(`--bichat-chart-${index + 1}`, '#257de0')),
        text: color('--bichat-color-text', '#1f2937'),
        muted: color('--bichat-color-text-muted', '#6b7280'),
        grid: color('--bichat-color-border', '#e5e7eb'),
        surface: color('--bichat-color-surface', '#ffffff'),
        dark: element.closest('.dark, [data-theme="dark"]') !== null,
    };
}
async function drawPng(source: string, title: string, theme: ChartTheme, font: string, notes: string[] = []): Promise<string> {
    const image = new Image();
    image.src = source;
    await image.decode();
    const canvas = document.createElement('canvas');
    const pad = 32;
    const head = title ? 72 : pad;
    canvas.width = image.width + pad * 2;
    canvas.height = image.height + head + pad + notes.length * 32;
    const context = canvas.getContext('2d')!;
    context.fillStyle = theme.surface;
    context.fillRect(0, 0, canvas.width, canvas.height);
    context.fillStyle = theme.text;
    context.font = `600 28px ${font}`;
    context.fillText(title, pad, 48, image.width);
    context.drawImage(image, pad, head);
    context.fillStyle = theme.muted;
    context.font = `400 22px ${font}`;
    notes.forEach((note, index) => context.fillText(note, pad, head + image.height + 28 + index * 32, image.width));
    return canvas.toDataURL('image/png');
}
export function ChartCard(props: ChartCardProps) {
    const { t, locale } = useTranslation();
    let card: HTMLElement | undefined;
    let chart: ApexCharts | undefined;
    const [theme, setTheme] = createSignal<ChartTheme>();
    const [width, setWidth] = createSignal(0);
    // A chart in a hidden tab has no size to draw into, so it is drawn when the tab first opens.
    const [visible, setVisible] = createSignal(false);
    const [expanded, setExpanded] = createSignal(false);
    const [asTable, setAsTable] = createSignal(false);
    const [exporting, setExporting] = createSignal(false);
    const fullscreen = () => props.host ? props.host.isFullscreen : expanded();
    const title = () => props.chartData.title || t('BiChat.Chart.Title');
    const model = createMemo(() => chartModel(props.chartData, locale, t('BiChat.Chart.RestOfSlices')));
    const exact = createMemo(() => valueFormatter(model(), locale));
    const rows = () => Array.from({ length: Math.max(...model().series.map((series) => series.data.length)) }, (_, index) => index);
    const hasData = () => model().series.some((series) => series.data.length > 0);
    const options = createMemo(() => theme() && chartOptions(props.chartData, model(), theme()!, locale, width()));
    onMount(() => {
        const read = () => card && setTheme(readTheme(card));
        read();
        const themeObserver = new MutationObserver(read);
        themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class', 'data-theme'] });
        const sizeObserver = new ResizeObserver(([entry]) => {
            if (entry.contentRect.width === 0)
                return;
            // In steps, so that dragging a window edge does not redraw the chart at every pixel.
            setWidth(Math.floor((entry.contentRect.width - 16) / 20) * 20);
            setVisible(true);
        });
        if (card)
            sizeObserver.observe(card);
        onCleanup(() => {
            themeObserver.disconnect();
            sizeObserver.disconnect();
        });
    });
    const exportPng = async () => {
        if (!chart || exporting())
            return;
        setExporting(true);
        try {
            const result = await chart.dataURI({ scale: 2 });
            if (!('imgURI' in result))
                throw new Error('The chart did not return an image');
            const link = document.createElement('a');
            link.href = await drawPng(result.imgURI, title(), theme()!, getComputedStyle(card!).fontFamily, props.notes);
            link.download = `${title().replace(/[\\/:*?"<>|\s]+/g, '_').slice(0, 80)}.png`;
            link.click();
        }
        catch (error) {
            console.error('Failed to export chart:', error);
            props.onExportError?.(error instanceof Error ? error.message : 'Failed to export chart');
        }
        finally {
            setExporting(false);
        }
    };
    const expand = () => props.host?.onToggleFullscreen ? props.host.onToggleFullscreen() : setExpanded(true);
    return (<Expandable expanded={!props.host && expanded()} title={title()} onCollapse={() => setExpanded(false)}>
      <section ref={card} class={`bichat-chart relative flex w-full min-w-0 flex-col ${fullscreen() ? 'min-h-0 flex-1' : ''} ${props.host || fullscreen() ? '' : 'bichat-card'}`} data-testid="bichat-chart-card" aria-label={title()}>
        <header class="bichat-card-head" style={props.host ? { 'padding-block': '0.25rem 0' } : undefined}>
          <h4 class={`bichat-card-title min-w-0 flex-1 ${fullscreen() || props.host ? 'bichat-sr-only' : ''}`}>{title()}</h4>
          {props.leading}
          <Show when={hasData()}>
            <div class="bichat-table-tools">
              <Show when={!props.hideTableSwitch}><button type="button" onClick={() => setAsTable((value) => !value)} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={asTable() ? t('BiChat.Chart.ShowChart') : t('BiChat.Chart.ShowTable')} title={asTable() ? t('BiChat.Chart.ShowChart') : t('BiChat.Chart.ShowTable')}><Show when={asTable()} fallback={<TableIcon size={16}/>}><ChartBar size={16}/></Show></button></Show>
              <button type="button" onClick={() => void exportPng()} disabled={exporting() || asTable()} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.Chart.DownloadPNG')} title={exporting() ? t('BiChat.Chart.Exporting') : t('BiChat.Chart.DownloadPNG')}><Show when={exporting()} fallback={<DownloadSimple size={16}/>}><span class="bichat-spinner"/></Show></button>
              <Show when={!fullscreen() && (!props.host || props.host.onToggleFullscreen)}>
                <button type="button" onClick={expand} class="bichat-icon-btn bichat-icon-btn--sm" aria-label={t('BiChat.DataTable.Expand')} title={t('BiChat.DataTable.Expand')}><ArrowsOut size={16}/></button>
              </Show>
            </div>
          </Show>
        </header>
        <Show when={hasData()} fallback={<p class="bichat-label bichat-text-2 m-0 px-3 pb-3">{t('BiChat.Chart.NoData')}</p>}>
          <div class={`relative min-h-0 px-2 pb-2 ${fullscreen() ? 'flex-1' : ''} ${asTable() ? 'hidden' : ''}`} style={isPie(model().type) && !fullscreen() ? { 'max-width': '32rem' } : undefined}>
            <Show when={visible() && options()}>{(current) => <ApexChart options={current()} series={isPie(model().type) ? model().series[0].data : model().series} height={fullscreen() ? '100%' : props.chartData.height ?? DEFAULT_HEIGHT} onReady={(instance) => { chart = instance; }}/>}</Show>
          </div>
          <For each={props.notes}>{(note) => <p class="bichat-meta m-0 px-3 pb-2" data-testid="bichat-chart-note">{note}</p>}</For>
          <Show when={asTable()}>
            <div class={`overflow-auto ${fullscreen() ? 'min-h-0 flex-1' : 'max-h-[26rem]'}`} tabIndex={0} role="group" aria-label={title()}>
              <table class="bichat-table">
                <thead><tr><th scope="col"/><For each={model().series}>{(series) => <th scope="col" class="bichat-num">{series.name}</th>}</For></tr></thead>
                <tbody><For each={rows()}>{(row) => (<tr>
                    <td>{model().labels[row] ?? row + 1}</td>
                    <For each={model().series}>{(series) => <td class="bichat-num">{pointText(series.data[row], exact(), '—')}</td>}</For>
                  </tr>)}</For></tbody>
              </table>
            </div>
          </Show>
        </Show>
      </section>
    </Expandable>);
}
function ApexChart(props: {
    options: ApexOptions;
    series: ApexOptions['series'];
    height: string | number;
    onReady: (chart: ApexCharts | undefined) => void;
}) {
    let element!: HTMLDivElement;
    let chart: ApexCharts | undefined;
    let disposed = false;
    let pending: Promise<unknown> = Promise.resolve();
    const options = (): ApexOptions => ({ ...props.options, series: props.series, chart: { ...props.options.chart, width: '100%', height: props.height } });
    const enqueue = (work: () => Promise<unknown> | undefined) => {
        pending = pending.then(() => disposed ? undefined : work()).catch((error) => {
            if (!disposed)
                console.error('Chart render failed', error);
        });
    };
    onMount(() => {
        chart = new ApexCharts(element, options());
        props.onReady(chart);
        enqueue(() => chart?.render());
    });
    createEffect(on(options, (next) => enqueue(() => chart?.updateOptions(next, false, false)), { defer: true }));
    onCleanup(() => {
        disposed = true;
        props.onReady(undefined);
        void pending.then(() => chart?.destroy());
    });
    return <div ref={element} class={props.height === '100%' ? 'absolute inset-2' : ''}/>;
}
