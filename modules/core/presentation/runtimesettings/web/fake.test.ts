import { describe, expect, it } from 'vitest'
import { goDuration } from './fixtures/runtime-settings/fake'

// The fixture stores durations in Duration.String form like the server, so the screen sees the same
// canonical value back.
describe('fixture goDuration', () => {
  it('formats like time.Duration.String', () => {
    expect(goDuration('45s')).toBe('45s')
    expect(goDuration('90s')).toBe('1m30s')
    expect(goDuration('2h')).toBe('2h0m0s')
    expect(goDuration('1.5h')).toBe('1h30m0s')
    expect(goDuration('1m0.5s')).toBe('1m0.5s')
    expect(goDuration('0')).toBe('0s')
    expect(goDuration('500ms')).toBe('500ms')
    expect(goDuration('1.5ms')).toBe('1.5ms')
  })

  it('keeps the sign and sub-millisecond precision', () => {
    expect(goDuration('-2s')).toBe('-2s')
    expect(goDuration('-1h30m')).toBe('-1h30m0s')
    expect(goDuration('1us')).toBe('1µs')
    expect(goDuration('250µs')).toBe('250µs')
    expect(goDuration('7ns')).toBe('7ns')
  })
})
