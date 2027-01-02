// The client of the runtime settings HTTP JSON API (controllers.RuntimeSettingsAPIController):
//
//   GET    <base>                     list (groups and the settings the user may read)
//   GET    <base>/<key>               one setting
//   PUT    <base>/<key>               set an override: {"value", "reason", "revision"}
//   POST   <base>/<key>/reset         remove the override: {"reason", "revision"}
//   GET    <base>/<key>/history       the audit trail, newest first (?limit=&offset=)
import { typedSetting, type Draft, type HistoryPage, type Problem, type Setting, type SettingsList } from './model'

/** ApiError is a failed call: status 0 when the server was not reached. */
export class ApiError extends Error {
  constructor(readonly status: number, readonly problem?: Problem) {
    super(problem?.detail || (status === 0 ? 'network error' : `HTTP ${status}`))
    this.name = 'ApiError'
  }
}

export interface RuntimeSettingsApi {
  list(signal?: AbortSignal): Promise<SettingsList>
  get(key: string, signal?: AbortSignal): Promise<Setting>
  update(key: string, draft: Draft, reason: string, revision: number): Promise<Setting>
  reset(key: string, reason: string, revision: number): Promise<Setting>
  history(key: string, offset: number, limit: number, signal?: AbortSignal): Promise<HistoryPage>
}

export type Headers = () => Record<string, string>

// A setting value field holding an integer beyond 2^53: JSON.parse would round it, so it is read as
// its exact digits (a string) instead. Only these fields carry setting values; an escaped occurrence
// inside a JSON string (\"value\":) does not match, because a backslash stands before its closing quote.
// The digits are kept for int64 only: a float64 written without an exponent (1e16 as 10000000000000000)
// gets its number back once the setting's type is known (model.ts typedSetting, typedValue).
const UNSAFE_INTEGER_VALUE = /("(?:value|default_value|old_value|new_value)"\s*:\s*)(-?\d{16,})(?=\s*[,}\]])/g

/** exactIntegers quotes the int64 values JSON.parse cannot hold exactly, keeping every other value. */
export function exactIntegers(text: string): string {
  return text.replace(UNSAFE_INTEGER_VALUE, (match, prefix: string, digits: string) =>
    Number.isSafeInteger(Number(digits)) ? match : `${prefix}"${digits}"`)
}

export function createApi(base: string, headers: Headers = () => ({}), fetchImpl: typeof fetch = (...args) => fetch(...args)): RuntimeSettingsApi {
  const root = base.replace(/\/+$/, '')
  const url = (key: string, suffix = '') => `${root}/${encodeURIComponent(key)}${suffix}`

  async function call<T>(method: string, target: string, body?: string, signal?: AbortSignal): Promise<T> {
    let response: Response
    try {
      response = await fetchImpl(target, {
        method,
        credentials: 'same-origin',
        headers: { Accept: 'application/json', ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}), ...headers() },
        ...(body !== undefined ? { body } : {}),
        ...(signal ? { signal } : {}),
      })
    } catch (e) {
      if ((e as { name?: string })?.name === 'AbortError') throw e
      throw new ApiError(0)
    }
    const text = await response.text()
    let parsed: unknown
    try {
      parsed = text ? JSON.parse(exactIntegers(text)) : undefined
    } catch {
      parsed = undefined
    }
    if (!response.ok) throw new ApiError(response.status, (parsed ?? undefined) as Problem | undefined)
    return parsed as T
  }

  return {
    list: async (signal) => {
      const list = await call<SettingsList>('GET', root, undefined, signal)
      return { ...list, items: (list.items ?? []).map(typedSetting) }
    },
    get: async (key, signal) => typedSetting(await call<Setting>('GET', url(key), undefined, signal)),
    // The value goes in as the draft's JSON literal: an int64 keeps its exact digits.
    update: async (key, draft, reason, revision) =>
      typedSetting(await call<Setting>('PUT', url(key), `{"value":${draft.json},"reason":${JSON.stringify(reason)},"revision":${JSON.stringify(revision)}}`)),
    reset: async (key, reason, revision) =>
      typedSetting(await call<Setting>('POST', url(key, '/reset'), JSON.stringify({ reason, revision }))),
    history: (key, offset, limit, signal) =>
      call<HistoryPage>('GET', `${url(key, '/history')}?limit=${limit}&offset=${offset}`, undefined, signal),
  }
}
