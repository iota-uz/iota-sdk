import { createContext, createSignal, onCleanup, onMount, useContext, type Accessor, type JSX } from 'solid-js'
import { createMCPClient, type EventSourceFactory, type FetchLike, type MCPClient, type MCPEvent } from './api'
import { baseLang, createTranslator, type HostTranslate, type Messages, type Translate } from './i18n'

/** What every screen shares: the API client, the words, the page routes and the server's events. */
export interface MCPContextValue {
  client: MCPClient
  t: Translate
  lang: string
  /** Where the screens' own pages live (/mcp): links to /mcp/plans/{id} and the like. */
  routeBase: string
  /** The clock the countdowns and relative times read, ticking every second. */
  now: Accessor<number>
  /** Whether the event stream is connected. */
  live: Accessor<boolean>
  /** Listens to the server's events; returns the unsubscribe function. */
  onEvent: (listener: (event: MCPEvent) => void) => () => void
}

const Ctx = createContext<MCPContextValue>()

export interface MCPProviderProps {
  basePath?: string
  routeBase?: string
  lang?: string
  messages?: Partial<Messages>
  t?: HostTranslate
  fetch?: FetchLike
  eventSource?: EventSourceFactory
  /** A ready client (tests, hosts that wrap fetch); basePath, fetch and eventSource are then ignored. */
  client?: MCPClient
  children: JSX.Element
}

export function MCPProvider(props: MCPProviderProps) {
  const client = props.client ?? createMCPClient({ basePath: props.basePath, fetch: props.fetch, eventSource: props.eventSource })
  const lang = baseLang(props.lang ?? (typeof document === 'undefined' ? 'en' : document.documentElement.lang))
  const t = createTranslator({ lang, messages: props.messages, t: props.t })
  const [now, setNow] = createSignal(Date.now())
  const [live, setLive] = createSignal(false)
  const listeners = new Set<(e: MCPEvent) => void>()

  onMount(() => {
    const tick = setInterval(() => setNow(Date.now()), 1000)
    // EventSource reconnects on its own: an error marks the stream offline until it opens again.
    const stop = client.subscribe((event) => { for (const l of listeners) l(event) }, setLive)
    onCleanup(() => { clearInterval(tick); stop() })
  })

  const value: MCPContextValue = {
    client, t, lang,
    routeBase: (props.routeBase ?? '/mcp').replace(/\/+$/, ''),
    now, live,
    onEvent: (l) => { listeners.add(l); return () => listeners.delete(l) },
  }
  return <Ctx.Provider value={value}>{props.children}</Ctx.Provider>
}

export function useMCP(): MCPContextValue {
  const ctx = useContext(Ctx)
  if (!ctx) throw new Error('MCP screens must render inside <MCPProvider>')
  return ctx
}

/** Calls listener for each server event while the calling component is mounted. */
export function useMCPEvents(listener: (event: MCPEvent) => void) {
  const { onEvent } = useMCP()
  onMount(() => onCleanup(onEvent(listener)))
}
