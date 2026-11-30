// Fixes of validation issues; loaded with the validation panel, not with the canvas.
import { takenIds, uniqueId } from './graph'
import type { AutomationGraph, GraphError, SplitFix } from './types'

/** A fix path the editor can apply: a top-level param of a node ("nodes[2].params.tool_schema"). */
export function removablePath(path: string): { index: number; param: string } | null {
  const m = /^nodes\[(\d+)\]\.params\.([^.[\]]+)$/.exec(path)
  return m ? { index: Number(m[1]), param: m[2]! } : null
}

/** The graph with an issue's fix applied (the param removed), or null when the path is not one it can remove. */
export function applyFix(graph: AutomationGraph, path: string): AutomationGraph | null {
  const at = removablePath(path)
  const node = at ? graph.nodes[at.index] : undefined
  if (!at || !node || !node.params || !(at.param in node.params)) return null
  const { [at.param]: _removed, ...params } = node.params as Record<string, unknown>
  const nodes = graph.nodes.slice()
  nodes[at.index] = { ...node, params }
  return { ...graph, nodes }
}

/**
 * The graph with a split applied: the trigger gets its own copy of the node (the node's type, its current
 * params without the split's `drop` values, and the node's outgoing edges), and the trigger's edges to the
 * node go to the copy. `copy` is the new node's id. Null when the split no longer fits the graph: the trigger
 * or the node is gone, the trigger's event is not the one the split was judged for, the trigger does not lead straight to the node or reaches it another way as well (a
 * step between them is shared, so moving it is the author's), or the copy would keep none of the `require`
 * params (it would resolve nothing).
 */
export function applySplit(graph: AutomationGraph, split: SplitFix): { graph: AutomationGraph; copy: string } | null {
  const node = graph.nodes.find((n) => n.id === split.node)
  const trigger = graph.triggers.find((tr) => tr.id === split.trigger)
  // The trigger's event changed since the check: the split judged for the old one may drop what the new one has.
  if (!node || !trigger || (split.event && split.event !== trigger.event)) return null
  const direct = graph.edges.filter((e) => e.from.node === trigger.id && e.to === node.id)
  if (direct.length === 0 || reachesOtherwise(graph, trigger.id, node.id)) return null
  // An id holds at most 40 characters: room is kept for the copy's «_N».
  const copy = uniqueId(node.id.length > 36 ? node.id.slice(0, 36).replace(/_+$/, '') : node.id, takenIds(graph))
  const outgoing = graph.edges.filter((e) => e.from.node === node.id).map((e) => ({ from: { node: copy, outcome: e.from.outcome }, to: e.to }))
  const edges = graph.edges.map((e) => (e.from.node === trigger.id && e.to === node.id ? { from: { ...e.from }, to: copy } : e))
  const at = graph.nodes.indexOf(node)
  // An edit made since the check removed every dropped value: the issue is resolved, nothing to split.
  if (!holdsDropped(node.params, split.drop ?? {})) return null
  const params = dropValues(structuredClone((node.params ?? {}) as Record<string, unknown>), split.drop ?? {})
  if (split.require?.length && !split.require.some((path) => nonEmptyList(params, path))) return null
  const nodes = [...graph.nodes.slice(0, at + 1), { id: copy, type: node.type, params }, ...graph.nodes.slice(at + 1)]
  return { graph: { ...graph, nodes, edges: [...edges, ...outgoing] }, copy }
}

/**
 * Removes, from each list param named by a dotted path, the values listed for it; a list left empty is
 * removed. A path that does not lead to a list is left as it is. Mutates and returns `params` (a copy).
 */
function dropValues(params: Record<string, unknown>, drop: Record<string, string[]>): Record<string, unknown> {
  for (const [path, values] of Object.entries(drop)) {
    const keys = path.split('.')
    const last = keys.pop()!
    let parent: unknown = params
    for (const key of keys) parent = isRecord(parent) ? parent[key] : undefined
    if (!isRecord(parent) || !Array.isArray(parent[last])) continue
    const gone = new Set(values)
    const kept = (parent[last] as unknown[]).filter((v) => !gone.has(v as string))
    if (kept.length === 0) delete parent[last]
    else parent[last] = kept
  }
  return params
}

/** Whether `from` reaches `to` by a path that does not start with a direct edge between them. */
function reachesOtherwise(graph: AutomationGraph, from: string, to: string): boolean {
  const next = new Map<string, string[]>()
  for (const e of graph.edges) {
    if (e.from.node === from && e.to === to) continue
    next.set(e.from.node, [...(next.get(e.from.node) ?? []), e.to])
  }
  const seen = new Set([from])
  const queue = [from]
  while (queue.length > 0) {
    for (const n of next.get(queue.shift()!) ?? []) {
      if (n === to) return true
      if (!seen.has(n)) { seen.add(n); queue.push(n) }
    }
  }
  return false
}

/** Whether a list param named by a dotted path of `drop` still holds one of the values listed for it. */
function holdsDropped(params: unknown, drop: Record<string, string[]>): boolean {
  return Object.entries(drop).some(([path, values]) => {
    let at: unknown = params
    for (const key of path.split('.')) at = isRecord(at) ? at[key] : undefined
    return Array.isArray(at) && at.some((v) => values.includes(v as string))
  })
}

/** Whether the param at a dotted path is a non-empty list. */
function nonEmptyList(params: Record<string, unknown>, path: string): boolean {
  let at: unknown = params
  for (const key of path.split('.')) at = isRecord(at) ? at[key] : undefined
  return Array.isArray(at) && at.length > 0
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/** What applying an issue's fix gives: the graph, and the id of a node the fix added (placed near `near`). */
export type FixResult = { graph: AutomationGraph; added?: { id: string; near: string } }

/** Applies an issue's fix (a split or a removal), or null when the editor cannot apply it to this graph. */
export function fixOf(graph: AutomationGraph, fix: NonNullable<GraphError['fix']>): FixResult | null {
  if (fix.split) {
    const done = applySplit(graph, fix.split)
    return done ? { graph: done.graph, added: { id: done.copy, near: fix.split.node } } : null
  }
  const next = applyFix(graph, fix.remove)
  return next ? { graph: next } : null
}
