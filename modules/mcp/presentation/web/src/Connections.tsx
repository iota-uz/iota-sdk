import { For, Show, createResource, createSignal, type JSX } from 'solid-js'
import { Badge, Button, Checkbox, ConfirmationDialog, CopyButton, Dialog, Input, Select } from '@iota-uz/sdk/solid-ui'
import { AUTONOMY_MODES, type AutonomyMode, type ConnectionsResponse, type OAuthClient, type TokenRecord } from './api'
import { ConnectPanel } from './ConnectPanel'
import { useMCP } from './context'
import { absoluteTime, errorText, relativeTime, scopeDescription, scopeName } from './model'
import { Empty, LoadState, Notice, PageHeader, Section, createNotice } from './ui'

const EXPIRY_OPTIONS = [7, 30, 90, 365, 0] as const

export function AutonomySelect(props: { value: AutonomyMode; onChange: (mode: AutonomyMode) => void; label: string; disabled?: boolean }) {
  const { t } = useMCP()
  return (
    <Select
      aria-label={props.label}
      value={props.value}
      disabled={props.disabled}
      options={AUTONOMY_MODES.map((m) => ({ value: m, label: t(`mode.${m}`) }))}
      onChange={(e) => props.onChange(e.currentTarget.value as AutonomyMode)}
    />
  )
}

function Meta(props: { children: JSX.Element }) {
  return <div class="flex flex-wrap gap-x-2 gap-y-0.5 text-xs text-300">{props.children}</div>
}

export function Connections(props: { serverName?: string }) {
  const { client, t, lang } = useMCP()
  const [data, { refetch, mutate }] = createResource<ConnectionsResponse>(() => client.connections())
  // Read only when loaded: reading a resource in its error state throws.
  const loaded = () => (data.error ? undefined : data.latest)
  const notice = createNotice()
  const [revokingClient, setRevokingClient] = createSignal<OAuthClient>()
  const [revokingToken, setRevokingToken] = createSignal<TokenRecord>()
  const [busy, setBusy] = createSignal(false)
  const [minting, setMinting] = createSignal(false)
  const [minted, setMinted] = createSignal<string>()

  const setMode = async (c: OAuthClient, mode: AutonomyMode) => {
    const prev = c.autonomy_mode
    mutate((d) => d && { ...d, clients: d.clients.map((x) => (x.client_id === c.client_id ? { ...x, autonomy_mode: mode } : x)) })
    try {
      await client.setClientMode(c.client_id, mode)
      notice.ok(t('clients.mode_saved', { name: c.name, mode: t(`mode.${mode}`) }))
    } catch (err) {
      mutate((d) => d && { ...d, clients: d.clients.map((x) => (x.client_id === c.client_id ? { ...x, autonomy_mode: prev } : x)) })
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    }
  }

  const revokeClient = async () => {
    const c = revokingClient()
    if (!c) return
    setBusy(true)
    try {
      await client.revokeClient(c.client_id)
      mutate((d) => d && { ...d, clients: d.clients.filter((x) => x.client_id !== c.client_id) })
      notice.ok(t('clients.revoked', { name: c.name }))
    } catch (err) {
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy(false)
      setRevokingClient(undefined)
    }
  }

  const revokeToken = async () => {
    const tok = revokingToken()
    if (!tok) return
    setBusy(true)
    try {
      await client.revokeToken(tok.id)
      mutate((d) => d && { ...d, tokens: d.tokens.filter((x) => x.id !== tok.id) })
      notice.ok(t('tokens.revoked', { name: tok.name }))
    } catch (err) {
      notice.fail(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy(false)
      setRevokingToken(undefined)
    }
  }

  return (
    <div class="space-y-6">
      <PageHeader title={t('nav.connections')} lead={t('connect.lead')} />
      <Notice notice={notice.notice()} onDismiss={notice.clear} />
      <LoadState loading={data.loading && !loaded()} error={data.error ? errorText(data.error) : undefined} retry={refetch}>
        <Show when={loaded()}>
          {(d) => (
            <>
              <ConnectPanel endpoint={d().resource_url} oauthEnabled={d().oauth_dcr_enabled} serverName={props.serverName} token={minted()} />

              <Section title={t('clients.title')} lead={t('clients.lead')}>
                <Show when={d().clients.length} fallback={<Empty title={t('clients.empty')} hint={t('clients.empty_hint')} />}>
                  <ul class="-my-3 divide-y divide-subtle">
                    <For each={d().clients}>
                      {(c) => (
                        <li class="flex flex-col gap-3 py-3 sm:flex-row sm:items-center sm:justify-between">
                          <div class="min-w-0 space-y-1">
                            <div class="flex flex-wrap items-center gap-2">
                              <span class="font-medium text-100">{c.name}</span>
                              <Show when={c.software}><span class="text-xs text-300">{c.software}</span></Show>
                            </div>
                            <div class="flex flex-wrap gap-1"><For each={c.scopes}>{(s) => <Badge variant="gray">{s}</Badge>}</For></div>
                            <Meta>
                              <Show when={c.connected_at}><span title={absoluteTime(c.connected_at, lang)}>{t('clients.connected', { when: relativeTime(c.connected_at, lang) })}</span></Show>
                              <span title={absoluteTime(c.last_used_at, lang)}>
                                {c.last_used_at ? t('clients.last_used', { when: relativeTime(c.last_used_at, lang) }) : t('clients.never_used')}
                              </span>
                              <Show when={c.last_ip}><span class="font-mono">{c.last_ip}</span></Show>
                            </Meta>
                          </div>
                          <div class="flex items-center gap-2 sm:shrink-0">
                            <div class="min-w-44">
                              <AutonomySelect label={`${t('clients.autonomy')}: ${c.name}`} value={c.autonomy_mode} onChange={(m) => void setMode(c, m)} />
                            </div>
                            <Button size="sm" variant="danger" onClick={() => setRevokingClient(c)}>{t('common.revoke')}</Button>
                          </div>
                        </li>
                      )}
                    </For>
                  </ul>
                </Show>
              </Section>

              <Section
                title={t('tokens.title')}
                lead={t('tokens.lead')}
                actions={<Button size="sm" onClick={() => setMinting(true)}>+ {t('tokens.new')}</Button>}
              >
                <Show when={d().tokens.length} fallback={<Empty title={t('tokens.empty')} icon="⚿" />}>
                  <ul class="-my-3 divide-y divide-subtle">
                    <For each={d().tokens}>
                      {(tok) => (
                        <li class="flex flex-col gap-3 py-3 sm:flex-row sm:items-center sm:justify-between">
                          <div class="min-w-0 space-y-1">
                            <div class="flex flex-wrap items-center gap-2">
                              <span class="font-medium text-100">{tok.name}</span>
                              <Show when={tok.prefix}><code class="rounded bg-surface-400 px-1.5 py-0.5 font-mono text-xs text-200">{tok.prefix}…</code></Show>
                              <Badge variant="blue">{t(`mode.${tok.autonomy_mode}`)}</Badge>
                            </div>
                            <div class="flex flex-wrap gap-1"><For each={tok.scopes}>{(s) => <Badge variant="gray">{s}</Badge>}</For></div>
                            <Meta>
                              <span title={absoluteTime(tok.expires_at, lang)}>{tok.expires_at ? t('tokens.expires', { when: relativeTime(tok.expires_at, lang) }) : t('tokens.no_expiry')}</span>
                              <span>{tok.last_used_at ? t('clients.last_used', { when: relativeTime(tok.last_used_at, lang) }) : t('clients.never_used')}</span>
                            </Meta>
                          </div>
                          <Button size="sm" variant="danger" class="self-start sm:self-auto" onClick={() => setRevokingToken(tok)}>{t('common.revoke')}</Button>
                        </li>
                      )}
                    </For>
                  </ul>
                </Show>
              </Section>

              <MintTokenDialog
                open={minting()}
                scopes={d().available_scopes}
                onClose={() => setMinting(false)}
                onCreated={(token, record) => {
                  setMinted(token)
                  mutate((x) => x && { ...x, tokens: [record, ...x.tokens] })
                }}
              />
            </>
          )}
        </Show>
      </LoadState>

      <ConfirmationDialog
        open={Boolean(revokingClient())}
        onOpenChange={(o) => !o && setRevokingClient(undefined)}
        heading={t('clients.revoke_title', { name: revokingClient()?.name ?? '' })}
        text={t('clients.revoke_text')}
        confirmText={t('common.revoke')}
        cancelText={t('common.cancel')}
        closeLabel={t('common.close')}
        danger
        busy={busy()}
        onConfirm={() => void revokeClient()}
      />
      <ConfirmationDialog
        open={Boolean(revokingToken())}
        onOpenChange={(o) => !o && setRevokingToken(undefined)}
        heading={t('tokens.revoke_title', { name: revokingToken()?.name ?? '' })}
        text={t('tokens.revoke_text')}
        confirmText={t('common.revoke')}
        cancelText={t('common.cancel')}
        closeLabel={t('common.close')}
        danger
        busy={busy()}
        onConfirm={() => void revokeToken()}
      />
    </div>
  )
}

export function MintTokenDialog(props: {
  open: boolean
  scopes: ConnectionsResponse['available_scopes']
  onClose: () => void
  onCreated: (token: string, record: TokenRecord) => void
}) {
  const { client, t } = useMCP()
  const [name, setName] = createSignal('')
  const [scopes, setScopes] = createSignal<string[]>([])
  const [mode, setMode] = createSignal<AutonomyMode>('auto_guarded')
  const [days, setDays] = createSignal<number>(90)
  const [error, setError] = createSignal<string>()
  const [busy, setBusy] = createSignal(false)
  const [secret, setSecret] = createSignal<string>()

  const reset = () => { setName(''); setScopes([]); setMode('auto_guarded'); setDays(90); setError(undefined); setSecret(undefined) }
  const close = () => { if (busy()) return; reset(); props.onClose() }
  const toggle = (s: string, on: boolean) => setScopes((cur) => (on ? [...new Set([...cur, s])] : cur.filter((x) => x !== s)))

  const submit = async (e: Event) => {
    e.preventDefault()
    if (!name().trim()) { setError(t('tokens.name_required')); return }
    if (!scopes().length) { setError(t('tokens.scope_required')); return }
    setError(undefined)
    setBusy(true)
    try {
      const res = await client.createToken({ name: name().trim(), scopes: scopes(), autonomy_mode: mode(), expires_in_days: days() || null })
      setSecret(res.token)
      props.onCreated(res.token, res.record)
    } catch (err) {
      setError(t('common.action_failed', { error: errorText(err) }))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={(o) => !o && close()} busy={busy()} dismissOnBackdrop={!secret()} aria-labelledby="mcp-mint-title">
      <Show
        when={secret()}
        fallback={
          <form onSubmit={(e) => void submit(e)} class="flex max-h-[85vh] w-full flex-col sm:w-[32rem]">
            <header class="flex items-center justify-between gap-3 border-b border-subtle py-2 pl-4 pr-2">
              <h3 id="mcp-mint-title" class="font-medium" data-dialog-title tabindex="-1">{t('tokens.new')}</h3>
              <button type="button" class="drawer-close" aria-label={t('common.close')} data-dialog-close onClick={close}>✕</button>
            </header>
            <div class="flex-1 space-y-4 overflow-y-auto px-4 py-4">
              <Input label={t('tokens.name')} description={t('tokens.name_hint')} value={name()} maxlength={80} onInput={(e) => setName(e.currentTarget.value)} />
              <fieldset class="space-y-2">
                <legend class="mb-1 text-sm font-medium text-100">{t('tokens.scopes')}</legend>
                <For each={props.scopes}>
                  {(s) => (
                    <div>
                      <Checkbox label={<span class="font-mono text-sm">{scopeName(s)}</span>} checked={scopes().includes(scopeName(s))} onChange={(e) => toggle(scopeName(s), e.currentTarget.checked)} />
                      <Show when={scopeDescription(s)}><p class="ml-8 text-xs text-300">{scopeDescription(s)}</p></Show>
                    </div>
                  )}
                </For>
              </fieldset>
              <div class="grid gap-4 sm:grid-cols-2">
                <div>
                  <label class="mb-1 block text-sm font-medium text-100">{t('clients.autonomy')}</label>
                  <AutonomySelect label={t('clients.autonomy')} value={mode()} onChange={setMode} />
                  <p class="mt-1 text-xs text-300">{t(`mode.${mode()}.hint`)}</p>
                </div>
                <Select
                  label={t('tokens.expiry')}
                  value={String(days())}
                  options={EXPIRY_OPTIONS.map((n) => ({ value: String(n), label: n ? t('tokens.expiry_days', { n }) : t('tokens.expiry_never') }))}
                  onChange={(e) => setDays(Number(e.currentTarget.value))}
                />
              </div>
              <Show when={error()}><p role="alert" class="text-sm text-red-600 dark:text-red-400">{error()}</p></Show>
            </div>
            <footer class="flex flex-col-reverse gap-3 border-t border-subtle px-4 py-3 sm:flex-row sm:justify-end">
              <Button type="button" variant="secondary" data-dialog-close onClick={close}>{t('common.cancel')}</Button>
              <Button type="submit" loading={busy()}>{t('tokens.create')}</Button>
            </footer>
          </form>
        }
      >
        {(token) => (
          <div class="w-full space-y-4 p-4 sm:w-[32rem]">
            <h3 class="font-medium text-100" data-dialog-title tabindex="-1">{t('tokens.created_title')}</h3>
            <div role="alert" class="rounded-lg border border-yellow-500/40 bg-yellow-500/10 px-3 py-2 text-sm text-yellow-800 dark:text-yellow-200">
              ⚠ {t('tokens.created_warning')}
            </div>
            <div class="flex items-center gap-2 rounded-lg border border-subtle bg-surface-300 px-3 py-2">
              <code class="min-w-0 flex-1 break-all font-mono text-sm text-100" data-testid="minted-token">{token()}</code>
              <CopyButton text={token()} showText labels={{ copy: t('common.copy'), copied: t('common.copied') }} />
            </div>
            <div class="flex justify-end">
              <Button onClick={close}>{t('tokens.done')}</Button>
            </div>
          </div>
        )}
      </Show>
    </Dialog>
  )
}
