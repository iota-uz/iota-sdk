import { vi } from 'vitest'

const observers = new Set<{ callback: IntersectionObserverCallback; targets: Set<Element> }>()

/** jsdom has no layout, so tests say when the end of a list comes into view. */
export function stubIntersectionObserver(): void {
  observers.clear()
  vi.stubGlobal('IntersectionObserver', class {
    private readonly entry
    constructor(callback: IntersectionObserverCallback) { this.entry = { callback, targets: new Set<Element>() }; observers.add(this.entry) }
    observe(target: Element) { this.entry.targets.add(target) }
    unobserve(target: Element) { this.entry.targets.delete(target) }
    disconnect() { observers.delete(this.entry) }
  })
}

export function scrollToEnd(): void {
  for (const { callback, targets } of [...observers]) {
    const entries = [...targets].filter((target) => target.isConnected).map((target) => ({ target, isIntersecting: true }) as unknown as IntersectionObserverEntry)
    if (entries.length > 0) callback(entries, undefined as unknown as IntersectionObserver)
  }
}
