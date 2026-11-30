import { For, Show, createResource, createSignal } from 'solid-js'
import { Badge, Button, Checkbox, type BadgeVariant } from '@iota-uz/sdk/solid-ui'
import type { Problem, ProblemOrigin } from './api'
import { useMCP } from './context'
import { absoluteTime, errorText, formatMs, relativeTime } from './model'
import { Disclosure, Empty, LoadState, Notice, PageHeader, createNotice } from './ui'

/** The average duration of a problem's calls. */
export const averageMs = (p: Problem) => (p.total_ms != null && p.occurrences > 0 ? p.total_ms / p.occurrences : null)

/** The problem's details as text: a string as is, a structure as indented JSON. */
export function detailsText(details: unknown): string {
  if (details === null || details === undefined || details === '') return ''
  if (typeof details === 'string') return details
  if (typeof details === 'object' && Object.keys(details).length === 0) return ''
  try { return JSON.stringify(details, null, 2) } catch { return String(details) }
}

const originVariant: Record<ProblemOrigin, BadgeVariant> = { auto: 'blue', agent: 'purple', merged: 'gray' }

/** The triage dashboard of mcp.problems: failed and slow calls grouped, with the session trace. */
export function Problems() {
  const { client, t } = useMCP()
  const [showResolved, setShowResolved] = createSignal(false)
  // The source is an object: a bare `false` would keep createResource from fetching at all.
  const [problems, { refetch, mutate }] = createResource(() => ({ resolved: showResolved() }), async (q) => (await client.problems(q.resolved)).problems)
  // Read only when loaded: reading a resource in its error state throws.
  const loaded = () => (problems.error ? undefined : problems.latest)
  const [busy, setBusy] = createSignal<string>()
  const notice = createNotice()

  const resolve = async (p: Problem) => {
    setBusy(p.id)
    try {
      await client.resolveProblem(p.id)
      mutate((list) => (showResolved() ? list?.map((x) => (x.id === p.id ? { ...x, resolved_at: new Date().toISOString() } : x)) : list?.filter((x) => x.id !== p.id)))
      notice.ok(t('problems.resolved'))
    } catch (err) {
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy(undefined)
    }
  }

  return (
    <div class="space-y-5">
      <PageHeader
        title={t('problems.title')}
        lead={t('problems.lead')}
        actions={<Checkbox label={t('problems.show_resolved')} checked={showResolved()} onChange={(e) => setShowResolved(e.currentTarget.checked)} />}
      />
      <Notice notice={notice.notice()} onDismiss={notice.clear} />
      <LoadState loading={problems.loading && !loaded()} error={problems.error ? errorText(problems.error) : undefined} retry={refetch}>
        <Show when={loaded()?.length} fallback={<div class="rounded-xl border border-subtle bg-surface-600"><Empty title={t('problems.empty')} icon="✓" /></div>}>
          <ul class="space-y-3">
            <For each={loaded()}>{(p) => <ProblemRow problem={p} busy={busy() === p.id} onResolve={() => void resolve(p)} />}</For>
          </ul>
        </Show>
      </LoadState>
    </div>
  )
}

function ProblemRow(props: { problem: Problem; busy: boolean; onResolve: () => void }) {
  const { t, lang, now } = useMCP()
  const [open, setOpen] = createSignal(false)
  const id = `mcp-problem-${props.problem.id}`
  const p = () => props.problem
  return (
    <li class={`rounded-xl border border-subtle bg-surface-600 p-4 shadow-sm ${p().resolved_at ? 'opacity-60' : ''}`}>
      <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div class="min-w-0 space-y-1.5">
          <div class="flex flex-wrap items-center gap-2">
            <Badge variant={originVariant[p().origin] ?? 'gray'}>{t(`problems.origin.${p().origin}`)}</Badge>
            <Show when={p().error_code}><code class="rounded bg-red-500/10 px-1.5 py-0.5 font-mono text-xs text-red-700 dark:text-red-300">{p().error_code}</code></Show>
            <Show when={p().method}><code class="font-mono text-xs text-300">{p().method}</code></Show>
            <Show when={p().kind}><span class="text-xs text-300">{p().kind}</span></Show>
          </div>
          <p class="font-medium text-100">{p().summary}</p>
          <Show when={detailsText(p().details)}><pre class="max-h-40 overflow-auto whitespace-pre-wrap break-words rounded bg-surface-400 p-2 font-mono text-xs text-200">{detailsText(p().details)}</pre></Show>
          <div class="flex flex-wrap gap-x-3 gap-y-1 text-xs text-300">
            <span class="font-medium text-200">{t('problems.occurrences', { n: p().occurrences })}</span>
            <Show when={p().max_ms != null}><span class="tabular-nums">{t('problems.timing', { max: formatMs(p().max_ms), avg: formatMs(averageMs(p())) })}</span></Show>
            <Show when={p().client_name || p().client_id}><span>✦ {p().client_name || p().client_id}</span></Show>
            <Show when={p().last_seen_at}><span title={absoluteTime(p().last_seen_at, lang)}>{t('problems.last_seen', { when: relativeTime(p().last_seen_at, lang, now()) })}</span></Show>
          </div>
        </div>
        <Show when={!p().resolved_at}>
          <Button size="sm" variant="secondary" class="self-start" loading={props.busy} onClick={() => props.onResolve()}>✓ {t('problems.resolve')}</Button>
        </Show>
      </div>
      <Show when={p().recent_calls?.length}>
        <div class="mt-3"><Disclosure open={open()} onToggle={() => setOpen((v) => !v)} controls={id} /></div>
        <Show when={open()}>
          <div id={id} class="mt-3 border-t border-subtle pt-3">
            <h3 class="mb-2 text-xs font-medium uppercase tracking-wide text-300">{t('problems.trace')}</h3>
            <ol class="space-y-1 font-mono text-xs">
              <For each={p().recent_calls}>
                {(c) => (
                  <li class={`grid grid-cols-[auto_1fr_auto] items-baseline gap-3 rounded px-2 py-1 ${c.ok ? 'text-200' : 'bg-red-500/10 text-red-700 dark:text-red-300'}`}>
                    <span aria-hidden="true">{c.ok ? '✓' : '✗'}</span>
                    <span class="min-w-0 truncate">
                      <Show when={c.nested}><span class="text-300" aria-hidden="true">↳ </span></Show>
                      {c.tool}
                      <Show when={c.code}><span class="ml-2">{c.code}</span></Show>
                    </span>
                    <span class="tabular-nums text-300" title={absoluteTime(c.at, lang)}>{formatMs(c.duration_ms)}</span>
                  </li>
                )}
              </For>
            </ol>
          </div>
        </Show>
      </Show>
    </li>
  )
}
