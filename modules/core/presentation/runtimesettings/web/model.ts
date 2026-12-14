// The model of the runtime settings screen: the wire types of the HTTP JSON API
// (controllers.RuntimeSettingsAPIController), value formatting and parsing per setting type, filtering,
// grouping and the URL state. Nothing here touches the DOM, so it is unit tested on its own.

export type ValueType = 'bool' | 'int64' | 'float64' | 'duration' | 'string' | 'enum'
export type SettingValue = boolean | number | string | null

export interface SettingOption { value: string; label_key?: string; label: string }

export interface SettingGroup {
  key: string
  label_key?: string
  label: string
  order: number
  count: number
  overridden_count: number
}

/** One setting as GET /api/settings/runtime lists it (RuntimeSettingResponse). */
export interface Setting {
  key: string
  group: string
  group_label_key?: string
  group_label: string
  label_key: string
  label: string
  description_key?: string
  description: string
  unit?: string
  type: ValueType
  options?: SettingOption[]
  value: SettingValue
  default_value: SettingValue
  is_overridden: boolean
  can_write: boolean
  require_reason: boolean
  revision: number
  updated_by?: number
  updated_by_name?: string
  updated_at?: string
}

export interface SettingsList { groups: SettingGroup[]; items: Setting[] }

export type HistoryAction = 'set' | 'reset'

export interface HistoryItem {
  id: number
  key: string
  action: HistoryAction
  old_value: SettingValue
  new_value: SettingValue
  reason: string
  changed_by?: number
  changed_by_name: string
  changed_at: string
}

export interface HistoryPage { key: string; items: HistoryItem[]; total: number; limit: number; offset: number; has_more: boolean }

/** The problem document the API answers an error with (serrorhttp.Problem). */
export interface Problem {
  status?: number
  detail?: string
  code?: string
  reason?: string
  fields?: Array<{ field: string; reason?: string; message: string }>
}

// ---------------------------------------------------------------------------------------------------
// Messages

/** The namespace of the screen's strings in the core locale files. */
export const MESSAGE_PREFIX = 'RuntimeSettings.'

export type Translator = (key: string, params?: Record<string, string | number>) => string

/**
 * translator reads RuntimeSettings.<key> through the host's message lookup and fills {name} parameters.
 * A missing message falls back to the key's last segment, never to an empty string.
 */
export function translator(raw: (key: string) => string): Translator {
  return (key, params) => {
    const full = MESSAGE_PREFIX + key
    let text = raw(full)
    if (!text || text === full) text = key.slice(key.lastIndexOf('.') + 1)
    if (params) for (const [k, v] of Object.entries(params)) text = text.split(`{${k}}`).join(String(v))
    return text
  }
}

// ---------------------------------------------------------------------------------------------------
// Values

type TypedSetting = Pick<Setting, 'type' | 'unit' | 'options'>

const INT64_MAX = 9223372036854775807n
const INT64_MIN = -9223372036854775808n

function numberLocale(lang: string): string {
  // uz-Cyrl has no number data in every engine: the digits are the same as uz.
  return lang === 'uz-Cyrl' ? 'uz' : lang || 'en'
}

/** formatNumber groups digits for the user's language; an unsupported language falls back to en. */
export function formatNumber(value: number | bigint, lang: string): string {
  try {
    return new Intl.NumberFormat(numberLocale(lang), { maximumFractionDigits: 10 }).format(value)
  } catch {
    return String(value)
  }
}

/**
 * typedValue undoes the exact-digit reading for a setting that is not int64: Go writes a large float64
 * (1e16) without an exponent, so the API client reads it as digits like an int64; only an int64 keeps
 * them, every other type gets its number back.
 */
export function typedValue(setting: Pick<Setting, 'type'>, value: SettingValue): SettingValue {
  if (setting.type !== 'int64' && typeof value === 'string' && /^-?\d{16,}$/.test(value)) return Number(value)
  return value
}

/** typedSetting is a setting from the API with its value and default in their type's form. */
export function typedSetting(setting: Setting): Setting {
  return { ...setting, value: typedValue(setting, setting.value), default_value: typedValue(setting, setting.default_value) }
}

/**
 * int64Of is an int64 value as a bigint: the API sends a safe integer as a number and a larger one as
 * its exact digits (api.ts exactIntegers). Undefined when the value is not an integer.
 */
export function int64Of(value: SettingValue | undefined): bigint | undefined {
  if (typeof value === 'number') return Number.isInteger(value) ? BigInt(value) : undefined
  if (typeof value === 'string' && /^-?\d+$/.test(value)) return BigInt(value)
  return undefined
}

const DURATION_PART = /(\d+(?:\.\d*)?|\.\d+)(ns|us|µs|μs|ms|s|m|h)/g
const DURATION_RE = /^[-+]?(?:(?:\d+(?:\.\d*)?|\.\d+)(?:ns|us|µs|μs|ms|s|m|h))+$/
const UNIT_NS: Record<string, number> = { ns: 1, us: 1e3, 'µs': 1e3, 'μs': 1e3, ms: 1e6, s: 1e9, m: 60e9, h: 3600e9 }

/** durationNanos parses a Go duration ("1h30m", "500ms", "0"); undefined when it is not one. */
export function durationNanos(text: string): number | undefined {
  const s = text.trim()
  if (s === '0' || s === '+0' || s === '-0') return 0
  if (!DURATION_RE.test(s)) return undefined
  const sign = s.startsWith('-') ? -1 : 1
  let total = 0
  for (const m of s.matchAll(DURATION_PART)) total += Number(m[1]) * UNIT_NS[m[2]!]!
  return sign * total
}

/**
 * prettyDuration drops the zero parts Go's Duration.String writes: "1h0m0s" is "1h", "5m0s" is "5m",
 * "1h30m0s" is "1h30m". Anything else is returned unchanged.
 */
export function prettyDuration(text: string): string {
  const m = /^(-?)(?:(\d+)h)?(?:(\d+)m)?(?:(\d+(?:\.\d+)?)s)?$/.exec(text)
  if (!m || text === '' || text === '-') return text
  const [, sign, h, min, sec] = m
  const parts: string[] = []
  if (h && Number(h) !== 0) parts.push(`${h}h`)
  if (min && Number(min) !== 0) parts.push(`${min}m`)
  if (sec && Number(sec) !== 0) parts.push(`${sec}s`)
  if (parts.length === 0) return '0s'
  return sign + parts.join('')
}

/** optionLabel is the translated label of an enum value, or the value itself. */
export function optionLabel(setting: Pick<Setting, 'options'>, value: string): string {
  return setting.options?.find((o) => o.value === value)?.label || value
}

/**
 * formatValue is a value as the screen shows it: grouped numbers, the unit, a translated on/off and
 * enum label, a compact duration. A null value is a dash.
 */
export function formatValue(setting: TypedSetting, value: SettingValue | undefined, lang: string, t: Translator): string {
  if (value === null || value === undefined) return '—'
  const unit = setting.unit ? ` ${setting.unit}` : ''
  switch (setting.type) {
    case 'bool':
      return value === true ? t('Screen.Bool.On') : t('Screen.Bool.Off')
    case 'int64': {
      const n = int64Of(value)
      return (n === undefined ? String(value) : formatNumber(n, lang)) + unit
    }
    case 'float64':
      return typeof value === 'number' ? formatNumber(value, lang) + unit : String(value) + unit
    case 'duration':
      return prettyDuration(String(value))
    case 'enum':
      return optionLabel(setting, String(value))
    case 'string':
      return String(value) === '' ? t('Screen.EmptyString') : String(value)
    default:
      return String(value)
  }
}

/** editorText is the text an editor starts from for a value. */
export function editorText(setting: TypedSetting, value: SettingValue | undefined): string {
  if (value === null || value === undefined) return ''
  if (setting.type === 'duration') return prettyDuration(String(value))
  return String(value)
}

/** A parsed draft: the JSON literal sent as the value and the value it stands for. */
export interface Draft { json: string; value: SettingValue }

export type ParseResult = { ok: true; draft: Draft } | { ok: false; error: string }

/**
 * parseDraft checks what the user typed against the setting's type, as the server's codec does
 * (runtimesettings.ParseJSONValue): the result's error is a message key under RuntimeSettings.Screen.
 * An int64 is sent as its exact digits, never through a float, so values beyond 2^53 survive.
 */
export function parseDraft(setting: TypedSetting, input: string | boolean): ParseResult {
  if (setting.type === 'bool') {
    if (typeof input !== 'boolean') return { ok: false, error: 'Screen.Validation.Bool' }
    return { ok: true, draft: { json: String(input), value: input } }
  }
  const raw = String(input)
  if (raw.includes('\u0000')) return { ok: false, error: 'Screen.Validation.Nul' }
  switch (setting.type) {
    case 'int64': {
      const s = raw.replace(/[\s  _']/g, '')
      if (s === '') return { ok: false, error: 'Screen.Validation.Required' }
      if (!/^[-+]?\d+$/.test(s)) return { ok: false, error: 'Screen.Validation.Integer' }
      const n = BigInt(s)
      if (n > INT64_MAX || n < INT64_MIN) return { ok: false, error: 'Screen.Validation.Range' }
      // A value beyond 2^53 stays its exact digits, as the API sends it back.
      const exact = Number.isSafeInteger(Number(n)) ? Number(n) : n.toString()
      return { ok: true, draft: { json: n.toString(), value: exact } }
    }
    case 'float64': {
      let s = raw.replace(/[\s  _]/g, '')
      if (s === '') return { ok: false, error: 'Screen.Validation.Required' }
      // A decimal comma is what ru and uz keyboards type.
      if (!s.includes('.') && (s.match(/,/g) ?? []).length === 1) s = s.replace(',', '.')
      if (!/^[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?$/.test(s)) return { ok: false, error: 'Screen.Validation.Number' }
      const n = Number(s)
      if (!Number.isFinite(n)) return { ok: false, error: 'Screen.Validation.Number' }
      return { ok: true, draft: { json: JSON.stringify(n), value: n } }
    }
    case 'duration': {
      const s = raw.trim()
      if (s === '') return { ok: false, error: 'Screen.Validation.Required' }
      if (durationNanos(s) === undefined) return { ok: false, error: 'Screen.Validation.Duration' }
      return { ok: true, draft: { json: JSON.stringify(s), value: s } }
    }
    case 'enum': {
      if (!setting.options?.some((o) => o.value === raw)) return { ok: false, error: 'Screen.Validation.Option' }
      return { ok: true, draft: { json: JSON.stringify(raw), value: raw } }
    }
    case 'string':
    default:
      return { ok: true, draft: { json: JSON.stringify(raw), value: raw } }
  }
}

/** sameValue reports whether a draft equals the current value (an unchanged editor offers no Save). */
export function sameValue(setting: TypedSetting, current: SettingValue | undefined, draft: Draft): boolean {
  if (current === null || current === undefined) return false
  switch (setting.type) {
    case 'int64': {
      const n = int64Of(current)
      return n !== undefined && n.toString() === draft.json
    }
    case 'float64':
      return Number(draft.value) === current
    case 'duration':
      return durationNanos(String(current)) === durationNanos(String(draft.value))
    default:
      return current === draft.value
  }
}

// ---------------------------------------------------------------------------------------------------
// Filtering, grouping and URL state

export type SourceFilter = 'all' | 'overridden'

export interface ViewState { group: string; query: string; source: SourceFilter }

/** matches reports whether a setting matches a search: its key, label, description or group. */
export function matches(setting: Setting, query: string): boolean {
  const q = query.trim().toLocaleLowerCase()
  if (q === '') return true
  return [setting.key, setting.label, setting.description, setting.group, setting.group_label]
    .some((field) => (field ?? '').toLocaleLowerCase().includes(q))
}

export function filterSettings(items: readonly Setting[], view: ViewState): Setting[] {
  return items.filter((s) =>
    (view.group === '' || s.group === view.group) &&
    (view.source === 'all' || s.is_overridden) &&
    matches(s, view.query))
}

export interface GroupSection { group: SettingGroup; items: Setting[] }

/**
 * groupSettings arranges settings under their groups in the API's group order; a setting whose group
 * the list omits still gets a section. Counts are recomputed from allItems, so a save or reset updates
 * the overridden count without a reload.
 */
export function groupSettings(groups: readonly SettingGroup[], items: readonly Setting[], allItems: readonly Setting[]): GroupSection[] {
  const byGroup = new Map<string, Setting[]>()
  for (const s of items) {
    const list = byGroup.get(s.group)
    if (list) list.push(s)
    else byGroup.set(s.group, [s])
  }
  const known = new Map(groups.map((g) => [g.key, g]))
  const ordered: SettingGroup[] = [...groups]
  for (const s of items) {
    if (!known.has(s.group)) {
      const g: SettingGroup = { key: s.group, label: s.group_label || s.group, order: Number.MAX_SAFE_INTEGER, count: 0, overridden_count: 0 }
      known.set(s.group, g)
      ordered.push(g)
    }
  }
  return ordered
    .filter((g) => byGroup.has(g.key))
    .map((g) => {
      const all = allItems.filter((s) => s.group === g.key)
      return { group: { ...g, count: all.length, overridden_count: all.filter((s) => s.is_overridden).length }, items: byGroup.get(g.key)! }
    })
}

/** One tab of the group filter: key '' is «all groups». */
export interface GroupTab { key: string; label: string; count: number }

/**
 * groupTabs are the tabs of the group filter: «all» first, then every group that holds a setting, in
 * the API's group order. A tab counts the settings that pass the search and the source filter, so it
 * shows where the matches are before the user switches to it; a group without matches keeps its tab
 * with 0. allLabel is the «all» tab's label.
 */
export function groupTabs(groups: readonly SettingGroup[], items: readonly Setting[], view: Pick<ViewState, 'query' | 'source'>, allLabel: string): GroupTab[] {
  const matching = filterSettings(items, { group: '', query: view.query, source: view.source })
  const counts = new Map<string, number>()
  for (const s of matching) counts.set(s.group, (counts.get(s.group) ?? 0) + 1)
  const tabs: GroupTab[] = [{ key: '', label: allLabel, count: matching.length }]
  for (const sec of groupSettings(groups, items, items)) {
    tabs.push({ key: sec.group.key, label: sec.group.label, count: counts.get(sec.group.key) ?? 0 })
  }
  return tabs
}

/** readViewState reads ?group=, ?q= and ?overridden=1 (a consumer deep-links with ?group=<group>). */
export function readViewState(search: string): ViewState {
  const p = new URLSearchParams(search)
  const overridden = (p.get('overridden') ?? '').toLowerCase()
  return {
    group: (p.get('group') ?? '').trim(),
    query: p.get('q') ?? '',
    source: overridden === '1' || overridden === 'true' ? 'overridden' : 'all',
  }
}

/** writeViewState is search with the view state written in; other parameters are kept. */
export function writeViewState(search: string, view: ViewState): string {
  const p = new URLSearchParams(search)
  if (view.group) p.set('group', view.group)
  else p.delete('group')
  if (view.query.trim()) p.set('q', view.query)
  else p.delete('q')
  if (view.source === 'overridden') p.set('overridden', '1')
  else p.delete('overridden')
  const s = p.toString()
  return s ? `?${s}` : ''
}

// ---------------------------------------------------------------------------------------------------
// Errors

export type ErrorKind = 'value' | 'reason' | 'conflict' | 'forbidden' | 'not_found' | 'network' | 'unknown'

export interface ExplainedError { kind: ErrorKind; message: string }

/**
 * explainProblem turns an API failure into what the screen shows. A validation failure keeps the
 * server's message (the setting's own Validate hook speaks there), so it is never swallowed.
 */
export function explainProblem(status: number, problem: Problem | undefined, t: Translator): ExplainedError {
  if (status === 0) return { kind: 'network', message: t('Screen.Errors.Network') }
  const field = problem?.fields?.find((f) => f.field === 'reason' || f.field === 'value')
  if (status === 409 || problem?.reason === 'revision_conflict') return { kind: 'conflict', message: t('Screen.Errors.Conflict') }
  if (status === 403) return { kind: 'forbidden', message: t('Screen.Errors.Forbidden') }
  if (status === 404) return { kind: 'not_found', message: t('Screen.Errors.NotFound') }
  if (field?.field === 'reason' || problem?.reason === 'reason_required' || problem?.reason === 'invalid_reason') {
    return { kind: 'reason', message: problem?.reason === 'reason_required' ? t('Screen.Reason.Required') : (field?.message || problem?.detail || t('Screen.Reason.Required')) }
  }
  if (status === 400 || status === 422) {
    return { kind: 'value', message: field?.message || problem?.detail || t('Screen.Errors.Invalid') }
  }
  return { kind: 'unknown', message: t('Screen.Errors.Save') }
}

// ---------------------------------------------------------------------------------------------------
// Time

function dateLocale(lang: string): string {
  return lang === 'uz-Cyrl' ? 'uz-Cyrl-UZ' : lang || 'en'
}

/** relativeTime is "5 minutes ago" in the user's language. */
export function relativeTime(iso: string, lang: string, now: number = Date.now()): string {
  const then = Date.parse(iso)
  if (Number.isNaN(then)) return ''
  const seconds = Math.round((then - now) / 1000)
  const steps: Array<[Intl.RelativeTimeFormatUnit, number]> = [['year', 31536000], ['month', 2592000], ['week', 604800], ['day', 86400], ['hour', 3600], ['minute', 60]]
  let rtf: Intl.RelativeTimeFormat
  try {
    rtf = new Intl.RelativeTimeFormat(dateLocale(lang), { numeric: 'auto' })
  } catch {
    rtf = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })
  }
  for (const [unit, size] of steps) {
    if (Math.abs(seconds) >= size) return rtf.format(Math.round(seconds / size), unit)
  }
  return rtf.format(0, 'second')
}

/** absoluteTime is the date and time in the user's language. */
export function absoluteTime(iso: string, lang: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  try {
    return new Intl.DateTimeFormat(dateLocale(lang), { dateStyle: 'medium', timeStyle: 'short' }).format(d)
  } catch {
    return d.toISOString()
  }
}
