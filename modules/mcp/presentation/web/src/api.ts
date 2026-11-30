// The HTTP JSON/SSE contract of the MCP control plane (served under basePath, default /mcp-ui).
// Envelopes and request bodies follow the contract exactly (snake_case); the fields inside records that
// the contract leaves open are optional, and the screens render them defensively.

export type AutonomyMode = 'auto' | 'auto_guarded' | 'draft' | 'approve'
export const AUTONOMY_MODES: readonly AutonomyMode[] = ['auto', 'auto_guarded', 'draft', 'approve']

/** A scope the server can grant: a bare name or a name with a description. */
export type ScopeInfo = string | { name: string; description?: string }

export interface OAuthClient {
  client_id: string
  name: string
  scopes: string[]
  autonomy_mode: AutonomyMode
  software?: string | null
  connected_at?: string | null
  expires_at?: string | null
  last_used_at?: string | null
  last_ip?: string | null
}

export interface TokenRecord {
  id: string
  name: string
  /** The visible start of the token (iota_ab12…), never the secret. */
  prefix?: string | null
  scopes: string[]
  autonomy_mode: AutonomyMode
  created_at: string
  expires_at?: string | null
  last_used_at?: string | null
  last_ip?: string | null
}

export interface ConnectionsResponse {
  resource_url: string
  oauth_dcr_enabled: boolean
  clients: OAuthClient[]
  tokens: TokenRecord[]
  available_scopes: ScopeInfo[]
}

export interface CreateTokenRequest {
  name: string
  scopes: string[]
  autonomy_mode: AutonomyMode
  /** null: the token does not expire. */
  expires_in_days: number | null
}

export interface CreateTokenResponse {
  /** The secret (iota_…), returned once. */
  token: string
  record: TokenRecord
}

/** The plan statuses of pkg/mcp/changes (PlanStatus*), plus undone after an Undo. */
export type PlanStatus = 'pending_approval' | 'approved' | 'applying' | 'applied' | 'rejected' | 'expired' | 'failed' | 'undone'
export const PENDING: PlanStatus = 'pending_approval'
export type ChangeOp = 'create' | 'update' | 'delete'

export interface Link { label: string; href: string }

/** A field value as pkg/fielddiff renders it: a present value (null included), absent, or redacted. */
export type FieldValue = { state: 'value'; value: unknown } | { state: 'absent' } | { state: 'redacted' }

/** One field of a change (pkg/fielddiff.Diff); label is the localized field name when the server adds it. */
export interface FieldChange {
  field: string
  label?: string
  before?: FieldValue | unknown
  after?: FieldValue | unknown
}

/** One change of a plan (pkg/mcp/changes.PlanItem), with optional presentation extras. */
export interface PlanChange {
  /** The position in the plan: what excluded_indices refers to. */
  index: number
  op: ChangeOp | string
  entity: string
  id?: string | null
  ref?: string | null
  /** The record's page (deep link). */
  url?: string | null
  diff: FieldChange[]
  entity_label?: string
  title?: string | null
  problems?: string[]
}

export interface Receipt {
  operation_id: string
  applied?: number
  skipped?: number
  links?: Link[]
}

export interface Plan {
  id: string
  status: PlanStatus
  title?: string | null
  summary?: string | null
  tool?: string | null
  client_id?: string | null
  client_name?: string | null
  session_id?: string | null
  created_at: string
  expires_at?: string | null
  plan_hash: string
  /** Why the policy sent this plan for approval, in words. */
  policy_reasons?: string[]
  /** The rules or guardrails that fired (badge labels). */
  policy_triggers?: string[]
  items: PlanChange[]
  execution_mode?: AutonomyMode | null
  excluded_indices?: number[]
  operation_id?: string | null
  receipt?: Receipt | null
  rejection_note?: string | null
  rejected_by?: string | null
  rejected_at?: string | null
  error?: string | null
}

/** A standing grant created on approval (pkg/mcp/changes.PolicyGrantInput); empty fields match any. */
export interface RememberGrant {
  /** How long matching plans apply without asking again. */
  ttl_hours: number
  entity?: string
  op?: string
  client_id?: string
  max_batch?: number
  max_amount_minor?: number
  currency?: string
}

export interface ApproveRequest {
  plan_hash: string
  excluded_indices?: number[]
  remember_grant?: RememberGrant
}

export interface ApproveResponse {
  status: PlanStatus | string
  operation_id: string
  receipt?: Receipt | null
  error?: string | null
}

export type OperationStatus = 'applied' | 'undone' | 'failed'

export interface Operation {
  id: string
  plan_id?: string | null
  tool?: string | null
  client_id?: string | null
  client_name?: string | null
  by_agent?: boolean
  actor?: string | null
  /** The server's summary; summary_i18n by language when it localizes it. */
  summary: string
  summary_i18n?: Record<string, string>
  status: OperationStatus | string
  created_at: string
  items?: PlanChange[]
  links?: Link[]
  undoable?: boolean
  undo_operation_id?: string | null
}

export interface MCPSession {
  id: string
  client_name?: string | null
  token_name?: string | null
  user?: string | null
  autonomy_mode?: AutonomyMode | null
  live_calls?: number
  calls?: number
  created_at: string
  last_active_at?: string | null
  expires_at?: string | null
}

export interface ActivityResponse { operations: Operation[]; sessions: MCPSession[] }
export interface UndoResponse { status: string; undo_operation_id: string }

/** A CEL autonomy rule (pkg/mcp/changes.PolicyRule): when expression matches, mode decides. */
export interface PolicyRule {
  id: string
  scope_type?: string | null
  scope_id?: string | null
  entity?: string | null
  op?: string | null
  mode: AutonomyMode
  /** A CEL expression over the change (entity, op, amount_minor, currency, record_count, client…). */
  expression: string
  priority?: number
  description?: string | null
  enabled?: boolean
  created_by?: string | null
  created_at?: string | null
}

export interface PolicyRuleInput {
  description: string
  expression: string
  mode: AutonomyMode
  entity?: string
  op?: string
  priority?: number
}

/** The tenant's default mode and the auto_guarded thresholds (pkg/mcp/changes.AutoGuardedConfig). */
export interface PolicyDefaults {
  mode: AutonomyMode
  /** A plan with more changes than this asks for approval. */
  max_batch_size?: number | null
  /** A plan moving more than this (minor units: tiyin, cents) asks for approval, by currency. */
  max_amount_minor_by_currency?: Record<string, number> | null
  /** Ops that always ask (delete by default). */
  approval_ops?: string[] | null
  /** Tool categories that always ask (rbac by default). */
  approval_categories?: string[] | null
}

/** A remembered approval (pkg/mcp/changes.PolicyGrant). */
export interface StandingGrant {
  id: string
  subject?: string | null
  client_id?: string | null
  client_name?: string | null
  entity?: string | null
  op?: string | null
  max_amount_minor?: number | null
  currency?: string | null
  max_batch?: number | null
  expires_at?: string | null
  created_by?: string | null
  created_at: string
}

export interface PoliciesResponse { rules: PolicyRule[]; grants: StandingGrant[]; defaults: PolicyDefaults }
/** POST /api/policies: a new rule, or the defaults (preset and thresholds). */
export type SavePolicyRequest = { rule: PolicyRuleInput } | { defaults: PolicyDefaults }

export type ProblemOrigin = 'auto' | 'agent' | 'merged'

/** One call of the session ring buffer (pkg/mcp/problems.RecentCall). */
export interface RecentCall {
  at: string
  tool: string
  nested?: boolean
  duration_ms: number
  ok: boolean
  code?: string | null
}

/** A row of mcp.problems (pkg/mcp/problems.Problem). */
export interface Problem {
  id: string
  origin: ProblemOrigin
  kind?: string | null
  method?: string | null
  error_code?: string | null
  summary: string
  details?: unknown
  client_id?: string | null
  client_name?: string | null
  /** The last calls of the session the problem came from (up to 20). */
  recent_calls?: RecentCall[]
  occurrences: number
  total_ms?: number | null
  max_ms?: number | null
  first_seen_at?: string | null
  last_seen_at?: string | null
  resolved_at?: string | null
}

export interface ProblemsResponse { problems: Problem[] }

export type MCPEvent =
  | { type: 'plan_updated'; data: { plan?: Plan; plan_id?: string; status?: PlanStatus } }
  | { type: 'operation_applied'; data: { operation?: Operation; operation_id?: string; plan_id?: string } }
  | { type: 'operation_undone'; data: { operation_id: string; undo_operation_id?: string } }

export const EVENT_TYPES = ['plan_updated', 'operation_applied', 'operation_undone'] as const

/** The error a request ends with: the server's error text when it sent one. */
export class APIError extends Error {
  constructor(readonly status: number, message: string, readonly code?: string) {
    super(message)
    this.name = 'APIError'
  }
}

export type FetchLike = (input: string, init?: RequestInit) => Promise<Response>
export type EventSourceFactory = (url: string) => { addEventListener(type: string, listener: (ev: Event) => void): void; close(): void }

export interface ClientOptions {
  basePath?: string
  fetch?: FetchLike
  eventSource?: EventSourceFactory
}

export const DEFAULT_BASE_PATH = '/mcp-ui'

const enc = encodeURIComponent

/** The client of the control-plane API; every screen and card talks to the server through it. */
export function createMCPClient(options: ClientOptions = {}) {
  const base = (options.basePath ?? DEFAULT_BASE_PATH).replace(/\/+$/, '')
  const doFetch: FetchLike = options.fetch ?? ((input, init) => fetch(input, init))

  async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const res = await doFetch(`${base}/api${path}`, {
      method,
      credentials: 'same-origin',
      headers: body === undefined ? { Accept: 'application/json' } : { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
    const text = await res.text()
    let json: unknown
    try { json = text ? JSON.parse(text) : {} } catch { json = {} }
    if (!res.ok) {
      const err = (json ?? {}) as { error?: unknown; message?: unknown; code?: unknown }
      const message = typeof err.error === 'string' ? err.error : typeof err.message === 'string' ? err.message : `HTTP ${res.status}`
      throw new APIError(res.status, message, typeof err.code === 'string' ? err.code : undefined)
    }
    return json as T
  }

  return {
    basePath: base,
    connections: () => request<ConnectionsResponse>('GET', '/connections'),
    revokeClient: (clientId: string) => request<unknown>('POST', `/connections/${enc(clientId)}/revoke`),
    setClientMode: (clientId: string, autonomy_mode: AutonomyMode) => request<unknown>('PATCH', `/connections/${enc(clientId)}`, { autonomy_mode }),
    createToken: (body: CreateTokenRequest) => request<CreateTokenResponse>('POST', '/tokens', body),
    revokeToken: (id: string) => request<unknown>('DELETE', `/tokens/${enc(id)}`),
    plans: (status?: string) => request<{ plans: Plan[] }>('GET', `/plans${status ? `?status=${enc(status)}` : ''}`),
    plan: (id: string) => request<{ plan: Plan }>('GET', `/plans/${enc(id)}`),
    approvePlan: (id: string, body: ApproveRequest) => request<ApproveResponse>('POST', `/plans/${enc(id)}/approve`, body),
    rejectPlan: (id: string, note: string) => request<{ status: string }>('POST', `/plans/${enc(id)}/reject`, { note }),
    activity: (limit = 50) => request<ActivityResponse>('GET', `/activity?limit=${limit}`),
    undo: (operationId: string) => request<UndoResponse>('POST', `/operations/${enc(operationId)}/undo`),
    policies: () => request<PoliciesResponse>('GET', '/policies'),
    savePolicy: (body: SavePolicyRequest) => request<unknown>('POST', '/policies', body),
    deleteRule: (id: string) => request<unknown>('DELETE', `/policies/${enc(id)}`),
    revokeGrant: (id: string) => request<unknown>('DELETE', `/grants/${enc(id)}`),
    problems: (resolved = false) => request<ProblemsResponse>('GET', `/problems?resolved=${resolved}`),
    resolveProblem: (id: string) => request<unknown>('POST', `/problems/${enc(id)}/resolve`),

    /**
     * Subscribes to the server's events (plan_updated, operation_applied, operation_undone). Returns the
     * unsubscribe function; a no-op where the browser has no EventSource (tests, old engines).
     */
    subscribe(onEvent: (event: MCPEvent) => void, onStatus?: (live: boolean) => void): () => void {
      const factory: EventSourceFactory | undefined = options.eventSource
        ?? (typeof EventSource === 'undefined' ? undefined : (url) => new EventSource(url, { withCredentials: true }))
      if (!factory) return () => {}
      const source = factory(`${base}/api/events`)
      source.addEventListener('open', () => onStatus?.(true))
      source.addEventListener('error', () => onStatus?.(false))
      for (const type of EVENT_TYPES) {
        source.addEventListener(type, (ev: Event) => {
          const raw = (ev as MessageEvent).data
          let data: unknown = {}
          try { data = typeof raw === 'string' && raw ? JSON.parse(raw) : {} } catch { return }
          onStatus?.(true)
          onEvent({ type, data } as MCPEvent)
        })
      }
      return () => source.close()
    },
  }
}

export type MCPClient = ReturnType<typeof createMCPClient>
