/** Locale-aware display formatting shared by chat components. */
const INTL_LOCALES: Record<string, string> = { en: 'en-GB', ru: 'ru-RU', uz: 'uz-UZ', oz: 'uz-Cyrl-UZ', 'uz-cyrl': 'uz-Cyrl-UZ' };
export function intlLocale(locale?: string): string {
    const key = (locale ?? '').toLowerCase();
    return INTL_LOCALES[key] ?? (key || 'en-GB');
}
const isEnglish = (locale?: string) => intlLocale(locale).startsWith('en');
const isCyrillic = (locale?: string) => /^(ru|uz-Cyrl)/.test(intlLocale(locale));
/** Grouping by spaces and a decimal comma for ru/uz; the usual comma and point for English. */
export function formatNumber(value: number, locale?: string, options: Intl.NumberFormatOptions = {}): string {
    const base = isEnglish(locale) ? 'en-GB' : 'ru-RU';
    return new Intl.NumberFormat(base, { maximumFractionDigits: 2, ...options }).format(value);
}
const pad = (value: number) => String(value).padStart(2, '0');
const MONTHS_EN = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
export function formatDate(date: Date, locale?: string): string {
    return isEnglish(locale)
        ? `${date.getDate()} ${MONTHS_EN[date.getMonth()]} ${date.getFullYear()}`
        : `${pad(date.getDate())}.${pad(date.getMonth() + 1)}.${date.getFullYear()}`;
}
export function formatTime(date: Date): string {
    return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}
export function formatDateTime(date: string | Date, locale?: string): string {
    const value = new Date(date);
    return Number.isNaN(value.getTime()) ? '' : `${formatDate(value, locale)} ${formatTime(value)}`;
}
export function formatDuration(ms: number, locale?: string): string {
    const seconds = formatNumber(ms / 1000, locale, { maximumFractionDigits: 1, minimumFractionDigits: ms < 10000 ? 1 : 0 });
    return `${seconds} ${isCyrillic(locale) ? 'с' : 's'}`;
}
export function formatBytes(bytes: number, locale?: string): string {
    const units = isCyrillic(locale) ? ['Б', 'КБ', 'МБ', 'ГБ'] : ['B', 'KB', 'MB', 'GB'];
    let value = bytes;
    let unit = 0;
    while (value >= 1024 && unit < units.length - 1) {
        value /= 1024;
        unit += 1;
    }
    return `${formatNumber(value, locale, { maximumFractionDigits: unit > 1 ? 1 : 0 })} ${units[unit]}`;
}
