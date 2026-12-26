import { formatDate, formatNumber, formatTime } from './format';
export type ColumnType = 'string' | 'number' | 'boolean' | 'date' | 'url' | 'null';
export interface FormattedCell {
    display: string;
    raw: unknown;
    type: ColumnType;
    isNull: boolean;
}
export interface CellFormatOptions {
    locale?: string;
    /** Decimal places shared by a whole numeric column, so its decimal marks line up. */
    decimals?: number;
    yes?: string;
    no?: string;
}
const URL_PATTERN = /^https?:\/\//i;
const DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?\s*(Z|UTC|GMT|[+-]\d{2}(?::?\d{2})?)?(?:\s+[A-Z]{3,4})?)?$/;
// Numbers under these headers name a thing or a person. Separators and totals would be wrong for them.
const IDENTIFIER_HEADER = /(^|[\s_.,(/-])(id|ids|uuid|code|phone|tel|zip|inn|tin|pinfl|jshshir|stir|mfo|kod|telefon|raqam|raqami|hisob|ид|код|номер|тел|телефон|инн|пинфл|жшшир|стир|мфо|окэд|счет|счёт|р\/с|рақам|рақами|ҳисоб)(?=$|[\s_.,)/:-])|(^|[\s_])no\.?$|№|^#/i;
const YEAR_HEADER = /(^|[\s_.,(/-])(year|yil|год|йил)(?=$|[\s_.,)/:-])/i;
/** Go writes a missing time as its zero time. */
const ZERO_DATE = /^0001-01-01/;
const MAX_SAMPLE = 20;
/** No value to show in a numeric or date column: a blank string is not a zero. */
export const isBlank = (value: unknown) => value === null || value === undefined || (typeof value === 'string' && value.trim() === '');
const isNumeric = (value: unknown) => typeof value === 'number' || (typeof value === 'string' && value.trim() !== '' && !Number.isNaN(Number(value)));
/** Phone numbers, personal numbers, cards and accounts: recognisable by their digits alone. */
const looksLikeIdentifier = (value: unknown) => /^(998\d{9}|\d{14}|\d{16,}|0\d+)$/.test(String(value).trim());
const isYear = (value: unknown) => /^(19|20)\d{2}$/.test(String(value).trim());
export function inferColumnType(values: unknown[], backendHint?: string, header = ''): ColumnType {
    const sample = values.filter((value) => !isBlank(value)).slice(0, MAX_SAMPLE);
    const every = (test: (value: unknown) => boolean) => sample.length > 0 && sample.every(test);
    if (backendHint === 'number' || (!backendHint && every(isNumeric)))
        return IDENTIFIER_HEADER.test(header) || every(looksLikeIdentifier) || (YEAR_HEADER.test(header) && every(isYear)) ? 'string' : 'number';
    if (backendHint)
        return backendHint === 'boolean' || backendHint === 'date' ? backendHint : every((value) => URL_PATTERN.test(String(value))) ? 'url' : 'string';
    if (sample.length === 0)
        return 'null';
    if (every((value) => typeof value === 'boolean' || value === 'true' || value === 'false'))
        return 'boolean';
    if (every((value) => typeof value === 'string' && DATE_PATTERN.test(value)))
        return 'date';
    return every((value) => typeof value === 'string' && URL_PATTERN.test(value)) ? 'url' : 'string';
}
/** Decimal places for a column: none for whole numbers, two for sums, up to four for rates and coefficients. */
export function columnDecimals(values: unknown[]): number {
    let decimals = 0;
    let largest = 0;
    let smallest = Infinity;
    for (const value of values) {
        const number = Number(value);
        if (isBlank(value) || !Number.isFinite(number))
            continue;
        largest = Math.max(largest, Math.abs(number));
        if (number !== 0)
            smallest = Math.min(smallest, Math.abs(number));
        decimals = Math.max(decimals, (/\.(\d+)/.exec(number.toFixed(6).replace(/0+$/, ''))?.[1] ?? '').length);
    }
    // Amounts read as money: 300,50 rather than 300,5.
    if (decimals === 1 && largest >= 1000)
        return 2;
    return Math.min(decimals, largest < 10 || (largest < 1000 && smallest < 0.1) ? 4 : 2);
}
interface CellDate {
    date: Date;
    hasTime: boolean;
}
export function parseCellDate(text: string): CellDate | null {
    const match = DATE_PATTERN.exec(text.trim());
    if (!match)
        return null;
    const [, year, month, day, hour = '00', minute = '00', second = '00', zone] = match;
    const written = new Date(Number(year), Number(month) - 1, Number(day), Number(hour), Number(minute));
    // Midnight is how a date without a time is stored. Shifting it by a zone would invent a time.
    if (hour === '00' && minute === '00' && second === '00')
        return { date: written, hasTime: false };
    const instant = zone ? new Date(`${year}-${month}-${day}T${hour}:${minute}:${second}${/^[A-Z]/.test(zone) ? 'Z' : zone.replace(/^([+-]\d{2}):?(\d{2})?$/, (_all, hours: string, minutes = '00') => `${hours}:${minutes}`)}`) : written;
    return Number.isNaN(instant.getTime()) ? null : { date: instant, hasTime: true };
}
function formatDateCell(text: string, locale?: string): string {
    const parsed = parseCellDate(text);
    if (!parsed)
        return text;
    return parsed.hasTime ? `${formatDate(parsed.date, locale)} ${formatTime(parsed.date)}` : formatDate(parsed.date, locale);
}
export function formatCellValue(value: unknown, type: ColumnType, options: CellFormatOptions = {}): FormattedCell {
    if (value === null || value === undefined || ((type === 'number' || type === 'date') && isBlank(value)) || (type === 'date' && ZERO_DATE.test(String(value))))
        return { display: '—', raw: value, type, isNull: true };
    const cell = (display: string): FormattedCell => ({ display, raw: value, type, isNull: false });
    switch (type) {
        case 'number': {
            const number = Number(value);
            return cell(Number.isFinite(number) ? formatNumber(number, options.locale, { minimumFractionDigits: options.decimals ?? 0, maximumFractionDigits: options.decimals ?? 6 }) : String(value));
        }
        case 'boolean':
            return cell(String(value).toLowerCase() === 'true' ? options.yes ?? 'true' : options.no ?? 'false');
        case 'date':
            return cell(formatDateCell(String(value), options.locale));
        default:
            return cell(typeof value === 'object' ? JSON.stringify(value) : String(value));
    }
}
