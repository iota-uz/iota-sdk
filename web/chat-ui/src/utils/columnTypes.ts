import type { DatePeriod } from '../types';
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
    /** Set when a date is the first day of a group; the group is named instead of the day. */
    period?: DatePeriod;
    periodName?: (start: Date, period: DatePeriod) => string;
}
const URL_PATTERN = /^https?:\/\//i;
const DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?\s*(Z|UTC|GMT|[+-]\d{2}(?::?\d{2})?)?(?:\s+[A-Z]{3,4})?)?$/;
// Numbers under these headers name a thing or a person. Separators and totals would be wrong for them.
const IDENTIFIER_HEADER = /(^|[\s_.,(/-])(id|ids|uuid|code|phone|tel|zip|inn|tin|pinfl|jshshir|stir|mfo|kod|telefon|raqam|raqami|hisob|ид|код|номер|тел|телефон|инн|пинфл|жшшир|стир|мфо|окэд|счет|счёт|р\/с|рақам|рақами|ҳисоб)(?=$|[\s_.,)/:-])|(^|[\s_])no\.?$|№|^#/i;
const ID_WORDS = new Set(['id', 'ids', 'uuid', 'uuids', 'guid', 'guids', 'identifier', 'identifikator', 'identifikatori', 'ид', 'идентификатор', 'идентификатори']);
/** «policyId», «id_filiala», «Филиал (ID)» — but not «paid» or «is_valid»: only a whole word counts. */
export const namesIdentifier = (text: string) => text.replace(/(\p{Ll}|\d)(\p{Lu})/gu, '$1 $2').toLowerCase().split(/[^\p{L}]+/u).some((word) => ID_WORDS.has(word));
/** «Policy Number» names a policy, «Number of policies», «Claims number» and «Total number» count them. */
function namesNumbered(text: string): boolean {
    const word = /([a-z]+)[\s_]+number\.?$/i.exec(text.replace(/([a-z])([A-Z])/g, '$1 $2').trim())?.[1].toLowerCase();
    return word !== undefined && !(/[^s]s$/.test(word) && word !== 'series') && !/(ed|paid|sold|total|average|avg|mean|max|min|maximum|minimum|overall|net|new|active|open|number|daily|monthly|yearly|annual)$/.test(word);
}
const YEAR_HEADER = /(^|[\s_.,(/-])(year|yil|год|йил)(?=$|[\s_.,)/:-])/i;
/** Go writes a missing time as its zero time. */
const ZERO_DATE = /^0001-01-01/;
const MAX_SAMPLE = 20;
/** No value to show: a blank string is not a zero, and nothing to click on. */
export const isBlank = (value: unknown) => value === null || value === undefined || (typeof value === 'string' && value.trim() === '');
const isNumeric = (value: unknown) => typeof value === 'number' || (typeof value === 'string' && value.trim() !== '' && !Number.isNaN(Number(value)));
/** Phone numbers, personal numbers, cards and accounts: recognisable by their digits alone. */
const looksLikeIdentifier = (value: unknown) => /^(998\d{9}|\d{14}|\d{16,}|0\d+)$/.test(String(value).trim());
/** A number however it is written: 1234.56, «1 234,56», «12,4%», «1,234.56». Null when it cannot be told: «1,234» may be either. */
export function readNumber(value: unknown): number | null {
    const number = typeof value === 'number' ? value : typeof value === 'string' ? readWritten(value) : null;
    // «1e309» is written like a number and reads as infinity.
    return number !== null && Number.isFinite(number) ? number : null;
}
function readWritten(value: string): number | null {
    const text = value.trim().replace(/\s*%$/, '').replace(/[−–](?=\d)/, '-').replace(/[\u00a0\u202f]/g, ' ');
    if (/^[+-]?(\d+(\.\d+)?|\.\d+)(e[+-]?\d+)?$/i.test(text))
        return Number(text);
    if (/^[+-]?\d{1,3}( \d{3})+([.,]\d+)?$/.test(text) || /^[+-]?\d+,(\d{1,2}|\d{4,})$/.test(text))
        return Number(text.replace(/ /g, '').replace(',', '.'));
    return /^[+-]?\d{1,3}(,\d{3})+\.\d+$/.test(text) || /^[+-]?\d{1,3}(,\d{3}){2,}$/.test(text) ? Number(text.replace(/,/g, '')) : null;
}
const isYear = (value: unknown) => /^(19|20)\d{2}$/.test(String(value).trim());
/** `header` is what the column is called, one name per line. */
export function inferColumnType(values: unknown[], backendHint?: string, header = ''): ColumnType {
    const sample = values.filter((value) => !isBlank(value)).slice(0, MAX_SAMPLE);
    const every = (test: (value: unknown) => boolean) => sample.length > 0 && sample.every(test);
    if (backendHint === 'number' || (!backendHint && every(isNumeric)))
        return IDENTIFIER_HEADER.test(header) || namesIdentifier(header) || header.split('\n').some(namesNumbered) || every(looksLikeIdentifier) || (YEAR_HEADER.test(header) && every(isYear)) ? 'string' : 'number';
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
    if (isBlank(value) || (type === 'date' && ZERO_DATE.test(String(value))))
        return { display: '—', raw: value, type, isNull: true };
    const cell = (display: string): FormattedCell => ({ display, raw: value, type, isNull: false });
    switch (type) {
        case 'number': {
            const number = Number(value);
            return cell(Number.isFinite(number) ? formatNumber(number, options.locale, { minimumFractionDigits: options.decimals ?? 0, maximumFractionDigits: options.decimals ?? 6 }) : String(value));
        }
        case 'boolean':
            return cell(String(value).toLowerCase() === 'true' ? options.yes ?? 'true' : options.no ?? 'false');
        case 'date': {
            const start = options.period && options.periodName && parseCellDate(String(value));
            if (start) {
                const name = options.periodName!(start.date, options.period!);
                return { ...cell(name), raw: name };
            }
            return cell(formatDateCell(String(value), options.locale));
        }
        default:
            return cell(typeof value === 'object' ? JSON.stringify(value) : String(value));
    }
}
