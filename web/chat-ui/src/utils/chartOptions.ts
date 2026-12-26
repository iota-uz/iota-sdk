/** Turns a chart from the assistant into ApexCharts options that follow the interface theme. */
import type { ApexOptions } from 'apexcharts';
import type { ChartData, ChartSeries } from '../types';
import { isRecord } from './chartSpec';
import { columnDecimals, formatCellValue } from './columnTypes';
import { formatNumber, intlLocale, numberFormat } from './format';
export interface ChartTheme {
    palette: string[];
    text: string;
    muted: string;
    grid: string;
    surface: string;
    dark: boolean;
}
export interface ChartModel {
    type: ChartData['chartType'];
    labels: string[];
    series: ChartSeries[];
    horizontal: boolean;
}
export const isPie = (type: ChartData['chartType']) => type === 'pie' || type === 'donut';
const MAX_SLICES = 8;
const LONG_LABEL = 16;
function foldSlices(labels: string[], values: number[], otherLabel: string) {
    if (values.length <= MAX_SLICES)
        return { labels, values };
    const order = values.map((value, index) => ({ value, label: labels[index] ?? '' })).sort((a, b) => b.value - a.value);
    const rest = order.slice(MAX_SLICES - 1);
    const kept = [...order.slice(0, MAX_SLICES - 1), { value: rest.reduce((sum, slice) => sum + slice.value, 0), label: otherLabel }];
    return { labels: kept.map((slice) => slice.label), values: kept.map((slice) => slice.value) };
}
export function chartModel(data: ChartData, locale: string, otherLabel: string): ChartModel {
    const labels = (data.labels ?? []).map((label) => /^\d{4}-\d{2}-\d{2}/.test(label) ? formatCellValue(label, 'date', { locale }).display : label);
    if (isPie(data.chartType)) {
        const folded = foldSlices(labels, data.series[0]?.data ?? [], otherLabel);
        return { type: data.chartType, labels: folded.labels, series: [{ name: data.series[0]?.name ?? data.title, data: folded.values }], horizontal: false };
    }
    const plot = isRecord(data.options?.plotOptions) && isRecord(data.options.plotOptions.bar) ? data.options.plotOptions.bar : {};
    const longLabels = labels.length <= 20 && labels.some((label) => label.length > LONG_LABEL);
    return { type: data.chartType, labels, series: data.series, horizontal: data.chartType === 'bar' && (plot.horizontal === true || longLabels) };
}
/** Exact values of a chart, for its tooltip and table. */
export function valueFormatter(model: ChartModel, locale: string): (value: number) => string {
    const digits = Math.max(2, columnDecimals(model.series.flatMap((series) => series.data)));
    return (value) => formatNumber(value, locale, { maximumFractionDigits: digits });
}
/** Short axis and bar labels: «1,2 млн», «11,3 млрд». */
export function compactNumber(value: number, locale: string): string {
    if (Math.abs(value) <= 10000)
        return formatNumber(value, locale, { maximumFractionDigits: Math.abs(value) < 1 ? 4 : 2 });
    return numberFormat(intlLocale(locale), { notation: 'compact', maximumFractionDigits: 1 }).format(value);
}
/** An axis from zero in round steps that leaves room for the label above the tallest bar. */
export function scaleAboveLabels(values: number[]): { min: number; max: number; tickAmount: number } | undefined {
    const highest = Math.max(...values);
    if (!(highest > 0) || values.some((value) => value < 0))
        return undefined;
    const rough = highest / 4;
    const magnitude = 10 ** Math.floor(Math.log10(rough));
    const step = [1, 2, 2.5, 5, 10].map((factor) => factor * magnitude).find((size) => size >= rough)!;
    const tickAmount = Math.ceil(highest * 1.1 / step);
    return { min: 0, max: Number((step * tickAmount).toPrecision(12)), tickAmount };
}
const readText = (value: unknown) => isRecord(value) && typeof value.text === 'string' && value.text.trim() ? value.text : undefined;
export function chartOptions(data: ChartData, model: ChartModel, theme: ChartTheme, locale: string, narrow: boolean): ApexOptions {
    const source = data.options ?? {};
    const axes = (Array.isArray(source.yaxis) ? source.yaxis : [source.yaxis]).map((axis) => isRecord(axis) ? axis : {});
    const labelStyle = { colors: theme.muted, fontSize: '12px' };
    const axisTitle = (text: string | undefined) => ({ text, style: { color: theme.muted, fontSize: '12px', fontWeight: 400 } });
    const compact = (value: unknown) => typeof value === 'number' ? compactNumber(value, locale) : String(value ?? '');
    const exact = valueFormatter(model, locale);
    const full = (value: unknown) => typeof value === 'number' ? exact(value) : String(value ?? '');
    const pie = isPie(model.type);
    const bars = model.labels.length || model.series[0]?.data.length || 1;
    const labelBars = model.type === 'bar' && model.series.length === 1 && bars <= 12;
    const line = model.type === 'line' || model.type === 'area';
    const logarithmic = data.logarithmic === true && !model.series.some((series) => series.data.some((value) => value <= 0));
    const scale = labelBars && !model.horizontal && !logarithmic ? scaleAboveLabels(model.series[0].data) : undefined;
    const common: ApexOptions = {
        chart: {
            type: model.type,
            stacked: isRecord(source.chart) && source.chart.stacked === true,
            background: 'transparent',
            fontFamily: 'inherit',
            foreColor: theme.text,
            toolbar: { show: false },
            zoom: { enabled: false },
            animations: { enabled: false },
        },
        theme: { mode: theme.dark ? 'dark' : 'light' },
        colors: theme.palette,
        states: { hover: { filter: { type: 'none' } }, active: { filter: { type: 'none' } } },
        legend: {
            show: pie || model.series.length > 1,
            position: pie && !narrow ? 'right' : 'top',
            horizontalAlign: 'left',
            fontSize: '13px',
            fontFamily: 'inherit',
            labels: { colors: theme.text },
            markers: { size: 5, strokeWidth: 0, offsetX: -3 },
            itemMargin: { horizontal: 8, vertical: 3 },
        },
        tooltip: { theme: theme.dark ? 'dark' : 'light', shared: !pie && !model.horizontal && model.type !== 'bar', intersect: model.type === 'bar', y: { formatter: full } },
    };
    if (pie) {
        const total = model.series[0]?.data.reduce((sum, value) => sum + value, 0) || 1;
        return {
            ...common,
            legend: { ...common.legend, formatter: (name, { seriesIndex }) => `${name} — ${formatNumber((model.series[0].data[seriesIndex] ?? 0) / total, locale, { style: 'percent', maximumFractionDigits: 1 })}` },
            labels: model.labels,
            stroke: { width: 2, colors: [theme.surface] },
            plotOptions: { pie: { expandOnClick: false, donut: { size: '62%' } } },
            dataLabels: { enabled: false },
        };
    }
    const valueLabels = { style: labelStyle, formatter: compact };
    return {
        ...common,
        stroke: line ? { width: 2, curve: 'straight', lineCap: 'round' } : { width: 2, colors: ['transparent'] },
        fill: { type: 'solid', opacity: model.type === 'area' ? 0.14 : 1 },
        markers: { size: line && bars <= 12 ? 4 : 0, strokeColors: theme.surface, strokeWidth: 2, hover: { size: 5 } },
        plotOptions: {
            bar: {
                horizontal: model.horizontal,
                columnWidth: bars <= 3 ? '30%' : bars <= 7 ? '50%' : '65%',
                barHeight: bars <= 3 ? '36%' : '60%',
                borderRadius: 4,
                borderRadiusApplication: 'end',
                borderRadiusWhenStacked: 'last',
                dataLabels: { position: 'top' },
            },
        },
        dataLabels: labelBars ? {
            enabled: true,
            formatter: compact,
            offsetY: model.horizontal ? 0 : -20,
            offsetX: model.horizontal ? 8 : 0,
            textAnchor: model.horizontal ? 'start' : 'middle',
            style: { fontSize: '12px', fontWeight: 500, colors: [theme.text] },
            background: { enabled: false },
            dropShadow: { enabled: false },
        } : { enabled: false },
        grid: { borderColor: theme.grid, strokeDashArray: 0, xaxis: { lines: { show: model.horizontal } }, yaxis: { lines: { show: !model.horizontal } }, padding: { left: 8, right: model.horizontal ? 40 : 8, top: labelBars && !model.horizontal ? 8 : 0, bottom: 0 } },
        xaxis: {
            type: 'category',
            categories: model.labels,
            tickAmount: !model.horizontal && line && bars > 14 ? 10 : undefined,
            axisBorder: { show: true, color: theme.grid },
            axisTicks: { show: false },
            title: axisTitle(readText(isRecord(source.xaxis) ? source.xaxis.title : undefined)),
            tooltip: { enabled: false },
            crosshairs: { stroke: { color: theme.muted, width: 1, dashArray: 0 } },
            labels: model.horizontal ? valueLabels : { style: labelStyle, hideOverlappingLabels: true, rotate: -45, maxHeight: 90, trim: false },
        },
        yaxis: axes.map((axis) => ({
            seriesName: typeof axis.seriesName === 'string' ? axis.seriesName : undefined,
            opposite: axis.opposite === true,
            min: typeof axis.min === 'number' ? axis.min : undefined,
            max: typeof axis.max === 'number' ? axis.max : undefined,
            ...(typeof axis.min === 'number' || typeof axis.max === 'number' ? {} : scale),
            logarithmic,
            title: axisTitle(readText(axis.title)),
            labels: model.horizontal ? { style: labelStyle, maxWidth: narrow ? 120 : 220 } : valueLabels,
        })),
    };
}
