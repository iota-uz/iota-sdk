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
    expect(absoluteTime(at, 'ru', 'Asia/Tashkent')).toMatch(/^15 дек\. 2026 г\., 02:10:00$/)
    expect(absoluteTime(at, 'en', 'Asia/Tashkent')).toBe('Dec 15, 2026, 2:10:00 AM')
  })

  it('keeps the browser zone without one, or with one the browser does not know', () => {
    expect(shortTime(at, 'ru')).toBe('21:10:00')
    expect(shortTime(at, 'ru', '')).toBe('21:10:00')
    expect(shortTime(at, 'ru', 'Mars/Olympus')).toBe('21:10:00')
    expect(absoluteTime(at, 'en')).toBe('Dec 14, 2026, 9:10:00 PM')
  })

  it('shows nothing for a timestamp that is not one', () => {
    expect(absoluteTime('invalid', 'en', 'Asia/Tashkent')).toBe('')
    expect(shortTime('', 'en', 'Asia/Tashkent')).toBe('')
  })
})
