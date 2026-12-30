import { For, Match, Show, Switch, createMemo, createSignal, createUniqueId, onCleanup, onMount, type JSX } from 'solid-js'
import { Button, Checkbox, Dialog, DialogBusyStatus, EmptyState, Input, Radio, RadioGroup, Select, Skeleton, createFlash } from '@iota-uz/sdk/solid-ui'
import { useApp } from './context'
import { Icon } from './Icon'
import { RecipientPicker } from './Recipients'
import {
  absoluteTime, attentionText, errorText, eventGroups, graphPath, nodeChoice, saveErrorText, testResultText,
  type NotificationEvent, type NotificationsResult, type NotificationsSave, type NotificationsTest,
} from './model'

/** The section's view as the URL keeps it (D1): the search and the event whose «Configure» is open. */
function readView(search: string): { query: string; configure: string } {
  const q = new URLSearchParams(search)
  return { query: (q.get('q') ?? '').trim(), configure: q.get('configure') ?? '' }
}
function writeView(view: { query: string; configure: string }): string {
  const url = new URL(window.location.href)
  if (view.query) url.searchParams.set('q', view.query)
  else url.searchParams.delete('q')
  if (view.configure) url.searchParams.set('configure', view.configure)
  else url.searchParams.delete('configure')
  return url.pathname + url.search + url.hash
}

type TestState = { busy: boolean; result?: NotificationsTest; error?: string }
type OwnState = { busy: boolean; error?: string }

/**
 * The section «Notifications» of automations (#1351, NP1–NP8): every event that declares a notification,
 * the graphs that deliver it, «Configure» (add the event to a notification graph or create one from the
 * template), «Send a test», the prior setup of events still on rules and the graphs that need attention.
 */
export default function NotificationsPage(): JSX.Element {
  const app = useApp()
  const t = app.t
  const [view, setView] = createSignal(readView(window.location.search))
  const [data, setData] = createSignal<NotificationsResult>()
  const [loadedAt, setLoadedAt] = createSignal<Date>()
  const [error, setError] = createSignal<string>()
  const [loading, setLoading] = createSignal(true)
  const [tests, setTests] = createSignal<Record<string, TestState>>({})
  const [owning, setOwning] = createSignal<Record<string, OwnState>>({})
  // A changed row or card is highlighted about 4 s and fades (F5).
  const highlight = createFlash()
  let seq = 0

  // The answer to an older request never replaces a newer one (S6).
  const load = async (): Promise<NotificationsResult | undefined> => {
    const mine = ++seq
    setLoading(true)
    setError(undefined)
    try {
      const res = await app.call('automations.notifications', {})
      if (mine !== seq) return undefined
      setData(res)
      setLoadedAt(new Date())
      return res
    } catch (e) {
      if (mine === seq) setError(errorText(t, e, t('Notifications.Actions.Load')))
      return undefined
    } finally {
      if (mine === seq) setLoading(false)
    }
  }
  let searchTimer: ReturnType<typeof setTimeout> | undefined
  onCleanup(() => clearTimeout(searchTimer))
  const [typed, setTyped] = createSignal(view().query)
  onMount(() => {
    void load()
    // Back and Forward restore the entry's search and dialog; a search still waiting to be written would
    // otherwise rewrite the restored entry with the text of the one left.
    const onPop = () => {
      clearTimeout(searchTimer)
      const next = readView(window.location.search)
      setView(next)
      setTyped(next.query)
    }
    const up = () => void load()
    window.addEventListener('popstate', onPop)
    window.addEventListener('online', up)
    onCleanup(() => { window.removeEventListener('popstate', onPop); window.removeEventListener('online', up) })
  })

  const onSearch = (value: string) => {
    setTyped(value)
    clearTimeout(searchTimer)
    searchTimer = setTimeout(() => {
      const next = { ...view(), query: value.trim() }
      setView(next)
      window.history.replaceState(window.history.state, '', writeView(next))
    }, 150)
  }
  const resetSearch = () => {
    clearTimeout(searchTimer)
    setTyped('')
    const next = { ...view(), query: '' }
    setView(next)
    window.history.pushState({}, '', writeView(next))
  }
  // Opening «Configure» is a history entry: Back closes it (D1).
  const configure = (key: string) => {
    const next = { ...view(), configure: key }
    setView(next)
    window.history.pushState({}, '', writeView(next))
  }
  const closeConfigure = () => {
    const next = { ...view(), configure: '' }
    setView(next)
    window.history.replaceState({}, '', writeView(next))
  }

  const can = () => data()?.can ?? { manage: false, enable: false, test: false }
  const groups = createMemo(() => eventGroups(data()?.events ?? [], view().query, app.lang))
  const configuring = () => {
    const key = view().configure
    const d = data()
    if (!key || !d || !d.can.manage) return undefined
    return d.events.find((e) => e.key === key && e.native)
  }
  const keyName = (event: NotificationEvent) => (key: string) => event.recipient_keys.find((k) => k.key === key)?.name ?? key
  const channelName = (key: string) => data()?.channels.find((c) => c.key === key)?.label ?? key

  const sendTest = async (event: NotificationEvent) => {
    if (tests()[event.key]?.busy) return
    setTests((cur) => ({ ...cur, [event.key]: { busy: true } }))
    try {
      const res = await app.call('automations.notifications_test', { event_key: event.key })
      setTests((cur) => ({ ...cur, [event.key]: { busy: false, result: res } }))
    } catch (e) {
      setTests((cur) => ({ ...cur, [event.key]: { busy: false, error: errorText(t, e, t('Notifications.Actions.Test')) } }))
    }
  }
  const own = async (id: string, name: string) => {
    if (owning()[id]?.busy) return
    setOwning((cur) => ({ ...cur, [id]: { busy: true } }))
    try {
      const res = await app.call('automations.notifications_own', { id })
      if (res.ok) {
        setOwning((cur) => ({ ...cur, [id]: { busy: false } }))
        app.toast.notify({
          variant: 'success', title: t('Notifications.Attention.Enabled', { name }),
          action: { label: t('Notifications.OpenGraph'), onAction: () => app.navigate(graphPath(app.props.basePath, id)) },
        })
        await load()
        return
      }
      const reason = res.error === 'HUMAN_REQUIRED' ? t('Errors.HumanRequired')
        : res.error === 'VALIDATION_FAILED' ? t('Notifications.Attention.Invalid')
          : t('Errors.Forbidden')
      setOwning((cur) => ({ ...cur, [id]: { busy: false, error: reason } }))
    } catch (e) {
      setOwning((cur) => ({ ...cur, [id]: { busy: false, error: errorText(t, e, t('Notifications.Actions.Own')) } }))
    }
  }
  // F5: the dialog closes, the event's row is highlighted and the catalog is read again.
  // A save refreshes the section and marks its event; it closes its dialog only while that dialog is the one
  // open (Back and another «Configure» may have replaced it while the request ran).
  const saved = (key: string, open: () => boolean) => {
    if (open()) closeConfigure()
    highlight.flash(key)
    void load()
  }

  // ——— parts of a row (a table row on a computer, a card on a phone: T6) ———
  const title = (e: NotificationEvent) => (
    <div class="flex min-w-0 flex-col">
      <span class="font-medium text-100 break-words" data-testid="event-title">{e.title || e.key}</span>
      <Show when={e.description}><span class="text-xs text-300 line-clamp-2">{e.description}</span></Show>
    </div>
  )
  // The rule that delivers the event: an event no graph can start on, or one handed to graphs only once a
  // trigger delivering it is turned on (it became one after the migration).
  const legacy = (e: NotificationEvent) => (
        <div class="flex flex-col gap-1 text-sm" data-testid="legacy">
          <span class="flex items-center gap-1.5 text-200"><Icon name="clock" class="text-300" />{t('Notifications.Legacy.Title')}</span>
          <Show when={e.legacy} fallback={<span class="text-300">{t('Notifications.NotConfigured')}</span>}>
            {(l) => (
              <dl class="grid grid-cols-[auto_1fr] gap-x-2 gap-y-0.5 text-xs">
                <dt class="text-300">{t('Notifications.Legacy.Recipients')}</dt>
                <dd class="min-w-0 break-words">{[...l().users, ...l().groups, ...l().roles, ...l().recipient_keys.map(keyName(e))].join(', ') || t('Recipients.Nobody')}</dd>
                <dt class="text-300">{t('Notifications.Legacy.Channels')}</dt>
                <dd class="min-w-0 break-words">{(l().channels.length > 0 ? l().channels : ['in_app']).map(channelName).join(', ')}</dd>
                <Show when={!l().enabled}>
                  <dt class="text-300">{t('Notifications.Legacy.State')}</dt>
                  <dd>{t('Notifications.Legacy.Off')}</dd>
                </Show>
              </dl>
            )}
          </Show>
        </div>
  )
  const delivery = (e: NotificationEvent) => (
    <Switch>
      <Match when={!e.native || (e.legacy && e.graphs.length === 0)}>{legacy(e)}</Match>
      <Match when={e.graphs.length === 0}>
        <span class="flex items-center gap-1.5 text-sm text-300" data-testid="not-configured"><Icon name="dot" />{t('Notifications.NotConfigured')}</span>
      </Match>
      <Match when={e.graphs.length > 0}>
        <Show when={e.legacy}>{legacy(e)}</Show>
        <ul class="flex flex-col gap-1 text-sm" data-testid="event-graphs">
          <For each={e.graphs}>
            {(g) => (
              <li class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                <a class="min-w-0 break-words font-medium text-brand hover:underline" href={graphPath(app.props.basePath, g.id)}>{g.name}</a>
                <span class="flex items-center gap-1 whitespace-nowrap text-200" data-testid="graph-state">
                  <Icon name={g.enabled ? 'play' : 'pause'} size={14} class={g.enabled ? 'text-green' : 'text-300'} />
                  {g.enabled ? t('Notifications.GraphOn') : t('Notifications.GraphOff')}
                </span>
                <Show when={!g.delivers}>
                  <span class="text-xs text-300">{t('Notifications.NotDelivering')}</span>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </Match>
    </Switch>
  )
  const actions = (e: NotificationEvent) => (
    <div class="flex flex-wrap items-center gap-2 md:justify-end">
      {/* NP5, NP7: no «Configure» for a prior setup or without the right: not in the DOM. */}
      <Show when={can().manage && e.native}>
        <Button variant="secondary" size="sm" class="min-h-9 [@media(pointer:coarse)]:min-h-11" onClick={() => configure(e.key)} aria-label={t('Notifications.ConfigureNamed', { event: e.title || e.key })} data-testid="configure">{t('Notifications.Configure')}</Button>
      </Show>
      <Show when={can().test}>
        <Button
          variant="ghost" size="sm" class="min-h-9 [@media(pointer:coarse)]:min-h-11" loading={tests()[e.key]?.busy ?? false}
          onClick={() => void sendTest(e)} aria-label={tests()[e.key]?.busy || tests()[e.key]?.error ? undefined : t('Notifications.TestNamed', { event: e.title || e.key })} data-testid="send-test"
        >{tests()[e.key]?.busy ? t('Notifications.Test.Sending') : tests()[e.key]?.error ? t('Common.Retry') : t('Notifications.Test.Send')}</Button>
      </Show>
    </div>
  )
  const testLine = (e: NotificationEvent) => (
    <Show when={tests()[e.key] && !tests()[e.key]!.busy}>
      <Show when={tests()[e.key]!.error} fallback={
        <p role="status" class="iota-reveal flex items-start gap-1.5 text-sm" data-testid="test-result">
          <Icon name="check" class="mt-0.5 text-green" />{testResultText(t, tests()[e.key]!.result!, app.lang, keyName(e))}
        </p>
      }>
        <p role="alert" class="flex items-start gap-1.5 text-sm" data-testid="test-error"><Icon name="alert" class="mt-0.5 text-danger" />{tests()[e.key]!.error}</p>
      </Show>
    </Show>
  )

  return (
    <div class="relative flex min-w-0 flex-col gap-4 p-4 md:p-6" data-testid="notifications-page">
      <header class="flex min-w-0 flex-col gap-1">
        <nav aria-label={t('Notifications.Path')} class="min-w-0 truncate text-sm text-200">
          <a href={app.props.basePath} class="hover:underline" data-testid="crumb">{t('Title')}</a>
        </nav>
        <div class="flex min-w-0 items-center justify-between gap-3">
          <h1 class="truncate text-xl font-semibold">{t('Notifications.Title')}</h1>
          <Show when={data()?.channels_path}>
            <a class="flex shrink-0 items-center gap-1 text-sm text-brand hover:underline" href={data()!.channels_path} data-testid="channels-link">
              {t('Notifications.Channels')}<Icon name="arrow" size={14} />
            </a>
          </Show>
        </div>
        <p class="text-sm text-200">{t('Notifications.Lead')}</p>
      </header>
      <Show when={data() && !can().manage}>
        {/* S5, NP7: why there is nothing to change, in words; no action is rendered. */}
        <p class="flex items-center gap-2 text-sm text-200" data-testid="read-only-note"><Icon name="lock" />{t('Notifications.ReadOnly')}</p>
      </Show>
      <Show when={error() && data()}>
        <p role="alert" class="flex flex-wrap items-center gap-2 text-sm text-300" data-testid="notifications-stale">
          <Icon name="alert" class="text-yellow" />{t('List.Stale', { time: loadedAt() ? absoluteTime(loadedAt()!.toISOString(), app.lang, app.props.timeZone) : '' })}
          <Button variant="ghost" size="sm" onClick={() => void load()}>{t('Common.Retry')}</Button>
        </p>
      </Show>
      <Switch>
        <Match when={!data() && error()}>
          <div role="alert" class="flex flex-col items-start gap-3 rounded-lg border border-subtle p-6" data-testid="notifications-error">
            <p>{error()}</p>
            <Button variant="secondary" onClick={() => void load()} icon={<Icon name="refresh" />}>{t('Common.Retry')}</Button>
          </div>
        </Match>
        <Match when={!data() && loading()}>
          <div class="flex flex-col gap-4" role="status" aria-busy="true" aria-label={t('Common.Loading')} data-testid="notifications-loading">
            <Skeleton variant="table" lines={3} />
            <Skeleton variant="table" lines={5} />
          </div>
        </Match>
        <Match when={data()}>
          {(d) => (
            <div class="iota-fade-in flex min-w-0 flex-col gap-6">
              <Show when={d().attention.length > 0}>
                <section aria-labelledby="attention-title" class="flex flex-col gap-2 rounded-lg border border-subtle bg-surface-600 p-4" data-testid="attention">
                  <h2 id="attention-title" class="flex items-center gap-2 font-medium"><Icon name="alert" class="text-yellow" />{t('Notifications.Attention.Title')}</h2>
                  <ul class="flex flex-col">
                    <For each={d().attention}>
                      {(item) => (
                        <li class="flex flex-col gap-2 border-t border-subtle py-3 first:border-t-0 first:pt-1 md:flex-row md:items-center md:justify-between" data-testid={`attention-${item.id}`}>
                          <div class="flex min-w-0 flex-col gap-0.5">
                            <a class="break-words font-medium text-brand hover:underline" href={graphPath(app.props.basePath, item.id)}>{item.name}</a>
                            <span class="text-sm text-200" data-testid="attention-reason">{attentionText(t, item)}</span>
                            <Show when={owning()[item.id]?.error}>
                              <span role="alert" class="flex items-center gap-1.5 text-sm"><Icon name="alert" class="text-danger" />{owning()[item.id]!.error}</span>
                            </Show>
                          </div>
                          <Show when={d().can.enable}>
                            <Button
                              variant="secondary" size="sm" class="min-h-9 shrink-0 self-start md:self-center [@media(pointer:coarse)]:min-h-11"
                              loading={owning()[item.id]?.busy ?? false} onClick={() => void own(item.id, item.name)} data-testid="take-ownership"
                            >{owning()[item.id]?.busy ? t('Notifications.Attention.Owning') : owning()[item.id]?.error ? t('Common.Retry') : t('Notifications.Attention.Own')}</Button>
                          </Show>
                        </li>
                      )}
                    </For>
                  </ul>
                </section>
              </Show>
              <div class="md:w-80">
                <Input
                  type="text" placeholder={t('Notifications.Search')} aria-label={t('Notifications.Search')} value={typed()}
                  addonLeft={<Icon name="search" class="text-300" />}
                  onInput={(e) => onSearch(e.currentTarget.value)}
                  data-testid="notifications-search"
                />
              </div>
              <Switch>
                <Match when={d().events.length === 0}>
                  <EmptyState data-testid="notifications-empty" title={t('Notifications.EmptyTitle')} description={t('Notifications.EmptyText')} />
                </Match>
                <Match when={groups().length === 0}>
                  <EmptyState
                    data-testid="notifications-empty-filtered"
                    title={t('List.NothingFor', { query: view().query })}
                    description={<Button variant="secondary" onClick={resetSearch}>{t('Notifications.ResetSearch')}</Button>}
                  />
                </Match>
                <Match when={groups().length > 0}>
                  <For each={groups()}>
                    {(group, gi) => (
                      <section aria-labelledby={`module-${gi()}`} class="flex min-w-0 flex-col gap-2" data-testid="module">
                        <h2 id={`module-${gi()}`} class="text-sm font-semibold uppercase tracking-wide text-200">{group.module}</h2>
                        <div class="hidden overflow-x-auto rounded-lg border border-subtle bg-surface-600 md:block">
                          <table class="w-full table-fixed text-sm" data-testid="events-table">
                            <colgroup><col class="w-[34%]" /><col /><col class="w-72" /></colgroup>
                            <thead class="bg-surface-500 text-left text-xs text-200">
                              <tr>
                                <th scope="col" class="px-4 py-2 font-medium">{t('Notifications.Columns.Event')}</th>
                                <th scope="col" class="px-4 py-2 font-medium">{t('Notifications.Columns.Delivery')}</th>
                                <th scope="col" class="px-4 py-2 font-medium"><span class="sr-only">{t('Notifications.Columns.Actions')}</span></th>
                              </tr>
                            </thead>
                            <tbody>
                              <For each={group.events}>
                                {(e) => (
                                  <tr class="border-t border-subtle align-top" classList={{ 'iota-flash': highlight.flashing(e.key) }} data-testid={`event-${e.key}`}>
                                    <td class="px-4 py-3">{title(e)}</td>
                                    <td class="px-4 py-3"><div class="flex flex-col gap-2">{delivery(e)}{testLine(e)}</div></td>
                                    <td class="px-4 py-3">{actions(e)}</td>
                                  </tr>
                                )}
                              </For>
                            </tbody>
                          </table>
                        </div>
                        <ul class="flex flex-col gap-3 md:hidden" data-testid="events-cards">
                          <For each={group.events}>
                            {(e) => (
                              <li class="flex min-w-0 flex-col gap-3 rounded-lg border border-subtle bg-surface-600 p-4" classList={{ 'iota-flash': highlight.flashing(e.key) }} data-testid={`card-${e.key}`}>
                                {title(e)}
                                {delivery(e)}
                                {testLine(e)}
                                {actions(e)}
                              </li>
                            )}
                          </For>
                        </ul>
                      </section>
                    )}
                  </For>
                </Match>
              </Switch>
            </div>
          )}
        </Match>
      </Switch>
      {/* Keyed by the event: a catalog read again (Reload, AS3) keeps the dialog and what is chosen in it. */}
      <Show when={configuring()?.key} keyed>
        {(key) => {
          let open = true
          onCleanup(() => { open = false })
          return (
            <ConfigureDialog
              event={configuring()!} data={data()!} reload={load}
              onSaved={() => saved(key, () => open)}
              onClose={closeConfigure}
            />
          )
        }}
      </Show>
    </div>
  )
}

const LEVELS = ['info', 'success', 'warning', 'error'] as const

/**
 * «Configure» of an event (NP2): add it to a delivery step of an existing notification graph, or create a
 * graph from the template trigger → delivery → end. A version saved meanwhile is named with who and when,
 * and «Reload» reads the graphs again (AS3). While a request runs the dialog cannot be closed (F4).
 */
function ConfigureDialog(props: {
  event: NotificationEvent
  data: NotificationsResult
  reload(): Promise<NotificationsResult | undefined>
  onSaved(id: string): void
  onClose(): void
}): JSX.Element {
  const app = useApp()
  const t = app.t
  const graphs = () => props.data.graphs
  // The recipients the event reaches now, before any graph delivers it: a graph takes their place, so a new
  // one starts with them chosen and nobody is lost unnoticed.
  const current = () => (props.event.graphs.length === 0 && props.event.legacy?.enabled ? props.event.legacy.params : undefined)
  const [mode, setMode] = createSignal<'add' | 'create'>(graphs().length > 0 && !current() ? 'add' : 'create')
  const [graphId, setGraphId] = createSignal(graphs().length === 1 ? graphs()[0]!.id : '')
  const [nodeId, setNodeId] = createSignal('')
  const [name, setName] = createSignal(t('Notifications.DefaultName', { module: props.event.module }))
  const [users, setUsers] = createSignal<string[]>((current()?.users ?? []).map(String))
  const [groups, setGroups] = createSignal<string[]>([...(current()?.groups ?? [])])
  const [roles, setRoles] = createSignal<string[]>((current()?.roles ?? []).map(String))
  const [keys, setKeys] = createSignal<string[]>([...(current()?.recipient_keys ?? [])])
  const [channels, setChannels] = createSignal<string[]>([...(current()?.channels ?? ['in_app'])])
  const [level, setLevel] = createSignal('')
  const [busy, setBusy] = createSignal(false)
  const [slow, setSlow] = createSignal(false)
  const [notice, setNotice] = createSignal<string>()
  const [conflict, setConflict] = createSignal<NonNullable<NotificationsSave['conflict']>>()
  const [reloading, setReloading] = createSignal(false)
  let slowTimer: ReturnType<typeof setTimeout> | undefined
  onCleanup(() => clearTimeout(slowTimer))

  const graph = () => graphs().find((g) => g.id === graphId())
  const eventTitle = (key: string) => props.data.events.find((e) => e.key === key)?.title || key
  // A recipient key by its name, from whichever event declares it (a step's keys are its events').
  const keyName = (key: string) => {
    for (const e of [props.event, ...props.data.events]) {
      const k = e.recipient_keys.find((x) => x.key === key)
      if (k) return k.name
    }
    return key
  }
  const nobody = () => users().length + groups().length + roles().length + keys().length === 0
  // A step chosen before the catalog was read again may take the event no longer: Add needs it to.
  const stepOk = () => {
    const n = graph()?.nodes.find((x) => x.id === nodeId())
    return Boolean(n && nodeChoice(props.event, n).ok)
  }
  const ready = () => (mode() === 'add' ? stepOk() : name().trim() !== '' && !nobody())

  /** What a request was sent with: its result is told from these, not from the form edited meanwhile. */
  type Sent = { mode: 'add' | 'create'; graphId: string; graphName: string; event: string }
  const done = (res: NotificationsSave, sent: Sent) => {
    const id = res.id ?? sent.graphId
    const open = { label: t('Notifications.OpenGraph'), onAction: () => app.navigate(graphPath(app.props.basePath, id)) }
    if (res.enable_failed) app.toast.notify({ variant: 'warning', title: t('Notifications.CreatedOff', { name: sent.graphName }), action: open })
    else app.toast.notify({ variant: 'success', title: sent.mode === 'add' ? t('Notifications.Added', { event: sent.event, name: sent.graphName }) : t('Notifications.Created', { name: sent.graphName }), action: open })
    props.onSaved(id)
  }
  // While a request runs the form cannot be edited (the fieldset is disabled); a failure gives it back.
  const submit = async () => {
    if (busy() || !ready()) return
    const sentMode = mode()
    // The dialog may be replaced while the request runs (Back, another «Configure»): its event is read now.
    const sentEvent = { key: props.event.key, title: props.event.title }
    setBusy(true)
    setNotice(undefined)
    setConflict(undefined)
    slowTimer = setTimeout(() => setSlow(true), 4000)
    try {
      if (sentMode === 'add') {
        const g = graph()!
        const res = await app.call('automations.notifications_add', { event_key: sentEvent.key, automation_id: g.id, deliver_node_id: nodeId(), expected_version: g.version })
        if (res.ok) { setBusy(false); done(res, { mode: sentMode, graphId: g.id, graphName: g.name, event: sentEvent.title }); return }
        if (res.conflict) setConflict(res.conflict)
        else setNotice(saveErrorText(t, res.errors ?? []))
      } else {
        const graphName = name().trim()
        const res = await app.call('automations.notifications_create', {
          name: graphName, event_keys: [sentEvent.key],
          params: { users: users().map(Number), groups: groups(), roles: roles().map(Number), recipient_keys: keys(), channels: channels(), level: level() },
        })
        if (res.ok) { setBusy(false); done(res, { mode: sentMode, graphId: '', graphName, event: sentEvent.title }); return }
        setNotice(res.conflict ? t('Errors.Conflict') : saveErrorText(t, res.errors ?? []))
      }
    } catch (e) {
      setNotice(errorText(t, e, sentMode === 'add' ? t('Notifications.Actions.Add') : t('Notifications.Actions.Create')))
    } finally {
      clearTimeout(slowTimer)
      setSlow(false)
      setBusy(false)
    }
  }
  const reread = async () => {
    setReloading(true)
    const res = await props.reload()
    setReloading(false)
    if (!res) { setNotice(t('Notifications.ReloadFailed')); return }
    setConflict(undefined)
    setNotice(undefined)
    // The step chosen may be gone or may now take the event no longer.
    const g = res.graphs.find((x) => x.id === graphId())
    const n = g?.nodes.find((x) => x.id === nodeId())
    if (!n || !nodeChoice(props.event, n).ok) setNodeId('')
  }
  const toggle = (list: () => string[], set: (v: string[]) => void, key: string, on: boolean) => set(on ? [...new Set([...list(), key])] : list().filter((k) => k !== key))
  // Each radio group its own name: the browser moves within a group by the arrow keys.
  const radios = createUniqueId()

  return (
    <Dialog open busy={busy()} onOpenChange={(open) => { if (!open) props.onClose() }} class="md:w-full md:max-w-2xl" aria-labelledby="configure-title" data-testid="configure-dialog">
      <header class="flex items-center justify-between gap-3 border-b border-subtle py-1 pl-4 pr-2">
        <h3 id="configure-title" class="truncate font-medium" data-dialog-title tabindex="-1">{t('Notifications.ConfigureTitle', { event: props.event.title || props.event.key })}</h3>
        <button type="button" class="drawer-close" aria-label={t('Common.Close')} data-dialog-close onClick={() => props.onClose()}>
          <Icon name="x" size={20} />
        </button>
      </header>
      <form
        class="flex max-h-[70vh] flex-col gap-4 overflow-y-auto overscroll-contain px-4 py-3" data-dialog-body
        onSubmit={(e) => { e.preventDefault(); void submit() }} id="configure-form"
      >
        <fieldset class="flex min-w-0 flex-col gap-4" disabled={busy()} data-testid="configure-fields">
        <RadioGroup name={`${radios}-mode`} label={t('Notifications.How')} value={mode()} onValueChange={(v) => { setMode(v as 'add' | 'create'); setNotice(undefined); setConflict(undefined) }} groupClass="flex-col" data-testid="configure-mode">
          <Radio value="add" disabled={graphs().length === 0} label={t('Notifications.ModeAdd')} data-testid="mode-add">
            <Show when={graphs().length === 0}><span class="block text-xs font-normal text-200">{t('Notifications.NoGraphs')}</span></Show>
          </Radio>
          <Radio value="create" label={t('Notifications.ModeCreate')} data-testid="mode-create" />
        </RadioGroup>
        <Show when={mode() === 'add'} fallback={
          <div class="iota-reveal flex flex-col gap-4" data-testid="create-form">
            <Input label={t('Notifications.Name')} value={name()} onInput={(e) => setName(e.currentTarget.value)} required data-testid="graph-name" />
            <fieldset class="flex flex-col gap-3">
              <legend class="mb-1 text-sm font-medium">{t('Notifications.Recipients')}</legend>
              <RecipientPicker kind="users" label={t('Recipients.Users')} value={users()} onChange={setUsers} disabled={busy()} />
              <RecipientPicker kind="groups" label={t('Recipients.Groups')} value={groups()} onChange={setGroups} disabled={busy()} />
              <RecipientPicker kind="roles" label={t('Recipients.Roles')} value={roles()} onChange={setRoles} disabled={busy()} />
              <Show when={props.event.recipient_keys.length > 0}>
                <div class="flex flex-col gap-1.5" role="group" aria-labelledby="configure-keys" data-testid="recipient-keys">
                  <span id="configure-keys" class="text-sm font-medium">{t('Recipients.Keys')}</span>
                  <For each={props.event.recipient_keys}>
                    {(k) => <Checkbox label={k.name} checked={keys().includes(k.key)} onChange={(e) => toggle(keys, setKeys, k.key, e.currentTarget.checked)} />}
                  </For>
                </div>
              </Show>
              <Show when={nobody()}><p class="text-xs text-300" data-testid="nobody-hint">{t('Notifications.NobodyHint')}</p></Show>
            </fieldset>
            <div class="flex flex-col gap-1.5" role="group" aria-labelledby="configure-channels" data-testid="channels">
              <span id="configure-channels" class="text-sm font-medium">{t('Recipients.Channels')}</span>
              <For each={props.data.channels}>
                {(c) => <Checkbox label={c.label} checked={channels().includes(c.key)} onChange={(e) => toggle(channels, setChannels, c.key, e.currentTarget.checked)} />}
              </For>
              <Show when={channels().length === 0}><p class="text-xs text-300">{t('Recipients.ChannelsDefault')}</p></Show>
            </div>
            <Select
              label={t('Recipients.Level')} value={level()} onChange={(e) => setLevel(e.currentTarget.value)}
              options={[{ value: '', label: t('Recipients.LevelDefault') }, ...LEVELS.map((l) => ({ value: l, label: t(`Recipients.Levels.${l}`) }))]}
              data-testid="level"
            />
          </div>
        }>
          <div class="iota-reveal flex flex-col gap-4" data-testid="add-form">
            <RadioGroup name={`${radios}-graph`} label={t('Notifications.Graph')} value={graphId()} onValueChange={(v) => { setGraphId(v); setNodeId('') }} groupClass="flex-col" data-testid="graph-choice">
              <For each={graphs()}>
                {(g) => (
                  <Radio value={g.id} label={g.name}>
                    <span class="ml-2 text-xs font-normal text-200">{g.enabled ? t('Notifications.GraphOn') : t('Notifications.GraphOff')}</span>
                  </Radio>
                )}
              </For>
            </RadioGroup>
            <Show when={graph()}>
              {(g) => (
                <RadioGroup name={`${radios}-step`} label={t('Notifications.Step')} value={nodeId()} onValueChange={setNodeId} groupClass="flex-col" data-testid="node-choice">
                  <Show when={g().nodes.length > 0} fallback={<p class="text-sm text-300">{t('Notifications.NoSteps')}</p>}>
                    <For each={g().nodes}>
                      {(n, i) => {
                        const choice = () => nodeChoice(props.event, n)
                        const why = () => {
                          const c = choice()
                          if (c.ok) return ''
                          return c.reason === 'already' ? t('Notifications.StepAlready') : t('Notifications.StepNoKey', { keys: c.keys.map(keyName).join(', ') })
                        }
                        return (
                          <Radio value={n.id} disabled={!choice().ok} label={t('Notifications.StepName', { n: i() + 1 })} data-testid={`node-${n.id}`}>
                            <span class="mt-0.5 block text-xs font-normal text-200">
                              {n.events.length > 0 ? t('Notifications.StepFeeds', { events: n.events.map(eventTitle).join(', ') }) : t('Notifications.StepNoEvents')}
                            </span>
                            <Show when={n.recipient_keys.length > 0}>
                              <span class="block text-xs font-normal text-200">{t('Notifications.StepKeys', { keys: n.recipient_keys.map(keyName).join(', ') })}</span>
                            </Show>
                            <Show when={why()}>
                              <span class="mt-0.5 flex items-center gap-1 text-xs font-normal text-200" data-testid="node-why"><Icon name="lock" size={12} />{why()}</span>
                            </Show>
                          </Radio>
                        )
                      }}
                    </For>
                  </Show>
                </RadioGroup>
              )}
            </Show>
          </div>
        </Show>
        </fieldset>
      </form>
      <footer class="flex flex-col gap-2 border-t border-subtle px-4 py-3">
        <Show when={conflict()}>
          {(c) => (
            <div role="alert" class="flex flex-wrap items-center gap-2 text-sm" data-testid="configure-conflict">
              <Icon name="alert" class="text-yellow" />
              <span>{c().at ? t('Notifications.ConflictAt', { by: c().by, time: absoluteTime(c().at!, app.lang, app.props.timeZone) }) : t('Notifications.Conflict', { by: c().by })}</span>
              <Button variant="secondary" size="sm" loading={reloading()} onClick={() => void reread()} data-testid="configure-reload">{t('Notifications.Reload')}</Button>
            </div>
          )}
        </Show>
        <Show when={notice()}>
          <p role="alert" class="flex items-start gap-2 text-sm" data-testid="configure-notice"><Icon name="alert" class="mt-0.5 text-danger" />{notice()}</p>
        </Show>
        <Show when={slow()}><p role="status" class="text-sm text-200" data-testid="configure-slow">{t('Notifications.StillWaiting')}</p></Show>
        <DialogBusyStatus />
        <menu class="flex flex-col-reverse gap-3 sm:flex-row sm:justify-end">
          <Button variant="secondary" class="min-h-11 justify-center" data-dialog-close onClick={() => props.onClose()}>{t('Common.Cancel')}</Button>
          <Button
            variant="primary" class="min-h-11 justify-center" type="submit" form="configure-form" loading={busy()} disabled={!ready() || Boolean(conflict())}
            data-testid="configure-submit"
          >{busy() ? (mode() === 'add' ? t('Notifications.Adding') : t('Notifications.Creating')) : notice() ? t('Common.Retry') : mode() === 'add' ? t('Notifications.Add') : t('Notifications.Create')}</Button>
        </menu>
      </footer>
    </Dialog>
  )
}
