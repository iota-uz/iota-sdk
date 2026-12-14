import { describe, expect, it } from 'vitest'
import {
  durationNanos, editorText, explainProblem, filterSettings, formatValue, groupSettings, groupTabs, matches, parseDraft,
  prettyDuration, readViewState, relativeTime, sameValue, translator, typedValue, writeViewState,
  type Setting, type SettingGroup,
} from './model'

const t = translator((k) => ({
  'RuntimeSettings.Screen.Bool.On': 'On',
  'RuntimeSettings.Screen.Bool.Off': 'Off',
  'RuntimeSettings.Screen.EmptyString': '(empty)',
  'RuntimeSettings.Screen.Toast.Saved': '{label} saved',
} as Record<string, string>)[k] ?? k)

function setting(over: Partial<Setting>): Setting {
  return {
    key: 'billing.min_payment', group: 'billing', group_label: 'Billing', label_key: 'x', label: 'Minimum payment',
    description: 'Payments below it are refused.', type: 'int64', value: 1000, default_value: 1000, is_overridden: false,
    can_write: true, require_reason: false, revision: 0, ...over,
  }
}

describe('translator', () => {
  it('fills parameters and falls back to the last key segment', () => {
    expect(t('Screen.Toast.Saved', { label: 'Limit' })).toBe('Limit saved')
    expect(t('Screen.Missing.Key')).toBe('Key')
  })
})

describe('durations', () => {
  it('drops the zero parts of Duration.String', () => {
    expect(prettyDuration('1h0m0s')).toBe('1h')
    expect(prettyDuration('5m0s')).toBe('5m')
    expect(prettyDuration('1h30m0s')).toBe('1h30m')
    expect(prettyDuration('0s')).toBe('0s')
    expect(prettyDuration('1.5s')).toBe('1.5s')
    expect(prettyDuration('500ms')).toBe('500ms')
    expect(prettyDuration('-2m0s')).toBe('-2m')
  })

  it('parses Go durations and rejects the rest', () => {
    expect(durationNanos('1h30m')).toBe(5400e9)
    expect(durationNanos('500ms')).toBe(5e8)
    expect(durationNanos('0')).toBe(0)
    expect(durationNanos('1.5h')).toBe(5400e9)
    expect(durationNanos('10 minutes')).toBeUndefined()
    expect(durationNanos('5')).toBeUndefined()
    expect(durationNanos('')).toBeUndefined()
  })
})

describe('formatValue', () => {
  it('formats every type for display', () => {
    expect(formatValue(setting({ unit: 'UZS' }), 1000000, 'en', t)).toBe('1,000,000 UZS')
    expect(formatValue(setting({ type: 'float64', unit: '%' }), 2.5, 'en', t)).toBe('2.5 %')
    expect(formatValue(setting({ type: 'bool' }), true, 'en', t)).toBe('On')
    expect(formatValue(setting({ type: 'bool' }), false, 'en', t)).toBe('Off')
    expect(formatValue(setting({ type: 'duration' }), '1h0m0s', 'en', t)).toBe('1h')
    expect(formatValue(setting({ type: 'enum', options: [{ value: 'payme', label: 'Payme' }] }), 'payme', 'en', t)).toBe('Payme')
    expect(formatValue(setting({ type: 'enum', options: [] }), 'gone', 'en', t)).toBe('gone')
    expect(formatValue(setting({ type: 'string' }), '', 'en', t)).toBe('(empty)')
    expect(formatValue(setting({}), null, 'en', t)).toBe('—')
  })

  it('shows an int64 beyond 2^53 with its exact digits', () => {
    expect(formatValue(setting({ unit: 'UZS' }), '9007199254740993', 'en', t)).toBe('9,007,199,254,740,993 UZS')
    expect(editorText(setting({}), '9007199254740993')).toBe('9007199254740993')
  })

  it('survives a language Intl does not know', () => {
    expect(formatValue(setting({}), 1000, 'uz-Cyrl', t)).toMatch(/1\D?000/)
  })

  it('starts an editor from the compact duration', () => {
    expect(editorText(setting({ type: 'duration' }), '5m0s')).toBe('5m')
    expect(editorText(setting({ type: 'int64' }), 42)).toBe('42')
    expect(editorText(setting({ type: 'string' }), null)).toBe('')
  })
})

describe('parseDraft', () => {
  it('sends an int64 as its exact digits', () => {
    const big = parseDraft(setting({}), '9 223 372 036 854 775 807')
    expect(big).toEqual({ ok: true, draft: { json: '9223372036854775807', value: '9223372036854775807' } })
    expect(parseDraft(setting({}), '9223372036854775808')).toEqual({ ok: false, error: 'Screen.Validation.Range' })
    expect(parseDraft(setting({}), '12.5')).toEqual({ ok: false, error: 'Screen.Validation.Integer' })
    expect(parseDraft(setting({}), '')).toEqual({ ok: false, error: 'Screen.Validation.Required' })
    expect(parseDraft(setting({}), '+7')).toEqual({ ok: true, draft: { json: '7', value: 7 } })
  })

  it('accepts a decimal comma for float64', () => {
    expect(parseDraft(setting({ type: 'float64' }), '3,75')).toEqual({ ok: true, draft: { json: '3.75', value: 3.75 } })
    expect(parseDraft(setting({ type: 'float64' }), '1e3')).toEqual({ ok: true, draft: { json: '1000', value: 1000 } })
    expect(parseDraft(setting({ type: 'float64' }), 'NaN')).toEqual({ ok: false, error: 'Screen.Validation.Number' })
    expect(parseDraft(setting({ type: 'float64' }), '1,000.5')).toEqual({ ok: false, error: 'Screen.Validation.Number' })
  })

  it('checks durations, enums, strings and booleans', () => {
    expect(parseDraft(setting({ type: 'duration' }), ' 90s ')).toEqual({ ok: true, draft: { json: '"90s"', value: '90s' } })
    expect(parseDraft(setting({ type: 'duration' }), '90')).toEqual({ ok: false, error: 'Screen.Validation.Duration' })
    const e = setting({ type: 'enum', options: [{ value: 'a', label: 'A' }] })
    expect(parseDraft(e, 'a')).toEqual({ ok: true, draft: { json: '"a"', value: 'a' } })
    expect(parseDraft(e, 'b')).toEqual({ ok: false, error: 'Screen.Validation.Option' })
    expect(parseDraft(setting({ type: 'string' }), 'say "hi"')).toEqual({ ok: true, draft: { json: '"say \\"hi\\""', value: 'say "hi"' } })
    expect(parseDraft(setting({ type: 'string' }), 'a\u0000b')).toEqual({ ok: false, error: 'Screen.Validation.Nul' })
    expect(parseDraft(setting({ type: 'bool' }), true)).toEqual({ ok: true, draft: { json: 'true', value: true } })
  })

  it('compares a large float64 read back from the API with its unchanged draft', () => {
    const f = setting({ type: 'float64' })
    const current = typedValue(f, '10000000000000000')
    expect(current).toBe(1e16)
    const p = parseDraft(f, String(current))
    expect(p.ok && sameValue(f, current, p.draft)).toBe(true)
    expect(typedValue(setting({ type: 'int64' }), '10000000000000000')).toBe('10000000000000000')
  })

  it('compares a draft with the current value by meaning', () => {
    const d = setting({ type: 'duration' })
    expect(sameValue(d, '1h0m0s', { json: '"60m"', value: '60m' })).toBe(true)
    expect(sameValue(d, '1h0m0s', { json: '"61m"', value: '61m' })).toBe(false)
    expect(sameValue(setting({}), 1000, { json: '1000', value: 1000 })).toBe(true)
    // Beyond 2^53 the digits decide: 9007199254740993 and 9007199254740992 are one Number.
    expect(sameValue(setting({}), '9007199254740993', { json: '9007199254740992', value: '9007199254740992' })).toBe(false)
    expect(sameValue(setting({}), '9007199254740993', { json: '9007199254740993', value: '9007199254740993' })).toBe(true)
    expect(sameValue(setting({ type: 'float64' }), 2.5, { json: '2.50', value: 2.5 })).toBe(true)
    expect(sameValue(setting({ type: 'string' }), 'a', { json: '"a"', value: 'a' })).toBe(true)
  })
})

describe('filtering and grouping', () => {
  const groups: SettingGroup[] = [
    { key: 'billing', label: 'Billing', order: 10, count: 2, overridden_count: 1 },
    { key: 'osago', label: 'OSAGO', order: 20, count: 1, overridden_count: 0 },
  ]
  const items = [
    setting({ key: 'billing.min_payment', is_overridden: true }),
    setting({ key: 'billing.rate', label: 'Commission rate', description: 'Agent share' }),
    setting({ key: 'osago.timeout', group: 'osago', group_label: 'OSAGO', label: 'Request timeout', description: '' }),
    setting({ key: 'misc.flag', group: 'misc', group_label: 'Misc', label: 'Flag', description: '' }),
  ]

  it('searches key, label, description and group', () => {
    expect(matches(items[1]!, 'AGENT')).toBe(true)
    expect(matches(items[0]!, 'min_pay')).toBe(true)
    expect(matches(items[2]!, 'osago')).toBe(true)
    expect(matches(items[2]!, 'billing')).toBe(false)
  })

  it('filters by group, source and query', () => {
    expect(filterSettings(items, { group: 'billing', query: '', source: 'all' })).toHaveLength(2)
    expect(filterSettings(items, { group: '', query: '', source: 'overridden' }).map((s) => s.key)).toEqual(['billing.min_payment'])
    expect(filterSettings(items, { group: '', query: 'timeout', source: 'all' }).map((s) => s.key)).toEqual(['osago.timeout'])
  })

  it('keeps the API group order, appends unknown groups and recounts', () => {
    const sections = groupSettings(groups, items, items.map((s) => s.key === 'billing.rate' ? { ...s, is_overridden: true } : s))
    expect(sections.map((s) => s.group.key)).toEqual(['billing', 'osago', 'misc'])
    expect(sections[0]!.group.overridden_count).toBe(2)
    expect(sections[2]!.group.label).toBe('Misc')
    expect(groupSettings(groups, [items[2]!], items).map((s) => s.group.key)).toEqual(['osago'])
  })

  it('builds the group tabs: «all» first, API order, counts under the search and source filter', () => {
    const tab = (key: string, label: string, count: number) => ({ key, label, count })
    expect(groupTabs(groups, items, { query: '', source: 'all' }, 'All groups')).toEqual([
      tab('', 'All groups', 4), tab('billing', 'Billing', 2), tab('osago', 'OSAGO', 1), tab('misc', 'Misc', 1),
    ])
    // A group without matches keeps its tab with 0: the tabs do not jump while the user types.
    expect(groupTabs(groups, items, { query: 'timeout', source: 'all' }, 'All').map((x) => [x.key, x.count])).toEqual([
      ['', 1], ['billing', 0], ['osago', 1], ['misc', 0],
    ])
    expect(groupTabs(groups, items, { query: '', source: 'overridden' }, 'All').map((x) => [x.key, x.count])).toEqual([
      ['', 1], ['billing', 1], ['osago', 0], ['misc', 0],
    ])
    // A group the API lists without a readable setting has no tab.
    expect(groupTabs([...groups, { key: 'empty', label: 'Empty', order: 5, count: 0, overridden_count: 0 }], items, { query: '', source: 'all' }, 'All')
      .map((x) => x.key)).toEqual(['', 'billing', 'osago', 'misc'])
  })
})

describe('view state in the URL', () => {
  it('reads a deep link', () => {
    expect(readViewState('?group=osago')).toEqual({ group: 'osago', query: '', source: 'all' })
    expect(readViewState('?q=rate&overridden=1')).toEqual({ group: '', query: 'rate', source: 'overridden' })
    expect(readViewState('')).toEqual({ group: '', query: '', source: 'all' })
  })

  it('writes the state and keeps other parameters', () => {
    expect(writeViewState('?tab=x', { group: 'osago', query: 'a b', source: 'overridden' })).toBe('?tab=x&group=osago&q=a+b&overridden=1')
    expect(writeViewState('?group=osago&q=x&overridden=1', { group: '', query: ' ', source: 'all' })).toBe('')
  })
})

describe('explainProblem', () => {
  const tt = translator((k) => k)
  it('keeps the server message of a validation failure', () => {
    const e = explainProblem(400, { detail: 'x', reason: 'validation_failed', fields: [{ field: 'value', message: 'must be between 0 and 100' }] }, tt)
    expect(e).toEqual({ kind: 'value', message: 'must be between 0 and 100' })
  })
  it('classifies reason, conflict, permission and network failures', () => {
    expect(explainProblem(400, { reason: 'reason_required', fields: [{ field: 'reason', message: 'x' }] }, tt).kind).toBe('reason')
    expect(explainProblem(409, { reason: 'revision_conflict' }, tt).kind).toBe('conflict')
    expect(explainProblem(403, undefined, tt).kind).toBe('forbidden')
    expect(explainProblem(404, undefined, tt).kind).toBe('not_found')
    expect(explainProblem(0, undefined, tt).kind).toBe('network')
    expect(explainProblem(500, undefined, tt).kind).toBe('unknown')
  })
})

describe('relativeTime', () => {
  it('says how long ago', () => {
    const now = Date.parse('2026-12-01T12:00:00Z')
    expect(relativeTime('2026-12-01T10:00:00Z', 'en', now)).toBe('2 hours ago')
    expect(relativeTime('2026-12-01T11:59:50Z', 'en', now)).toBe('now')
    expect(relativeTime('not a date', 'en', now)).toBe('')
  })
})
