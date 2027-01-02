/** Decides whether a result table can be drawn as an honest chart, and builds that chart from its rows. */
import type { ColumnMeta } from '../hooks/useDataTable';
import type { ChartData } from '../types';
import type { FormattedCell } from './columnTypes';
import { isBlank, parseCellDate, readNumber } from './columnTypes';
const MAX_BARS = 30;
const MAX_POINTS = 370;
const MAX_SERIES = 3;
const LONG_LABEL = 16;
/** The whole cell says «total». «Total loss» and «Умумий жавобгарлик» are kinds of insurance. */
const TOTAL_CELL = /^((общий |промежуточный )?итого?|подытог|всего|(grand |sub[- ]?)?totals?|jami|жами|umumiy|умумий|barchasi|барчаси|hammasi|ҳаммаси|(umumiy|jami|умумий|жами|общая|итоговая) (summa|natija|hisob|сумма|натижа|ҳисоб)|[Σ∑])$/iu;
/** «Итого по филиалам», «Всего за год», «Total (UZS)», «Filiallar bo'yicha jami»: only where the row has its name. */
const TOTAL_NAME = /^(итого?|подытог)(?=[\s:,.(—–-])|^всего(?=\s+(по|за|на|в)\s|\s*[:,(—–-])|^(grand |sub[- ]?)?totals?(?=\s+(for|by)\s|\s*[:,(—–-])|^(jami|жами|barchasi|барчаси)(?=\s*[:,(—–-])|\s(jami|жами)$/iu;
/** Rows that name different measures («Премия», «Убыточность») share no axis. */
const MEASURE_NAME_HEADER = /(показател|метрик|параметр|metric|indicator|measure|ko['‘’ʻ`]?rsatkich|кўрсаткич)/i;
const UNIT_HEADER = /(валют|valyut|currency|ед\.?\s*изм|единиц[аы]?\s+изм|^(unit|единица)s?$|(^|\s)unit of\s|birlig|birlik|бирлиг|бирлик)/i;
/** The name of a column in the query. «business_unit» is a department. */
const UNIT_NAME = /(currency|valyut|valuta|(^|_)uom($|_)|measure_unit|unit_of|^unit$)/i;
const CURRENCY_CODE = /^(uzs|usd|eur|rub|kzt|gbp|cny|try|jpy|chf|aed|inr|krw|byn|uah|azn|gel|amd|kgs|tjs|tmt|afn|irr|pkr|pln|czk|sek|nok|dkk|cad|aud|nzd|sgd|hkd|thb|idr|myr|sar|qar|kwd|ils|egp|mnt|brl|mxn|zar)$/i;
/** 1…n under these headers is an order, wherever the column stands. */
const RANK_HEADER = /^(№|#|n|no\.?|№\s*п\/п|п\/п|t\/r|т\/р|место|ранг|позиция|rank|place|position|o['‘’ʻ`]?rin|ўрин)$/i;
/** What people and exports write where there is no value. */
const NO_VALUE = /^([-—–.]+|n\/?a|н\/?д|null|нет данных|yo['‘’ʻ`]?q|йўқ)$/i;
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
    ['million', /(^|[^а-яё])(млн|миллион)|(^|[^a-z])(mln|million)(?![a-z])/i],
    ['billion', /(^|[^а-яё])(млрд|миллиард)|(^|[^a-z])(mlrd|bln|bn|billion|milliard)(?![a-z])/i],
    ['trillion', /(^|[^а-яё])(трлн|триллион)|(^|[^a-z])(trln|trillion)(?![a-z])/i],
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
const DAY = 86_400_000;
/** The moment a cell names, read as the table shows it: dates, «2026-07» and years. Anything else is a name. */
function dateTime(value: unknown): number | null {
    const written = text(value);
    const month = /^((?:19|20)\d{2})(?:-(0[1-9]|1[0-2]))?$/.exec(written);
    return month ? new Date(Number(month[1]), Number(month[2] ?? 1) - 1).getTime() : parseCellDate(written)?.date.getTime() ?? null;
}
const hasNoValue = (value: unknown) => isBlank(value) || (typeof value === 'string' && NO_VALUE.test(value.trim()));
/** Every value must be readable: a gap in place of a figure that is there would be a lie. */
function isMeasurable(values: unknown[]): boolean {
    const present = values.filter((value) => !hasNoValue(value));
    const percents = present.filter((value) => typeof value === 'string' && value.trim().endsWith('%')).length;
    return present.length > 0 && present.every((value) => readNumber(value) !== null) && (percents === 0 || percents === present.length);
}
/** Values of one column in different units: such rows share no axis. */
function mixesUnits(column: ColumnMeta, values: string[]): boolean {
    if (column.type === 'number' || column.type === 'date')
        return false;
    const unit = (value: string) => unitOf(value) ?? (CURRENCY_CODE.test(value) ? value.toLowerCase() : undefined);
    // An empty currency next to dollars is not known to be dollars.
    if (UNIT_HEADER.test(column.header.trim()) || UNIT_NAME.test(column.name))
        return new Set(values.map((value) => unit(value) ?? value.toLowerCase())).size > 1;
    const units = values.filter(Boolean).map((value) => value.length <= 12 ? unit(value) : undefined);
    return units.every((value) => value !== undefined) && new Set(units).size > 1;
}
/** Row names that are measures with units of their own: «Премия, сум» next to «Договоры». */
function namesMeasures(names: string[]): boolean {
    // «30 дней» and «до 100 млн сум» are part of a name, not the unit of the row.
    const bare = names.map((name) => name.replace(/\d+(?:[\s.,]\d+)*\s?(?:%|\p{L}+(?:\s\p{L}+)?)/gu, ' '));
    const units = new Set(bare.map(unitOf));
    if (units.size < 2)
        return false;
    units.delete(undefined);
    return units.size > 1 || bare.some((name) => unitOf(/[,(][^,(]*$/.exec(name)?.[0] ?? '') !== undefined || /(percent|usd|eur|rub|kzt|uzs)$/.test(unitOf(/\s\S+$/.exec(name)?.[0] ?? '') ?? ''));
}
/** `loadedRows` is the whole table: a search must not turn «1…n» into a measure. */
export function tableChartPlan(columns: ColumnMeta[], shownRows: unknown[][], loadedRows = shownRows): TableChartPlan | null {
    const visible = columns.filter((column) => column.visible);
    // A total has no identifier, so its name may stand behind an empty cell; a comment that mentions a total stands behind a name.
    const nameOf = (row: unknown[]) => text(row[columns.find((column) => column.type !== 'number' && !hasNoValue(row[column.index]))?.index ?? -1]);
    const isTotal = (row: unknown[]) => TOTAL_NAME.test(nameOf(row)) || columns.some((column) => TOTAL_CELL.test(text(row[column.index]).replace(/[\s:.]+$/, '')));
    const rows = shownRows.filter((row) => !isTotal(row));
    if (rows.length < 2 || rows.length > MAX_POINTS)
        return null;
    const values = (column: ColumnMeta) => rows.map((row) => text(row[column.index]));
    // Hidden columns count too: hiding «Валюта» does not turn dollars into sums.
    if (columns.some((column) => mixesUnits(column, values(column))))
        return null;
    const loaded = loadedRows.filter((row) => !isTotal(row));
    // 1…n in the first column counts the rows, whatever its header says.
    const isRowIndex = (column: ColumnMeta) => RANK_HEADER.test(column.header.trim())
        || (column === columns[0] && loaded.length > 1 && loaded.map((row) => Number(row[column.index])).sort((x, y) => x - y).every((value, index) => value === index + 1));
    const measures = visible.filter((column) => column.type === 'number' && !isRowIndex(column) && isMeasurable(rows.map((row) => row[column.index]))).map((column) => distinctHeader(column, columns));
    if (measures.length === 0)
        return null;
    const names = visible.filter((column) => column.type !== 'number' && column.type !== 'null');
    const unique = names.filter((column) => values(column).every(Boolean) && distinct(values(column)) === rows.length);
    const isDate = (column: ColumnMeta) => rows.every((row) => dateTime(row[column.index]) !== null);
    const date = unique.find(isDate);
    const categories = names.filter((column) => !isDate(column) && column.type === 'string');
    const line = date && rows.length > 2 && categories.every((column) => distinct(values(column)) <= 1);
    // A name reads better than a number of a policy or a phone, which are text columns as well.
    const wordy = (column: ColumnMeta) => values(column).filter((value) => /\p{L}{3}/u.test(value)).length > rows.length / 2;
    const label = line ? date : unique.filter((column) => column.type === 'string' && !isDate(column)).sort((a, b) => Number(wordy(b)) - Number(wordy(a)))[0] ?? date;
    if (!label || (!line && rows.length > MAX_BARS) || MEASURE_NAME_HEADER.test(`${label.header}\n${label.name}`) || namesMeasures(values(label)))
        return null;
    const byUnit = new Map<string, ColumnMeta[]>();
    for (const column of measures) {
        const unit = unitOf(column.header);
        // «Договоры, тыс.» and «Выплаты, тыс.» share a scale and nothing else.
        if (unit && UNITS.some(([, pattern]) => pattern.test(column.header)))
            byUnit.set(unit, [...byUnit.get(unit) ?? [], column]);
    }
    const together = [...byUnit.values()].filter((group) => group.length > 1 && group.length <= MAX_SERIES);
    const time = (row: unknown[]) => dateTime(row[label.index]) ?? 0;
    return {
        kind: line ? 'line' : 'bar',
        label,
        choices: [...together, ...measures.map((column) => [column])],
        rows: line ? [...rows].sort((a, b) => time(a) - time(b)) : rows,
        totalsLeftOut: shownRows.length - rows.length,
    };
}
/** Points of a line stand at equal steps, so missing months would look like neighbours. */
export function hasDateGaps(plan: TableChartPlan): boolean {
    if (plan.kind !== 'line')
        return false;
    const times = plan.rows.map((row) => dateTime(row[plan.label.index]) ?? 0);
    const steps = times.slice(1).map((time, index) => time - times[index]).sort((a, b) => a - b);
    // A weekend is no gap in daily data, and neither is a night between hours.
    return steps[steps.length - 1] > Math.max(3.5 * DAY, steps[Math.floor((steps.length - 1) / 2)] * 1.6);
}
/** Columns with the same header are numbered in their order, otherwise the reader cannot tell them apart. */
function distinctHeader(column: ColumnMeta, columns: ColumnMeta[]): ColumnMeta {
    const same = columns.filter((other) => other.type === 'number' && other.header === column.header);
    return same.length > 1 ? { ...column, header: `${column.header} (${same.indexOf(column) + 1})` } : column;
}
export const choiceKey = (choice: ColumnMeta[]) => choice.map((column) => column.index).join('-');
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
        series: choice.map((column) => ({ name: column.header, data: plan.rows.map((row) => readNumber(row[column.index])) as number[] })),
        height: horizontal ? Math.max(320, labels.length * (choice.length > 1 ? 18 * choice.length : 28) + 72) : undefined,
        options: horizontal ? { plotOptions: { bar: { horizontal: true } }, xaxis: measure } : { yaxis: [measure] },
    };
}
