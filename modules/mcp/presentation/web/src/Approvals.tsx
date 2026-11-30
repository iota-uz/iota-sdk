import { For, Show, createResource, createSignal } from 'solid-js'
import { Badge } from '@iota-uz/sdk/solid-ui'
import type { Plan } from './api'
import { useMCP, useMCPEvents } from './context'
import { countdown, errorText, opLabel, relativeTime } from './model'
import { Empty, LiveIndicator, LoadState, PageHeader, StatusBadge } from './ui'

export const APPROVAL_FILTERS = ['pending_approval', 'applied', 'rejected', 'expired', 'all'] as const
export type ApprovalFilter = (typeof APPROVAL_FILTERS)[number]

/** The approvals inbox: plans a policy sent to a person, filterable by status, updated live. */
export function Approvals(props: { initialFilter?: ApprovalFilter }) {
  const { client, t, lang, now, routeBase } = useMCP()
  const [filter, setFilter] = createSignal<ApprovalFilter>(props.initialFilter ?? 'pending_approval')
  const [plans, { refetch, mutate }] = createResource(filter, async (f) => (await client.plans(f === 'all' ? undefined : f)).plans)
  // Read only when loaded: reading a resource in its error state throws.
  const loaded = () => (plans.error ? undefined : plans.latest)

  useMCPEvents((ev) => {
    if (ev.type !== 'plan_updated') return
    const p = ev.data.plan
    // A plan the event carries is merged in place; otherwise the list is read again.
    if (!p) { void refetch(); return }
    mutate((list) => {
      const rest = (list ?? []).filter((x) => x.id !== p.id)
      const keep = filter() === 'all' || p.status === filter()
      return keep ? [p, ...rest].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at)) : rest
    })
  })

  return (
    <div class="space-y-5">
      <PageHeader title={t('approvals.title')} lead={t('approvals.lead')} actions={<LiveIndicator />} />
      <div role="tablist" aria-label={t('approvals.title')} class="flex gap-1 overflow-x-auto rounded-lg bg-surface-400 p-1">
        <For each={APPROVAL_FILTERS}>
          {(f) => (
            <button
              type="button"
              role="tab"
              aria-selected={filter() === f}
              class={`whitespace-nowrap rounded-md px-3 py-1.5 text-sm font-medium transition-colors ${filter() === f ? 'bg-surface-600 text-100 shadow-sm' : 'text-300 hover:text-100'}`}
              onClick={() => setFilter(f)}
            >
              {t(`approvals.filter.${f}`)}
              <Show when={f === 'pending_approval' && filter() === 'pending_approval' && loaded()?.length}>
                <span class="ml-1.5 rounded-full bg-primary-500 px-1.5 text-xs text-white">{loaded()!.length}</span>
              </Show>
            </button>
          )}
        </For>
      </div>
      <LoadState loading={plans.loading && !loaded()} error={plans.error ? errorText(plans.error) : undefined} retry={refetch}>
        <Show when={loaded()?.length} fallback={<Empty title={t('approvals.empty')} hint={t('approvals.empty_hint')} icon="✓" />}>
          <ul class="space-y-2">
            <For each={loaded()}>{(p) => <PlanRow plan={p} href={`${routeBase}/plans/${encodeURIComponent(p.id)}`} now={now()} lang={lang} />}</For>
          </ul>
        </Show>
      </LoadState>
    </div>
  )
}

function PlanRow(props: { plan: Plan; href: string; now: number; lang: string }) {
  const { t } = useMCP()
  const left = () => (props.plan.status === 'pending_approval' ? countdown(props.plan.expires_at, props.now) : undefined)
  const counts = () => {
    const by: Record<string, number> = {}
    for (const c of props.plan.items) by[c.op] = (by[c.op] ?? 0) + 1
    return Object.entries(by)
  }
  return (
    <li>
      <a
        href={props.href}
        class="group flex flex-col gap-2 rounded-xl border border-subtle bg-surface-600 p-4 shadow-sm transition-colors hover:border-primary-500/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 sm:flex-row sm:items-center sm:justify-between"
      >
        <div class="min-w-0 space-y-1.5">
          <div class="flex flex-wrap items-center gap-2">
            <StatusBadge status={props.plan.status} />
            <span class="truncate font-medium text-100">{props.plan.title || t('approvals.changes', { n: props.plan.items.length })}</span>
          </div>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-300">
            <Show when={props.plan.client_name}><span>✦ {props.plan.client_name}</span></Show>
            <span>{relativeTime(props.plan.created_at, props.lang, props.now)}</span>
            <For each={counts()}>{([op, n]) => <span>{opLabel(t, op)} · {n}</span>}</For>
          </div>
          <Show when={props.plan.policy_triggers?.length}>
            <div class="flex flex-wrap gap-1"><For each={props.plan.policy_triggers}>{(tr) => <Badge variant="yellow">⚑ {tr}</Badge>}</For></div>
          </Show>
        </div>
        <div class="flex items-center gap-3 sm:shrink-0">
          <Show when={left()}>
            <span class="font-mono text-xs text-yellow-700 dark:text-yellow-300" title={t('approvals.expires', { when: relativeTime(props.plan.expires_at, props.lang, props.now) })}>⏱ {left()}</span>
          </Show>
          <span class="text-sm font-medium text-primary-600 group-hover:underline dark:text-primary-400">{t('approvals.review')} →</span>
        </div>
      </a>
    </li>
  )
}
