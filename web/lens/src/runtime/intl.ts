/**
 * `Intl`, with the locale data a browser may lack.
 *
 * Chromium lists Uzbek among its supported locales and ships no data for it:
 * numbers come out as «403,200,000.50», a billion as «1.2G» and December as
 * «2026 M12». Node carries the full CLDR, so no unit test sees it. Everything
 * the runtime formats goes through here; where the engine knows the locale it
 * answers itself, and where it does not, Uzbek is written from the nearest
 * notation the engine does have, with Uzbek words put in.
 */

export interface NumberFormatter {
  format: (value: number) => string
  formatToParts: (value: number) => Intl.NumberFormatPart[]
}

export interface DateFormatter {
  format: (value: Date | number) => string
}

const noBreakSpace = '\u00A0'

/**
 * Granite's code for Cyrillic Uzbek is `oz`, which no Intl implementation
 * knows; it is an alias of `uz-Cyrl` for every locale-data purpose.
 */
export function canonicalLocale(locale: string | undefined): string | undefined {
  const trimmed = locale?.trim()
  if (!trimmed) return undefined
  return /^oz\b/i.test(trimmed) ? 'uz-Cyrl' : trimmed
}

const isCyrillicUzbek = (locale: string | undefined): boolean => /^uz-cyrl\b/i.test(locale ?? '')
const isLatinUzbek = (locale: string | undefined): boolean => /^uz\b/i.test(locale ?? '') && !isCyrillicUzbek(locale)

let latinUzbekMissing: boolean | undefined

/** Whether this engine only claims to know Latin Uzbek. Asked once: engines do not learn. */
function lacks(locale: string | undefined): boolean {
  if (!isLatinUzbek(locale)) return false
  latinUzbekMissing ??= !new Intl.NumberFormat('uz', { notation: 'compact' }).format(1e9).includes('mlrd')
  return latinUzbekMissing
}

// Russian groups, separates and abbreviates exactly as Uzbek does; only the
// words differ, and the space Uzbek does not put before a percent sign.
const uzbekMagnitudes: Readonly<Record<string, string>> = { 'тыс.': 'ming', млн: 'mln', млрд: 'mlrd', трлн: 'trln' }

function uzbekNumberParts(parts: Intl.NumberFormatPart[]): Intl.NumberFormatPart[] {
  return parts.flatMap((part, index) => {
    if (part.type === 'compact') return [{ ...part, value: uzbekMagnitudes[part.value] ?? part.value }]
    if (part.type === 'literal' && parts[index + 1]?.value === '%') return []
    return [part]
  })
}

/** CLDR glues the Cyrillic Uzbek magnitude to its number: «8,29млн». A word stands apart from a figure. */
function spacedMagnitude(parts: Intl.NumberFormatPart[]): Intl.NumberFormatPart[] {
  return parts.flatMap((part, index) => part.type === 'compact' && index > 0 && parts[index - 1]!.type !== 'literal'
    ? [{ type: 'literal' as const, value: noBreakSpace }, part]
    : [part])
}

export function numberFormat(locale: string | undefined, options?: Intl.NumberFormatOptions): NumberFormatter {
  const canonical = canonicalLocale(locale)
  const rewrite = lacks(canonical) ? uzbekNumberParts : isCyrillicUzbek(canonical) ? spacedMagnitude : undefined
  if (!rewrite) return new Intl.NumberFormat(canonical, options)
  const base = new Intl.NumberFormat(lacks(canonical) ? 'ru' : canonical, options)
  const formatToParts = (value: number) => rewrite(base.formatToParts(value))
  return { formatToParts, format: (value) => formatToParts(value).map((part) => part.value).join('') }
}

const uzbekMonths = ['Yanvar', 'Fevral', 'Mart', 'Aprel', 'May', 'Iyun', 'Iyul', 'Avgust', 'Sentabr', 'Oktabr', 'Noyabr', 'Dekabr']
const uzbekMonthsShort = ['Yan', 'Fev', 'Mar', 'Apr', 'May', 'Iyn', 'Iyl', 'Avg', 'Sen', 'Okt', 'Noy', 'Dek']
const uzbekWeekdays = ['Yakshanba', 'Dushanba', 'Seshanba', 'Chorshanba', 'Payshanba', 'Juma', 'Shanba']
const uzbekWeekdaysShort = ['Yak', 'Dush', 'Sesh', 'Chor', 'Pay', 'Jum', 'Shan']
const englishMonths = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const englishWeekdays = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']

/** The Uzbek name for an English one, long for long; a numeric month stays a number. */
function translated(value: string, english: readonly string[], short: readonly string[], long: readonly string[]): string {
  const index = english.indexOf(value.slice(0, 3))
  if (index < 0) return value
  return (value.length > 4 ? long : short)[index]!
}

/** The date in the engine's day-month-year order with Uzbek names: «26 Dek 2026, 16:36». */
export function dateFormat(locale: string | undefined, options?: Intl.DateTimeFormatOptions): DateFormatter {
  const canonical = canonicalLocale(locale)
  if (!lacks(canonical)) return new Intl.DateTimeFormat(canonical, options)
  const base = new Intl.DateTimeFormat('en-GB', options)
  // «May» is as long short as it is long, so the option decides where the text cannot.
  const longMonth = options?.month === 'long' || options?.dateStyle === 'long' || options?.dateStyle === 'full'
  return {
    format: (value) => base.formatToParts(value).map((part) => {
      if (part.type === 'month') return translated(part.value, englishMonths, longMonth ? uzbekMonths : uzbekMonthsShort, uzbekMonths)
      if (part.type === 'weekday') return translated(part.value, englishWeekdays, uzbekWeekdaysShort, uzbekWeekdays)
      return part.value
    }).join(''),
  }
}

type RelativeUnit = 'second' | 'minute' | 'hour' | 'day'

const uzbekUnits: Readonly<Record<RelativeUnit, string>> = { second: 'soniya', minute: 'daqiqa', hour: 'soat', day: 'kun' }

/** «3 soat oldin», in the short form a control label has room for. */
export function relativeTimeText(locale: string | undefined, value: number, unit: RelativeUnit): string {
  const canonical = canonicalLocale(locale)
  if (!lacks(canonical)) {
    return new Intl.RelativeTimeFormat(canonical, { numeric: 'auto', style: 'short' }).format(value, unit)
  }
  if (value === 0) return unit === 'day' ? 'bugun' : 'hozir'
  if (unit === 'day' && value === -1) return 'kecha'
  if (unit === 'day' && value === 1) return 'ertaga'
  return `${Math.abs(value)} ${uzbekUnits[unit]}${value < 0 ? ' oldin' : 'dan keyin'}`
}
