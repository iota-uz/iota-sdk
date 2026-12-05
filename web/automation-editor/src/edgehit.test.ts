import { describe, expect, it } from 'vitest'
import { edgeNear, lineDistance, pathPoints } from './edgehit'
import { directPath, routePath } from './route'

describe('edge hit test', () => {
  it('reads the polyline of a drawn path, rounded corners included', () => {
    expect(pathPoints('M10,0L10,40Q10,50 20,50L90,50')).toEqual([{ x: 10, y: 0 }, { x: 10, y: 40 }, { x: 10, y: 50 }, { x: 20, y: 50 }, { x: 90, y: 50 }])
    expect(pathPoints(routePath([{ x: 0, y: 0 }, { x: 0, y: 60 }, { x: 80, y: 60 }, { x: 80, y: 120 }], 10)).at(-1)).toEqual({ x: 80, y: 120 })
    expect(pathPoints(directPath({ x: 0, y: 0 }, { x: 100, y: 200 }))[0]).toEqual({ x: 0, y: 0 })
  })
  it('measures the distance to the nearest stretch', () => {
    const line = [{ x: 0, y: 0 }, { x: 0, y: 100 }, { x: 100, y: 100 }]
    expect(lineDistance({ x: 6, y: 50 }, line)).toBe(6)
    expect(lineDistance({ x: 50, y: 103 }, line)).toBe(3)
    expect(lineDistance({ x: -3, y: -4 }, line)).toBe(5)
    expect(lineDistance({ x: 1, y: 1 }, [{ x: 0, y: 0 }, { x: 0, y: 0 }])).toBeCloseTo(Math.SQRT2)
  })
  it('picks the edge whose line passes nearest, within 10 flow units, from the drawn edges only', () => {
    const root = document.createElement('div')
    root.innerHTML = '<svg><path class="ae-edge" data-edge="a.ok" d="M0,0L0,100"></path><path class="ae-edge" data-edge="b.ok" d="M20,0L20,100"></path><path class="ae-edge ae-edge--draft" d="M8,0L8,100"></path></svg>'
    expect(edgeNear({ x: 7, y: 50 }, root)).toBe('a.ok')
    expect(edgeNear({ x: 14, y: 50 }, root)).toBe('b.ok')
    expect(edgeNear({ x: 40, y: 50 }, root)).toBeNull()
  })
})
