import { For, Show, createEffect, createMemo, createSignal, onCleanup } from 'solid-js'
import { Button, Combobox, Input, Switch, Textarea, ViewDrawer } from '@iota-uz/sdk/solid-ui'
import type { RPC } from './Integrations.solid.generated'
import { OAuthPopup } from './OAuthPopupView'
import {
  NAME_RE, availablePresets, changedCredentials, connectionPreset, errorCode, fieldErrorText,
  knownPresets, missingRequired, newCredentials, oauthErrorText, presetOptions, saveErrorText, schemaFields, slugify, warningText,
  type ConnectionView, type ConnectorView, type FormField, type ListResult, type Translator,
} from './model'

export type IntegrationCall = <K extends keyof RPC>(method: K, params: RPC[K]['params']) => Promise<RPC[K]['result']>

interface FormContext {
  call: IntegrationCall
  t: Translator
  refetch: () => void
  loadLatest: () => Promise<ListResult>
}

/** The result of an OAuth2 return the form shows: an error code or the connection it saved. */
export interface OAuthReturn { error?: string; connectedId?: string }

export type FormState =
  | { mode: 'create'; connector: ConnectorView; oauth?: OAuthReturn; prefill?: { name?: string; displayName?: string } }
  | { mode: 'edit'; connector: ConnectorView; connection: ConnectionView; oauth?: OAuthReturn }

export function ConnectionForm(props: {
  ctx: FormContext; state: FormState; onClose: () => void
  onSaved: (c: ConnectionView, created: boolean) => void
  onAuthorized?: (id: string) => void
}) {
  const t = props.ctx.t
  const connector = () => props.state.connector
  // The version the edit applies to: the one the drawer opened with, or the latest one the user loaded
  // after a version conflict.
  const [base, setBase] = createSignal(props.state.mode === 'edit' ? props.state.connection : undefined)
  const editing = () => base()
  const [resuming, setResuming] = createSignal(false)
  const fields = createMemo(() => schemaFields(connector().credential_schema))
  const initial = (): Record<string, string> => ({ ...(editing()?.fields ?? {}) })
  const [values, setValues] = createSignal<Record<string, string>>(initial())
  const [replaced, setReplaced] = createSignal<Set<string>>(new Set())
  const [shown, setShown] = createSignal<Set<string>>(new Set())
  const prefill = () => (props.state.mode === 'create' ? props.state.prefill : undefined)
  const [displayName, setDisplayName] = createSignal(editing()?.display_name ?? prefill()?.displayName ?? '')
  const [name, setName] = createSignal(editing()?.name ?? prefill()?.name ?? '')
  const [nameTouched, setNameTouched] = createSignal(Boolean(editing() || prefill()?.name))
  // One key per intent (this form): «Retry» after an ambiguous failure resends the same key, so the
  // server answers with what the first request did instead of doing it twice (F3).
  const newKey = () => typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : `${Date.now()}-${Math.random()}`
  let idempotencyKey = newKey()
  const [retry, setRetry] = createSignal(false)
  const [conflict, setConflict] = createSignal(false)
  const [notice, setNotice] = createSignal<string>()
  const [fieldErrors, setFieldErrors] = createSignal<Record<string, string>>({})
  const [error, setError] = createSignal<string>()
  // Warnings the connector raised for these credentials (a bot another service uses): the save goes
  // through only once the person confirmed them.
  const [warnings, setWarnings] = createSignal<string[]>([])
  const [confirmed, setConfirmed] = createSignal(false)
  // Warnings the person confirmed on earlier attempts of this draft: a later answer may name one more, and the
  // ones already confirmed are sent with it, so the two never alternate.
  const [accepted, setAccepted] = createSignal<string[]>([])
  const [busy, setBusy] = createSignal(false)
  const [slow, setSlow] = createSignal(false)
  let slowTimer: ReturnType<typeof setTimeout> | undefined
  onCleanup(() => clearTimeout(slowTimer))
  // A connector with a form and a sign-in (an email box) chooses by its preset field: a provider's sign-in,
  // or the form. Only the providers the application can sign in with are offered.
  const preset = () => (editing() ? connectionPreset(connector(), editing()) ?? 'custom' : values().preset || 'custom')
  const presetSignIn = () => (editing() ? connectionPreset(connector(), editing()) !== undefined : availablePresets(connector()).includes(preset()))
  const oauth = () => connector().auth === 'oauth2' || presetSignIn()
  const oauthState = () => props.state.oauth
  // Editing an OAuth2 connection changes its name only; signing in again is its own action.
  const signIn = () => oauth() && !editing()
  const providerTitle = () => (connector().auth === 'oauth2' ? connector().title : t(`Form.PresetProvider.${preset()}`))

  createEffect(() => { if (!nameTouched() && !editing()) setName(slugify(displayName(), connector().kind)) })
  const secretSet = (f: string) => Boolean(editing()) && !replaced().has(f)
  // New credentials are another bot: what was confirmed for the earlier ones does not carry over.
  const setValue = (k: string, v: string) => {
    setValues((cur) => ({ ...cur, [k]: v })); setWarnings([]); setAccepted([]); setConfirmed(false)
    clearConfirmError() // the confirmation asked for was about the earlier credentials, not these
  }
  // Only the "confirm first" message goes when the credentials or the switch change: a version conflict (and its
  // «Load latest») or another failure of the last save stays until the next save.
  const clearConfirmError = () => { if (error() === t('Form.ConfirmRequired')) setError(undefined) }
  const confirmList = () => [...new Set([...accepted(), ...warnings()])]

  const begin = () => { setBusy(true); setSlow(false); setError(undefined); setNotice(undefined); setRetry(false); setConflict(false); slowTimer = setTimeout(() => setSlow(true), 4000) }
  const end = () => { setBusy(false); setSlow(false); clearTimeout(slowTimer) }

  const [authorization, setAuthorization] = createSignal<RPC['automations.connections.oauth_start']['result']>()
  const startOAuth = async (params: RPC['automations.connections.oauth_start']['params']) => {
    const result = await props.ctx.call('automations.connections.oauth_start', { ...params, ...(props.onAuthorized ? { popup: true } : {}) })
    if (!props.onAuthorized) {
      window.location.assign(result.authorize_url)
      return
    }
    end()
    if (!result.popup_receipt || typeof BroadcastChannel === 'undefined') {
      setError(t('OAuth.unavailable'))
      return
    }
    setAuthorization(result)
  }

  const authorizeSaved = (saved: ConnectionView) =>
    startOAuth({ kind: connector().kind, name: saved.name, connection_id: saved.id })

  const submit = async (event: Event) => {
    event.preventDefault()
    if (busy()) return // one request at a time (F1)
    const local: Record<string, string> = {}
    if (!editing() && !NAME_RE.test(name())) local.name = 'name'
    if (!oauth()) Object.assign(local, missingRequired(fields(), values(), secretSet))
    setFieldErrors(local)
    if (Object.keys(local).length > 0) { focusFirstError(local); return }
    if (warnings().length > 0 && !confirmed()) {
      setError(t('Form.ConfirmRequired'))
      queueMicrotask(() => formRef?.querySelector<HTMLElement>('[data-field="confirm_warnings"]')?.focus())
      return
    }
    begin()
    try {
      if (signIn()) {
        await startOAuth({ kind: connector().kind, name: name(), display_name: displayName(), ...presetParam(connector().auth === 'oauth2' ? undefined : preset()) })
        return
      }
      const e = editing()
      const creds = e && !oauth() ? changedCredentials(fields(), values(), initial(), replaced()) : undefined
      if (resuming() && e && !creds && displayName() === (e.display_name ?? '')) {
        await authorizeSaved(e)
        return
      }
      const result = e
        ? await props.ctx.call('automations.connections.update', {
          id: e.id, version: e.version, display_name: displayName(), idempotency_key: idempotencyKey, ...(creds ? { credentials: creds } : {}),
          ...(confirmed() ? { confirm: confirmList() } : {}),
        })
        : await props.ctx.call('automations.connections.create', {
          kind: connector().kind, name: name(), display_name: displayName(), credentials: newCredentials(fields(), values()), idempotency_key: idempotencyKey,
          ...(confirmed() ? { confirm: confirmList() } : {}),
        })
      if (result.ok && result.connection) {
        const saved = result.connection
        if (saved.sign_in && saved.status === 'needs_reauth') {
          setBase(saved)
          setResuming(true)
          setValues(initial())
          setReplaced(new Set<string>())
          setShown(new Set<string>())
          setName(saved.name)
          setDisplayName(saved.display_name ?? '')
          setWarnings([])
          setAccepted([])
          setConfirmed(false)
          idempotencyKey = newKey()
          props.ctx.refetch()
          await authorizeSaved(saved)
          return
        }
        end(); props.onSaved(saved, props.state.mode === 'create'); return
      }
      end()
      if (result.error === 'confirmation_required') {
        // The request did nothing: ask again for the same intent, with the warnings confirmed.
        if (confirmed()) setAccepted(confirmList())
        setWarnings(result.warnings ?? [])
        setConfirmed(false)
        setError(undefined)
        queueMicrotask(() => formRef?.querySelector<HTMLElement>('[data-field="confirm_warnings"]')?.focus())
        return
      }
      const { idempotency_key: changedRetry, ...fieldsLeft } = result.fields ?? {}
      setFieldErrors(fieldsLeft)
      if (changedRetry) {
        // The key belongs to the first payload, whose answer was lost, and the draft changed since: the
        // first save may have gone through. The list shows what was saved; the edit goes through it.
        setError(t('Form.RetryChanged'))
        props.ctx.refetch()
        return
      }
      setError(saveErrorText(t, result))
      if (result.error === 'in_progress') setRetry(true) // the first request is still running: retry with the same key
      if (result.error === 'version_conflict') setConflict(true)
      if (result.fields) focusFirstError(fieldsLeft)
    } catch (e) {
      end()
      const code = errorCode(e)
      console.warn('automations: save failed', code)
      if (code === 'unavailable') setError(t(oauth() || resuming() ? 'OAuth.unavailable' : 'Form.Unavailable'))
      else if (code === 'version_conflict') { setError(t('Form.VersionConflict')); setConflict(true) }
      else { setError(t('Form.Failed')); setRetry(true) } // the answer was lost: «Retry» with the same key
    }
  }
  // After a version conflict the user loads the latest version explicitly: what they did not change
  // follows it, what they typed stays, and the next save (a new intent, a new key) applies the draft to it.
  const reload = async () => {
    const e = editing()
    if (!e || busy()) return
    begin()
    try {
      // A conflict that came as an RPC error did not invalidate the cached list: read past the cache.
      const list = await props.ctx.loadLatest()
      end()
      const latest = list.connectors.flatMap((c) => c.connections).find((x) => x.id === e.id)
      if (!latest) { setError(t('Form.Failed')); return }
      const before = e.fields ?? {}
      const after = latest.fields ?? {}
      setValues((cur) => {
        const next = { ...cur }
        for (const k of new Set([...Object.keys(before), ...Object.keys(after)])) {
          if ((cur[k] ?? '') !== (before[k] ?? '')) continue
          if (k in after) next[k] = after[k]!
          else delete next[k]
        }
        return next
      })
      if (displayName() === (e.display_name ?? '')) setDisplayName(latest.display_name ?? '')
      setBase(latest)
      idempotencyKey = newKey()
      setNotice(t('Form.Reloaded'))
      props.ctx.refetch()
    } catch (err) {
      end()
      console.warn('automations: reload failed', errorCode(err))
      setError(t('Form.Failed'))
      setConflict(true)
    }
  }
  const reauth = async () => {
    const e = editing()
    if (!e || busy()) return
    begin()
    try {
      await startOAuth({ kind: connector().kind, name: e.name, connection_id: e.id, ...presetParam(connectionPreset(connector(), e)) })
    } catch (err) {
      end()
      console.warn('automations: oauth_start failed', errorCode(err))
      setError(errorCode(err) === 'unavailable' ? t('OAuth.unavailable') : t('Form.Failed'))
    }
  }
  let formRef: HTMLFormElement | undefined
  const focusFirstError = (errs: Record<string, string>) => {
    queueMicrotask(() => {
      const first = Object.keys(errs)[0]
      const el = first ? formRef?.querySelector<HTMLElement>(`[data-field="${CSS.escape(first)}"]`) : undefined
      focusField(el)
    })
  }

  const title = () => (editing() ? t('Form.TitleEdit', { name: editing()!.display_name || editing()!.name }) : t('Form.TitleNew', { connector: connector().title }))
  return (
    <ViewDrawer open onOpenChange={(open) => { if (!open) props.onClose() }} busy={busy()} title={title()} closeLabel={t('Close')} data-testid="connection-form">
      <Show when={authorization()} keyed fallback={
        <form ref={formRef} class="flex flex-col gap-4 p-4 md:p-6" onSubmit={(e) => void submit(e)} novalidate>
          <Show when={oauthState()?.connectedId}>
            <p role="status" class="text-sm text-green">{t('OAuth.Connected')}</p>
          </Show>
          <Show when={oauthState()?.error}>{(code) => (
            <p role="alert" class="text-sm text-pink" data-testid="oauth-error">{oauthErrorText(t, code())}</p>
          )}</Show>
          <Input label={t('Form.DisplayName')} value={displayName()} onInput={(e) => setDisplayName(e.currentTarget.value)} description={t('Form.DisplayNameHint')}
            data-field="display_name" error={fieldErrors().display_name ? fieldErrorText(t, fieldErrors().display_name!) : undefined} disabled={busy()} autocomplete="off" />
          <Input label={t('Form.Name')} value={name()} onInput={(e) => { setNameTouched(true); setName(e.currentTarget.value) }} description={t('Form.NameHint')}
            data-field="name" error={fieldErrors().name ? fieldErrorText(t, fieldErrors().name!) : undefined} disabled={busy() || Boolean(editing())}
            required={!editing()} autocomplete="off" spellcheck={false} />
          <Show when={!oauth()} fallback={
            <Show when={editing()} fallback={<>
              <Show when={connector().auth !== 'oauth2'}><PresetField t={t} connector={connector()} field={fields().find((f) => f.name === 'preset')} value={preset()} onInput={(v) => setValue('preset', v)} disabled={busy()} /></Show>
              <p class="text-sm text-200">{t('Form.OAuthHint', { connector: providerTitle() })}</p>
            </>}>
              <div class="flex flex-col items-start gap-2">
                <p class="text-sm text-200">{t('Form.OAuthHint', { connector: providerTitle() })}</p>
                <Button type="button" variant="secondary" class="min-h-11 sm:min-h-9" onClick={() => void reauth()} disabled={busy()} data-testid="form-reauth">{t('SignInAgain')}</Button>
              </div>
            </Show>
        }>
          <For each={fields()}>{(f) => <Show when={f.name !== 'preset' || knownPresets(connector()).length === 0} fallback={
            // A saved connection with a login and a password stays one: it is not turned into a provider's sign-in
            // from here (an edit saves credentials, it does not start a sign-in), so the choice is for a new one.
            <Show when={!editing()}><PresetField t={t} connector={connector()} field={f} value={preset()} onInput={(v) => setValue('preset', v)} disabled={busy()} /></Show>}>
            <CredentialField t={t} field={f} value={values()[f.name] ?? ''} onInput={(v) => setValue(f.name, v)}
            error={fieldErrors()[f.name] ? fieldErrorText(t, fieldErrors()[f.name]!) : undefined} disabled={busy()}
            secretSet={secretSet(f.name)} shown={shown().has(f.name)}
            onShow={(s) => setShown((cur) => { const n = new Set(cur); if (s) n.add(f.name); else n.delete(f.name); return n })}
            onReplace={(r) => setReplaced((cur) => { const n = new Set(cur); if (r) n.add(f.name); else { n.delete(f.name); setValue(f.name, '') } return n })} /></Show>}</For>
        </Show>
        <Show when={warnings().length > 0}>
          <div class="flex flex-col items-start gap-2 rounded-md border border-subtle p-3" role="group" data-testid="form-warnings">
            <For each={warnings()}>{(code) => <p role="alert" class="text-sm text-pink">{warningText(t, code)}</p>}</For>
            <Switch checked={confirmed()} label={t('Form.ConfirmWarning')} onChange={(e) => { setConfirmed(e.currentTarget.checked); clearConfirmError() }}
              disabled={busy()} data-field="confirm_warnings" data-testid="form-confirm" />
          </div>
        </Show>
        <Show when={error()}>
          <div class="flex flex-col items-start gap-2">
            <p role="alert" class="text-sm text-pink" data-testid="form-error">{error()}</p>
            <Show when={conflict() && editing()}>
              <Button type="button" size="sm" variant="secondary" class="min-h-11 sm:min-h-9" onClick={() => void reload()} disabled={busy()} data-testid="form-reload">{t('Form.LoadLatest')}</Button>
            </Show>
          </div>
        </Show>
        <Show when={notice()}><p role="status" class="text-sm text-200" data-testid="form-notice">{notice()}</p></Show>
        <Show when={slow()}><p role="status" class="text-sm text-200">{t('Form.StillWaiting')}</p></Show>
        <div class="sticky bottom-0 flex flex-col-reverse gap-2 border-t border-subtle bg-surface-300 pt-4 sm:flex-row sm:justify-end">
          <Button type="button" variant="secondary" class="min-h-11 justify-center" data-dialog-close aria-disabled={busy() || undefined}
            onClick={() => { if (!busy()) props.onClose() }}>{t('Form.Cancel')}</Button>
          <Button type="submit" class="min-h-11 justify-center" loading={busy()} aria-disabled={busy() || undefined} data-testid="form-save">
            {busy() ? (signIn() ? t('Form.Redirecting', { connector: providerTitle() }) : t('Form.Saving'))
              : signIn() ? t('Form.SignInWith', { connector: providerTitle() }) : retry() ? t('Retry') : t('Form.Save')}
          </Button>
        </div>
      </form>
      }>
        {(auth) => <OAuthPopup
          t={t} authorization={auth}
          onBack={() => setAuthorization(undefined)}
          onResult={(result) => {
            setAuthorization(undefined)
            if (result.connectedId) props.onAuthorized?.(result.connectedId)
            else if (result.error) setError(oauthErrorText(t, result.error))
          }}
        />}
      </Show>
    </ViewDrawer>
  )
}

/** Focuses a field by its data-field element: a Combobox carries it on its wrapper, so its input takes the focus. */
export function focusField(el: HTMLElement | null | undefined) {
  if (!el) return
  const inner = el.matches('input, select, textarea, button') ? el : el.querySelector<HTMLElement>('[role="combobox"], input, select, textarea')
  ;(inner ?? el).focus()
}

/** The preset choice of a connector with a form and a sign-in: the form, and the providers that can be signed in with. */
function PresetField(props: { t: Translator; connector: ConnectorView; field: FormField | undefined; value: string; onInput: (v: string) => void; disabled: boolean }) {
  const options = () => presetOptions(props.connector, props.field?.options)
  return (
    <Show when={props.field && options().length > 1}>
      <label class="flex flex-col gap-2 text-sm">
        <span class="form-control-label">{props.field!.title}</span>
        <select class="form-control h-11 rounded-md border border-default bg-surface-300 px-3 text-100" value={props.value} disabled={props.disabled}
          onChange={(e) => props.onInput(e.currentTarget.value)} data-field="preset" data-testid="preset">
          <For each={options()}>{(o) => <option value={o} selected={o === props.value}>{props.t(`Form.Preset.${o}`)}</option>}</For>
        </select>
      </label>
    </Show>
  )
}

/** The preset a sign-in is for, as an RPC param (a connector whose own auth is OAuth2 has none). */
export function presetParam(preset: string | undefined): { preset?: string } {
  return preset && preset !== 'custom' ? { preset } : {}
}

function CredentialField(props: {
  t: Translator; field: FormField; value: string; onInput: (v: string) => void; error: string | undefined; disabled: boolean
  secretSet: boolean; shown: boolean; onShow: (shown: boolean) => void; onReplace: (replace: boolean) => void
}) {
  const t = props.t
  const f = () => props.field
  return (
    <Show when={f().kind === 'secret'} fallback={
      <Show when={f().kind === 'boolean'} fallback={
        <Show when={f().kind === 'enum'} fallback={
          <Show when={f().kind === 'textarea'} fallback={
          <Input label={f().title} description={f().description} type={f().kind === 'number' ? 'number' : 'text'} value={props.value}
            onInput={(e) => props.onInput(e.currentTarget.value)} error={props.error} disabled={props.disabled} required={f().required}
            placeholder={f().placeholder} data-field={f().name} autocomplete="off" spellcheck={false} />
          }>
            <Textarea label={f().title} description={f().description} value={props.value} rows={4}
              onInput={(e) => props.onInput(e.currentTarget.value)} error={props.error} disabled={props.disabled} required={f().required}
              placeholder={f().placeholder} data-field={f().name} autocomplete="off" spellcheck={false} />
          </Show>
        }>
          {/* K5: more than five options are searched in a Combobox; a short list stays a native select. */}
          <Show when={(f().options?.length ?? 0) > 5} fallback={
            <label class="flex flex-col gap-2 text-sm">
              <span class="form-control-label">{f().title}{f().required ? ' *' : ''}</span>
              <select class="form-control h-11 rounded-md border border-default bg-surface-300 px-3 text-100" value={props.value} disabled={props.disabled}
                onChange={(e) => props.onInput(e.currentTarget.value)} data-field={f().name} aria-invalid={props.error ? true : undefined}>
                <option value="" />
                <For each={f().options}>{(o) => <option value={o}>{o}</option>}</For>
              </select>
              <Show when={props.error}><span role="alert" class="text-pink">{props.error}</span></Show>
            </label>
          }>
            <div class="flex flex-col gap-2 text-sm">
              <Combobox label={<>{f().title}{f().required ? ' *' : ''}</>} value={props.value} disabled={props.disabled} searchable
                options={(f().options ?? []).map((o) => ({ value: o, label: o }))} onValueChange={(v) => props.onInput(Array.isArray(v) ? (v[0] ?? '') : String(v))} data-field={f().name} />
              <Show when={props.error}><span role="alert" class="text-pink">{props.error}</span></Show>
            </div>
          </Show>
        </Show>
      }>
        <Switch checked={props.value === 'true'} label={f().title} onChange={(e) => props.onInput(e.currentTarget.checked ? 'true' : 'false')} disabled={props.disabled} data-field={f().name} />
      </Show>
    }>
      <Show when={!props.secretSet} fallback={
        <div class="flex flex-col gap-2">
          <span class="form-control-label">{f().title}</span>
          <div class="flex flex-wrap items-center gap-3">
            <span class="text-sm text-200" data-testid={`secret-set-${f().name}`}>{t('Form.SecretSet')}</span>
            <Button type="button" size="sm" variant="secondary" class="min-h-11 sm:min-h-9" onClick={() => props.onReplace(true)} disabled={props.disabled} data-field={f().name}>{t('Form.Replace')}</Button>
          </div>
        </div>
      }>
        <div class="flex flex-col gap-1">
          <Input label={f().title} description={f().description} type={props.shown ? 'text' : 'password'} value={props.value}
            onInput={(e) => props.onInput(e.currentTarget.value)} error={props.error} disabled={props.disabled} required={f().required}
            data-field={f().name} autocomplete="new-password" spellcheck={false}
            addonRight={<button type="button" class="mx-2 min-h-11 px-2 text-sm text-200 sm:min-h-0" aria-pressed={props.shown} onClick={() => props.onShow(!props.shown)}>
              {props.shown ? t('Form.Hide') : t('Form.Show')}
            </button>} />
        </div>
      </Show>
    </Show>
  )
}
