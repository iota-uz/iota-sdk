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
const NARROW = 480;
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
/** The value of a point in words; a missing one is not a zero. */
export const pointText = (value: unknown, exact: (value: number) => string, missing: string) => typeof value === 'number' && Number.isFinite(value) ? exact(value) : missing;
/** Browsers without Uzbek number data write «4.2G», so Uzbek takes the Russian form and its own words. */
const UZBEK_SCALES: Record<string, [latin: string, cyrillic: string]> = { 'тыс.': ['ming', 'минг'], 'млн': ['mln', 'млн'], 'млрд': ['mlrd', 'млрд'], 'трлн': ['trln', 'трлн'] };
/** Short axis and bar labels: «1,2 млн», «11,3 млрд». */
export function compactNumber(value: number, locale: string): string {
    if (Math.abs(value) <= 10000)
        return formatNumber(value, locale, { maximumFractionDigits: Math.abs(value) < 1 ? 4 : 2 });
    const language = intlLocale(locale);
    if (!language.startsWith('uz'))
        return numberFormat(language, { notation: 'compact', maximumFractionDigits: 1 }).format(value);
    return numberFormat('ru-RU', { notation: 'compact', maximumFractionDigits: 1 }).formatToParts(value).map((part) => part.type === 'compact' ? UZBEK_SCALES[part.value]?.[/^uz-cyrl/i.test(language) ? 1 : 0] ?? part.value : part.value).join('');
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
const textWidth = (texts: string[]) => Math.max(0, ...texts.map((text) => text.length)) * 6.4;
const LABEL_GAP = 8;
/**
 * The value axis of lying bars: no more marks than fit side by side, and room for the label at the end of the longest bar.
 * Undefined when there is no such axis, also when the labels would leave the bars too little of the width.
 */
export function scaleBesideLabels(values: number[], width: number, labelWidth: number, format: (value: number) => string): { min: number; max: number; tickAmount: number } | undefined {
    const highest = Math.max(0, ...values);
    const lowest = Math.min(0, ...values);
    if (highest === lowest)
        return undefined;
    const room = labelWidth ? labelWidth + LABEL_GAP : 0;
    const magnitude = 10 ** Math.floor(Math.log10((highest - lowest) / 5));
    for (const step of [1, 2, 2.5, 5, 10, 20, 25, 50, 100, 200, 250, 500, 1000].map((factor) => factor * magnitude)) {
        let max = Math.ceil(highest / step - 1e-9);
        let min = Math.floor(lowest / step + 1e-9);
        const spare = (end: number, value: number) => Math.abs(end * step - value) / ((max - min) * step) * width;
        while (highest > 0 && spare(max, highest) < room && max - min <= 5)
            max += 1;
        while (lowest < 0 && spare(min, lowest) < room && max - min <= 5)
            min -= 1;
        const ticks = max - min;
        const marks = Array.from({ length: ticks + 1 }, (_, index) => format(Number(((min + index) * step).toPrecision(12))));
        if (labelWidth && highest - lowest < ticks * step * 0.35)
            return undefined;
        if (ticks <= 5 && spare(max, highest) >= (highest > 0 ? room : 0) && spare(min, lowest) >= (lowest < 0 ? room : 0) && (ticks === 1 || width / ticks >= textWidth(marks) + 8))
            return { min: Number((min * step).toPrecision(12)), max: Number((max * step).toPrecision(12)), tickAmount: ticks };
    }
    return undefined;
}
/** Labels above standing bars: they must not touch a neighbour bar or each other. */
function columnLabelsFit(values: Array<number | null>, labels: string[], slot: number, barShare: number, plotHeight: number): boolean {
    const width = textWidth(labels);
    if (width <= slot)
        return true;
    if (width > slot * (2 - barShare))
        return false;
    const span = Math.max(0, ...values.map(Number)) - Math.min(0, ...values.map(Number)) || 1;
    const height = (value: number) => value / span * plotHeight + (value < 0 ? -20 : 0);
    return values.every((value, index) => index === 0 || value === null || values[index - 1] === null || Math.abs(height(value) - height(values[index - 1]!)) > 16);
}
const readText = (value: unknown) => isRecord(value) && typeof value.text === 'string' && value.text.trim() ? value.text : undefined;
/** ApexCharts writes the legend and the tooltip with innerHTML, and the names come from data and from the assistant. */
const asHtml = (value: unknown) => String(value ?? '').replace(/[&<>"']/g, (sign) => `&#${sign.charCodeAt(0)};`);
export function chartOptions(data: ChartData, model: ChartModel, theme: ChartTheme, locale: string, width: number): ApexOptions {
    const narrow = width < NARROW;
    const source = data.options ?? {};
    const axes = (Array.isArray(source.yaxis) ? source.yaxis : [source.yaxis]).map((axis) => isRecord(axis) ? axis : {});
    const labelStyle = { colors: theme.muted, fontSize: '12px' };
    const axisTitle = (text: string | undefined) => ({ text, style: { color: theme.muted, fontSize: '12px', fontWeight: 400 } });
    const compact = (value: unknown) => typeof value === 'number' ? compactNumber(value, locale) : String(value ?? '');
    const exact = valueFormatter(model, locale);
    const full = (value: unknown) => typeof value === 'number' ? exact(value) : asHtml(value);
    const pie = isPie(model.type);
    const bars = model.labels.length || model.series[0]?.data.length || 1;
    const line = model.type === 'line' || model.type === 'area';
    const logarithmic = data.logarithmic === true && !model.series.some((series) => series.data.some((value) => value !== null && value <= 0));
    const stacked = isRecord(source.chart) && source.chart.stacked === true;
    const single = model.type === 'bar' && model.series.length === 1 && bars <= 12;
    const points = model.series[0]?.data ?? [];
    const pointLabels = single ? points.map((value) => typeof value === 'number' ? compactNumber(value, locale) : '') : [];
    const barShare = bars <= 3 ? 0.3 : bars <= 7 ? 0.5 : 0.65;
    const markWidth = textWidth(model.series.flatMap((series) => series.data).filter((value) => typeof value === 'number').map((value) => compactNumber(value, locale)));
    const slot = (width - Math.min(markWidth, 60) - 40) / bars;
    const totals = stacked ? model.labels.flatMap((_, index) => [1, -1].map((sign) => model.series.reduce((sum, series) => sum + Math.max(0, sign * (series.data[index] ?? 0)), 0) * sign)) : model.series.flatMap((series) => series.data).filter((value) => typeof value === 'number');
    const scaleBeside = (names: number, labelWidth: number) => scaleBesideLabels(totals, width - Math.min(names, textWidth(model.labels)) - 24 - markWidth / 2 - 8, labelWidth, (value) => compactNumber(value, locale));
    const lying = model.type === 'bar' && model.horizontal && !logarithmic && totals.some((value) => value !== 0);
    // On a phone long names give way when the figures would not fit otherwise.
    const nameWidths = narrow ? [Math.round(Math.min(160, width * 0.45)), Math.round(width * 0.3)] : [220];
    const scaleWithLabels = lying && single ? scaleBeside(nameWidths[0], textWidth(pointLabels)) : undefined;
    const nameWidth = !lying || scaleWithLabels ? nameWidths[0] : nameWidths.find((names) => scaleBeside(names, 0)) ?? nameWidths[0];
    const labelBars = single && (model.horizontal ? !lying || Boolean(scaleWithLabels) : columnLabelsFit(points, pointLabels, slot, barShare, 180));
    // The first and the last label may be wider than their column.
    const overhang = (label = '') => labelBars && !model.horizontal ? Math.max(0, Math.ceil((textWidth([label]) - slot) / 2)) : 0;
    const scale = lying ? scaleWithLabels ?? scaleBeside(nameWidth, 0) : labelBars && !model.horizontal && !logarithmic ? scaleAboveLabels(points) : undefined;
    const common: ApexOptions = {
        chart: {
            type: model.type,
            // ApexCharts pushes the label of a short lying bar back onto it, except in a stack; a stack of one looks the same.
            stacked: stacked || (labelBars && model.horizontal),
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
            formatter: (name) => asHtml(name),
            markers: { size: 5, strokeWidth: 0, offsetX: -3 },
            itemMargin: { horizontal: 8, vertical: 3 },
        },
        tooltip: { theme: theme.dark ? 'dark' : 'light', shared: !pie && !model.horizontal && model.type !== 'bar', intersect: model.type === 'bar',
            // A line passes the number of the point instead of its label.
            x: { formatter: (value, point?: { dataPointIndex?: number }) => asHtml(model.labels[point?.dataPointIndex ?? -1] ?? value) },
            y: { formatter: full, title: { formatter: (name) => name ? `${asHtml(name)}: ` : '' } } },
    };
    if (pie) {
        const total = model.series[0]?.data.reduce((sum, value) => sum + value, 0) || 1;
        return {
            ...common,
            legend: { ...common.legend, formatter: (name, { seriesIndex }) => `${asHtml(name)} — ${formatNumber((model.series[0].data[seriesIndex] ?? 0) / total, locale, { style: 'percent', maximumFractionDigits: 1 })}` },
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
                columnWidth: `${barShare * 100}%`,
                barHeight: bars <= 3 ? '36%' : '60%',
                borderRadius: 4,
                borderRadiusApplication: 'end',
                borderRadiusWhenStacked: 'last',
                dataLabels: { position: 'top', hideOverflowingLabels: false },
            },
        },
        dataLabels: labelBars ? {
            enabled: true,
            formatter: compact,
            offsetY: model.horizontal ? 0 : -20,
            offsetX: model.horizontal ? LABEL_GAP : 0,
            textAnchor: model.horizontal ? 'start' : 'middle',
            style: { fontSize: '12px', fontWeight: 500, colors: [theme.text] },
            background: { enabled: false },
            dropShadow: { enabled: false },
        } : { enabled: false },
        grid: { borderColor: theme.grid, strokeDashArray: 0, xaxis: { lines: { show: model.horizontal } }, yaxis: { lines: { show: !model.horizontal } }, padding: { left: 8 + overhang(pointLabels[0]), right: model.horizontal ? Math.ceil(markWidth / 2) + 4 : 8 + overhang(pointLabels.at(-1)), top: labelBars && !model.horizontal ? 8 : 0, bottom: 0 } },
        xaxis: {
            type: 'category',
            categories: model.labels,
            // For lying bars ApexCharts counts the marks of the value axis here.
            tickAmount: model.horizontal ? scale?.tickAmount : line && bars > 14 ? 10 : undefined,
            axisBorder: { show: true, color: theme.grid },
            axisTicks: { show: false },
            title: axisTitle(readText(isRecord(source.xaxis) ? source.xaxis.title : undefined)),
            tooltip: { enabled: false },
            crosshairs: { stroke: { color: theme.muted, width: 1, dashArray: 0 } },
            // Without a scale the marks would run into each other; the figures are in the tooltip and in the table.
            labels: model.horizontal ? { ...valueLabels, show: !lying || Boolean(scale) } : { style: labelStyle, hideOverlappingLabels: true, rotate: -45, maxHeight: 90, trim: false },
        },
        yaxis: axes.map((axis) => ({
            seriesName: typeof axis.seriesName === 'string' ? axis.seriesName : undefined,
            opposite: axis.opposite === true,
            min: typeof axis.min === 'number' ? axis.min : undefined,
            max: typeof axis.max === 'number' ? axis.max : undefined,
            ...(typeof axis.min === 'number' || typeof axis.max === 'number' ? {} : scale),
            logarithmic,
            title: axisTitle(readText(axis.title)),
            labels: model.horizontal ? { style: labelStyle, maxWidth: nameWidth } : valueLabels,
        })),
    };
}
