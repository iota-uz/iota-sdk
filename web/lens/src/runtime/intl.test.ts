import { afterEach, describe, expect, it, vi } from 'vitest'
import { numberFormat } from './intl'

// Chromium's answer for a locale it lists and has no data for: the root's
// notation. Node has the data, which is what makes it the reference here.
const native = { number: Intl.NumberFormat, date: Intl.DateTimeFormat, relative: Intl.RelativeTimeFormat }

async function withoutUzbek() {
  vi.resetModules()
  const rootFor = (locale?: Intl.LocalesArgument) => (/^uz(?!-Cyrl)/.test(String(locale)) ? 'en' : locale)
  vi.stubGlobal('Intl', {
    ...Object.fromEntries(Object.getOwnPropertyNames(Intl).map((key) => [key, Intl[key as keyof typeof Intl]])),
    NumberFormat: function NumberFormat(locale?: Intl.LocalesArgument, options?: Intl.NumberFormatOptions) {
      return new native.number(rootFor(locale), options)
    },
  })
  return import('./intl')
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.resetModules()
})

const plain = (text: string) => text.replace(/[\u00A0\u202F]/g, ' ')

describe('Uzbek without the engine\'s data', () => {
  it('writes numbers exactly as an engine that has the data', async () => {
    const intl = await withoutUzbek()
    for (const options of [
      { minimumFractionDigits: 2, maximumFractionDigits: 2 },
      { notation: 'compact', maximumFractionDigits: 2 },
      { style: 'unit', unit: 'percent', unitDisplay: 'narrow', maximumFractionDigits: 1 },
      { style: 'percent', maximumFractionDigits: 1 },
      { style: 'currency', currency: 'UZS' },
      { style: 'currency', currency: 'USD' },
      { style: 'currency', currency: 'EUR' },
      { style: 'currency', currency: 'USD', currencyDisplay: 'code' },
    ] as Intl.NumberFormatOptions[]) {
      for (const value of [0, 0.5, -12.5, 1_500, 8_290_000, 403_200_000, 1_200_000_000, 3_000_000_000_000]) {
        expect(plain(intl.numberFormat('uz', options).format(value))).toBe(plain(new native.number('uz', options).format(value)))
      }
    }
  })

  it('names every month and weekday', async () => {
    const intl = await withoutUzbek()
    for (const width of ['short', 'long'] as const) {
      for (let index = 0; index < 12; index += 1) {
        const date = new Date(Date.UTC(2026, index, index + 1))
        for (const options of [{ month: width, timeZone: 'UTC' }, { weekday: width, timeZone: 'UTC' }] as const) {
          expect(intl.dateFormat('uz', options).format(date).toLowerCase())
            .toBe(new native.date('uz', options).format(date).toLowerCase())
        }
      }
    }
    expect(intl.dateFormat('uz', { month: 'short', year: 'numeric', timeZone: 'UTC' }).format(new Date('2026-12-26'))).toBe('Dek 2026')
  })

  it('joins a date and a time without an English word, and keeps the requested digits and calendar', async () => {
    const intl = await withoutUzbek()
    const at = new Date('2026-12-26T16:36:00Z')
    expect(intl.dateFormat('uz', { dateStyle: 'long', timeStyle: 'short', timeZone: 'UTC' }).format(at)).toBe('26 Dekabr 2026, 16:36')
    expect(intl.numberFormat('uz-u-nu-arab').format(7)).toBe('٧')
    expect(intl.dateFormat('uz-u-ca-islamic-umalqura', { year: 'numeric', timeZone: 'UTC' }).format(at)).toContain('1448')
  })

  it('says how long ago in Uzbek', async () => {
    const intl = await withoutUzbek()
    const reference = new native.relative('uz', { numeric: 'auto', style: 'short' })
    for (const unit of ['second', 'minute', 'hour', 'day'] as const) {
      for (const value of [-45, -3, -1, 3]) expect(intl.relativeTimeText('uz', value, unit)).toBe(reference.format(value, unit))
    }
  })
})

it('keeps a Cyrillic Uzbek magnitude apart from its number, under either code', () => {
  for (const locale of ['uz-Cyrl', 'oz']) {
    expect(plain(numberFormat(locale, { notation: 'compact', maximumFractionDigits: 2 }).format(8_290_000))).toBe('8,29 млн')
  }
})
