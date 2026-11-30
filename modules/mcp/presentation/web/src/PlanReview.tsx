import { For, Match, Show, Switch as SolidSwitch, createMemo, createResource, createSignal } from 'solid-js'
import { Badge, Button, Checkbox, Dialog, Spinner, Switch, Textarea } from '@iota-uz/sdk/solid-ui'
import { APIError, PENDING, type ApproveResponse, type Plan, type PlanChange, type RememberGrant } from './api'
import { CopyAgentRef } from './CopyAgentRef'
import { useMCP, useMCPEvents } from './context'
import { countdown, errorText, formatValue, groupPlan, relativeTime, safeHref, type CreateGroup } from './model'
import { ChangeDiff, ChangeTitle, Links, LoadState, Notice, OpChip, SafeLink, StatusBadge, createNotice } from './ui'

/** How long a remembered approval lasts (the toggle under the decision). */
export const REMEMBER_HOURS = 24
const MAX_NOTE = 1000

/**
 * The standing grant "Remember" creates: plans of the same agent touching the same entity and op (when
 * the approved changes share them), up to as many changes as were approved, for REMEMBER_HOURS.
 */
export function rememberGrant(plan: Plan, excluded: ReadonlySet<number>): RememberGrant {
  const items = plan.items.filter((c) => !excluded.has(c.index))
  const only = (values: string[]) => (values.length && values.every((v) => v === values[0]) ? values[0] : undefined)
  const entity = only(items.map((c) => c.entity))
  const op = only(items.map((c) => c.op))
  return {
    ttl_hours: REMEMBER_HOURS,
    ...(entity ? { entity } : {}),
    ...(op ? { op } : {}),
    ...(plan.client_id ? { client_id: plan.client_id } : {}),
    max_batch: items.length,
  }
}

type Outcome =
  | { phase: 'applying' }
  | { phase: 'applied'; result: ApproveResponse }
  | { phase: 'undone' }

export function PlanReview(props: { planId: string; backHref?: string }) {
  const { client, t, lang, now, routeBase } = useMCP()
  const [plan, { refetch, mutate }] = createResource(() => props.planId, async (id) => (await client.plan(id)).plan)
  // Read only when loaded: reading a resource in its error state throws.
  const loaded = () => (plan.error ? undefined : plan.latest)
  const [excluded, setExcluded] = createSignal<ReadonlySet<number>>(new Set())
  const [remember, setRemember] = createSignal(false)
  const [rejecting, setRejecting] = createSignal(false)
  const [note, setNote] = createSignal('')
  const [busy, setBusy] = createSignal<'' | 'approve' | 'reject' | 'undo'>('')
  const [outcome, setOutcome] = createSignal<Outcome>()
  const notice = createNotice()

  useMCPEvents((ev) => {
    if (ev.type !== 'plan_updated') return
    const id = ev.data.plan?.id ?? ev.data.plan_id
    if (id !== props.planId) return
    if (ev.data.plan) mutate(ev.data.plan)
    else void refetch()
  })

  const sections = createMemo(() => groupPlan(loaded()?.items ?? []))
  const total = () => loaded()?.items.length ?? 0
  const included = () => total() - excluded().size
  const left = () => countdown(loaded()?.expires_at, now())
  const expired = () => Boolean(loaded()?.expires_at) && !left()
  const decidable = () => loaded()?.status === PENDING && !expired() && !outcome()
  const setIncluded = (indices: number[], on: boolean) =>
    setExcluded((cur) => {
      const next = new Set(cur)
      for (const i of indices) on ? next.delete(i) : next.add(i)
      return next
    })

  const approve = async () => {
    const p = loaded()
    if (!p) return
    if (included() === 0) { notice.fail(t('plan.none_selected')); return }
    setBusy('approve')
    notice.clear()
    setOutcome({ phase: 'applying' })
    try {
      const result = await client.approvePlan(p.id, {
        plan_hash: p.plan_hash,
        ...(excluded().size ? { excluded_indices: [...excluded()].sort((a, b) => a - b) } : {}),
        ...(remember() ? { remember_grant: rememberGrant(p, excluded()) } : {}),
      })
      if (result.error) throw new Error(result.error)
      setOutcome({ phase: 'applied', result })
      mutate({ ...p, status: (result.status as Plan['status']) || 'applied', operation_id: result.operation_id, receipt: result.receipt ?? p.receipt })
    } catch (err) {
      setOutcome(undefined)
      // 409: the plan changed under the reviewer (its hash no longer matches): show the new one.
      if (err instanceof APIError && err.status === 409) { notice.fail(t('plan.stale')); setExcluded(new Set<number>()); void refetch() }
      else notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy('')
    }
  }

  const reject = async () => {
    const p = loaded()
    if (!p) return
    setBusy('reject')
    try {
      const res = await client.rejectPlan(p.id, note().trim())
      mutate({ ...p, status: (res.status as Plan['status']) || 'rejected', rejection_note: note().trim() || null })
      setRejecting(false)
      setNote('')
      notice.ok(t('plan.rejected'))
    } catch (err) {
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy('')
    }
  }

  const undo = async (operationId: string) => {
    setBusy('undo')
    try {
      await client.undo(operationId)
      setOutcome({ phase: 'undone' })
      mutate((p) => p && { ...p, status: 'undone' })
      notice.ok(t('plan.undone'))
    } catch (err) {
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy('')
    }
  }

  const back = () => safeHref(props.backHref) ?? `${routeBase}/approvals`

  return (
    <div class="space-y-5 pb-28 sm:pb-0">
      <a href={back()} class="inline-flex items-center gap-1 text-sm text-300 hover:text-100">← {t('plan.back')}</a>
      <LoadState
        loading={plan.loading && !loaded()}
        error={plan.error ? (plan.error instanceof APIError && plan.error.status === 404 ? t('plan.not_found') : errorText(plan.error)) : undefined}
        retry={refetch}
      >
        <Show when={loaded()}>
          {(p) => (
            <>
              <header class="space-y-3">
                <div class="flex flex-wrap items-center gap-2">
                  <StatusBadge status={p().status} />
                  <Show when={decidable() && left()}>
                    <span class="inline-flex items-center gap-1 rounded-full bg-yellow-500/10 px-2 py-0.5 font-mono text-xs text-yellow-700 dark:text-yellow-300" aria-label={t('approvals.expires', { when: relativeTime(p().expires_at, lang, now()) })}>
                      ⏱ {left()}
                    </span>
                  </Show>
                  <CopyAgentRef entity="mcp.plan" id={p().id} mode="prompt" lang={lang} label={`app://mcp.plan/${p().id}`} />
                </div>
                <h1 class="text-xl font-semibold text-100 sm:text-2xl">{p().title || t('approvals.changes', { n: total() })}</h1>
                <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-300">
                  <Show when={p().client_name}><span>{t('plan.prepared_by', { client: p().client_name! })}</span></Show>
                  <span>{relativeTime(p().created_at, lang, now())}</span>
                  <Show when={p().tool}><code class="font-mono text-xs">{p().tool}</code></Show>
                </div>
                <Show when={p().summary}><p class="max-w-3xl text-sm text-200">{p().summary}</p></Show>
              </header>

              <Show when={p().policy_reasons?.length || p().policy_triggers?.length}>
                <aside class="rounded-xl border border-yellow-500/40 bg-yellow-500/10 p-4" aria-labelledby="mcp-policy-title">
                  <h2 id="mcp-policy-title" class="mb-2 flex items-center gap-2 text-sm font-medium text-yellow-800 dark:text-yellow-200">⚑ {t('plan.policy_title')}</h2>
                  <Show when={p().policy_triggers?.length}>
                    <div class="mb-2 flex flex-wrap gap-1"><For each={p().policy_triggers}>{(tr) => <Badge variant="yellow">{tr}</Badge>}</For></div>
                  </Show>
                  <ul class="list-disc space-y-1 pl-5 text-sm text-yellow-900 dark:text-yellow-100"><For each={p().policy_reasons}>{(r) => <li>{r}</li>}</For></ul>
                </aside>
              </Show>

              <Show when={p().rejection_note}>
                <p class="rounded-lg border border-subtle bg-surface-500 px-3 py-2 text-sm text-200">“{p().rejection_note}”</p>
              </Show>

              <Notice notice={notice.notice()} onDismiss={notice.clear} />
              <Outcome outcome={outcome()} plan={p()} busy={busy() === 'undo'} onUndo={(id) => void undo(id)} />

              <div class="space-y-4">
                <For each={sections()}>
                  {(s) => s.kind === 'table'
                    ? <GroupTable group={s} selectable={decidable()} excluded={excluded()} onToggle={setIncluded} />
                    : <SingleChange change={s.change} selectable={decidable()} included={!excluded().has(s.change.index)} onToggle={(on) => setIncluded([s.change.index], on)} />}
                </For>
              </div>

              <Show when={decidable()}>
                <div class="fixed inset-x-0 bottom-0 z-10 border-t border-subtle bg-surface-600/95 p-3 shadow-lg backdrop-blur sm:sticky sm:rounded-xl sm:border sm:p-4">
                  <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                    <div class="space-y-1">
                      <Switch size="sm" label={<span class="text-sm text-200">{t('plan.remember')}</span>} checked={remember()} onChange={(e) => setRemember(e.currentTarget.checked)} />
                      <Show when={excluded().size}><p class="text-xs text-300">{t('plan.excluded', { n: excluded().size })}</p></Show>
                    </div>
                    <div class="flex gap-2">
                      <Button variant="secondary" class="flex-1 justify-center sm:flex-none" disabled={Boolean(busy())} onClick={() => setRejecting(true)}>{t('plan.reject')}</Button>
                      <Button class="flex-1 justify-center sm:flex-none" loading={busy() === 'approve'} disabled={included() === 0 || Boolean(busy())} onClick={() => void approve()}>
                        {t('plan.approve_count', { n: included() })}
                      </Button>
                    </div>
                  </div>
                </div>
              </Show>
            </>
          )}
        </Show>
      </LoadState>

      <Dialog open={rejecting()} onOpenChange={(o) => !o && setRejecting(false)} busy={busy() === 'reject'} aria-labelledby="mcp-reject-title">
        <form class="w-full sm:w-[28rem]" onSubmit={(e) => { e.preventDefault(); void reject() }}>
          <header class="flex items-center justify-between gap-3 border-b border-subtle py-2 pl-4 pr-2">
            <h3 id="mcp-reject-title" class="font-medium" data-dialog-title tabindex="-1">{t('plan.reject_title')}</h3>
            <button type="button" class="drawer-close" aria-label={t('common.close')} data-dialog-close onClick={() => setRejecting(false)}>✕</button>
          </header>
          <div class="space-y-3 px-4 py-4">
            <p class="text-sm text-200">{t('plan.reject_text')}</p>
            <Textarea label={t('plan.reject_note')} value={note()} maxlength={MAX_NOTE} rows={4} onInput={(e) => setNote(e.currentTarget.value)} />
          </div>
          <footer class="flex flex-col-reverse gap-3 border-t border-subtle px-4 py-3 sm:flex-row sm:justify-end">
            <Button type="button" variant="secondary" data-dialog-close onClick={() => setRejecting(false)}>{t('common.cancel')}</Button>
            <Button type="submit" variant="danger" loading={busy() === 'reject'}>{t('plan.reject')}</Button>
          </footer>
        </form>
      </Dialog>
    </div>
  )
}

function Outcome(props: { outcome?: Outcome; plan: Plan; busy: boolean; onUndo: (operationId: string) => void }) {
  const { t } = useMCP()
  const receipt = () => (props.outcome?.phase === 'applied' ? props.outcome.result.receipt : undefined) ?? props.plan.receipt
  const operationId = () => (props.outcome?.phase === 'applied' ? props.outcome.result.operation_id : undefined) ?? props.plan.operation_id ?? receipt()?.operation_id
  const showApplied = () => props.outcome?.phase === 'applied' || (!props.outcome && props.plan.status === 'applied')
  return (
    <SolidSwitch>
      <Match when={props.outcome?.phase === 'applying'}>
        <div role="status" class="flex items-center gap-3 rounded-xl border border-primary-500/30 bg-primary-500/5 p-4 text-sm text-100">
          <Spinner class="h-4 w-4" /> {t('plan.applying')}
          <div class="ml-auto h-1.5 w-32 overflow-hidden rounded-full bg-surface-400" aria-hidden="true"><div class="h-full w-1/2 animate-pulse rounded-full bg-primary-500" /></div>
        </div>
      </Match>
      <Match when={showApplied()}>
        <div role="status" class="space-y-2 rounded-xl border border-green-500/30 bg-green-500/10 p-4">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-2 text-sm font-medium text-green-800 dark:text-green-200">
              <span aria-hidden="true">✦</span> {t('plan.applied')}
              <Show when={receipt()?.applied !== undefined}><span class="font-normal">· {t('plan.applied_count', { n: receipt()!.applied! })}</span></Show>
            </div>
            <Show when={operationId()}>
              {(id) => <Button size="sm" variant="secondary" loading={props.busy} onClick={() => props.onUndo(id())}>↶ {t('plan.undo')}</Button>}
            </Show>
          </div>
          <Links links={receipt()?.links} />
        </div>
      </Match>
    </SolidSwitch>
  )
}

function Select(props: { checked: boolean; indeterminate?: boolean; label: string; onChange: (on: boolean) => void }) {
  return <Checkbox aria-label={props.label} checked={props.checked} indeterminate={props.indeterminate} onChange={(e) => props.onChange(e.currentTarget.checked)} />
}

function SingleChange(props: { change: PlanChange; selectable: boolean; included: boolean; onToggle: (on: boolean) => void }) {
  const { t } = useMCP()
  return (
    <article id={`change-${props.change.index}`} class={`rounded-xl border bg-surface-600 transition-opacity ${props.included ? 'border-subtle' : 'border-dashed border-subtle opacity-60'} ${props.change.problems?.length ? 'ring-1 ring-red-500/40' : ''}`}>
      <header class="flex items-center gap-3 border-b border-subtle px-4 py-2.5">
        <Show when={props.selectable}><Select checked={props.included} label={t('plan.include', { n: props.change.index + 1 })} onChange={props.onToggle} /></Show>
        <ChangeTitle change={props.change} />
      </header>
      <div class="px-4 py-2"><ChangeDiff change={props.change} /></div>
      <Show when={props.change.problems?.length}>
        <ul class="border-t border-red-500/20 bg-red-500/5 px-4 py-2 text-sm text-red-700 dark:text-red-300"><For each={props.change.problems}>{(p) => <li>⚠ {p}</li>}</For></ul>
      </Show>
    </article>
  )
}

function GroupTable(props: { group: CreateGroup; selectable: boolean; excluded: ReadonlySet<number>; onToggle: (indices: number[], on: boolean) => void }) {
  const { t } = useMCP()
  const indices = () => props.group.rows.map((r) => r.index)
  const includedCount = () => indices().filter((i) => !props.excluded.has(i)).length
  const value = (row: PlanChange, field: string) => formatValue(row.diff.find((f) => f.field === field)?.after)
  return (
    <section class="overflow-hidden rounded-xl border border-subtle bg-surface-600">
      <header class="flex flex-wrap items-center gap-2 border-b border-subtle px-4 py-2.5">
        <OpChip op="create" />
        <h3 class="font-medium text-100">{props.group.label}</h3>
        <Badge variant="gray">{props.group.rows.length}</Badge>
      </header>
      <Show when={props.group.shared.length}>
        <div class="border-b border-subtle bg-surface-500/60 px-4 py-2.5">
          <div class="mb-1 text-xs font-medium uppercase tracking-wide text-300">{t('plan.shared')}</div>
          <dl class="flex flex-wrap gap-x-6 gap-y-1 text-sm">
            <For each={props.group.shared}>{(f) => <div class="flex gap-1.5"><dt class="text-300">{f.label || f.field}:</dt><dd class="font-medium text-100">{formatValue(f.after)}</dd></div>}</For>
          </dl>
        </div>
      </Show>
      <div class="overflow-x-auto">
        <table class="min-w-full text-sm">
          <thead class="bg-surface-500 text-left text-200">
            <tr>
              <Show when={props.selectable}>
                <th scope="col" class="w-10 px-3 py-2">
                  <Select
                    checked={includedCount() === indices().length}
                    indeterminate={includedCount() > 0 && includedCount() < indices().length}
                    label={t('plan.select_all')}
                    onChange={(on) => props.onToggle(indices(), on)}
                  />
                </th>
              </Show>
              <th scope="col" class="w-10 px-3 py-2 text-right font-medium">#</th>
              <For each={props.group.columns}>{(c) => <th scope="col" class="whitespace-nowrap px-3 py-2 font-medium">{c.label}</th>}</For>
            </tr>
          </thead>
          <tbody class="divide-y divide-subtle">
            <For each={props.group.rows}>
              {(row) => (
                <tr id={`change-${row.index}`} class={`${props.excluded.has(row.index) ? 'opacity-50' : ''} ${row.problems?.length ? 'bg-red-500/5' : ''}`}>
                  <Show when={props.selectable}>
                    <td class="px-3 py-2"><Select checked={!props.excluded.has(row.index)} label={t('plan.include', { n: row.index + 1 })} onChange={(on) => props.onToggle([row.index], on)} /></td>
                  </Show>
                  <td class="px-3 py-2 text-right tabular-nums text-300">
                    <SafeLink href={row.url}>{row.index + 1}</SafeLink>
                  </td>
                  <For each={props.group.columns}>{(c) => <td class="max-w-xs truncate whitespace-nowrap px-3 py-2 text-100" title={value(row, c.field)}>{value(row, c.field)}</td>}</For>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </div>
    </section>
  )
}
