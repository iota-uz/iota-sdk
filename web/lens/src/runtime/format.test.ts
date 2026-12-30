import { describe, expect, it } from 'vitest'
import type { FieldFormat } from '../contract'
import { clampedDeltaPercent, formatAxis, formatFieldValue, formatFieldValueAtReference, formatFieldValueExact } from './format'

describe('formatFieldValue', () => {
  it.each<{ name: string; value: unknown; field?: FieldFormat; expected: string }>([
    { name: 'default number', value: 1234.5, expected: '1,234.5' },
    { name: 'precision', value: 12.345, field: { kind: 'number', minorUnits: false, precision: 2 }, expected: '12.35' },
    { name: 'major-unit money', value: 123.45, field: { kind: 'money', currency: 'USD', minorUnits: false, precision: 2 }, expected: '$123.45' },
    { name: 'minor-unit money', value: 12345, field: { kind: 'money', currency: 'USD', minorUnits: true, precision: 2 }, expected: '$123.45' },
    { name: 'minor-unit scale ignores display precision', value: 12345, field: { kind: 'money', currency: 'USD', minorUnits: true, precision: 0 }, expected: '$123' },
    { name: 'percent is already percentage points', value: 7.5, field: { kind: 'percent', minorUnits: false, precision: 1 }, expected: '7.5%' },
    { name: 'Go date layout', value: '2026-07-19T09:30:00Z', field: { kind: 'date', minorUnits: false, layout: '02 Jan 2006 15:04' }, expected: '19 Jul 2026 09:30' },
    { name: 'string', value: 'ready', field: { kind: 'string', minorUnits: false }, expected: 'ready' },
    { name: 'null', value: null, field: { kind: 'string', minorUnits: false }, expected: '—' },
  ])('$name', ({ value, field, expected }) => {
    expect(formatFieldValue(value, field, 'en-US')).toBe(expected)
  })

  it.each(['UZS', 'JPY', 'KWD'])('always scales %s minor units by 100', (currency) => {
    const value = 1_234_567
    const expected = new Intl.NumberFormat('en-US', { style: 'currency', currency }).format(value / 100)
    const digits = (formatted: string) => formatted.replace(/\D/g, '')

    expect(digits(formatFieldValue(value, { kind: 'money', currency, minorUnits: true }, 'en-US')))
      .toBe(digits(expected))
  })
})

describe('formatAxis', () => {
  it('renders large money values with compact notation and no currency suffix', () => {
    const expected = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 }).format(1_200_000_000)
    const value = formatAxis(1_200_000_000, { kind: 'money', currency: 'USD', minorUnits: false }, 'en-US')
    expect(value).toBe(expected)
    expect(value).not.toContain('USD')
    expect(value).not.toContain('$')
  })

  it('scales minor-unit money before compacting', () => {
    const expected = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 }).format(12_000_000)
    const value = formatAxis(1_200_000_000, { kind: 'money', currency: 'UZS', minorUnits: true }, 'en-US')
    expect(value).toBe(expected)
    expect(value).not.toContain('UZS')
  })

  it('is locale-aware for compact money', () => {
    const value = formatAxis(1_200_000_000, { kind: 'money', currency: 'UZS', minorUnits: false }, 'ru-RU')
    expect(value).toContain('млрд')
    expect(value).not.toContain('UZS')
  })

  it('compacts plain numbers', () => {
    expect(formatAxis(1_500_000, { kind: 'number', minorUnits: false }, 'en-US')).toBe('1.5M')
  })

  it('delegates non-numeric formats to formatFieldValue', () => {
    const field: FieldFormat = { kind: 'date', minorUnits: false, layout: '2006-01-02' }
    expect(formatAxis('2026-07-20T00:00:00Z', field, 'en-US')).toBe(formatFieldValue('2026-07-20T00:00:00Z', field, 'en-US'))
  })
})

describe('compact formatting', () => {
  it.each([
    { locale: 'ru-RU', expected: '9.36 млрд' },
    { locale: 'uz-UZ', expected: '9.36 mlrd' },
    { locale: 'en-US', expected: '9.36B' },
  ])('takes magnitude words from $locale CLDR data with a pinned decimal separator', ({ locale, expected }) => {
    const field: FieldFormat = { kind: 'number', minorUnits: false, precision: 2, compact: true, decimalSeparator: '.' }
    expect(formatFieldValue(9_364_442_607, field, locale)).toBe(expected)
  })

  it('follows the locale separator when none is pinned', () => {
    const field: FieldFormat = { kind: 'number', minorUnits: false, precision: 2, compact: true }
    expect(formatFieldValue(9_364_442_607, field, 'ru-RU').replace(/\u00A0/g, ' ')).toBe('9,36 млрд')
  })

  it('appends the currency code to compact money instead of a symbol', () => {
    const field: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true, decimalSeparator: '.',
    }
    expect(formatFieldValue(230_310_000_000, field, 'ru-RU')).toBe(`230.31 млрд\u00A0UZS`)
  })

  it('prints compact money with the pinned grapheme too, so one board has one currency format', () => {
    const field: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true, symbol: 'so’m', decimalSeparator: '.',
    }
    expect(formatFieldValue(230_310_000_000, field, 'ru-RU')).toBe(`230.31 млрд\u00A0so’m`)
  })

  it('renders the pinned currency grapheme instead of the ISO code', () => {
    const field: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, symbol: 'so’m', decimalSeparator: '.',
    }
    expect(formatFieldValue(66_856_663_843.68, field, 'ru-RU')).toBe(`66 856 663 843.68\u00A0so’m`)
  })

  it('scales minor units before compacting', () => {
    const field: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: true, precision: 2, compact: true, decimalSeparator: '.',
    }
    expect(formatFieldValue(150_530_000_00, field, 'ru-RU')).toBe(`150.53 млн\u00A0UZS`)
  })

  it('pins the separator for percents too', () => {
    const field: FieldFormat = { kind: 'percent', minorUnits: false, precision: 1, decimalSeparator: '.' }
    expect(formatFieldValue(47.14, field, 'ru-RU')).toBe('47.1%')
  })
})

describe('one minus glyph', () => {
  // en-US emits U+002D and ru-RU emits U+2212 for the same number. A dashboard
  // that renders both prints two different operators for one meaning.
  it('writes U+2212 for every negative numeral, whatever the locale emits', () => {
    const money: FieldFormat = { kind: 'money', currency: 'UZS', minorUnits: false, precision: 0, symbol: 'so’m' }
    const number: FieldFormat = { kind: 'number', minorUnits: false, precision: 1 }
    const percent: FieldFormat = { kind: 'percent', minorUnits: false, precision: 1 }
    for (const locale of ['en-US', 'ru-RU', 'uz-UZ']) {
      expect(formatFieldValue(-1_250, money, locale)).toContain('−')
      expect(formatFieldValue(-1_250, money, locale)).not.toContain('-')
      expect(formatFieldValue(-12.5, number, locale)).toContain('−')
      expect(formatFieldValue(-12.5, number, locale)).not.toContain('-')
      expect(formatFieldValue(-12.5, percent, locale)).toContain('−')
      expect(formatFieldValue(-12.5, percent, locale)).not.toContain('-')
      expect(formatFieldValue(-1_250, undefined, locale)).not.toContain('-')
      expect(formatAxis(-1_250_000, { kind: 'number', minorUnits: false }, locale)).not.toContain('-')
    }
  })

  it('keeps the typographic minus even when the document pins the separator', () => {
    // Separator pinning buys server parity for notation; the sign is typography.
    const field: FieldFormat = { kind: 'number', minorUnits: false, precision: 1, decimalSeparator: '.' }
    expect(formatFieldValue(-12.5, field, 'ru-RU')).toBe('−12.5')
  })
})

describe('percent spacing follows the reader, not the call site', () => {
  it('spaces the sign the way the locale writes it', () => {
    const field: FieldFormat = { kind: 'percent', minorUnits: false, precision: 1 }
    expect(formatFieldValue(32.2, field, 'en-US')).toBe('32.2%')
    // ru-RU (CLDR) puts a no-break space before the sign.
    expect(formatFieldValue(32.2, field, 'ru-RU')).toBe('32,2 %')
  })

  it('drops the space only where the document asked to match the server', () => {
    const field: FieldFormat = { kind: 'percent', minorUnits: false, precision: 1, decimalSeparator: '.' }
    expect(formatFieldValue(32.2, field, 'ru-RU')).toBe('32.2%')
  })
})

describe('compact floor', () => {
  const field: FieldFormat = {
    kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true, decimalSeparator: '.',
  }

  it('renders values below 100 000 as the exact grouped integer', () => {
    expect(formatFieldValue(12_500, field, 'ru-RU')).toBe(`12 500\u00A0UZS`)
    expect(formatFieldValue(12_500, field, 'en-US')).toBe(`12,500\u00A0UZS`)
    expect(formatFieldValue(-72_400.6, field, 'ru-RU')).toBe(`−72 401\u00A0UZS`)
  })

  it('keeps compact notation from 100 000 upwards', () => {
    expect(formatFieldValue(125_000, field, 'ru-RU')).toBe(`125.00 тыс.\u00A0UZS`)
  })
})

describe('localized currency labels', () => {
  it.each([
    ['ru', 'сум'],
    ['uz', "so'm"],
    ['uz-Cyrl', 'сум'],
    ['en', 'UZS'],
  ])('uses the document symbol in exact and compact %s formats', (locale, symbol) => {
    const field: FieldFormat = { kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, symbol }
    const compact: FieldFormat = { ...field, compact: true }
    expect(formatFieldValue(1_234_567.89, field, locale)).toMatch(new RegExp(`\\s${symbol}$`))
    expect(formatFieldValue(11_300_000_000, compact, locale)).toMatch(new RegExp(`\\s${symbol}$`))
    expect(formatFieldValue(0, compact, locale)).toBe(`0\u00A0${symbol}`)
  })

  it('keeps the localized symbol in Russian parity output and chart tooltips', () => {
    const field: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true, symbol: 'сум',
    }
    const parity = { ...field, decimalSeparator: '.' }
    expect(formatFieldValue(1_234_567.89, { ...field, compact: false }, 'ru')).toBe('1\u00A0234\u00A0567,89\u00A0сум')
    expect(formatFieldValue(11_300_000_000, field, 'ru')).toBe('11,30\u00A0млрд\u00A0сум')
    expect(formatFieldValue(11_300_000_000, parity, 'ru')).toBe('11.30 млрд\u00A0сум')
    expect(formatFieldValueExact(11_300_000_000, parity, 'ru')).toBe('11 300 000 000\u00A0сум')
    expect(formatFieldValueAtReference(11_300_000_000, 11_300_000_000, parity, 'ru')).toBe('11.30\u00A0млрд\u00A0сум')
  })
})

describe('formatFieldValueExact', () => {
  it('returns the full grouped value for a compact money field', () => {
    const field: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true, decimalSeparator: '.',
    }
    expect(formatFieldValueExact(66_064_767_693.59, field, 'ru-RU')).toBe(`66 064 767 694\u00A0UZS`)
    expect(formatFieldValueExact(66_064_767_693.59, field, 'en-US')).toBe(`66,064,767,694\u00A0UZS`)
  })

  it('returns undefined when nothing was abbreviated away', () => {
    const compact: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true, decimalSeparator: '.',
    }
    expect(formatFieldValueExact(12_500, compact, 'ru-RU')).toBeUndefined()
    const plain: FieldFormat = { kind: 'money', currency: 'UZS', minorUnits: false, precision: 2 }
    expect(formatFieldValueExact(66_064_767_693.59, plain, 'ru-RU')).toBeUndefined()
    expect(formatFieldValueExact('n/a', compact, 'ru-RU')).toBeUndefined()
  })
})

describe('formatFieldValueAtReference', () => {
  it('uses one magnitude across a mixed tooltip group', () => {
    const field: FieldFormat = { kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true, decimalSeparator: '.' }
    expect([
      formatFieldValueAtReference(30_000_000, 30_000_000, field, 'ru-RU'),
      formatFieldValueAtReference(3_000_000, 30_000_000, field, 'ru-RU'),
      formatFieldValueAtReference(90_000, 30_000_000, field, 'ru-RU'),
    ]).toEqual([`30.00\u00A0млн\u00A0UZS`, `3.00\u00A0млн\u00A0UZS`, `0.09\u00A0млн\u00A0UZS`])
  })

  // Whether the magnitude is glued to its mantissa is the locale's call: en
  // writes «9.36B», ru writes «9,36 млрд». Inserting a space en never has made
  // this formatter disagree with every other cell in the same document.
  it('glues the magnitude the way the locale does', () => {
    const field: FieldFormat = { kind: 'number', minorUnits: false, precision: 2, compact: true, decimalSeparator: '.' }
    expect(formatFieldValueAtReference(9_360_000_000, 9_360_000_000, field, 'en-US')).toBe('9.36B')
    expect(formatFieldValueAtReference(9_360_000_000, 9_360_000_000, field, 'ru-RU')).toBe('9.36\u00A0млрд')
  })
})

describe('clampedDeltaPercent', () => {
  it('clamps beyond ±999.9%', () => {
    expect(clampedDeltaPercent(13_417.3, 'en')).toBe('>+999%')
    expect(clampedDeltaPercent(-4_641.5, 'en')).toBe('<−999%')
    expect(clampedDeltaPercent(13_417.3, 'ru')).toContain('999')
  })

  it('passes displayable values through', () => {
    expect(clampedDeltaPercent(999.9)).toBeUndefined()
    expect(clampedDeltaPercent(-999.9)).toBeUndefined()
    expect(clampedDeltaPercent(42.1)).toBeUndefined()
  })
})

describe('zero precision is a value, not an absence', () => {
  it('renders whole units for a symbol-money field asking for precision 0', () => {
    const field: FieldFormat = {
      kind: 'money', currency: 'UZS', minorUnits: false, precision: 0, symbol: 'so’m', decimalSeparator: '.',
    }
    // Dropping the 0 leaves Intl at its default fraction digits, which is how
    // "51 522 007 533,993 so’m" reached a headline that asked for whole units.
    expect(formatFieldValue(51_522_007_533.993, field, 'ru')).toBe(`51 522 007 534\u00A0so’m`)
  })

  it('keeps whole units for plain numbers and percentages', () => {
    expect(formatFieldValue(12.345, { kind: 'number', minorUnits: false, precision: 0 }, 'en-US')).toBe('12')
    expect(formatFieldValue(47.06, { kind: 'percent', minorUnits: false, precision: 0 }, 'en-US')).toBe('47%')
  })
})
