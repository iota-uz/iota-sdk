import { For, Show, createResource, createSignal } from 'solid-js'
import { Badge, Button, ConfirmationDialog } from '@iota-uz/sdk/solid-ui'
import type { ActivityResponse, MCPSession, Operation } from './api'
import { useMCP, useMCPEvents } from './context'
import { absoluteTime, errorText, relativeTime } from './model'
import { AgentBadge, ChangeDiff, ChangeTitle, Disclosure, Empty, LiveIndicator, LoadState, Links, Notice, PageHeader, Section, StatusBadge, createNotice } from './ui'

export const ACTIVITY_LIMIT = 50

/** The operation's summary in the screens' language when the server localized it. */
export const summaryOf = (op: Operation, lang: string) => op.summary_i18n?.[lang] || op.summary

/** The live agent activity timeline and the active MCP sessions. */
export function Activity(props: { limit?: number }) {
  const { client, t, lang } = useMCP()
  const [data, { refetch, mutate }] = createResource<ActivityResponse>(() => client.activity(props.limit ?? ACTIVITY_LIMIT))
  // Read only when loaded: reading a resource in its error state throws.
  const loaded = () => (data.error ? undefined : data.latest)
  const [undoing, setUndoing] = createSignal<Operation>()
  const [busy, setBusy] = createSignal(false)
  const notice = createNotice()

  const patch = (id: string, change: Partial<Operation>) =>
    mutate((d) => d && { ...d, operations: d.operations.map((o) => (o.id === id ? { ...o, ...change } : o)) })

  useMCPEvents((ev) => {
    if (ev.type === 'operation_applied') {
      const op = ev.data.operation
      if (!op) { void refetch(); return }
      mutate((d) => d && { ...d, operations: [op, ...d.operations.filter((o) => o.id !== op.id)].slice(0, props.limit ?? ACTIVITY_LIMIT) })
    } else if (ev.type === 'operation_undone') {
      patch(ev.data.operation_id, { status: 'undone', undoable: false, undo_operation_id: ev.data.undo_operation_id ?? null })
    }
  })

  const undo = async () => {
    const op = undoing()
    if (!op) return
    setBusy(true)
    try {
      const res = await client.undo(op.id)
      patch(op.id, { status: 'undone', undoable: false, undo_operation_id: res.undo_operation_id })
      notice.ok(t('activity.undo_done'))
    } catch (err) {
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy(false)
      setUndoing(undefined)
    }
  }

  return (
    <div class="space-y-5">
      <PageHeader title={t('activity.title')} lead={t('activity.lead')} actions={<LiveIndicator />} />
      <Notice notice={notice.notice()} onDismiss={notice.clear} />
      <LoadState loading={data.loading && !loaded()} error={data.error ? errorText(data.error) : undefined} retry={refetch}>
        <Show when={loaded()}>
          {(d) => (
            <div class="grid gap-5 lg:grid-cols-[minmax(0,1fr)_20rem]">
              <section aria-label={t('activity.title')}>
                <Show when={d().operations.length} fallback={<div class="rounded-xl border border-subtle bg-surface-600"><Empty title={t('activity.empty')} /></div>}>
                  <ol class="relative space-y-3 border-l border-subtle pl-5">
                    <For each={d().operations}>{(op) => <TimelineItem op={op} onUndo={() => setUndoing(op)} />}</For>
                  </ol>
                </Show>
              </section>
              <Sessions sessions={d().sessions} />
            </div>
          )}
        </Show>
      </LoadState>
      <ConfirmationDialog
        open={Boolean(undoing())}
        onOpenChange={(o) => !o && setUndoing(undefined)}
        heading={t('activity.undo_confirm', { summary: undoing() ? summaryOf(undoing()!, lang) : '' })}
        text={t('activity.undo_text')}
        confirmText={t('plan.undo')}
        cancelText={t('common.cancel')}
        closeLabel={t('common.close')}
        busy={busy()}
        onConfirm={() => void undo()}
      />
    </div>
  )
}

function TimelineItem(props: { op: Operation; onUndo: () => void }) {
  const { t, lang, now } = useMCP()
  const [open, setOpen] = createSignal(false)
  const detailId = `mcp-op-${props.op.id}`
  const undone = () => props.op.status === 'undone'
  const canUndo = () => props.op.status === 'applied' && props.op.undoable !== false
  return (
    <li class="relative">
      <span class={`absolute -left-[1.6rem] top-4 h-3 w-3 rounded-full border-2 border-surface-600 ${undone() ? 'bg-gray-400' : props.op.status === 'failed' ? 'bg-red-500' : 'bg-primary-500'}`} aria-hidden="true" />
      <article class={`rounded-xl border border-subtle bg-surface-600 p-4 shadow-sm ${undone() ? 'opacity-70' : ''}`}>
        <div class="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
          <div class="min-w-0 space-y-1">
            <div class="flex flex-wrap items-center gap-2">
              <Show when={props.op.by_agent !== false} fallback={<span class="text-xs text-300">{props.op.actor}</span>}><AgentBadge client={props.op.client_name} /></Show>
              <Show when={props.op.status !== 'applied'}><StatusBadge status={props.op.status} /></Show>
              <time class="text-xs text-300" datetime={props.op.created_at} title={absoluteTime(props.op.created_at, lang)}>{relativeTime(props.op.created_at, lang, now())}</time>
            </div>
            <p class={`text-sm text-100 ${undone() ? 'line-through decoration-gray-400' : ''}`}>{summaryOf(props.op, lang)}</p>
            <Show when={props.op.tool}><code class="font-mono text-xs text-300">{props.op.tool}</code></Show>
          </div>
          <Show when={canUndo()}>
            <Button size="sm" variant="secondary" class="self-start" onClick={() => props.onUndo()}>↶ {t('plan.undo')}</Button>
          </Show>
        </div>
        <div class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1">
          <Links links={props.op.links} />
          <Show when={props.op.items?.length}><Disclosure open={open()} onToggle={() => setOpen((v) => !v)} controls={detailId} /></Show>
        </div>
        <Show when={open()}>
          <div id={detailId} class="mt-3 space-y-3 border-t border-subtle pt-3">
            <For each={props.op.items}>
              {(c) => <div><ChangeTitle change={c} /><div class="mt-1 pl-1"><ChangeDiff change={c} /></div></div>}
            </For>
          </div>
        </Show>
      </article>
    </li>
  )
}

export function Sessions(props: { sessions: MCPSession[] }) {
  const { t, lang, now } = useMCP()
  return (
    <Section title={t('sessions.title')} class="self-start">
      <Show when={props.sessions.length} fallback={<p class="text-sm text-300">{t('sessions.empty')}</p>}>
        <ul class="-my-2 divide-y divide-subtle">
          <For each={props.sessions}>
            {(s) => {
              const running = () => (s.live_calls ?? 0) > 0
              return (
                <li class="space-y-1 py-2.5">
                  <div class="flex items-center justify-between gap-2">
                    <span class="flex min-w-0 items-center gap-2">
                      <span class={`h-2 w-2 shrink-0 rounded-full ${running() ? 'animate-pulse bg-green-500' : 'bg-gray-400'}`} aria-hidden="true" />
                      <span class="truncate text-sm font-medium text-100">{s.client_name || s.token_name || s.user || s.id}</span>
                    </span>
                    <Badge variant={running() ? 'blue' : 'gray'}>{running() ? t('sessions.live') : t('sessions.idle')}</Badge>
                  </div>
                  <div class="flex flex-wrap gap-x-2 text-xs text-300">
                    <Show when={s.autonomy_mode}><span>{t(`mode.${s.autonomy_mode!}`)}</span></Show>
                    <Show when={s.calls !== undefined}><span>{t('sessions.calls', { n: s.calls ?? 0 })}</span></Show>
                    <span title={absoluteTime(s.created_at, lang)}>{t('sessions.opened', { when: relativeTime(s.created_at, lang, now()) })}</span>
                    <Show when={s.last_active_at}><span>{t('sessions.last_active', { when: relativeTime(s.last_active_at, lang, now()) })}</span></Show>
                    <Show when={s.expires_at}><span>{t('sessions.ends', { when: relativeTime(s.expires_at, lang, now()) })}</span></Show>
                  </div>
                </li>
              )
            }}
          </For>
        </ul>
      </Show>
    </Section>
  )
}
