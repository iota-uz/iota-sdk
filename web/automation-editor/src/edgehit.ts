// The edge under the pointer (the canvas's hit test, instead of a hit path per edge, which doubled the style,
// layout and paint work of a whole-graph replacement, #1352 bench). A chunk of its own, fetched when the canvas
// mounts, so the canvas chunk stays within its size budget; until it arrives no edge takes the pointer.
import type { Point } from './route'

/** How far `p` lies from the polyline `line`. */
export function lineDistance(p: Point, line: readonly Point[]): number {
  let best = Infinity
  for (let i = 1; i < line.length; i += 1) {
    const a = line[i - 1]!
    const dx = line[i]!.x - a.x
    const dy = line[i]!.y - a.y
    const k = Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / (dx * dx + dy * dy || 1)))
    best = Math.min(best, Math.hypot(p.x - a.x - k * dx, p.y - a.y - k * dy))
  }
  return best
}

/**
 * The points of an edge's path `d` in order (M, L and Q coordinates): its polyline, the corner of a rounded
 * turn included, which is within a few px of the drawn curve.
 */
export function pathPoints(d: string): Point[] {
  const n = d.match(/-?\d+(?:\.\d+)?(?:e-?\d+)?/g)?.map(Number) ?? []
  const out: Point[] = []
  for (let i = 1; i < n.length; i += 2) out.push({ x: n[i - 1]!, y: n[i]! })
  return out
}

const parsed = new Map<string, Point[]>()

/**
 * The `data-edge` key of the drawn edge (path.ae-edge[data-edge] under `root`) whose line passes nearest
 * `p` (flow coordinates), within `within` flow units (the reference editor's 20 px hit stroke), or null.
 */
export function edgeNear(p: Point, root: Element, within = 10): string | null {
  let best: string | null = null
  let near = within
  for (const el of root.querySelectorAll('path.ae-edge[data-edge]')) {
    const d = el.getAttribute('d') ?? ''
    let line = parsed.get(d)
    if (!line) {
      if (parsed.size > 4000) parsed.clear()
      parsed.set(d, (line = pathPoints(d)))
    }
    const distance = lineDistance(p, line)
    if (distance < near) {
      near = distance
      best = el.getAttribute('data-edge')
    }
  }
  return best
}
