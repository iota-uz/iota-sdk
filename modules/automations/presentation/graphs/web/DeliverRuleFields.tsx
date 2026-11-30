import { For, Show, createMemo, type JSX } from 'solid-js'
import type { AutomationGraph, EditorCatalog } from '@iota-uz/sdk/automation-editor'
import { Checkbox } from '@iota-uz/sdk/solid-ui'
import { useApp } from './context'
import { Icon } from './Icon'
import { RecipientPicker } from './Recipients'
import { commonRecipientKeys, reachingEvents, readChannels, readRecipients, writeChannels, writeRecipients, type NotificationsResult, type Recipients } from './model'

/** What the delivery step's fields know of the tenant: its channels and the names of recipient keys. */
export type DeliverInfo = Pick<NotificationsResult, 'channels' | 'events'> | null

interface FieldProps {
  nodeId: string
  value: unknown
  onChange(value: unknown): void
  readOnly: boolean
  graph: AutomationGraph
  catalog: EditorCatalog
  /** undefined while it loads; null when it could not be read (keys and channels are named by their keys). */
  info: DeliverInfo | undefined
  /** Reads the info again after it could not be read. */
  onRetryInfo(): void
}

/**
 * The recipients of a `notifications.deliver_rule` step (NP3): people, groups and roles by search with names
 * as chips, and the recipient keys every trigger event that reaches the step declares. A key the step names
 * that some event lacks stays visible (checked, marked) so the author can take it off.
 */
export function DeliverRecipientsField(props: FieldProps): JSX.Element {
  const app = useApp()
  const t = app.t
  const value = () => readRecipients(props.value)
  const set = (patch: Partial<Recipients>) => props.onChange(writeRecipients({ ...value(), ...patch }))
  const offered = createMemo(() => commonRecipientKeys(props.graph, props.catalog, props.nodeId))
  const stray = () => value().recipient_keys.filter((k) => !offered().includes(k))
  // A key's name comes from the events that reach this step (the same events that offer it): two events may
  // name one key differently. The raw key when none of them names it.
  const reaching = createMemo(() => reachingEvents(props.graph, props.nodeId))
  const keyName = (key: string) => {
    for (const e of props.info?.events ?? []) {
      if (!reaching().has(e.key)) continue
      const k = e.recipient_keys.find((x) => x.key === key)
      if (k) return k.name
    }
    return key
  }
  const toggleKey = (key: string, on: boolean) => set({ recipient_keys: on ? [...new Set([...value().recipient_keys, key])] : value().recipient_keys.filter((k) => k !== key) })
  return (
    <fieldset class="flex min-w-0 flex-col gap-3" data-testid="deliver-recipients">
      <legend class="mb-1 text-sm font-medium">{t('Notifications.Recipients')}</legend>
      <RecipientPicker kind="users" label={t('Recipients.Users')} value={value().users} onChange={(users) => set({ users })} readOnly={props.readOnly} />
      <RecipientPicker kind="groups" label={t('Recipients.Groups')} value={value().groups} onChange={(groups) => set({ groups })} readOnly={props.readOnly} />
      <RecipientPicker kind="roles" label={t('Recipients.Roles')} value={value().roles} onChange={(roles) => set({ roles })} readOnly={props.readOnly} />
      <div class="flex flex-col gap-1.5" role="group" aria-labelledby={`keys-${props.nodeId}`} data-testid="deliver-keys">
        <span id={`keys-${props.nodeId}`} class="text-sm font-medium">{t('Recipients.Keys')}</span>
        <Show when={offered().length > 0 || stray().length > 0} fallback={<p class="text-xs text-300">{t('Recipients.NoCommonKeys')}</p>}>
          <For each={offered()}>
            {(k) => <Checkbox label={keyName(k)} checked={value().recipient_keys.includes(k)} disabled={props.readOnly} onChange={(e) => toggleKey(k, e.currentTarget.checked)} />}
          </For>
          <For each={stray()}>
            {(k) => (
              <div class="flex flex-col gap-0.5">
                <Checkbox label={keyName(k)} checked disabled={props.readOnly} onChange={(e) => toggleKey(k, e.currentTarget.checked)} />
                <span class="flex items-center gap-1 pl-8 text-xs text-200" data-testid="stray-key"><Icon name="alert" size={12} class="text-yellow" />{t('Recipients.KeyNotCommon')}</span>
              </div>
            )}
          </For>
          <p class="text-xs text-300">{t('Recipients.KeysHint')}</p>
        </Show>
      </div>
    </fieldset>
  )
}

/** The channels of a delivery step: checkboxes of the tenant's channels; none chosen is in-app only. */
export function DeliverChannelsField(props: FieldProps): JSX.Element {
  const app = useApp()
  const t = app.t
  const chosen = () => readChannels(props.value)
  const channels = () => {
    const known = props.info?.channels ?? []
    // A channel the step names that the tenant no longer offers stays listed, so it can be taken off.
    const extra = chosen().filter((c) => !known.some((k) => k.key === c)).map((c) => ({ key: c, label: c }))
    return [...known, ...extra]
  }
  const toggle = (el: HTMLInputElement, key: string) => {
    props.onChange(writeChannels(el.checked ? [...chosen(), key] : chosen().filter((c) => c !== key)))
    // Taking off the last channel leaves in-app, the default: the box shows what is stored.
    queueMicrotask(() => { el.checked = chosen().includes(key) })
  }
  return (
    <div class="flex flex-col gap-1.5" role="group" aria-labelledby={`channels-${props.nodeId}`} data-testid="deliver-channels">
      <span id={`channels-${props.nodeId}`} class="text-sm font-medium">{t('Recipients.Channels')}</span>
      <Show when={props.info !== undefined} fallback={<p role="status" class="text-xs text-300">{t('Common.Loading')}</p>}>
        <Show when={props.info === null}>
          <p role="alert" class="flex flex-wrap items-center gap-2 text-xs" data-testid="deliver-channels-failed">
            <span>{t('Recipients.ChannelsFailed')}</span>
            <button type="button" class="text-brand underline" onClick={() => props.onRetryInfo()}>{t('Common.Retry')}</button>
          </p>
        </Show>
        <For each={channels()}>
          {(c) => <Checkbox label={c.label} checked={chosen().includes(c.key)} disabled={props.readOnly} onChange={(e) => toggle(e.currentTarget, c.key)} />}
        </For>
      </Show>
      <p class="text-xs text-300">{t('Recipients.ChannelsDefault')}</p>
    </div>
  )
}
