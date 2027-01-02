import { For, Show, createSignal, onCleanup, onMount, type JSX } from 'solid-js'
import { Button, Skeleton, ViewDrawer } from '@iota-uz/sdk/solid-ui'
import type { RuntimeSettingsApi } from './api'
import { absoluteTime, formatValue, relativeTime, typedValue, type HistoryItem, type Setting, type Translator } from './model'
import { SourceBadge } from './SettingRow'

/** HISTORY_PAGE is how many entries one request loads. */
export const HISTORY_PAGE = 20

/**
 * HistoryDrawer is the audit trail of one setting (runtime_settings_history), newest first: who changed
 * it, when, from what to what and why. Further pages load on demand.
 */
export function HistoryDrawer(props: { setting: Setting; api: RuntimeSettingsApi; t: Translator; lang: string; onClose: () => void }): JSX.Element {
  const t = props.t
  const [items, setItems] = createSignal<HistoryItem[]>()
  const [total, setTotal] = createSignal(0)
  const [hasMore, setHasMore] = createSignal(false)
  const [loading, setLoading] = createSignal(false)
  const [failed, setFailed] = createSignal(false)
  const ctrl = new AbortController()
  onCleanup(() => ctrl.abort())

  const load = async (offset: number) => {
    // One page at a time: two requests for the same offset would append that page twice.
    if (loading()) return
    setLoading(true)
    setFailed(false)
    try {
      const page = await props.api.history(props.setting.key, offset, HISTORY_PAGE, ctrl.signal)
      setItems((prev) => offset === 0 ? page.items : [...(prev ?? []), ...page.items])
      setTotal(page.total)
      setHasMore(page.has_more)
    } catch (e) {
      if ((e as { name?: string })?.name === 'AbortError') return
      setFailed(true)
    } finally {
      setLoading(false)
    }
  }
  onMount(() => void load(0))

  // History values carry no type of their own: the setting's type decides (a large float64 is a number).
  const value = (v: HistoryItem['new_value']) => formatValue(props.setting, typedValue(props.setting, v), props.lang, t)

  return (
    <ViewDrawer open onOpenChange={(open) => { if (!open) props.onClose() }} closeLabel={t('Screen.Actions.Close')}
      title={t('Screen.History.Title', { label: props.setting.label })} data-testid="history-drawer">
      <div class="flex flex-col gap-5 p-4 md:p-6">
        <div class="flex flex-col gap-2 rounded-lg border border-subtle bg-surface-100 p-4">
          <code class="font-mono text-xs text-200 break-all">{props.setting.key}</code>
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-sm text-200">{t('Screen.History.Current')}</span>
            <span class="font-medium text-100" data-testid="history-current">{formatValue(props.setting, props.setting.value, props.lang, t)}</span>
            <SourceBadge overridden={props.setting.is_overridden} t={t} />
          </div>
          <span class="text-xs text-200">{t('Screen.DefaultValue', { value: formatValue(props.setting, props.setting.default_value, props.lang, t) })}</span>
        </div>

        <Show when={!failed() || items()} fallback={
          <div role="alert" class="flex flex-wrap items-center gap-3 text-sm" data-testid="history-error">
            <span class="text-pink">{t('Screen.History.LoadFailed')}</span>
            <Button size="sm" variant="secondary" onClick={() => void load(0)}>{t('Screen.Actions.Retry')}</Button>
          </div>
        }>
          <Show when={items()} fallback={<Skeleton variant="lines" lines={4} />}>
            {(list) => (
              <Show when={list().length > 0} fallback={<p class="text-sm text-200" data-testid="history-empty">{t('Screen.History.Empty')}</p>}>
                <p class="text-xs font-medium uppercase tracking-wide text-200">{t('Screen.History.Count', { count: total() })}</p>
                <ol class="flex flex-col" data-testid="history-list">
                  <For each={list()}>{(entry) => (
                    <li class="relative flex flex-col gap-1.5 border-l-2 border-subtle pb-5 pl-5 last:pb-0" data-testid="history-entry" data-action={entry.action}>
                      <span aria-hidden="true" class={`absolute -left-[7px] top-1.5 h-3 w-3 rounded-full ${entry.action === 'reset' ? 'bg-warning' : 'bg-brand-500'}`} />
                      <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                        <span class={`inline-flex items-center rounded-full border px-2 py-0.5 text-xs font-medium ${entry.action === 'reset' ? 'border-yellow bg-badge-yellow text-yellow' : 'border-blue bg-badge-blue text-blue'}`}>
                          {entry.action === 'reset' ? t('Screen.History.ActionReset') : t('Screen.History.ActionSet')}
                        </span>
                        <span class="font-medium text-100">{entry.changed_by_name || t('Screen.History.System')}</span>
                        <time class="text-200" datetime={entry.changed_at} title={absoluteTime(entry.changed_at, props.lang)}>
                          {absoluteTime(entry.changed_at, props.lang)} · {relativeTime(entry.changed_at, props.lang)}
                        </time>
                      </div>
                      <div class="flex flex-wrap items-center gap-2 text-sm" data-testid="history-change">
                        <span class="rounded bg-surface-100 px-1.5 py-0.5 text-200 line-through decoration-1">{value(entry.old_value)}</span>
                        <span aria-hidden="true" class="text-300">→</span>
                        <span class="sr-only">{t('Screen.History.To')}</span>
                        <span class="rounded bg-surface-100 px-1.5 py-0.5 font-medium text-100">{value(entry.new_value)}</span>
                        <Show when={entry.action === 'reset'}><span class="text-xs text-200">({t('Screen.Source.Default')})</span></Show>
                      </div>
                      <Show when={entry.reason.trim()} fallback={<p class="text-sm italic text-300">{t('Screen.History.NoReason')}</p>}>
                        <p class="text-sm text-200" data-testid="history-reason"><span class="sr-only">{t('Screen.Reason.Label')}: </span>“{entry.reason}”</p>
                      </Show>
                    </li>
                  )}</For>
                </ol>
                <Show when={hasMore()}>
                  <div class="flex flex-col items-start gap-2">
                    <Show when={failed()}><span role="alert" class="text-sm text-pink">{t('Screen.History.LoadFailed')}</span></Show>
                    <Button size="sm" variant="secondary" loading={loading()} disabled={loading()} onClick={() => void load(list().length)} data-testid="history-more">{t('Screen.History.More')}</Button>
                  </div>
                </Show>
              </Show>
            )}
          </Show>
        </Show>
      </div>
    </ViewDrawer>
  )
}
