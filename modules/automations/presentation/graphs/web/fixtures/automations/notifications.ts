import type { CatalogNode, EditorCatalog } from '../../../../../../../web/automation-editor/src/types'
import type { RPC } from '../../Automations.solid.generated'

/**
 * The section «Notifications» (#1351) of the fake backend: native events of two modules, one event still on
 * its rule (a prior setup), a notification graph whose two events reach one delivery step, and a migrated
 * graph without an owner that needs attention.
 */
export const KASKO_GRAPH = '00000000-0000-4000-8000-0000000001a1'
export const CRM_GRAPH = '00000000-0000-4000-8000-0000000001a2'
export const OPERATORS = '00000000-0000-4000-8000-00000000c001'

type Result = RPC['automations.notifications']['result']
type Graph = { name: string; run_as: 'owner' | 'initiator'; triggers: { id: string; event: string }[]; nodes: { id: string; type: string; params: Record<string, unknown> }[]; edges: { from: { node: string; outcome: string }; to: string }[] }

const SIGNED = 'kasko.policy.signed.v1'
const PAID = 'kasko.policy.paid.v1'
const CLAIM = 'kasko.claim.opened.v1'
const ASSIGNED = 'crm.client.assigned.v1'
const ACCESS = 'access.request.submitted.v1'
const WON = 'crm.deal.won.v1'
const buyer = { key: 'buyer', name: 'Buyer' }
const operator = { key: 'operator', name: 'Operator on duty' }

/** The node type of #1351 as the catalog shows it (pkg/automation/builtin/notify/deliver_rule.go). */
export const deliverRuleNode: CatalogNode = {
  type: 'notifications.deliver_rule', title: 'Deliver the event notification', group: 'Notifications', behavior: 'effect',
  description: 'Sends the notification of the event that started the run to the recipients, on the channels and at the level chosen.',
  params: {
    type: 'object', required: ['recipients'], additionalProperties: false,
    properties: {
      recipients: {
        type: 'object', title: 'Recipients', additionalProperties: false,
        properties: {
          users: { type: 'array', maxItems: 1000, items: { type: 'integer', minimum: 1 } },
          groups: { type: 'array', maxItems: 200, items: { type: 'string' } },
          roles: { type: 'array', maxItems: 200, items: { type: 'integer', minimum: 1 } },
          recipient_keys: { type: 'array', maxItems: 20, items: { type: 'string' }, 'x-event-participants': true },
        },
      },
      channels: { type: 'array', title: 'Channels', maxItems: 10, items: { type: 'string' } },
      level: { title: 'Level', enum: ['info', 'success', 'warning', 'error'], description: 'absent: the event\'s default level' },
    },
  },
  outcomes: ['sent', 'no_recipients', 'failed'], outcome_rule: { fixed: ['sent', 'no_recipients', 'failed'] }, expressions: [], templates: [], output: null,
}

/** The events of the notification graphs in the editor's catalog, with their recipient keys (participants). */
export function notificationCatalog(base: EditorCatalog): EditorCatalog {
  const ev = (key: string, title: string, group: string, participants: string[]) => ({ key, title, group, subject: 'none', payload: { type: 'object' }, trigger_params: null, participants })
  return {
    ...base,
    events: [
      ...base.events,
      ev(SIGNED, 'KASKO policy signed', 'KASKO', ['buyer', 'operator']),
      ev(PAID, 'KASKO policy paid', 'KASKO', ['operator']),
      ev(CLAIM, 'KASKO claim opened', 'KASKO', ['buyer', 'operator']),
      ev(ASSIGNED, 'Client assigned to a manager', 'CRM', ['assignee']),
      ev(WON, 'Deal won', 'CRM', []),
    ],
    nodes: [...base.nodes, deliverRuleNode],
  }
}

/** The KASKO graph: two events → one delivery step. `split`: the step also names «buyer», which «paid» lacks. */
export function kaskoGraph(split: boolean): Graph {
  return {
    name: 'Notifications: KASKO', run_as: 'owner',
    triggers: [{ id: 'signed', event: SIGNED }, { id: 'paid', event: PAID }],
    nodes: [
      { id: 'deliver', type: 'notifications.deliver_rule', params: { recipients: { users: [2], groups: [OPERATORS], recipient_keys: split ? ['operator', 'buyer'] : ['operator'] }, channels: ['in_app', 'email'] } },
      { id: 'fin', type: 'end', params: {} },
    ],
    edges: [
      { from: { node: 'signed', outcome: 'fired' }, to: 'deliver' },
      { from: { node: 'paid', outcome: 'fired' }, to: 'deliver' },
      { from: { node: 'deliver', outcome: 'sent' }, to: 'fin' },
      { from: { node: 'deliver', outcome: 'no_recipients' }, to: 'fin' },
      { from: { node: 'deliver', outcome: 'failed' }, to: 'fin' },
    ],
  }
}

export function crmGraph(): Graph {
  return {
    name: 'Notifications: CRM', run_as: 'owner',
    triggers: [{ id: 'won', event: WON }],
    nodes: [
      { id: 'deliver', type: 'notifications.deliver_rule', params: { recipients: { roles: [2] } } },
      { id: 'fin', type: 'end', params: {} },
    ],
    edges: [{ from: { node: 'won', outcome: 'fired' }, to: 'deliver' }, { from: { node: 'deliver', outcome: 'sent' }, to: 'fin' }],
  }
}

export function seedNotifications(can: Result['can'], empty: boolean): Result {
  if (empty) return { events: [], graphs: [], attention: [], channels: CHANNELS, can, channels_path: '/settings/notifications/channels' }
  const kasko = { id: KASKO_GRAPH, name: 'Notifications: KASKO', enabled: true, delivers: true }
  return {
    events: [
      { key: SIGNED, module: 'KASKO', title: 'KASKO policy signed', description: 'A client signed a KASKO policy.', native: true, graphs: [kasko], recipient_keys: [buyer, operator] },
      { key: PAID, module: 'KASKO', title: 'KASKO policy paid', description: 'The first payment of a policy arrived.', native: true, graphs: [kasko], recipient_keys: [operator] },
      { key: CLAIM, module: 'KASKO', title: 'KASKO claim opened', description: 'A client reported an insured event.', native: true, graphs: [], recipient_keys: [buyer, operator] },
      { key: ASSIGNED, module: 'CRM', title: 'Client assigned to a manager', description: '', native: true, graphs: [], recipient_keys: [{ key: 'assignee', name: 'Assigned manager' }] },
      {
        key: ACCESS, module: 'Users', title: 'Access requested', description: 'An employee asked for a permission.', native: true, graphs: [],
        recipient_keys: [{ key: 'approvers', name: 'Approvers of the request' }],
        legacy: { enabled: true, users: [], groups: [], roles: [], recipient_keys: ['Approvers of the request'], channels: ['in_app', 'email'], params: { users: [], groups: [], roles: [], recipient_keys: ['approvers'], channels: ['in_app', 'email'], level: '' } },
      },
      { key: WON, module: 'CRM', title: 'Deal won', description: 'A deal moved to «Won».', native: true, graphs: [{ id: CRM_GRAPH, name: 'Notifications: CRM', enabled: false, delivers: true }], recipient_keys: [] },
      {
        key: 'core.password.reset', module: 'Users', title: 'Password reset requested', description: '', native: false, graphs: [], recipient_keys: [],
        legacy: { enabled: true, users: ['Dilnoza Karimova'], groups: ['Support'], roles: [], recipient_keys: [], channels: ['in_app', 'email'], params: { users: [], groups: [], roles: [], recipient_keys: [], channels: ['in_app', 'email'], level: '' } },
      },
    ],
    graphs: [
      { id: KASKO_GRAPH, name: 'Notifications: KASKO', enabled: true, version: 3, nodes: [{ id: 'deliver', events: [SIGNED, PAID], recipient_keys: ['operator'] }] },
      { id: CRM_GRAPH, name: 'Notifications: CRM', enabled: false, version: 1, nodes: [{ id: 'deliver', events: [WON], recipient_keys: [] }] },
    ],
    attention: [{ id: CRM_GRAPH, name: 'Notifications: CRM', reason: 'no_owner' }],
    channels: CHANNELS,
    can,
    channels_path: '/settings/notifications/channels',
  }
}

const CHANNELS = [{ key: 'in_app', label: 'In the app' }, { key: 'email', label: 'Email' }, { key: 'telegram', label: 'Telegram' }]

const PEOPLE = [
  'Aziz Rakhimov', 'Dilnoza Karimova', 'Bobur Aliev', 'Malika Yusupova', 'Jasur Tursunov', 'Nodira Saidova', 'Otabek Nazarov', 'Kamola Ergasheva',
  'Sardor Umarov', 'Gulnora Xasanova', 'Rustam Qodirov', 'Feruza Mirzayeva', 'Akmal Islomov', 'Zarina Abdullayeva', 'Timur Sobirov', 'Lola Rahimova',
  'Sherzod Karimov', 'Madina Olimova', 'Ulugbek Shodiyev', 'Nigora Toshpulatova', 'Anvar Ibragimov', 'Shahnoza Valiyeva', 'Doniyor Ahmedov', 'Yulduz Hamidova',
]
export const USERS = PEOPLE.map((name, i) => ({ id: String(i + 1), label: name, hint: `${name.split(' ')[0]!.toLowerCase()}@acme.test` }))
export const GROUPS = [
  { id: OPERATORS, label: 'Operators', hint: '12 people' },
  { id: '00000000-0000-4000-8000-00000000c002', label: 'Support', hint: '5 people' },
  { id: '00000000-0000-4000-8000-00000000c003', label: 'Sales', hint: '8 people' },
]
export const ROLES = [{ id: '1', label: 'Administrator' }, { id: '2', label: 'Manager' }, { id: '3', label: 'Operator' }]

/** automations.recipients: people a page of 20 at a time, groups and roles whole (the server filters by the query). */
export function recipients(p: RPC['automations.recipients']['params']): RPC['automations.recipients']['result'] {
  const q = p.query.trim().toLowerCase()
  if (p.kind === 'users') {
    if (p.ids.length > 0) return { items: USERS.filter((u) => p.ids.includes(u.id)), has_more: false }
    const hit = USERS.filter((u) => !q || u.label.toLowerCase().includes(q) || u.hint.includes(q))
    const page = hit.slice(p.offset, p.offset + 20)
    return { items: page, has_more: p.offset + page.length < hit.length }
  }
  const all = p.kind === 'groups' ? GROUPS : ROLES
  return { items: all.filter((x) => !q || x.label.toLowerCase().includes(q)), has_more: false }
}

/** The triggers whose runs reach a node, following the edges through any steps between. */
export function triggersReaching(graph: Graph, nodeId: string): Graph['triggers'] {
  return graph.triggers.filter((trigger) => {
    const seen = new Set([trigger.id])
    const queue = [trigger.id]
    while (queue.length > 0) {
      const current = queue.shift()!
      for (const edge of graph.edges) {
        if (edge.from.node !== current || seen.has(edge.to)) continue
        if (edge.to === nodeId) return true
        seen.add(edge.to)
        queue.push(edge.to)
      }
    }
    return false
  })
}

/** Whether `from` reaches `to` by a path that does not start with a direct edge between them. */
function reachesOtherwise(graph: Graph, from: string, to: string): boolean {
  const seen = new Set([from])
  const queue = graph.edges.filter((e) => e.from.node === from && e.to !== to).map((e) => e.to)
  while (queue.length > 0) {
    const cur = queue.shift()!
    if (cur === to) return true
    if (seen.has(cur)) continue
    seen.add(cur)
    for (const e of graph.edges) if (e.from.node === cur) queue.push(e.to)
  }
  return false
}

/** The delivery steps of a graph as the section lists them: the events that reach each and the keys it names. */
export function deliverySteps(graph: Graph): { id: string; events: string[]; recipient_keys: string[] }[] {
  return graph.nodes.filter((n) => n.type === 'notifications.deliver_rule').map((n) => ({
    id: n.id,
    events: [...new Set(triggersReaching(graph, n.id).map((tr) => tr.event))],
    recipient_keys: [...(((n.params.recipients ?? {}) as { recipient_keys?: string[] }).recipient_keys ?? [])],
  }))
}

/**
 * Validation of delivery steps as the server's (CheckNode): a recipient key that a trigger event reaching
 * the step lacks (straight or through other steps) is an error naming the event. The fix that moves the event
 * to its own step is offered only when it resolves the error: the trigger reaches the step only by a direct
 * edge, and the copy without the keys still names somebody.
 */
export function checkDeliverSteps(graph: Graph, catalog: EditorCatalog): NonNullable<RPC['automations.validate']['result']['errors']> {
  const out: NonNullable<RPC['automations.validate']['result']['errors']> = []
  graph.nodes.forEach((node, index) => {
    if (node.type !== 'notifications.deliver_rule') return
    const rec = (node.params.recipients ?? {}) as { users?: unknown[]; groups?: unknown[]; roles?: unknown[]; recipient_keys?: string[] }
    const keys = rec.recipient_keys ?? []
    for (const trigger of triggersReaching(graph, node.id)) {
      const event = catalog.events.find((e) => e.key === trigger.event)
      const declared = new Set(event?.participants ?? [])
      const missing = keys.filter((k) => !declared.has(k))
      if (missing.length === 0) continue
      const kept = keys.filter((k) => declared.has(k))
      const somebody = kept.length + (rec.users?.length ?? 0) + (rec.groups?.length ?? 0) + (rec.roles?.length ?? 0) > 0
      const direct = graph.edges.some((e) => e.from.node === trigger.id && e.to === node.id) && !reachesOtherwise(graph, trigger.id, node.id)
      out.push({
        path: `nodes[${index}].params.recipients.recipient_keys`, code: 'recipient_key_not_declared',
        message: `event "${event?.title ?? trigger.event}" (trigger ${trigger.id}) has no recipient "${missing.join('", "')}": move the event to its own delivery node`,
        ...(somebody && direct ? { fix: { remove: '', label: 'Move the event to its own delivery node', split: { trigger: trigger.id, event: trigger.event, node: node.id, drop: { 'recipients.recipient_keys': missing }, require: ['recipients.users', 'recipients.groups', 'recipients.roles', 'recipients.recipient_keys'] } } } : {}),
      })
    }
  })
  return out
}
