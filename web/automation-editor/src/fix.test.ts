import { describe, expect, it } from 'vitest'
import type { AutomationGraph } from './types'
import { applyFix, applySplit, removablePath } from './fix'

const graph = {
  name: 'g', triggers: [], edges: [],
  nodes: [{ id: 'call', type: 'mcp_tool', params: { tool: 'weather', tool_schema: { hash: 'x', input_schema: {} } } }],
} as unknown as AutomationGraph

describe('issue fixes', () => {
  it('removes a top-level param of a node, and nothing else', () => {
    const next = applyFix(graph, 'nodes[0].params.tool_schema')
    expect(next?.nodes[0]?.params).toEqual({ tool: 'weather' })
    expect((graph.nodes[0]!.params as Record<string, unknown>).tool_schema).toBeDefined()
  })
  it('refuses paths it cannot apply', () => {
    expect(removablePath('nodes[0].params.a.b')).toBeNull()
    expect(removablePath('triggers[0].params.a')).toBeNull()
    expect(applyFix(graph, 'nodes[3].params.tool_schema')).toBeNull()
    expect(applyFix(graph, 'nodes[0].params.missing')).toBeNull()
  })
})

describe('a fix follows its node', () => {
  it('names the same node after a node before it is removed', async () => {
    const { rebaseErrors } = await import('./validation')
    const two = {
      name: 'g', triggers: [], edges: [],
      nodes: [{ id: 'first', type: 'mcp_tool', params: { tool_schema: {} } }, { id: 'second', type: 'mcp_tool', params: { tool_schema: {} } }],
    } as unknown as AutomationGraph
    const warning = { path: 'nodes[1].params.tool_schema', message: 'changed', code: 'tool_schema_changed', fix: { remove: 'nodes[1].params.tool_schema', label: 'Update' } }
    const without = { ...two, nodes: [two.nodes[1]!] } as AutomationGraph
    const [moved] = rebaseErrors([warning], two, without)
    expect(moved?.path).toBe('nodes[0].params.tool_schema')
    expect(moved?.fix?.remove).toBe('nodes[0].params.tool_schema')
    const fixed = applyFix(without, moved!.fix!.remove)
    expect((fixed?.nodes[0]?.params as Record<string, unknown>).tool_schema).toBeUndefined()
    // The flagged node gone: its fix is gone too.
    expect(rebaseErrors([warning], two, { ...two, nodes: [two.nodes[0]!] } as AutomationGraph)).toEqual([])
  })
})

// A notification graph: two events reach one delivery node; the second lacks the recipient key «buyer».
const shared = {
  name: 'Notifications: KASKO', run_as: 'owner',
  triggers: [{ id: 'signed', event: 'kasko.signed' }, { id: 'paid', event: 'kasko.paid' }],
  nodes: [
    { id: 'deliver', type: 'notifications.deliver_rule', params: { recipients: { users: [7], recipient_keys: ['buyer'] }, channels: ['email'] } },
    { id: 'fin', type: 'end', params: {} },
  ],
  edges: [
    { from: { node: 'signed', outcome: 'fired' }, to: 'deliver' },
    { from: { node: 'paid', outcome: 'fired' }, to: 'deliver' },
    { from: { node: 'deliver', outcome: 'sent' }, to: 'fin' },
    { from: { node: 'deliver', outcome: 'no_recipients' }, to: 'fin' },
  ],
} as unknown as AutomationGraph
const split = { trigger: 'paid', event: 'kasko.paid', node: 'deliver', drop: { 'recipients.recipient_keys': ['buyer'] } }

describe('a split fix', () => {
  it('gives the trigger its own copy of the node without the dropped values, and the node\'s outgoing edges', async () => {
    const { applySplit } = await import('./fix')
    const done = applySplit(shared, split)
    expect(done?.copy).toBe('deliver_2')
    const g = done!.graph
    expect(g.nodes.map((n) => n.id)).toEqual(['deliver', 'deliver_2', 'fin'])
    expect(g.nodes[1]).toEqual({ id: 'deliver_2', type: 'notifications.deliver_rule', params: { recipients: { users: [7] }, channels: ['email'] } })
    // The trigger's edge goes to the copy; the other trigger keeps the original.
    expect(g.edges).toContainEqual({ from: { node: 'paid', outcome: 'fired' }, to: 'deliver_2' })
    expect(g.edges).toContainEqual({ from: { node: 'signed', outcome: 'fired' }, to: 'deliver' })
    expect(g.edges).not.toContainEqual({ from: { node: 'paid', outcome: 'fired' }, to: 'deliver' })
    expect(g.edges).toContainEqual({ from: { node: 'deliver_2', outcome: 'sent' }, to: 'fin' })
    expect(g.edges).toContainEqual({ from: { node: 'deliver_2', outcome: 'no_recipients' }, to: 'fin' })
    // The original is untouched, and its params are copied, not shared.
    expect(g.nodes[0]).toBe(shared.nodes[0])
    expect(shared.edges).toHaveLength(4)
    expect((g.nodes[1]!.params as { recipients: unknown }).recipients).not.toBe((shared.nodes[0]!.params as { recipients: unknown }).recipients)
    expect((shared.nodes[0]!.params as { recipients: { recipient_keys: string[] } }).recipients.recipient_keys).toEqual(['buyer'])
  })
  it('copies the node\'s params as they are now: edits made after the check are kept', async () => {
    const { applySplit } = await import('./fix')
    // After the check the author removed user 7, added user 9 and a key «operator».
    const edited = { ...shared, nodes: [{ ...shared.nodes[0]!, params: { recipients: { users: [9], recipient_keys: ['operator', 'buyer'] }, channels: ['email', 'in_app'] } }, shared.nodes[1]!] } as AutomationGraph
    const copy = applySplit(edited, split)!.graph.nodes[1]!
    expect(copy.params).toEqual({ recipients: { users: [9], recipient_keys: ['operator'] }, channels: ['email', 'in_app'] })
    // A path that is not a list is left alone.
    const odd = applySplit(edited, { ...split, drop: { 'recipients.users.x': ['9'], channels: ['email'] } })!.graph.nodes[1]!
    expect(odd.params).toEqual({ recipients: { users: [9], recipient_keys: ['operator', 'buyer'] }, channels: ['in_app'] })
  })
  it('refuses a split that no longer fits the graph', async () => {
    const { applySplit } = await import('./fix')
    expect(applySplit(shared, { ...split, trigger: 'gone' })).toBeNull()
    expect(applySplit(shared, { ...split, node: 'gone' })).toBeNull()
    // The trigger's event changed since the check: the split judged for the old event does not apply.
    const moved = { ...shared, triggers: shared.triggers.map((tr) => (tr.id === 'paid' ? { ...tr, event: 'kasko.renewed' } : tr)) } as AutomationGraph
    expect(applySplit(moved, split)).toBeNull()
    // The trigger reaches the node through a shared step: not a straight edge to move.
    const through = { ...shared, edges: shared.edges.map((e) => (e.from.node === 'paid' ? { ...e, to: 'fin' } : e)) } as AutomationGraph
    expect(applySplit(through, split)).toBeNull()
  })
  it('fixOf names the added node and where it goes; a removal adds nothing', async () => {
    const { fixOf } = await import('./fix')
    expect(fixOf(shared, { remove: '', label: 'Move', split })?.added).toEqual({ id: 'deliver_2', near: 'deliver' })
    const removed = fixOf(graph, { remove: 'nodes[0].params.tool_schema', label: 'Update' })
    expect(removed?.added).toBeUndefined()
    expect(removed?.graph.nodes[0]?.params).toEqual({ tool: 'weather' })
    expect(fixOf(shared, { remove: '', label: 'Move' })).toBeNull()
  })
  it('a split names its trigger and node by id, so it applies after other edits and not once they are gone', () => {
    const edited = { ...shared, nodes: [{ id: 'first', type: 'end', params: {} }, ...shared.nodes] } as AutomationGraph
    expect(applySplit(edited, split)).not.toBeNull()
    const noTrigger = { ...edited, triggers: [edited.triggers[0]!] } as AutomationGraph
    expect(applySplit(noTrigger, split)).toBeNull()
    // The author removed «buyer» from the node after the check: nothing is left to split off.
    const resolved = { ...edited, nodes: edited.nodes.map((n) => (n.id === 'deliver' ? { ...n, params: { recipients: { users: [7] }, channels: ['email'] } } : n)) } as AutomationGraph
    expect(applySplit(resolved, split)).toBeNull()
  })
})

describe('a split that would resolve nothing', () => {
  const base = (recipients: Record<string, unknown>, extraEdges: AutomationGraph['edges'] = []): AutomationGraph => ({
    name: 'n', triggers: [{ id: 'paid', event: 'kasko.policy.paid.v1' }],
    nodes: [{ id: 'deliver', type: 'notifications.deliver_rule', params: { recipients } }, { id: 'vip', type: 'branch', params: { expression: 'true' } }],
    edges: [{ from: { node: 'paid', outcome: 'fired' }, to: 'deliver' }, ...extraEdges],
  } as unknown as AutomationGraph)
  const split = { trigger: 'paid', node: 'deliver', drop: { 'recipients.recipient_keys': ['buyer'] }, require: ['recipients.users', 'recipients.recipient_keys'] }

  it('is not applied when the copy would name nobody', () => {
    expect(applySplit(base({ users: [], recipient_keys: ['buyer'] }), split)).toBeNull()
    expect(applySplit(base({ users: [7], recipient_keys: ['buyer'] }), split)).not.toBeNull()
  })

  it('is not applied when the trigger also reaches the node another way', () => {
    const g = base({ users: [7], recipient_keys: ['buyer'] }, [
      { from: { node: 'paid', outcome: 'fired' }, to: 'vip' }, { from: { node: 'vip', outcome: 'true' }, to: 'deliver' },
    ])
    expect(applySplit(g, split)).toBeNull()
  })
})

describe('the copy of a split', () => {
  it('keeps its id within the 40 characters of an id', () => {
    const id = 'deliver_to_the_operators_of_the_branches'
    expect(id.length).toBe(40)
    const g = {
      name: 'n', triggers: [{ id: 'paid', event: 'e' }],
      nodes: [{ id, type: 'notifications.deliver_rule', params: { recipients: { users: [7], recipient_keys: ['buyer'] } } }],
      edges: [{ from: { node: 'paid', outcome: 'fired' }, to: id }],
    } as unknown as AutomationGraph
    const done = applySplit(g, { trigger: 'paid', node: id, drop: { 'recipients.recipient_keys': ['buyer'] } })
    expect(done).not.toBeNull()
    expect(done!.copy.length).toBeLessThanOrEqual(40)
    expect(/^[a-z][a-z0-9_]{0,39}$/.test(done!.copy)).toBe(true)
  })
})
