// A fake of the runtime settings HTTP JSON API (controllers.RuntimeSettingsAPIController) for the fixture:
// the same routes, wire shapes, typed parsing, Validate hooks, RequireReason, optimistic revisions and
// per-setting RBAC, held in memory.
import type { HistoryItem, Problem, Setting, SettingGroup, SettingValue } from '../../model'

export interface FakeOptions {
  scenario: 'default' | 'empty' | 'error' | 'loading'
  delay: number
  /** No setting is writable (a user with RuntimeSettings.Read only). */
  readOnly: boolean
  /** The first write answers 409 (someone else saved meanwhile). */
  conflictOnce: boolean
  /** History requests fail. */
  historyFails: boolean
  calls: Array<{ method: string; path: string; body?: unknown }>
}

/** The fixture's clock: tests freeze the page at this instant. */
export const NOW = Date.parse('2026-12-01T12:00:00Z')
const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString()

interface Def {
  setting: Omit<Setting, 'value' | 'is_overridden' | 'revision' | 'updated_by' | 'updated_by_name' | 'updated_at'>
  override?: { value: SettingValue; by: string; minutes: number; revision: number }
  validate?: (v: SettingValue) => string | undefined
  history?: Array<Omit<HistoryItem, 'id' | 'key'>>
}

const groups: Record<string, Omit<SettingGroup, 'count' | 'overridden_count'>> = {
  billing: { key: 'billing', label: 'Billing', order: 10 },
  osago: { key: 'osago', label: 'OSAGO', order: 20 },
  notifications: { key: 'notifications', label: 'Notifications', order: 30 },
}

function base(key: string, group: keyof typeof groups, label: string, description: string, rest: Partial<Setting> & Pick<Setting, 'type' | 'default_value'>): Def['setting'] {
  return {
    key, group, group_label: groups[group]!.label, label_key: `Fixture.${key}`, label, description,
    can_write: true, require_reason: false, ...rest,
  }
}

function definitions(): Def[] {
  return [
    {
      setting: base('billing.min_payment', 'billing', 'Minimum payment', 'Payments below this amount are refused at checkout.', { type: 'int64', unit: 'UZS', default_value: 1000 }),
      override: { value: 5000, by: 'Aziza Karimova', minutes: 125, revision: 2 },
      validate: (v) => typeof v === 'number' && (v < 0 || v > 10_000_000) ? 'minimum payment must be between 0 and 10000000 UZS' : undefined,
      history: [
        { action: 'set', old_value: 2000, new_value: 5000, reason: 'Card processing fees went up', changed_by: 7, changed_by_name: 'Aziza Karimova', changed_at: ago(125) },
        { action: 'set', old_value: 1000, new_value: 2000, reason: '', changed_by: 3, changed_by_name: 'Timur Rakhimov', changed_at: ago(60 * 24 * 9) },
      ],
    },
    {
      setting: base('billing.commission_rate', 'billing', 'Commission rate', 'Share of each payment kept as the agent commission.', { type: 'float64', unit: '%', default_value: 2.5 }),
      validate: (v) => typeof v === 'number' && (v < 0 || v > 100) ? 'commission rate must be between 0 and 100' : undefined,
    },
    {
      setting: base('billing.payment_provider', 'billing', 'Payment provider', 'Gateway new invoices are paid through.', {
        type: 'enum', default_value: 'payme', require_reason: true,
        options: [{ value: 'payme', label: 'Payme' }, { value: 'click', label: 'Click' }, { value: 'uzum', label: 'Uzum Bank' }],
      }),
    },
    {
      setting: base('osago.sync_enabled', 'osago', 'Registry sync', 'Send issued policies to the OSAGO registry.', { type: 'bool', default_value: true, require_reason: true }),
      override: { value: false, by: 'Timur Rakhimov', minutes: 60 * 26, revision: 1 },
      history: [
        { action: 'set', old_value: true, new_value: false, reason: 'Registry maintenance window, INC-2231', changed_by: 3, changed_by_name: 'Timur Rakhimov', changed_at: ago(60 * 26) },
      ],
    },
    {
      setting: base('osago.request_timeout', 'osago', 'Registry request timeout', 'How long one registry call may take before it is retried.', { type: 'duration', default_value: '30s' }),
      override: { value: '45s', by: 'Aziza Karimova', minutes: 15, revision: 3 },
      validate: (v) => typeof v === 'string' && /^0/.test(v) ? 'timeout must be positive' : undefined,
    },
    {
      setting: base('osago.partner_code', 'osago', 'Partner code', 'Identifier of the insurer in the registry.', { type: 'string', default_value: 'EAI', can_write: false }),
    },
    {
      setting: base('notifications.retry_backoff', 'notifications', 'Retry backoff', 'Pause before a failed notification is sent again.', { type: 'duration', default_value: '5m0s' }),
    },
    {
      setting: base('notifications.max_attempts', 'notifications', 'Delivery attempts', 'How many times one notification is tried.', { type: 'int64', default_value: 5, can_write: false }),
      override: { value: 8, by: 'System', minutes: 60 * 24 * 40, revision: 1 },
    },
  ]
}

interface Row { def: Def; setting: Setting; history: HistoryItem[] }

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function problem(status: number, detail: string, extra: Partial<Problem> = {}): Response {
  return json(status, { type: 'about:blank', title: '', status, detail, code: '', ...extra })
}

/** parse checks a JSON value against the setting's type like runtimesettings.ParseJSONValue. */
function parse(setting: Setting, raw: unknown): { value?: SettingValue; error?: string } {
  switch (setting.type) {
    case 'bool': return typeof raw === 'boolean' ? { value: raw } : { error: `setting "${setting.key}" expects a JSON boolean` }
    case 'int64': return typeof raw === 'number' && Number.isInteger(raw) ? { value: raw } : { error: `setting "${setting.key}" expects an integer number` }
    case 'float64': return typeof raw === 'number' && Number.isFinite(raw) ? { value: raw } : { error: `setting "${setting.key}" expects a JSON number` }
    case 'duration': return typeof raw === 'string' && /^[-+]?((\d+(\.\d*)?|\.\d+)(ns|us|µs|ms|s|m|h))+$|^0$/.test(raw.trim())
      ? { value: goDuration(raw.trim()) } : { error: `invalid duration "${String(raw)}" for "${setting.key}" (expected Go duration such as 500ms, 30s, 5m, 24h)` }
    case 'enum': return typeof raw === 'string' && setting.options?.some((o) => o.value === raw) ? { value: raw } : { error: `value "${String(raw)}" is not an allowed option for "${setting.key}"` }
    default: return typeof raw === 'string' ? { value: raw } : { error: `setting "${setting.key}" expects a JSON string` }
  }
}

/** goDuration is the Duration.String form the server stores ("45s", "1h0m0s", "-2s", "1µs", "1.5ms"). */
export function goDuration(text: string): string {
  const units: Record<string, bigint> = { ns: 1n, us: 1_000n, 'µs': 1_000n, 'μs': 1_000n, ms: 1_000_000n, s: 1_000_000_000n, m: 60_000_000_000n, h: 3_600_000_000_000n }
  const negative = text.startsWith('-')
  let ns = 0n
  for (const m of text.matchAll(/(\d+)?(?:\.(\d*))?(ns|us|µs|μs|ms|s|m|h)/g)) {
    const unit = units[m[3]!]!
    ns += BigInt(m[1] ?? '0') * unit
    const frac = m[2] ?? ''
    if (frac) ns += BigInt(frac) * unit / 10n ** BigInt(frac.length)
  }
  if (ns === 0n) return '0s'
  const sign = negative ? '-' : ''
  // Below a second Go prints the largest unit that keeps the value at or above one: 1.5ms, 250µs, 7ns.
  const fixed = (value: bigint, unit: bigint) => {
    const whole = value / unit
    const rest = (value % unit).toString().padStart(unit.toString().length - 1, '0').replace(/0+$/, '')
    return rest ? `${whole}.${rest}` : `${whole}`
  }
  if (ns < 1_000n) return `${sign}${ns}ns`
  if (ns < 1_000_000n) return `${sign}${fixed(ns, 1_000n)}µs`
  if (ns < 1_000_000_000n) return `${sign}${fixed(ns, 1_000_000n)}ms`
  const h = ns / units.h!
  const min = (ns % units.h!) / units.m!
  const sec = fixed(ns % units.m!, units.s!)
  if (h > 0n) return `${sign}${h}h${min}m${sec}s`
  if (min > 0n) return `${sign}${min}m${sec}s`
  return `${sign}${sec}s`
}

export function installFake(apiPath: string, opts: FakeOptions): void {
  let nextID = 100
  let conflictPending = opts.conflictOnce
  const rows: Row[] = opts.scenario === 'empty' ? [] : definitions().map((def) => {
    const o = def.override
    const setting: Setting = {
      ...def.setting,
      can_write: def.setting.can_write && !opts.readOnly,
      value: o ? o.value : def.setting.default_value,
      is_overridden: Boolean(o),
      revision: o?.revision ?? 0,
      ...(o ? { updated_by: 1, updated_by_name: o.by, updated_at: ago(o.minutes) } : {}),
    }
    const history = (def.history ?? []).map((h) => ({ ...h, id: nextID++, key: def.setting.key }))
    return { def, setting, history }
  })
  const find = (key: string) => rows.find((r) => r.setting.key === key)

  const list = () => {
    const out = new Map<string, SettingGroup>()
    for (const r of rows) {
      const g = out.get(r.setting.group) ?? { ...groups[r.setting.group]!, count: 0, overridden_count: 0 }
      g.count++
      if (r.setting.is_overridden) g.overridden_count++
      out.set(r.setting.group, g)
    }
    return { groups: [...out.values()].sort((a, b) => a.order - b.order), items: rows.map((r) => r.setting) }
  }

  const write = (r: Row, action: 'set' | 'reset', value: SettingValue, reason: string, revision: number | undefined): Response => {
    if (!r.setting.can_write) return problem(403, `permission denied to modify setting "${r.setting.key}"`)
    if (r.setting.require_reason && reason.trim() === '') {
      return problem(400, `change reason is required for setting "${r.setting.key}"`, { reason: 'reason_required', fields: [{ field: 'reason', reason: 'required', message: `change reason is required for setting "${r.setting.key}"` }] })
    }
    if (conflictPending) {
      conflictPending = false
      // Someone else saved meanwhile: the stored revision moves on.
      r.setting = { ...r.setting, revision: r.setting.revision + 1, updated_by_name: 'Someone else', updated_at: new Date().toISOString() }
    }
    if (revision !== undefined && revision !== r.setting.revision) {
      return problem(409, `setting "${r.setting.key}" was modified concurrently (expected revision ${revision}, current revision ${r.setting.revision})`, { reason: 'revision_conflict' })
    }
    if (action === 'set') {
      const message = r.def.validate?.(value)
      if (message) return problem(400, message, { reason: 'validation_failed', fields: [{ field: 'value', reason: 'validation_failed', message }] })
    }
    r.history.unshift({ id: nextID++, key: r.setting.key, action, old_value: r.setting.value, new_value: value, reason: reason.trim(), changed_by: 1, changed_by_name: 'Test User', changed_at: new Date().toISOString() })
    r.setting = {
      ...r.setting,
      value,
      is_overridden: action === 'set',
      revision: r.setting.revision + 1,
      ...(action === 'set' ? { updated_by: 1, updated_by_name: 'Test User', updated_at: new Date().toISOString() } : { updated_by: undefined, updated_by_name: undefined, updated_at: undefined }),
    }
    return json(200, r.setting)
  }

  const handle = (method: string, path: string, query: URLSearchParams, body: Record<string, unknown> | undefined): Response => {
    if (opts.scenario === 'error') return problem(500, 'internal error')
    const rest = path.slice(apiPath.length).replace(/^\//, '')
    if (rest === '' && method === 'GET') return json(200, list())
    const [rawKey, action] = rest.split('/')
    const r = find(decodeURIComponent(rawKey ?? ''))
    if (!r) return problem(404, `runtime setting "${rawKey}" is not registered`)
    if (action === 'history' && method === 'GET') {
      if (opts.historyFails) return problem(500, 'internal error')
      const limit = Number(query.get('limit') ?? 50) || 50
      const offset = Number(query.get('offset') ?? 0) || 0
      const items = r.history.slice(offset, offset + limit)
      return json(200, { key: r.setting.key, items, total: r.history.length, limit, offset, has_more: offset + items.length < r.history.length })
    }
    if (action === 'reset' && method === 'POST') {
      return write(r, 'reset', r.setting.default_value, String(body?.reason ?? ''), body?.revision as number | undefined)
    }
    if (!action && method === 'GET') return json(200, r.setting)
    if (!action && (method === 'PUT' || method === 'PATCH')) {
      const parsed = parse(r.setting, body?.value)
      if (parsed.error) return problem(400, parsed.error, { reason: 'invalid_value', fields: [{ field: 'value', reason: 'invalid', message: parsed.error }] })
      return write(r, 'set', parsed.value!, String(body?.reason ?? ''), body?.revision as number | undefined)
    }
    return problem(405, 'method not allowed')
  }

  const original = window.fetch.bind(window)
  window.fetch = async (input, init) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, window.location.href)
    if (!url.pathname.startsWith(apiPath)) return original(input, init)
    const method = (init?.method ?? 'GET').toUpperCase()
    const body = typeof init?.body === 'string' && init.body ? JSON.parse(init.body) as Record<string, unknown> : undefined
    opts.calls.push({ method, path: url.pathname + url.search, ...(body ? { body } : {}) })
    if (opts.scenario === 'loading') return new Promise<Response>(() => {})
    if (opts.delay > 0) await new Promise((resolve) => setTimeout(resolve, opts.delay))
    return handle(method, url.pathname, url.searchParams, body)
  }
}
