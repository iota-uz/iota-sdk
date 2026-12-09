import { Show, createEffect, createMemo, createSignal, createUniqueId, on, type JSX } from 'solid-js'
import { Button, Input, Select, Switch } from '@iota-uz/sdk/solid-ui'
import {
  absoluteTime, editorText, formatValue, parseDraft, relativeTime, sameValue,
  type Draft, type Setting, type Translator,
} from './model'

/** What a row asks the screen to do; the screen owns the API, the dialogs and the list. */
export interface RowActions {
  /** Saves a draft. The promise resolves with a message to show under the editor, or undefined. */
  save: (setting: Setting, draft: Draft) => Promise<string | undefined>
  reset: (setting: Setting) => void
  history: (setting: Setting) => void
}

export function SourceBadge(props: { overridden: boolean; t: Translator }): JSX.Element {
  return (
    <span data-testid="source-badge" data-source={props.overridden ? 'overridden' : 'default'}
      class={`inline-flex shrink-0 items-center rounded-full border px-2 py-0.5 text-xs font-medium ${props.overridden ? 'border-blue bg-badge-blue text-blue' : 'border-subtle bg-badge-gray text-200'}`}>
      {props.overridden ? props.t('Screen.Source.Overridden') : props.t('Screen.Source.Default')}
    </span>
  )
}

function LockIcon() {
  return <svg aria-hidden="true" width="14" height="14" viewBox="0 0 256 256" fill="currentColor"><path d="M208,80H176V56a48,48,0,0,0-96,0V80H48A16,16,0,0,0,32,96V208a16,16,0,0,0,16,16H208a16,16,0,0,0,16-16V96A16,16,0,0,0,208,80ZM96,56a32,32,0,0,1,64,0V80H96ZM208,208H48V96H208V208Z" /></svg>
}

function HistoryIcon() {
  return <svg aria-hidden="true" width="16" height="16" viewBox="0 0 256 256" fill="currentColor"><path d="M136,80v43.47l36.12,21.67a8,8,0,0,1-8.24,13.72l-40-24A8,8,0,0,1,120,128V80a8,8,0,0,1,16,0Zm-8-48A95.44,95.44,0,0,0,60.08,60.15C52.81,67.51,46.35,74.59,40,82V64a8,8,0,0,0-16,0v40a8,8,0,0,0,8,8H72a8,8,0,0,0,0-16H49c7.15-8.42,14.27-16.35,22.39-24.57a80,80,0,1,1,1.66,114.75,8,8,0,1,0-11,11.64A96,96,0,1,0,128,32Z" /></svg>
}

function ResetIcon() {
  return <svg aria-hidden="true" width="16" height="16" viewBox="0 0 256 256" fill="currentColor"><path d="M224,128a96,96,0,0,1-94.71,96H128A95.38,95.38,0,0,1,62.1,197.8a8,8,0,0,1,11-11.63A80,80,0,1,0,71.43,71.39a3.07,3.07,0,0,1-.26.25L44.59,96H72a8,8,0,0,1,0,16H24a8,8,0,0,1-8-8V56a8,8,0,0,1,16,0V85.8L60.25,60A96,96,0,0,1,224,128Z" /></svg>
}

/**
 * SettingRow is one setting: its label, description and key, the typed editor (or the value, read
 * only), where the value comes from and the row's actions.
 */
export function SettingRow(props: { setting: Setting; t: Translator; lang: string; actions: RowActions; highlighted: boolean }): JSX.Element {
  const t = props.t
  const s = () => props.setting
  const [text, setText] = createSignal(editorText(s(), s().value))
  const [error, setError] = createSignal<string>()
  const [saving, setSaving] = createSignal(false)
  // A new revision (saved here, reset, or reloaded after a conflict) is the editor's new starting point.
  createEffect(on(() => [s().revision, s().value] as const, () => { setText(editorText(s(), s().value)); setError(undefined) }, { defer: true }))

  const parsed = createMemo(() => s().type === 'bool' ? undefined : parseDraft(s(), text()))
  const dirty = createMemo(() => {
    const p = parsed()
    if (!p) return false
    return p.ok ? !sameValue(s(), s().value, p.draft) : text() !== editorText(s(), s().value)
  })
  const clientError = () => {
    const p = parsed()
    return p && !p.ok && dirty() ? t(p.error) : undefined
  }
  const shownError = () => error() ?? clientError()
  // Unique per row, not derived from the key: a.b-c and a-b.c would map to one id.
  const uid = createUniqueId()
  const inputId = () => `rs-${uid}`

  const commit = async (draft: Draft) => {
    if (saving()) return
    setSaving(true)
    setError(undefined)
    const message = await props.actions.save(s(), draft)
    setSaving(false)
    if (message) setError(message)
  }
  const submit = () => {
    const p = parsed()
    if (!p || !dirty() || saving()) return
    if (!p.ok) { setError(t(p.error)); return }
    void commit(p.draft)
  }
  const cancel = () => { setText(editorText(s(), s().value)); setError(undefined) }
  const onKeyDown: JSX.EventHandler<HTMLElement, KeyboardEvent> = (e) => {
    if (e.key === 'Enter' && s().type !== 'enum') { e.preventDefault(); submit() }
    else if (e.key === 'Escape' && dirty()) { e.preventDefault(); e.stopPropagation(); cancel() }
  }

  const unitAddon = () => s().unit && (s().type === 'int64' || s().type === 'float64') ? <span class="text-sm text-200" data-testid="unit">{s().unit}</span> : undefined
  const meta = () => {
    const at = s().updated_at
    if (!s().is_overridden || !at) return undefined
    const when = relativeTime(at, props.lang)
    return s().updated_by_name ? t('Screen.ChangedBy', { when, who: s().updated_by_name! }) : t('Screen.Changed', { when })
  }

  const editor = (): JSX.Element => {
    switch (s().type) {
      case 'bool':
        return (
          <Switch
            id={inputId()}
            checked={s().value === true}
            disabled={saving()}
            aria-label={s().label}
            aria-describedby={shownError() ? `${inputId()}-row-error` : undefined}
            label={s().value === true ? t('Screen.Bool.On') : t('Screen.Bool.Off')}
            onChange={(e) => {
              const next = e.currentTarget.checked
              // The switch shows the saved value until the server answers (or the reason dialog is cancelled).
              e.currentTarget.checked = s().value === true
              void commit({ json: String(next), value: next })
            }}
            data-testid="value-switch"
          />
        )
      case 'enum':
        return (
          <Select
            id={inputId()}
            value={text()}
            disabled={saving()}
            aria-label={s().label}
            options={(s().options ?? []).map((o) => ({ value: o.value, label: o.label || o.value }))}
            onChange={(e) => { setText(e.currentTarget.value); setError(undefined) }}
            onKeyDown={onKeyDown}
            aria-invalid={shownError() ? true : undefined}
            aria-describedby={shownError() ? `${inputId()}-row-error` : undefined}
            data-testid="value-select"
          />
        )
      default:
        return (
          <Input
            id={inputId()}
            type="text"
            inputmode={s().type === 'int64' ? 'numeric' : s().type === 'float64' ? 'decimal' : undefined}
            value={text()}
            disabled={saving()}
            aria-label={s().label}
            placeholder={s().type === 'duration' ? t('Screen.DurationPlaceholder') : undefined}
            onInput={(e) => { setText(e.currentTarget.value); setError(undefined) }}
            onKeyDown={onKeyDown}
            addonRight={unitAddon()}
            aria-invalid={shownError() ? true : undefined}
            aria-describedby={[shownError() ? `${inputId()}-row-error` : '', s().type === 'duration' ? `${inputId()}-hint` : ''].filter(Boolean).join(' ') || undefined}
            class={s().type === 'int64' || s().type === 'float64' || s().type === 'duration' ? 'tabular-nums' : undefined}
            data-testid="value-input"
          />
        )
    }
  }

  return (
    <li class={`grid grid-cols-1 gap-x-6 gap-y-3 px-4 py-4 transition-colors md:grid-cols-[minmax(0,1fr)_minmax(16rem,22rem)] md:px-5 ${props.highlighted ? 'bg-badge-blue/40' : ''}`}
      data-testid="setting-row" data-key={s().key} data-type={s().type} data-writable={s().can_write ? 'true' : 'false'}>
      <div class="flex min-w-0 flex-col gap-1">
        <div class="flex flex-wrap items-center gap-2">
          <label for={s().can_write ? inputId() : undefined} class="font-medium text-100" data-testid="setting-label">{s().label}</label>
          <Show when={s().require_reason}>
            <span class="inline-flex items-center rounded-full border border-yellow bg-badge-yellow px-2 py-0.5 text-xs font-medium text-yellow" data-testid="reason-badge">{t('Screen.ReasonRequired')}</span>
          </Show>
          <Show when={!s().can_write}>
            <span class="inline-flex items-center gap-1 rounded-full border border-subtle px-2 py-0.5 text-xs text-200" data-testid="readonly-badge" title={t('Screen.ReadOnlyHint')}><LockIcon />{t('Screen.ReadOnly')}</span>
          </Show>
        </div>
        <Show when={s().description}><p class="text-sm text-200">{s().description}</p></Show>
        <code class="w-fit break-all font-mono text-xs text-300" data-testid="setting-key">{s().key}</code>
      </div>

      <div class="flex min-w-0 flex-col gap-2">
        <Show when={s().can_write} fallback={
          <div class="flex min-h-[2.6875rem] items-center rounded-lg border border-dashed border-subtle px-3 text-sm font-medium text-100" data-testid="value-readonly" aria-label={`${s().label}: ${formatValue(s(), s().value, props.lang, t)}`}>
            {formatValue(s(), s().value, props.lang, t)}
          </div>
        }>
          {editor()}
        </Show>
        <Show when={s().type === 'duration' && s().can_write}>
          <span id={`${inputId()}-hint`} class="text-xs text-200">{t('Screen.DurationHint')}</span>
        </Show>
        <Show when={shownError()}>
          <p id={`${inputId()}-row-error`} role="alert" class="text-xs text-danger" data-testid="row-error">{shownError()}</p>
        </Show>
        <Show when={dirty() && s().can_write && s().type !== 'bool'}>
          <div class="flex gap-2">
            <Button size="sm" type="button" loading={saving()} disabled={!parsed()?.ok} onClick={submit} data-testid="save">{t('Screen.Actions.Save')}</Button>
            <Button size="sm" type="button" variant="secondary" disabled={saving()} onClick={cancel} data-testid="cancel">{t('Screen.Actions.Cancel')}</Button>
          </div>
        </Show>
        <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
          <SourceBadge overridden={s().is_overridden} t={t} />
          <Show when={meta()}>
            {(m) => <span class="text-xs text-200" title={s().updated_at ? absoluteTime(s().updated_at!, props.lang) : undefined} data-testid="setting-meta">{m()}</span>}
          </Show>
          <Show when={s().is_overridden}>
            <span class="text-xs text-300" data-testid="setting-default">{t('Screen.DefaultValue', { value: formatValue(s(), s().default_value, props.lang, t) })}</span>
          </Show>
          <div class="ml-auto flex items-center gap-1">
            <Show when={s().is_overridden && s().can_write}>
              <Button size="xs" variant="ghost" type="button" icon={<ResetIcon />} disabled={saving()} onClick={() => props.actions.reset(s())}
                aria-label={t('Screen.Actions.ResetFor', { label: s().label })} data-testid="reset">{t('Screen.Actions.Reset')}</Button>
            </Show>
            <Button size="xs" variant="ghost" type="button" icon={<HistoryIcon />} onClick={() => props.actions.history(s())}
              aria-label={t('Screen.Actions.HistoryFor', { label: s().label })} data-testid="history">{t('Screen.Actions.History')}</Button>
          </div>
        </div>
      </div>
    </li>
  )
}
