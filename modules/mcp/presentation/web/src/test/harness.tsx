import type { JSX } from 'solid-js'
import { vi } from 'vitest'
import { createMCPClient, type EventSourceFactory } from '../api'
import { MCPProvider } from '../context'

export interface Call { method: string; url: string; body?: unknown }

/** A fetch that answers by "METHOD /path" (path after /mcp-ui/api) and records every call. */
export function fakeServer(routes: Record<string, unknown | ((body: unknown) => unknown)>) {
  const calls: Call[] = []
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    const body = init?.body ? JSON.parse(String(init.body)) : undefined
    calls.push({ method, url, body })
    const path = url.replace(/^\/mcp-ui\/api/, '')
    const key = `${method} ${path}`
    const route = routes[key] ?? routes[`${method} ${path.split('?')[0]}`]
    if (route === undefined) return new Response(JSON.stringify({ error: `no route ${key}` }), { status: 404 })
    const value = typeof route === 'function' ? (route as (b: unknown) => unknown)(body) : route
    if (value instanceof Response) return value
    return new Response(JSON.stringify(value ?? {}), { status: 200, headers: { 'Content-Type': 'application/json' } })
  })
  return { fetch, calls }
}

/** An event stream the test pushes named events into. */
export function fakeEvents() {
  const listeners = new Map<string, ((ev: Event) => void)[]>()
  const factory: EventSourceFactory = () => ({
    addEventListener: (type, l) => listeners.set(type, [...(listeners.get(type) ?? []), l]),
    close: () => listeners.clear(),
  })
  const emit = (type: string, data: unknown) => {
    for (const l of listeners.get(type) ?? []) l(new MessageEvent(type, { data: JSON.stringify(data) }))
  }
  return { factory, emit }
}

export function withProvider(server: ReturnType<typeof fakeServer>, children: () => JSX.Element, events = fakeEvents(), lang = 'en') {
  const client = createMCPClient({ fetch: server.fetch, eventSource: events.factory })
  return () => <MCPProvider client={client} lang={lang}>{children()}</MCPProvider>
}
