import { For, Match, Show, Switch } from 'solid-js'
import { Activity } from './Activity'
import type { EventSourceFactory, FetchLike, MCPClient } from './api'
import { Approvals } from './Approvals'
import { Connections } from './Connections'
import { MCPProvider, useMCP } from './context'
import type { HostTranslate, Messages } from './i18n'
import { PlanReview } from './PlanReview'
import { Policies } from './Policies'
import { Problems } from './Problems'

export const MCP_VIEWS = ['connections', 'approvals', 'plan', 'activity', 'policies', 'problems'] as const
export type MCPView = (typeof MCP_VIEWS)[number]

export interface MCPAppProps {
  /** The screen to show; read from the URL under routeBase when omitted. */
  view?: MCPView
  /** The plan of the plan view; read from …/plans/{id} when omitted. */
  planId?: string
  /** Where the JSON/SSE API lives (default /mcp-ui). */
  basePath?: string
  /** Where the screens' pages live (default /mcp). */
  routeBase?: string
  lang?: string
  messages?: Partial<Messages>
  t?: HostTranslate
  /** The server name the connect commands register (default iota). */
  serverName?: string
  /** Show the section tabs above the screen (default true). */
  nav?: boolean
  fetch?: FetchLike
  eventSource?: EventSourceFactory
  client?: MCPClient
}

/** The view and plan id a path names under routeBase: /mcp/plans/abc → { view: 'plan', planId: 'abc' }. */
export function routeFromPath(pathname: string, routeBase = '/mcp'): { view: MCPView; planId?: string } {
  const base = routeBase.replace(/\/+$/, '')
  const rest = pathname.startsWith(base) ? pathname.slice(base.length) : pathname
  const [first, second] = rest.split('/').filter(Boolean)
  if (first === 'plans' && second) return { view: 'plan', planId: decodeURIComponent(second) }
  if (first === 'plans') return { view: 'approvals' }
  if (first && (MCP_VIEWS as readonly string[]).includes(first) && first !== 'plan') return { view: first as MCPView }
  return { view: 'connections' }
}

const NAV: { view: Exclude<MCPView, 'plan'>; key: `nav.${Exclude<MCPView, 'plan'>}` }[] = [
  { view: 'connections', key: 'nav.connections' },
  { view: 'approvals', key: 'nav.approvals' },
  { view: 'activity', key: 'nav.activity' },
  { view: 'policies', key: 'nav.policies' },
  { view: 'problems', key: 'nav.problems' },
]

function Nav(props: { current: MCPView }) {
  const { t, routeBase } = useMCP()
  const active = (v: MCPView) => v === props.current || (v === 'approvals' && props.current === 'plan')
  return (
    <nav aria-label="MCP" class="-mx-4 overflow-x-auto px-4 sm:mx-0 sm:px-0">
      <ul class="flex gap-1 border-b border-subtle">
        <For each={NAV}>
          {(n) => (
            <li>
              <a
                href={`${routeBase}/${n.view}`}
                aria-current={active(n.view) ? 'page' : undefined}
                class={`-mb-px inline-flex whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium transition-colors ${active(n.view) ? 'border-primary-500 text-100' : 'border-transparent text-300 hover:text-100'}`}
              >
                {t(n.key)}
              </a>
            </li>
          )}
        </For>
      </ul>
    </nav>
  )
}

/** The MCP control plane: one of its six screens under a shared provider (API client, words, events). */
export function MCPApp(props: MCPAppProps) {
  const route = () => {
    const fromURL = typeof location === 'undefined' ? { view: 'connections' as MCPView } : routeFromPath(location.pathname, props.routeBase)
    return { view: props.view ?? fromURL.view, planId: props.planId ?? fromURL.planId }
  }
  return (
    <MCPProvider basePath={props.basePath} routeBase={props.routeBase} lang={props.lang} messages={props.messages} t={props.t} fetch={props.fetch} eventSource={props.eventSource} client={props.client}>
      <div class="mx-auto w-full max-w-6xl space-y-6 px-4 py-6 sm:px-6">
        <Show when={props.nav !== false}><Nav current={route().view} /></Show>
        <Switch>
          <Match when={route().view === 'connections'}><Connections serverName={props.serverName} /></Match>
          <Match when={route().view === 'approvals'}><Approvals /></Match>
          <Match when={route().view === 'plan' && route().planId}><PlanReview planId={route().planId!} /></Match>
          <Match when={route().view === 'activity'}><Activity /></Match>
          <Match when={route().view === 'policies'}><Policies /></Match>
          <Match when={route().view === 'problems'}><Problems /></Match>
        </Switch>
      </div>
    </MCPProvider>
  )
}
