import { Show, createSignal, type JSX } from 'solid-js'
import { Button, Dialog, DialogBusyStatus, Textarea } from '@iota-uz/sdk/solid-ui'
import { formatValue, type Draft, type Setting, type Translator } from './model'

/** What the dialog is asked to confirm: saving a draft, or resetting to the default. */
export type ChangeRequest =
  | { mode: 'set'; setting: Setting; draft: Draft }
  | { mode: 'reset'; setting: Setting }

/** The outcome of a submit: close the dialog, or keep it open with an error on the reason. */
export type SubmitOutcome = { close: true } | { close: false; reasonError: string }

/**
 * ChangeDialog confirms a change and collects its reason. It opens for every reset and for a save of a
 * setting with RequireReason; the reason is then mandatory (blank text never reaches the server), and
 * otherwise optional. While the request runs the dialog is busy and cannot be closed.
 */
export function ChangeDialog(props: {
  request: ChangeRequest
  t: Translator
  lang: string
  onSubmit: (reason: string) => Promise<SubmitOutcome>
  onClose: () => void
}): JSX.Element {
  const t = props.t
  const [reason, setReason] = createSignal('')
  const [error, setError] = createSignal<string>()
  const [busy, setBusy] = createSignal(false)
  const setting = () => props.request.setting
  const required = () => setting().require_reason
  const target = () => props.request.mode === 'set' ? props.request.draft.value : setting().default_value
  let textarea: HTMLTextAreaElement | undefined

  const submit = async (event?: Event) => {
    event?.preventDefault()
    if (busy()) return
    const text = reason().trim()
    if (required() && text === '') {
      setError(t('Screen.Reason.Required'))
      textarea?.focus()
      return
    }
    setError(undefined)
    setBusy(true)
    const outcome = await props.onSubmit(text)
    setBusy(false)
    if (outcome.close) props.onClose()
    else {
      setError(outcome.reasonError)
      textarea?.focus()
    }
  }

  return (
    <Dialog open busy={busy()} onOpenChange={(open) => { if (!open) props.onClose() }} class="w-full max-w-lg"
      aria-labelledby="rs-change-title" data-testid="change-dialog" initialFocus={() => textarea}>
      <form class="flex flex-col gap-4 p-4 md:p-6" onSubmit={(e) => void submit(e)} novalidate>
        <div class="flex flex-col gap-1">
          <h2 id="rs-change-title" class="font-medium text-100" data-dialog-title tabindex="-1">
            {props.request.mode === 'reset' ? t('Screen.Reset.Title', { label: setting().label }) : t('Screen.Reason.Title', { label: setting().label })}
          </h2>
          <code class="font-mono text-xs text-300 break-all">{setting().key}</code>
        </div>
        <div class="flex flex-wrap items-center gap-2 rounded-md border border-subtle bg-surface-100 px-3 py-2 text-sm" data-testid="change-summary">
          <span class="text-200">{formatValue(setting(), setting().value, props.lang, t)}</span>
          <span aria-hidden="true" class="text-300">→</span>
          <span class="sr-only">{t('Screen.History.To')}</span>
          <span class="font-medium text-100">{formatValue(setting(), target(), props.lang, t)}</span>
          <Show when={props.request.mode === 'reset'}><span class="text-xs text-200">({t('Screen.Source.Default')})</span></Show>
        </div>
        <Textarea
          ref={(el) => { textarea = el }}
          label={required() ? t('Screen.Reason.Label') : t('Screen.Reason.LabelOptional')}
          required={required()}
          rows={3}
          maxLength={1000}
          value={reason()}
          placeholder={t('Screen.Reason.Placeholder')}
          error={error()}
          onInput={(e) => { setReason(e.currentTarget.value); if (error()) setError(undefined) }}
          data-testid="reason-input"
        />
        <p class="-mt-2 text-xs text-200">{t('Screen.Reason.Hint')}</p>
        <DialogBusyStatus />
        <div class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
          <Button type="button" variant="secondary" class="min-h-11 justify-center sm:min-h-9" data-dialog-close onClick={() => { if (!busy()) props.onClose() }} data-testid="change-cancel">
            {t('Screen.Actions.Cancel')}
          </Button>
          <Button type="submit" variant={props.request.mode === 'reset' ? 'danger' : 'primary'} class="min-h-11 justify-center sm:min-h-9" loading={busy()} data-testid="change-confirm">
            {props.request.mode === 'reset' ? t('Screen.Actions.Reset') : t('Screen.Actions.Save')}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
