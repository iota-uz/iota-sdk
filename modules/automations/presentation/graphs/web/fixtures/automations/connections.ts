import type { RPC } from '../../../../integrations/web/Integrations.solid.generated'
import { publishOAuthReturn } from '../../../../integrations/web/oauthPopup'
import type { EditorCatalog } from '../../../../../../../web/automation-editor/src/types'
import type { FakeOptions } from './fake'

const emailConnection = '00000000-0000-4000-8000-000000000153'
const receipt = 'a'.repeat(64)
const telegram = 'telegram_bot'
const openai = 'openai'
const imap = 'imap'
const callback = '?oauth_return&connected=' + emailConnection + '#oauth-receipt=' + receipt
const oauthStoreKey = 'fixture-oauth-connection'

export function completeFixtureOAuth() {
  localStorage.setItem(oauthStoreKey, emailConnection)
  publishOAuthReturn(window.location)
}

export function fixtureConnections(opts: FakeOptions) {
  if (!opts.connectorSetup) return undefined
  const botConnections: RPC['automations.connectors.list']['result']['connectors'][number]['connections'] = []
  let platformEnabled = false
  const configured = !opts.noConnectionKeys
  const oauthPresets = ['gmail', 'm365']

  function options(): Record<string, { id: string; name: string }[]> {
    return {
      [telegram]: [
        ...botConnections.map((conn) => ({ id: conn.id, name: conn.display_name ?? conn.name })),
        ...(opts.platformBot ? [{ id: 'platform:telegram_bot', name: 'Platform bot' }] : []),
      ],
      [openai]: platformEnabled ? [{ id: 'platform:openai', name: 'Platform key' }] : [],
      [imap]: localStorage.getItem(oauthStoreKey) === emailConnection ? [{ id: emailConnection, name: 'Support inbox' }] : [],
    }
  }

  function catalog(base: EditorCatalog): EditorCatalog {
    const available = options()
    const connection = { type: 'string' }
    const sourceNode = base.nodes.find((node) => node.type === 'telegram.send_message')!
    const send = {
      ...sourceNode, type: 'telegram.send', connected: available[telegram]!.length > 0, requires: [telegram], connector: telegram,
      params: { ...sourceNode.params, properties: { ...(sourceNode.params.properties as Record<string, unknown>), connection } },
    }
    const model = base.nodes.find((node) => node.type === 'ai.classify')!
    return {
      ...base,
      nodes: [
        ...base.nodes.filter((node) => node !== sourceNode && node !== model), send,
        ...(opts.telegram ? [{ ...send, type: 'dispatch', title: 'Dispatch', connected: true, requires: [],
          dispatch: { param: 'action', prefix: 'telegram.' } }] : []),
        { ...model, type: 'ai.llm', title: 'Ask a model', connected: platformEnabled, requires: [openai], connector: openai,
          params: { ...model.params, properties: { ...(model.params.properties as Record<string, unknown>), connection } } },
      ],
      events: [
        ...base.events.filter((event) => !event.key.startsWith('telegram.')),
        { key: 'telegram.message_received.v1', title: 'Telegram message received', group: 'Telegram', subject: 'none', payload: {},
          trigger_params: { type: 'object', properties: { connection } }, requires: [telegram], tenant_connection_only: true, connected: botConnections.length > 0 },
        { key: 'email.message_received.v1', title: 'Email received', group: 'Email', subject: 'none', payload: {},
          trigger_params: { type: 'object', properties: { connection } }, requires: [imap], connected: available[imap]!.length > 0 },
      ],
    }
  }

  const handlers: { [K in keyof RPC]?: (params: RPC[K]['params']) => RPC[K]['result'] } = {
    'automations.connectors.list': () => ({
      configured, can_manage: Boolean(opts.can.connections_manage), can_manage_secrets: false, secrets_configured: false,
      connectors: [
        { kind: telegram, title: 'Telegram', category: 'messaging', auth: 'api_key', icon: '', description: '', nodes: [], connections: botConnections, platform: null,
          credential_schema: { type: 'object', properties: { token: { type: 'string', title: 'Bot token', 'x-secret': true } }, required: ['token'] } },
        { kind: openai, title: 'OpenAI', category: 'ai', auth: 'api_key', icon: '', description: '', nodes: [], connections: [],
          credential_schema: {}, platform: { available: true, policy: 'opt_in', enabled_for_tenant: platformEnabled } },
        { kind: imap, title: 'Email (IMAP)', category: 'email', auth: 'custom', icon: '', description: '', nodes: [], connections: [],
          credential_schema: { type: 'object', properties: { preset: { type: 'string', title: 'Account', enum: ['custom', ...oauthPresets], 'x-oauth-client': { gmail: 'google', m365: 'microsoft' } } } },
          oauth_presets: oauthPresets, platform: null },
      ],
    }),
    'automations.connections.create': (params) => {
      if (!params.confirm?.includes('foreign_webhook@123456')) return { ok: false, error: 'confirmation_required', warnings: ['foreign_webhook@123456'] }
      const connection = {
        id: 'bot-' + (botConnections.length + 1), kind: params.kind, name: params.name, display_name: params.display_name ?? null,
        version: 1, identity: '@fixture_bot', status: 'connected' as const, status_reason: null, used_by: 0,
        created_at: '2026-12-07T00:00:00Z', updated_at: '2026-12-07T00:00:00Z', last_checked_at: null,
      }
      botConnections.push(connection)
      return { ok: true, connection }
    },
    'automations.platform.set_enabled': ({ enabled }) => { platformEnabled = enabled; return { ok: true } },
    'automations.connections.oauth_start': () => ({ authorize_url: callback, popup_receipt: receipt }),
  }

  const fetch = window.fetch.bind(window)
  window.fetch = async (input, init) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    if (!url.endsWith('/settings/integrations/rpc')) return fetch(input, init)
    const body = JSON.parse(String(init?.body)) as { id: number; method: keyof RPC; params: never }
    opts.calls.push({ method: body.method, params: body.params })
    return Response.json({ jsonrpc: '2.0', id: body.id, result: handlers[body.method]?.(body.params) })
  }

  return { catalog, options }
}
