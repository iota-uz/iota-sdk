import { For, Show, createMemo, createSignal, onMount } from 'solid-js'
import { Button, Select } from '@iota-uz/sdk/solid-ui'
import { ConnectionForm, type IntegrationCall } from '../../integrations/web/ConnectionForm'
import type { ConnectorView, ListResult, Translator as IntegrationTranslator } from '../../integrations/web/model'
import type { Translator } from './model'

export function ConnectionField(props: {
  t: Translator
  integrationT: IntegrationTranslator
  call: IntegrationCall
  loadConnectors: () => void
  retryConnectors: () => void
  fetchConnectors: () => Promise<ListResult>
  integrations: ListResult | undefined
  loadFailed: boolean
  kinds: string[]
  tenantOnly: boolean
  options: { id: string; name: string }[]
  value: unknown
  readOnly: boolean
  canManage: boolean
  onChange: (value: string | undefined) => void
  onConnected: (id: string) => Promise<void>
}) {
  const t = props.t
  const [form, setForm] = createSignal<ConnectorView>()
  const [pending, setPending] = createSignal(false)
  const [saved, setSaved] = createSignal<string>()
  const [error, setError] = createSignal<string>()
  const connectors = createMemo(() => props.kinds.flatMap((kind) => props.integrations?.connectors.find((c) => c.kind === kind) ?? []))
  const multiple = () => connectors().length > 1
  const value = () => typeof props.value === 'string' ? props.value : ''
  const missing = () => props.options.length === 0 || (value() !== '' && !props.options.some((o) => o.id === value()))
  onMount(() => { if (props.canManage || missing()) props.loadConnectors() })
  const allowed = () => !props.readOnly && props.canManage && props.integrations?.can_manage
  const addLabel = () => props.options.length ? t('Editor.AddConnection') : t('Editor.ConnectAccount')
  const withConnector = (action: string, connector: ConnectorView) => multiple() ? t('Editor.ConnectorAction', { action, connector: connector.title }) : action
  const configured = () => props.integrations?.configured

  const refresh = async (id: string) => {
    setSaved(id)
    setPending(true)
    setError(undefined)
    try {
      await props.onConnected(id)
      setSaved(undefined)
    } catch {
      setError(t('Editor.RefreshConnectionsFailed'))
    } finally {
      setPending(false)
    }
  }

  const connected = (id: string) => {
    setForm(undefined)
    void refresh(id)
  }

  const enable = async (kind: string) => {
    setPending(true)
    setError(undefined)
    try {
      await props.call('automations.platform.set_enabled', { kind, enabled: true })
    } catch {
      setError(t('Editor.EnablePlatformFailed'))
      setPending(false)
      return
    }
    await refresh('platform:' + kind)
  }

  return (
    <div class="flex flex-col gap-2" data-testid="connection-field">
      <Show when={props.options.length > 0}>
        <Select
          label={t('Editor.Connection')}
          value={value()}
          disabled={props.readOnly || pending()}
          placeholder={props.options.length > 1 ? t('Editor.PickConnection') : t('Editor.OnlyConnection', { name: props.options[0]?.name ?? '' })}
          options={props.options.map((o) => ({ value: o.id, label: o.name }))}
          onChange={(e) => props.onChange(e.currentTarget.value || undefined)}
        />
      </Show>
      <Show when={missing() && props.tenantOnly}>
        <p class="text-sm text-200">{t('Editor.TenantConnectionOnly')}</p>
      </Show>
      <Show when={missing() && !props.canManage}>
        <p class="text-sm text-200" data-testid="connection-admin-note">{t('Editor.ConnectionNeedsAdmin')}</p>
      </Show>
      <Show when={configured() === false && (missing() || props.canManage)}>
        <p class="text-sm text-200" role="status" data-testid="connections-not-configured">{props.integrationT('NotConfigured')}</p>
      </Show>
      <Show when={!props.readOnly && props.canManage && !props.integrations}>
        <Show when={props.loadFailed} fallback={<p role="status" class="text-sm text-200">{t('Common.Loading')}</p>}>
          <p role="alert" class="text-sm text-pink">{t('Editor.LoadConnectorsFailed')}</p>
          <Button variant="secondary" size="sm" onClick={props.retryConnectors}>{t('Common.Retry')}</Button>
        </Show>
      </Show>
      <Show when={allowed()}>
        <For each={connectors()}>{(connector) => {
          const platform = () => !props.tenantOnly && connector.platform?.available && connector.platform.policy === 'opt_in' && !connector.platform.enabled_for_tenant
          return (
            <div class="flex flex-wrap gap-2">
              <Show when={platform()}>
                <Button type="button" size="sm" variant={missing() ? 'primary' : 'secondary'} disabled={pending() || Boolean(saved())}
                  onClick={() => void enable(connector.kind)}>{withConnector(t('Editor.EnablePlatform'), connector)}</Button>
              </Show>
              <Show when={configured()}>
                <Button type="button" size="sm" variant={missing() && !platform() ? 'primary' : 'secondary'} disabled={pending() || Boolean(saved())}
                  onClick={() => { setError(undefined); setForm(connector) }}>{withConnector(addLabel(), connector)}</Button>
              </Show>
            </div>
          )
        }}</For>
      </Show>
      <Show when={pending()}><p role="status" class="text-sm text-200">{t('Common.Loading')}</p></Show>
      <Show when={error()}>
        <p class="text-sm text-pink" role="alert">{error()}</p>
        <Show when={saved()}>{(id) =>
          <Button type="button" variant="secondary" size="sm" disabled={pending()} onClick={() => void refresh(id())}>{t('Common.Retry')}</Button>
        }</Show>
      </Show>
      <Show when={form()} keyed>{(connector) =>
        <ConnectionForm ctx={{ t: props.integrationT, call: props.call, refetch: props.retryConnectors, loadLatest: props.fetchConnectors }}
          state={{ mode: 'create', connector }} onClose={() => setForm(undefined)}
          onSaved={(connection) => connected(connection.id)} onAuthorized={connected} />
      }</Show>
    </div>
  )
}
