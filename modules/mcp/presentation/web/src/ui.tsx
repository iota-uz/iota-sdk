// Small building blocks the MCP screens share. Colors come from the SDK tokens (text-100…300,
// bg-surface-*, border-subtle, primary-*), which follow the host's light and dark theme.
import { For, Match, Show, Switch, createSignal, type JSX } from 'solid-js'
import { Badge, Button, ErrorAlert, Skeleton, type BadgeVariant } from '@iota-uz/sdk/solid-ui'
import type { FieldChange, Link, PlanChange, PlanStatus } from './api'
import { useMCP } from './context'
import { changedFields, fieldLabel, formatValue, opLabel, safeHref } from './model'

export function PageHeader(props: { title: JSX.Element; lead?: JSX.Element; actions?: JSX.Element }) {
  return (
    <header class="flex flex-wrap items-start justify-between gap-4">
      <div class="min-w-0 max-w-2xl space-y-1">
        <h1 class="text-xl font-semibold text-100 sm:text-2xl">{props.title}</h1>
        <Show when={props.lead}><p class="text-sm text-200">{props.lead}</p></Show>
      </div>
      <Show when={props.actions}><div class="flex flex-wrap items-center gap-2">{props.actions}</div></Show>
    </header>
  )
}

export function Section(props: { title: JSX.Element; lead?: JSX.Element; actions?: JSX.Element; children: JSX.Element; class?: string }) {
  return (
    <section class={`rounded-xl border border-subtle bg-surface-600 shadow-sm ${props.class ?? ''}`}>
      <header class="flex flex-wrap items-start justify-between gap-3 border-b border-subtle px-4 py-3 sm:px-5">
        <div class="min-w-0 space-y-0.5">
          <h2 class="text-base font-medium text-100">{props.title}</h2>
          <Show when={props.lead}><p class="text-sm text-300">{props.lead}</p></Show>
        </div>
        <Show when={props.actions}><div class="flex items-center gap-2">{props.actions}</div></Show>
      </header>
      <div class="p-4 sm:p-5">{props.children}</div>
    </section>
  )
}

/** The live marker of a screen fed by the event stream. */
export function LiveIndicator() {
  const { t, live } = useMCP()
  return (
    <span class="inline-flex items-center gap-1.5 text-xs text-300" role="status" aria-live="polite">
      <span class={`h-2 w-2 rounded-full ${live() ? 'bg-green-500 animate-pulse' : 'bg-gray-400'}`} aria-hidden="true" />
      {live() ? t('common.live') : t('common.offline')}
    </span>
  )
}

const statusVariant: Record<string, BadgeVariant> = {
  pending_approval: 'yellow', approved: 'blue', applying: 'blue', applied: 'green', rejected: 'gray', expired: 'gray', failed: 'pink', undone: 'purple',
}

export function StatusBadge(props: { status: PlanStatus | string }) {
  const { t } = useMCP()
  const known = () => props.status in statusVariant
  return <Badge variant={statusVariant[props.status] ?? 'gray'}>{known() ? t(`status.${props.status as PlanStatus}`) : props.status}</Badge>
}

export function AgentBadge(props: { client?: string | null }) {
  const { t } = useMCP()
  return (
    <span class="inline-flex items-center gap-1 rounded-full bg-primary-500/10 px-2 py-0.5 text-xs font-medium text-primary-600 dark:text-primary-400">
      {t('common.by_agent')}
      <Show when={props.client}><span class="font-normal text-200">· {props.client}</span></Show>
    </span>
  )
}

/** A link from server or agent data; rendered as plain text when its URL is not safe. */
export function SafeLink(props: { href?: string | null; children: JSX.Element; class?: string }) {
  const href = () => safeHref(props.href)
  return (
    <Show when={href()} fallback={<span class={props.class}>{props.children}</span>}>
      <a href={href()} class={`text-primary-600 underline-offset-2 hover:underline dark:text-primary-400 ${props.class ?? ''}`}>{props.children}</a>
    </Show>
  )
}

export function Links(props: { links?: Link[] | null }) {
  return (
    <Show when={props.links?.length}>
      <ul class="flex flex-wrap gap-x-3 gap-y-1 text-sm">
        <For each={props.links}>{(l) => <li><SafeLink href={l.href}>{l.label} ↗</SafeLink></li>}</For>
      </ul>
    </Show>
  )
}

export function LoadState(props: { loading: boolean; error?: string; retry: () => void; children: JSX.Element }) {
  const { t } = useMCP()
  return (
    <Switch fallback={props.children}>
      <Match when={props.error}>
        <ErrorAlert role="alert">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <span>
              {t('common.load_failed')}
              <Show when={props.error && props.error !== t('common.load_failed')}><span class="mt-0.5 block text-xs opacity-80">{props.error}</span></Show>
            </span>
            <Button size="sm" variant="secondary" onClick={props.retry}>{t('common.retry')}</Button>
          </div>
        </ErrorAlert>
      </Match>
      <Match when={props.loading}>
        <div aria-busy="true" aria-label={t('common.loading')}><Skeleton variant="lines" lines={4} /></div>
      </Match>
    </Switch>
  )
}

export function Empty(props: { title: JSX.Element; hint?: JSX.Element; icon?: string }) {
  return (
    <div class="flex flex-col items-center gap-2 px-4 py-10 text-center">
      <span class="grid h-10 w-10 place-items-center rounded-full bg-surface-400 text-lg text-300" aria-hidden="true">{props.icon ?? '✦'}</span>
      <p class="font-medium text-100">{props.title}</p>
      <Show when={props.hint}><p class="max-w-sm text-sm text-300">{props.hint}</p></Show>
    </div>
  )
}

/** A short result line: success or failure of the last action, announced to screen readers. */
export function Notice(props: { notice?: { ok: boolean; text: string }; onDismiss?: () => void }) {
  const { t } = useMCP()
  return (
    <Show when={props.notice}>
      {(n) => (
        <div
          role={n().ok ? 'status' : 'alert'}
          class={`flex items-start justify-between gap-3 rounded-lg border px-3 py-2 text-sm ${n().ok ? 'border-green-500/30 bg-green-500/10 text-green-700 dark:text-green-300' : 'border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-300'}`}
        >
          <span>{n().text}</span>
          <Show when={props.onDismiss}>
            <button type="button" class="text-xs opacity-70 hover:opacity-100" aria-label={t('common.close')} onClick={() => props.onDismiss?.()}>✕</button>
          </Show>
        </div>
      )}
    </Show>
  )
}

export function createNotice() {
  const [notice, setNotice] = createSignal<{ ok: boolean; text: string }>()
  let timer: ReturnType<typeof setTimeout> | undefined
  const show = (ok: boolean, text: string) => {
    setNotice({ ok, text })
    clearTimeout(timer)
    if (ok) timer = setTimeout(() => setNotice(undefined), 6000)
  }
  return { notice, ok: (text: string) => show(true, text), fail: (text: string) => show(false, text), clear: () => setNotice(undefined) }
}

const opTone: Record<string, string> = {
  create: 'bg-green-500/10 text-green-700 dark:text-green-300',
  update: 'bg-blue-500/10 text-blue-700 dark:text-blue-300',
  delete: 'bg-red-500/10 text-red-700 dark:text-red-300',
}

export function OpChip(props: { op: string }) {
  const { t } = useMCP()
  return <span class={`inline-flex rounded px-1.5 py-0.5 text-xs font-medium ${opTone[props.op] ?? 'bg-surface-400 text-200'}`}>{opLabel(t, props.op)}</span>
}

/** Before → after of one field: the old value struck through, the new one emphasized. */
export function FieldDiff(props: { field: FieldChange; op: string }) {
  const { t } = useMCP()
  return (
    <div class="grid grid-cols-1 gap-1 py-1.5 sm:grid-cols-[minmax(8rem,14rem)_1fr] sm:gap-4">
      <dt class="text-sm text-300">{fieldLabel(props.field)}</dt>
      <dd class="flex min-w-0 flex-wrap items-baseline gap-x-2 text-sm">
        <Show when={props.op !== 'create'}>
          <span class={`break-words ${props.op === 'update' ? 'text-300 line-through decoration-red-500/60' : 'text-200'}`}>
            <span class="sr-only">{t('diff.before')}: </span>{formatValue(props.field.before)}
          </span>
        </Show>
        <Show when={props.op === 'update'}><span class="text-300" aria-hidden="true">→</span></Show>
        <Show when={props.op !== 'delete'}>
          <span class="break-words font-medium text-100">
            <span class="sr-only">{t('diff.after')}: </span>{formatValue(props.field.after)}
          </span>
        </Show>
      </dd>
    </div>
  )
}

export function ChangeDiff(props: { change: PlanChange }) {
  return (
    <dl class="divide-y divide-subtle">
      <For each={changedFields(props.change)}>{(f) => <FieldDiff field={f} op={props.change.op} />}</For>
    </dl>
  )
}

export function ChangeTitle(props: { change: PlanChange }) {
  const title = () => props.change.title || [props.change.entity_label || props.change.entity, props.change.id].filter(Boolean).join(' #')
  return (
    <span class="inline-flex min-w-0 items-center gap-2">
      <OpChip op={props.change.op} />
      <SafeLink href={props.change.url} class="truncate font-medium text-100">{title()}</SafeLink>
    </span>
  )
}

export function Disclosure(props: { open: boolean; onToggle: () => void; controls: string }) {
  const { t } = useMCP()
  return (
    <button
      type="button"
      class="inline-flex items-center gap-1 text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
      aria-expanded={props.open}
      aria-controls={props.controls}
      onClick={() => props.onToggle()}
    >
      <span class={`inline-block transition-transform ${props.open ? 'rotate-90' : ''}`} aria-hidden="true">›</span>
      {props.open ? t('common.show_less') : t('common.show_more')}
    </button>
  )
}
