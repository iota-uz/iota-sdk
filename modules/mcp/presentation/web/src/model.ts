// Pure helpers of the MCP screens: link safety, value and time formatting, plan grouping, connect commands.
import type { FieldChange, PlanChange, ScopeInfo } from './api'
import type { Translate } from './i18n'

/**
 * A link from server or agent data, or undefined when it is not safe to render: only same-origin paths
 * (/x, not //x) and http(s) URLs pass, so a javascript: or data: URL never becomes an href.
 */
export function safeHref(href: string | null | undefined): string | undefined {
  const value = (href ?? '').trim()
  if (!value) return undefined
  if (value.startsWith('/') && !value.startsWith('//') && !value.startsWith('/\\')) return value
  try {
    const url = new URL(value)
    return url.protocol === 'https:' || url.protocol === 'http:' ? url.href : undefined
  } catch {
    return undefined
  }
}

/** Whether v is a pkg/fielddiff value ({state: value|absent|redacted}). */
function isFieldValue(v: unknown): v is { state: string; value?: unknown } {
  if (!v || typeof v !== 'object' || Array.isArray(v)) return false
  const keys = Object.keys(v)
  const state = (v as { state?: unknown }).state
  return (state === 'value' || state === 'absent' || state === 'redacted') && keys.every((k) => k === 'state' || k === 'value')
}

export const REDACTED = '••••••'

/** A field value in words: — for nothing, ✓/✗ for booleans, JSON for structures; fielddiff values unwrapped. */
export function formatValue(value: unknown): string {
  if (isFieldValue(value)) {
    if (value.state === 'redacted') return REDACTED
    if (value.state === 'absent') return '—'
    value = value.value
  }
  if (value === null || value === undefined || value === '') return '—'
  if (typeof value === 'string') return value
  if (typeof value === 'number' || typeof value === 'bigint') return String(value)
  if (typeof value === 'boolean') return value ? '✓' : '✗'
  try { return JSON.stringify(value) } catch { return String(value) }
}

const same = (a: unknown, b: unknown) => formatValue(a) === formatValue(b)

/** The fields of a change that actually change (an update lists only those). */
export function changedFields(change: PlanChange): FieldChange[] {
  if (change.op !== 'update') return change.diff
  return change.diff.filter((f) => !same(f.before, f.after))
}

export const fieldLabel = (f: FieldChange) => f.label || f.field

/** How many changes form a group table: three or more creates of the same entity. */
export const GROUP_MIN = 3

export interface CreateGroup {
  kind: 'table'
  entity: string
  label: string
  /** Fields whose value is the same in every row, shown once above the table. */
  shared: FieldChange[]
  /** The remaining fields, the table's columns. */
  columns: { field: string; label: string }[]
  rows: PlanChange[]
}

export interface SingleChange { kind: 'single'; change: PlanChange }
export type PlanSection = CreateGroup | SingleChange

/**
 * The sections of a plan's review in plan order: three or more creates of one entity become one table
 * with the fields they share hoisted above it; every other change is shown on its own as a diff.
 */
export function groupPlan(changes: readonly PlanChange[]): PlanSection[] {
  const creates = new Map<string, PlanChange[]>()
  for (const c of changes) {
    if (c.op !== 'create') continue
    const list = creates.get(c.entity) ?? []
    list.push(c)
    creates.set(c.entity, list)
  }
  const sections: PlanSection[] = []
  const emitted = new Set<string>()
  for (const c of changes) {
    const group = c.op === 'create' ? creates.get(c.entity) : undefined
    if (!group || group.length < GROUP_MIN) { sections.push({ kind: 'single', change: c }); continue }
    if (emitted.has(c.entity)) continue
    emitted.add(c.entity)
    const order: { field: string; label: string }[] = []
    const seen = new Set<string>()
    for (const row of group) for (const f of row.diff) {
      if (!seen.has(f.field)) { seen.add(f.field); order.push({ field: f.field, label: fieldLabel(f) }) }
    }
    const valueOf = (row: PlanChange, field: string) => row.diff.find((f) => f.field === field)?.after
    const shared: FieldChange[] = []
    const columns: { field: string; label: string }[] = []
    for (const col of order) {
      const first = valueOf(group[0]!, col.field)
      const isShared = first !== undefined && group.every((r) => r.diff.some((f) => f.field === col.field) && same(valueOf(r, col.field), first))
      if (isShared) shared.push({ field: col.field, label: col.label, after: first })
      else columns.push(col)
    }
    sections.push({ kind: 'table', entity: c.entity, label: c.entity_label || c.entity, shared, columns, rows: group })
  }
  return sections
}

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 365 * 86400], ['month', 30 * 86400], ['week', 7 * 86400], ['day', 86400], ['hour', 3600], ['minute', 60], ['second', 1],
]

/** “5 minutes ago” / “in 2 hours”, in the screens' language. */
export function relativeTime(iso: string | null | undefined, lang: string, now = Date.now()): string {
  if (!iso) return ''
  const at = Date.parse(iso)
  if (Number.isNaN(at)) return ''
  const diff = Math.round((at - now) / 1000)
  const abs = Math.abs(diff)
  const fmt = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  if (abs < 45) return fmt.format(0, 'second')
  for (const [unit, secs] of UNITS) {
    if (abs >= secs || unit === 'second') return fmt.format(Math.round(diff / secs), unit)
  }
  return ''
}

export function absoluteTime(iso: string | null | undefined, lang: string): string {
  if (!iso) return ''
  const at = new Date(iso)
  if (Number.isNaN(at.getTime())) return ''
  return new Intl.DateTimeFormat(lang, { dateStyle: 'medium', timeStyle: 'short' }).format(at)
}

/** A countdown to iso: 4:59, 1:02:03, or undefined once it passed. */
export function countdown(iso: string | null | undefined, now = Date.now()): string | undefined {
  if (!iso) return undefined
  const left = Math.floor((Date.parse(iso) - now) / 1000)
  if (Number.isNaN(left) || left <= 0) return undefined
  const h = Math.floor(left / 3600)
  const m = Math.floor((left % 3600) / 60)
  const s = left % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  if (h >= 24) return `${Math.floor(h / 24)}d ${h % 24}h`
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`
}

export function formatMs(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || Number.isNaN(ms)) return '—'
  if (ms < 1000) return `${Math.round(ms)} ms`
  return `${(ms / 1000).toFixed(ms < 10_000 ? 2 : 1)} s`
}

export const scopeName = (s: ScopeInfo) => (typeof s === 'string' ? s : s.name)
export const scopeDescription = (s: ScopeInfo) => (typeof s === 'string' ? undefined : s.description)

export const opLabel = (t: Translate, op: string) =>
  op === 'create' || op === 'update' || op === 'delete' ? t(`op.${op}`) : op

export const CODEX_TOKEN_ENV = 'IOTA_MCP_TOKEN'

export interface ConnectSnippet { id: 'claude' | 'cursor' | 'codex' | 't3'; label: string; kind: 'command' | 'config'; text: string }

/** The copy-paste line (or config) for each supported agent client. */
export function connectSnippets(endpoint: string, serverName: string, token?: string): ConnectSnippet[] {
  const name = serverName.replace(/[^\w.-]/g, '-') || 'iota'
  const header = token ? { Authorization: `Bearer ${token}` } : undefined
  const json = (value: unknown) => JSON.stringify(value, null, 2)
  const server = { type: 'http', url: endpoint, ...(header ? { headers: header } : {}) }
  return [
    {
      id: 'claude', label: 'Claude Code', kind: 'command',
      text: `claude mcp add --transport http ${name} ${endpoint}` + (token ? ` \\\n  --header "Authorization: Bearer ${token}"` : ''),
    },
    { id: 'cursor', label: 'Cursor', kind: 'config', text: json({ mcpServers: { [name]: { url: endpoint, ...(header ? { headers: header } : {}) } } }) },
    {
      id: 'codex', label: 'Codex', kind: 'command',
      text: token
        ? `export ${CODEX_TOKEN_ENV}=${token}\ncodex mcp add ${name} --url ${endpoint} --bearer-token-env-var ${CODEX_TOKEN_ENV}`
        : `codex mcp add ${name} --url ${endpoint}`,
    },
    { id: 't3', label: 'T3 Code', kind: 'config', text: json({ mcpServers: { [name]: server } }) },
  ]
}

/** The canonical agent reference of an entity: app://<entity>/<id>. */
export const agentRef = (entity: string, id: string) => `app://${encodeURIComponent(entity)}/${encodeURIComponent(id)}`

export async function copyText(text: string): Promise<void> {
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(text)
    return
  }
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.opacity = '0'
  document.body.appendChild(area)
  area.select()
  try { document.execCommand('copy') } finally { area.remove() }
}

export const errorText = (err: unknown) => (err instanceof Error ? err.message : String(err))
