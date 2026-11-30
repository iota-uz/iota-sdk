import { For, Show, createEffect, createMemo, createSignal, on } from 'solid-js'
import { Badge, Checkbox, CopyButton, Input } from '@iota-uz/sdk/solid-ui'
import { useMCP } from './context'
import { CODEX_TOKEN_ENV, connectSnippets, type ConnectSnippet } from './model'

export interface ConnectPanelProps {
  /** The MCP resource URL agents connect to. */
  endpoint: string
  oauthEnabled: boolean
  /** The server name agents register it under. */
  serverName?: string
  /** A token to prefill (right after minting one). */
  token?: string
}

/** How to connect an agent: the endpoint and a one-click copy for each supported client. */
export function ConnectPanel(props: ConnectPanelProps) {
  const { t } = useMCP()
  const [withToken, setWithToken] = createSignal(Boolean(props.token) || !props.oauthEnabled)
  const [token, setToken] = createSignal(props.token ?? '')
  // A token minted on the same page fills the commands in at once.
  createEffect(on(() => props.token, (tok) => { if (tok) { setToken(tok); setWithToken(true) } }, { defer: true }))
  const [active, setActive] = createSignal<ConnectSnippet['id']>('claude')
  const snippets = createMemo(() => connectSnippets(props.endpoint, props.serverName ?? 'iota', withToken() ? (token().trim() || '<your-token>') : undefined))
  const current = () => snippets().find((s) => s.id === active()) ?? snippets()[0]!
  const hint = () => {
    switch (active()) {
      case 'codex': return withToken() ? t('connect.codex_hint', { env: CODEX_TOKEN_ENV }) : undefined
      case 'cursor': return t('connect.cursor_hint')
      case 't3': return t('connect.t3_hint')
      default: return undefined
    }
  }
  const copyLabels = () => ({ copy: current().kind === 'config' ? t('connect.copy_config') : t('connect.copy_command'), copied: t('common.copied') })

  return (
    <section class="overflow-hidden rounded-xl border border-subtle bg-surface-600 shadow-sm" aria-labelledby="mcp-connect-title">
      <div class="space-y-4 p-4 sm:p-5">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="max-w-xl space-y-1">
            <h2 id="mcp-connect-title" class="flex items-center gap-2 text-base font-medium text-100">
              <span class="grid h-7 w-7 place-items-center rounded-lg bg-primary-500/10 text-primary-600 dark:text-primary-400" aria-hidden="true">⌁</span>
              {t('connect.title')}
            </h2>
            <p class="text-sm text-200">{t('connect.lead')}</p>
          </div>
          <Badge variant={props.oauthEnabled ? 'green' : 'gray'}>{props.oauthEnabled ? t('connect.oauth_badge_on') : t('connect.oauth_badge_off')}</Badge>
        </div>

        <div class="space-y-1.5">
          <div class="text-xs font-medium uppercase tracking-wide text-300">{t('connect.endpoint')}</div>
          <div class="flex items-center gap-2 rounded-lg border border-subtle bg-surface-500 px-3 py-2">
            <code class="min-w-0 flex-1 truncate font-mono text-sm text-100">{props.endpoint}</code>
            <CopyButton text={props.endpoint} labels={{ copy: t('common.copy'), copied: t('common.copied') }} />
          </div>
          <p class="text-sm text-300">{props.oauthEnabled ? t('connect.oauth_on') : t('connect.oauth_off')}</p>
        </div>

        <div class="space-y-2">
          <Checkbox label={t('connect.use_token')} checked={withToken()} onChange={(e) => setWithToken(e.currentTarget.checked)} />
          <Show when={withToken()}>
            <Input
              type="password"
              aria-label={t('connect.token_placeholder')}
              placeholder={t('connect.token_placeholder')}
              value={token()}
              autocomplete="off"
              spellcheck={false}
              onInput={(e) => setToken(e.currentTarget.value)}
            />
          </Show>
        </div>
      </div>

      <div class="border-t border-subtle bg-surface-500/60">
        <div role="tablist" aria-label={t('connect.title')} class="flex gap-1 overflow-x-auto px-3 pt-2 sm:px-4">
          <For each={snippets()}>
            {(s) => (
              <button
                type="button"
                role="tab"
                id={`mcp-connect-tab-${s.id}`}
                aria-selected={active() === s.id}
                aria-controls="mcp-connect-panel"
                class={`whitespace-nowrap rounded-t-lg px-3 py-2 text-sm font-medium transition-colors ${active() === s.id ? 'bg-surface-600 text-100 shadow-sm' : 'text-300 hover:text-100'}`}
                onClick={() => setActive(s.id)}
              >
                {s.label}
              </button>
            )}
          </For>
        </div>
        <div id="mcp-connect-panel" role="tabpanel" aria-labelledby={`mcp-connect-tab-${active()}`} class="space-y-2 bg-surface-600 p-4 sm:p-5">
          <div class="relative">
            <pre class="overflow-x-auto whitespace-pre rounded-lg border border-subtle bg-surface-300 p-3 pr-28 font-mono text-xs leading-relaxed text-100 sm:text-sm"><code>{current().text}</code></pre>
            <div class="absolute right-2 top-2">
              <CopyButton text={current().text} showText labels={copyLabels()} />
            </div>
          </div>
          <Show when={hint()}><p class="text-xs text-300">{hint()}</p></Show>
        </div>
      </div>
    </section>
  )
}
