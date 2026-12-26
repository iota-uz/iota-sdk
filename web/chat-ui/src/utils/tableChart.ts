/** Decides whether a result table can be drawn as an honest chart, and builds that chart from its rows. */
import type { ColumnMeta } from '../hooks/useDataTable';
import type { ChartData } from '../types';
import type { FormattedCell } from './columnTypes';
import { isBlank, parseCellDate } from './columnTypes';
const MAX_BARS = 30;
const MAX_POINTS = 370;
const MAX_SERIES = 3;
const LONG_LABEL = 16;
const TOTAL_ROW = /^(итого|всего|total|grand total|jami|жами|umumiy|умумий)(?=$|[\s:,.(])/i;
/** Rows that name different measures («Премия», «Убыточность») share no axis. */
const MEASURE_NAME_HEADER = /(показател|метрик|параметр|metric|indicator|measure|ko['‘’ʻ`]?rsatkich|кўрсаткич)/i;
const UNIT_HEADER = /(валют|valyut|currency|ед\.?\s*изм|единиц|(^|[\s_])unit|birlig|birlik|бирлиг|бирлик)/i;
const UNITS: Array<[string, RegExp]> = [
    ['percent', /%|процент|percent|foiz|фоиз/i],
    ['usd', /\$|(^|[^a-z])usd(?![a-z])|доллар/i],
    ['eur', /€|(^|[^a-z])eur(?![a-z])|евро(?![а-яё])/i],
    ['rub', /₽|(^|[^a-z])rub(?![a-z])|(^|[^а-яё])руб/i],
    ['kzt', /₸|(^|[^a-z])kzt(?![a-z])|тенге/i],
    ['uzs', /(^|[^a-z])(uzs|so['‘’ʻ`]?m|soum)(?![a-z])|(^|[^а-яёўқғҳ])(сум|сўм)(?![а-яёўқғҳ])/i],
    ['pieces', /(^|[^а-яё])шт(?![а-яё])|(^|[^a-z])(pcs|dona)(?![a-z])|(^|[^а-яё])дона(?![а-яё])/i],
    ['days', /(^|[^а-яё])(дн|дней|дни|кун)(?![а-яё])|(^|[^a-z])(days?|kun)(?![a-z])/i],
];
const SCALES: Array<[string, RegExp]> = [
    ['thousand', /(^|[^а-яё])тыс|(^|[^a-z])(thousand|ming)(?![a-z])|(^|[^а-яё])минг(?![а-яё])/i],
    ['million', /(^|[^а-яё])млн|(^|[^a-z])(mln|million)(?![a-z])/i],
    ['billion', /(^|[^а-яё])(млрд|миллиард)|(^|[^a-z])(mlrd|bln|billion|milliard)(?![a-z])/i],
];
/** The unit a header or a value names, with its scale: «млн сум» and «сум» are not the same axis. */
export function unitOf(text: string): string | undefined {
    const unit = UNITS.find(([, pattern]) => pattern.test(text))?.[0];
    const scale = SCALES.find(([, pattern]) => pattern.test(text))?.[0];
    return unit || scale ? [scale, unit].filter(Boolean).join(' ') : undefined;
}
export interface TableChartPlan {
    kind: 'bar' | 'line';
    label: ColumnMeta;
    /** What one chart may show: columns of one unit together, any other column on its own. */
    choices: ColumnMeta[][];
    rows: unknown[][];
    /** «Итого» rows are left out: next to its own parts a total hides them. */
    totalsLeftOut: number;
}
const text = (value: unknown) => String(value ?? '').trim();
const distinct = (values: string[]) => new Set(values.filter(Boolean)).size;
/** ISO dates, «2026-07» and years order themselves by text; anything else is a name. */
const dateKey = (value: unknown): string | null => {
    const written = text(value);
    return parseCellDate(written) || /^(19|20)\d{2}(-(0[1-9]|1[0-2]))?$/.test(written) ? written : null;
};
/** 1…n in the first column counts the rows, whatever its header says. */
const isRowIndex = (rows: unknown[][], column: ColumnMeta) => column.index === 0 && rows.length > 2 && [...rows].map((row) => Number(row[column.index])).sort((a, b) => a - b).every((value, index) => value === index + 1);
export function tableChartPlan(columns: ColumnMeta[], shownRows: unknown[][]): TableChartPlan | null {
    const visible = columns.filter((column) => column.visible);
    const isTotal = (row: unknown[]) => visible.some((column) => column.type === 'string' && TOTAL_ROW.test(text(row[column.index])));
    const rows = shownRows.filter((row) => !isTotal(row));
    if (rows.length < 2 || rows.length > MAX_POINTS)
        return null;
    const values = (column: ColumnMeta) => rows.map((row) => text(row[column.index]));
    // Hidden columns count too: hiding «Валюта» does not turn dollars into sums.
    const mixedUnits = columns.some((column) => {
        const units = values(column).filter(Boolean).map((value) => UNIT_HEADER.test(column.header) ? value.toLowerCase() : value.length <= 12 ? unitOf(value) : undefined);
        return column.type !== 'number' && column.type !== 'date' && units.every((unit) => unit !== undefined) && new Set(units).size > 1;
    });
    if (mixedUnits)
        return null;
    const measures = visible.filter((column) => column.type === 'number' && !isRowIndex(rows, column) && rows.some((row) => !isBlank(row[column.index])));
    if (measures.length === 0)
        return null;
    const names = visible.filter((column) => column.type !== 'number' && column.type !== 'null');
    const unique = names.filter((column) => values(column).every(Boolean) && distinct(values(column)) === rows.length);
    const isDate = (column: ColumnMeta) => rows.every((row) => dateKey(row[column.index]) !== null);
    const date = unique.find(isDate);
    const categories = names.filter((column) => !isDate(column) && column.type === 'string');
    const line = date && rows.length > 2 && categories.every((column) => distinct(values(column)) <= 1);
    // A name reads better than a number of a policy or a phone, which are text columns as well.
    const wordy = (column: ColumnMeta) => values(column).filter((value) => /\p{L}{3}/u.test(value)).length > rows.length / 2;
    const label = line ? date : unique.filter((column) => column.type === 'string' && !isDate(column)).sort((a, b) => Number(wordy(b)) - Number(wordy(a)))[0] ?? date;
    if (!label || (!line && rows.length > MAX_BARS) || MEASURE_NAME_HEADER.test(label.header) || distinct(values(label).map((value) => unitOf(value) ?? '')) > 1)
        return null;
    const byUnit = new Map<string, ColumnMeta[]>();
    for (const column of measures) {
        const unit = unitOf(column.header);
        if (unit)
            byUnit.set(unit, [...byUnit.get(unit) ?? [], column]);
    }
    const together = [...byUnit.values()].filter((group) => group.length > 1 && group.length <= MAX_SERIES);
    const key = (row: unknown[]) => dateKey(row[label.index]) ?? '';
    return {
        kind: line ? 'line' : 'bar',
        label,
        choices: [...together, ...measures.map((column) => [column])],
        rows: line ? [...rows].sort((a, b) => key(a) < key(b) ? -1 : 1) : rows,
        totalsLeftOut: shownRows.length - rows.length,
    };
}
/** Points of a line stand at equal steps, so missing months would look like neighbours. */
export function hasDateGaps(plan: TableChartPlan): boolean {
    if (plan.kind !== 'line')
        return false;
    const times = plan.rows.map((row) => Date.parse(text(row[plan.label.index]).slice(0, 10)));
    const steps = times.slice(1).map((time, index) => time - times[index]).sort((a, b) => a - b);
    return steps[steps.length - 1] > steps[Math.floor(steps.length / 2)] * 3.5;
}
export const choiceName = (choice: ColumnMeta[]) => choice.map((column) => column.header).join(' · ');
export function tableChartData(plan: TableChartPlan, choice: ColumnMeta[], title: string, formatCell: (value: unknown, columnIndex: number) => FormattedCell): ChartData {
    const labels = plan.rows.map((row) => formatCell(row[plan.label.index], plan.label.index).display);
    const horizontal = plan.kind === 'bar' && (labels.length > 12 || labels.some((label) => label.length > LONG_LABEL));
    const measure = { title: { text: choice.length === 1 ? choice[0].header : undefined } };
    return {
        chartType: plan.kind,
        title,
        labels,
        // An empty cell stays a gap: ApexCharts skips null, and a zero would be a figure nobody reported.
        series: choice.map((column) => ({ name: column.header, data: plan.rows.map((row) => isBlank(row[column.index]) ? null : Number(row[column.index])) as number[] })),
        height: horizontal ? Math.max(320, labels.length * (choice.length > 1 ? 18 * choice.length : 28) + 72) : undefined,
        options: horizontal ? { plotOptions: { bar: { horizontal: true } }, xaxis: measure } : { yaxis: [measure] },
    };
}
