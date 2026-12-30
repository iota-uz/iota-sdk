import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { absoluteTime, shortTime } from './util'

// The host's display zone (EditorProps.timeZone) wins over the browser's: a browser in UTC shows
// Tashkent's wall clock, past midnight on the next day.
describe('run timestamps in a display time zone', () => {
  const at = '2026-12-14T21:10:00Z'
  let tz: string | undefined
  beforeAll(() => { tz = process.env.TZ; process.env.TZ = 'UTC' })
  afterAll(() => { if (tz === undefined) delete process.env.TZ; else process.env.TZ = tz })

  it('shows the configured zone', () => {
    expect(new Date(at).getTimezoneOffset()).toBe(0)
    expect(shortTime(at, 'ru', 'Asia/Tashkent')).toBe('02:10:00')
    // The day and the wall clock, not the locale's punctuation: the zone moves both past midnight.
    const ru = absoluteTime(at, 'ru', 'Asia/Tashkent')
    expect(ru).toMatch(/\b15\b/)
    expect(ru).toContain('2026')
    expect(ru).toContain('02:10:00')
    const en = absoluteTime(at, 'en', 'Asia/Tashkent')
    expect(en).toMatch(/\b15\b/)
    expect(en).toMatch(/\b2:10:00\b/)
  })

  it('keeps the browser zone without one, or with one the browser does not know', () => {
    expect(shortTime(at, 'ru')).toBe('21:10:00')
    expect(shortTime(at, 'ru', '')).toBe('21:10:00')
    expect(shortTime(at, 'ru', 'Mars/Olympus')).toBe('21:10:00')
    const local = absoluteTime(at, 'en')
    expect(local).toMatch(/\b14\b/)
    expect(local).toMatch(/\b9:10:00\b/)
  })

  it('shows nothing for a timestamp that is not one', () => {
    expect(absoluteTime('invalid', 'en', 'Asia/Tashkent')).toBe('')
    expect(shortTime('', 'en', 'Asia/Tashkent')).toBe('')
  })
})
