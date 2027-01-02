import { For, Show, createEffect, createMemo, createSignal, createUniqueId, onCleanup, onMount, type Component, type JSX } from 'solid-js'
import { useClientHost, type SolidRouteProps } from '@iota-uz/sdk/solid'
import { Button, EmptyState, ErrorAlert, Input, Skeleton, ToastProvider, useToast } from '@iota-uz/sdk/solid-ui'
import type { Props } from './RuntimeSettings.solid.generated'
import { ApiError, createApi, type RuntimeSettingsApi } from './api'
import { ChangeDialog, type ChangeRequest, type SubmitOutcome } from './ChangeDialog'
import { HistoryDrawer } from './HistoryDrawer'
import {
  explainProblem, filterSettings, formatValue, groupSettings, groupTabs, readViewState, translator, writeViewState,
  type Draft, type ExplainedError, type GroupTab, type Setting, type SettingsList, type SourceFilter, type Translator, type ViewState,
} from './model'
import { SettingRow, type RowActions } from './SettingRow'

/** RuntimeSettings is the screen of /settings/runtime. The host mounts it; the toasts live inside. */
const RuntimeSettings: Component<SolidRouteProps<Props>> = (props) => (
  <ToastProvider>
    <Screen {...props} />
  </ToastProvider>
)
export default RuntimeSettings

interface PendingChange { request: ChangeRequest; resolve: (message: string | undefined) => void }

function SearchIcon() {
  return <svg aria-hidden="true" width="16" height="16" viewBox="0 0 256 256" fill="currentColor" class="text-300"><path d="M229.66,218.34l-50.07-50.06a88.11,88.11,0,1,0-11.31,11.31l50.06,50.07a8,8,0,0,0,11.32-11.32ZM40,112a72,72,0,1,1,72,72A72.08,72.08,0,0,1,40,112Z" /></svg>
}

const Screen: Component<SolidRouteProps<Props>> = (props) => {
  const host = useClientHost()
  const toast = useToast()
  const init = props.route.initial
  const lang = host.locale.language
  const t = translator((k) => host.locale.t(k))
  const api: RuntimeSettingsApi = createApi(init.apiPath, () => {
    const s = host.session.snapshot()
    return { ...(s.csrf ? { 'x-csrf-token': s.csrf } : {}), ...s.headers }
  })

  const [data, setData] = createSignal<SettingsList>()
  const [loadError, setLoadError] = createSignal<ExplainedError>()
  const [view, setView] = createSignal<ViewState>(readViewState(typeof window === 'undefined' ? '' : window.location.search))
  const [pending, setPending] = createSignal<PendingChange>()
  const [historyFor, setHistoryFor] = createSignal<Setting>()
  const [highlight, setHighlight] = createSignal<string>()
  let highlightTimer: ReturnType<typeof setTimeout> | undefined
  onCleanup(() => clearTimeout(highlightTimer))

  let generation = 0
  // Writes applied to the list so far: a list read before a write lands may carry the setting's older
  // value and revision, so a load that saw a write land meanwhile reads the list again.
  let writes = 0
  const load = async (): Promise<void> => {
    const current = ++generation
    const writesAtStart = writes
    setLoadError(undefined)
    try {
      const list = await api.list()
      if (current !== generation) return
      if (writes !== writesAtStart) return load()
      setData({ groups: list.groups ?? [], items: list.items ?? [] })
    } catch (e) {
      if (current !== generation) return
      const err = e instanceof ApiError ? e : new ApiError(0)
      setLoadError(err.status === 0 || err.status >= 500 ? { kind: 'network', message: t('Screen.Errors.Load') } : explainProblem(err.status, err.problem, t))
    }
  }
  onMount(() => void load())

  // The view lives in the URL (?group=, ?q=, ?overridden=1), so a consumer deep-links into one group and
  // the browser's back button restores a filter.
  createEffect(() => {
    const next = writeViewState(window.location.search, view())
    if (next !== window.location.search) window.history.replaceState(window.history.state, '', `${window.location.pathname}${next}${window.location.hash}`)
  })
  onMount(() => {
    const onPop = () => setView(readViewState(window.location.search))
    window.addEventListener('popstate', onPop)
    onCleanup(() => window.removeEventListener('popstate', onPop))
  })
  const patchView = (patch: Partial<ViewState>) => setView((v) => ({ ...v, ...patch }))

  const items = () => data()?.items ?? []
  const groups = () => data()?.groups ?? []
  const tabs = createMemo(() => groupTabs(groups(), items(), view(), t('Screen.Group.All')))
  // A group is known while it has a tab, i.e. a readable setting: a group the API still lists after its
  // last setting left the list (a lost permission) falls back to «all» like an unknown one, so the
  // active tab and the filtered list never disagree.
  const unknownGroup = createMemo(() => {
    const g = view().group
    return g !== '' && data() !== undefined && !tabs().some((x) => x.key === g)
  })
  const effectiveView = createMemo<ViewState>(() => unknownGroup() ? { ...view(), group: '' } : view())
  const visible = createMemo(() => filterSettings(items(), effectiveView()))
  const sections = createMemo(() => groupSettings(groups(), visible(), items()))
  const overriddenTotal = createMemo(() => items().filter((s) => s.is_overridden).length)
  const byKey = createMemo(() => new Map(items().map((s) => [s.key, s])))
  const sectionByKey = createMemo(() => new Map(sections().map((sec) => [sec.group.key, sec])))
  // The tablist and its one panel: the panel is the list of the active tab (index-based ids, a group key
  // is not a safe id).
  const uid = createUniqueId()
  const panelId = `rs-groups-${uid}-panel`
  const tabId = (index: number) => `rs-groups-${uid}-tab-${index}`
  const filtered = () => effectiveView().group !== '' || effectiveView().query.trim() !== '' || effectiveView().source !== 'all'

  const replace = (updated: Setting) => {
    writes++
    setData((d) => d && { ...d, items: d.items.map((s) => s.key === updated.key ? updated : s) })
    setHistoryFor((h) => h && h.key === updated.key ? updated : h)
    setHighlight(updated.key)
    clearTimeout(highlightTimer)
    highlightTimer = setTimeout(() => setHighlight(undefined), 2500)
  }
  const drop = (key: string) => setData((d) => d && { ...d, items: d.items.filter((s) => s.key !== key) })

  /** refresh reloads one setting after a conflict; a setting the user may no longer read leaves the list. */
  const refresh = async (key: string) => {
    try {
      replace(await api.get(key))
    } catch (e) {
      if (e instanceof ApiError && (e.status === 403 || e.status === 404)) drop(key)
    }
  }

  /**
   * failure explains a failed write. A value error stays with the editor (the server's message, the
   * setting's own validation); a conflict reloads the setting; a lost permission reloads the list.
   */
  const failure = async (setting: Setting, e: unknown): Promise<ExplainedError> => {
    const err = e instanceof ApiError ? e : new ApiError(0)
    const explained = explainProblem(err.status, err.problem, t)
    // The reload lands before the message: a new revision resets the row's editor, and the message
    // must outlive that reset.
    if (explained.kind === 'conflict') await refresh(setting.key)
    if (explained.kind === 'forbidden' || explained.kind === 'not_found') await load()
    return explained
  }

  const write = async (request: ChangeRequest, reason: string): Promise<{ ok: true } | { ok: false; error: ExplainedError }> => {
    const setting = request.setting
    try {
      const updated = request.mode === 'set'
        ? await api.update(setting.key, request.draft, reason, setting.revision)
        : await api.reset(setting.key, reason, setting.revision)
      replace(updated)
      toast.notify(request.mode === 'set'
        ? { variant: 'success', title: t('Screen.Toast.Saved', { label: setting.label }) }
        : { variant: 'success', title: t('Screen.Toast.Reset', { label: setting.label, value: formatValue(updated, updated.value, lang, t) }) })
      return { ok: true }
    } catch (e) {
      return { ok: false, error: await failure(setting, e) }
    }
  }

  const ask = (request: ChangeRequest) => new Promise<string | undefined>((resolve) => setPending({ request, resolve }))

  const actions: RowActions = {
    save: async (setting: Setting, draft: Draft) => {
      if (setting.require_reason) return ask({ mode: 'set', setting, draft })
      const result = await write({ mode: 'set', setting, draft }, '')
      return result.ok ? undefined : result.error.message
    },
    reset: (setting) => {
      void ask({ mode: 'reset', setting }).then((message) => {
        if (message) toast.notify({ variant: 'error', title: message })
      })
    },
    history: (setting) => setHistoryFor(setting),
  }

  /** submit runs the confirmed change: a reason error keeps the dialog open, anything else closes it. */
  const submitPending = async (reason: string): Promise<SubmitOutcome> => {
    const p = pending()
    if (!p) return { close: true }
    const result = await write(p.request, reason)
    if (result.ok) { p.resolve(undefined); return { close: true } }
    if (result.error.kind === 'reason') return { close: false, reasonError: result.error.message }
    p.resolve(result.error.message)
    return { close: true }
  }
  const closePending = () => {
    const p = pending()
    setPending(undefined)
    p?.resolve(undefined)
  }

  return (
    <div class="flex flex-col gap-6 p-4 md:p-6" data-testid="runtime-settings">
      <header class="flex flex-col gap-1">
        <nav aria-label={t('Screen.Breadcrumb')}>
          <a href={init.settingsPath} class="text-sm text-200 underline-offset-2 hover:underline" data-testid="back-to-settings">← {t('Screen.Back')}</a>
        </nav>
        <h1 class="text-2xl font-semibold text-100">{t('Title')}</h1>
        <p class="max-w-3xl text-sm text-200">{t('Screen.Subtitle')}</p>
      </header>

      <Show when={!loadError()} fallback={
        <ErrorAlert role="alert" data-testid="load-error">
          <div class="flex flex-wrap items-center gap-3">
            <span>{loadError()!.kind === 'forbidden' ? t('Screen.Errors.Forbidden') : t('Screen.Errors.Load')}</span>
            <Button size="sm" variant="secondary" onClick={() => void load()} data-testid="retry">{t('Screen.Actions.Retry')}</Button>
          </div>
        </ErrorAlert>
      }>
        <Show when={data()} fallback={<div class="flex flex-col gap-4" data-testid="loading" aria-busy="true"><Skeleton variant="card" /><Skeleton variant="card" /></div>}>
          <Show when={items().length > 0} fallback={
            <div class="rounded-lg border border-subtle bg-surface-300" data-testid="empty">
              <EmptyState class="py-16" title={t('Screen.Empty.Title')} description={t('Screen.Empty.Text')} />
            </div>
          }>
            <Toolbar t={t} view={view()} onChange={patchView} />
            <GroupTabs t={t} tabs={tabs()} active={effectiveView().group} panelId={panelId} tabId={tabId} onSelect={(group) => patchView({ group })} />
            <div id={panelId} role="tabpanel" aria-labelledby={tabId(Math.max(0, tabs().findIndex((x) => x.key === effectiveView().group)))}
              class="-mt-2 flex flex-col gap-4" data-testid="group-panel">
            <p class="text-sm text-200" data-testid="summary" aria-live="polite">
              {t('Screen.Summary', { shown: visible().length, total: items().length, overridden: overriddenTotal() })}
            </p>
            <Show when={unknownGroup()}>
              <p role="status" class="rounded-lg border border-yellow bg-badge-yellow px-3 py-2 text-sm text-yellow" data-testid="unknown-group">
                {t('Screen.UnknownGroup', { group: view().group })}
              </p>
            </Show>
            <Show when={sections().length > 0} fallback={
              <div class="rounded-lg border border-subtle bg-surface-300" data-testid="no-match">
                <EmptyState class="py-12 pb-4" title={t('Screen.NoMatch.Title')} description={t('Screen.NoMatch.Text')} />
                <Show when={filtered()}>
                  <div class="flex justify-center pb-10">
                    <Button variant="secondary" onClick={() => setView({ group: '', query: '', source: 'all' })} data-testid="clear-filters">{t('Screen.NoMatch.Clear')}</Button>
                  </div>
                </Show>
              </div>
            }>
              <div class="flex flex-col gap-6">
                {/* Sections are keyed by group: every change rebuilds the section objects, and remounting
                    them would drop the rows' drafts and errors. */}
                <For each={sections().map((sec) => sec.group.key)}>{(groupKey) => (
                  <Show when={sectionByKey().get(groupKey)}>{(sec) => (
                  <section class="overflow-hidden rounded-lg border border-subtle bg-surface-300" aria-labelledby={`rs-group-${sec().group.key}`}
                    data-testid="group" data-group={sec().group.key}>
                    <header class="flex flex-wrap items-center justify-between gap-2 border-b border-subtle px-4 py-3 md:px-5">
                      <h2 id={`rs-group-${sec().group.key}`} class="font-medium text-100">
                        <Show when={effectiveView().group === ''} fallback={sec().group.label}>
                          <button type="button" class="underline-offset-2 hover:underline" onClick={() => patchView({ group: sec().group.key })} data-testid="group-link">{sec().group.label}</button>
                        </Show>
                      </h2>
                      <span class="text-xs text-200" data-testid="group-count">
                        {t('Screen.GroupCount', { count: sec().group.count, overridden: sec().group.overridden_count })}
                      </span>
                    </header>
                    <ul class="divide-y divide-subtle" role="list">
                      {/* Rows are keyed by the setting's key, not its object: a save replaces the object, and
                          the row (its draft, its error) must stay. */}
                      <For each={sec().items.map((s) => s.key)}>{(key) => (
                        <Show when={byKey().get(key)}>
                          {(setting) => <SettingRow setting={setting()} t={t} lang={lang} actions={actions} highlighted={highlight() === key} />}
                        </Show>
                      )}</For>
                    </ul>
                  </section>
                  )}</Show>
                )}</For>
              </div>
            </Show>
            </div>
          </Show>
        </Show>
      </Show>

      <Show when={pending()}>
        {(p) => <ChangeDialog request={p().request} t={t} lang={lang} onSubmit={submitPending} onClose={closePending} />}
      </Show>
      <Show when={historyFor()}>
        {(s) => <HistoryDrawer setting={s()} api={api} t={t} lang={lang} onClose={() => setHistoryFor(undefined)} />}
      </Show>
    </div>
  )
}

function Toolbar(props: {
  t: Translator
  view: ViewState
  onChange: (patch: Partial<ViewState>) => void
}): JSX.Element {
  const t = props.t
  const sources: Array<{ value: SourceFilter; label: () => string }> = [
    { value: 'all', label: () => t('Screen.Filter.All') },
    { value: 'overridden', label: () => t('Screen.Filter.Overridden') },
  ]
  return (
    <div class="flex flex-col gap-3 sm:flex-row sm:items-end" role="search" data-testid="toolbar">
      <Input
        type="text"
        wrapperClass="sm:max-w-md sm:flex-1"
        value={props.view.query}
        placeholder={t('Screen.Search.Placeholder')}
        aria-label={t('Screen.Search.Label')}
        addonLeft={<SearchIcon />}
        onInput={(e) => props.onChange({ query: e.currentTarget.value })}
        onKeyDown={(e) => { if (e.key === 'Escape' && props.view.query) { e.preventDefault(); props.onChange({ query: '' }) } }}
        data-testid="search"
      />
      <div class="inline-flex h-[2.6875rem] shrink-0 items-stretch self-start rounded-lg border border-default bg-surface-300 p-1 sm:self-auto" role="group" aria-label={t('Screen.Filter.Label')} data-testid="source-filter">
        <For each={sources}>{(s) => (
          <button type="button" aria-pressed={props.view.source === s.value}
            class={`rounded-md px-3 text-sm font-medium transition-colors ${props.view.source === s.value ? 'bg-surface-500 text-100 shadow-sm' : 'text-200 hover:text-100'}`}
            onClick={() => props.onChange({ source: s.value })} data-testid={`source-${s.value}`}>
            {s.label()}
          </button>
        )}</For>
      </div>
    </div>
  )
}

/**
 * GroupTabs is the group filter: a horizontal tablist, «all» first, each tab with the number of settings
 * that pass the search and the source filter. On a narrow screen the row scrolls sideways and keeps the
 * active tab in view. Arrow keys, Home and End move between tabs and open them.
 */
function GroupTabs(props: {
  t: Translator
  tabs: GroupTab[]
  active: string
  panelId: string
  tabId: (index: number) => string
  onSelect: (group: string) => void
}): JSX.Element {
  let list!: HTMLDivElement
  const tabEls = () => Array.from(list.querySelectorAll<HTMLButtonElement>('[role="tab"]'))
  // Which ends of the row hide tabs: a hidden end fades out, so the row reads as scrollable.
  const [hidden, setHidden] = createSignal({ start: false, end: false })
  const measure = () => {
    const max = list.scrollWidth - list.clientWidth
    setHidden({ start: max > 1 && list.scrollLeft > 1, end: max > 1 && list.scrollLeft < max - 1 })
  }
  // reveal scrolls the active tab into the row's view (a deep link to a late group on a phone); only the
  // row scrolls, never the page.
  const reveal = () => {
    const tab = tabEls()[props.tabs.findIndex((x) => x.key === props.active)]
    if (tab && list.scrollWidth > list.clientWidth) {
      const pad = 32
      if (tab.offsetLeft - pad < list.scrollLeft) list.scrollLeft = Math.max(0, tab.offsetLeft - pad)
      else if (tab.offsetLeft + tab.offsetWidth + pad > list.scrollLeft + list.clientWidth) list.scrollLeft = tab.offsetLeft + tab.offsetWidth + pad - list.clientWidth
    }
    measure()
  }
  onMount(() => {
    measure()
    if (typeof ResizeObserver === 'undefined') return
    // A narrower row may hide the active tab: a resize reveals it again. A scroll by the user only
    // measures, so the row can still be scrolled by hand.
    const observer = new ResizeObserver(reveal)
    observer.observe(list)
    onCleanup(() => observer.disconnect())
  })
  const fade = (): JSX.CSSProperties | undefined => {
    const h = hidden()
    if (!h.start && !h.end) return undefined
    const mask = `linear-gradient(to right, ${h.start ? 'transparent 0, #000 2rem' : '#000 0'}, ${h.end ? '#000 calc(100% - 2rem), transparent 100%' : '#000 100%'})`
    return { 'mask-image': mask, '-webkit-mask-image': mask }
  }
  createEffect(reveal)
  const onKeyDown = (e: KeyboardEvent) => {
    if (!['ArrowRight', 'ArrowLeft', 'Home', 'End'].includes(e.key)) return
    const tabs = tabEls()
    const current = tabs.indexOf(e.target as HTMLButtonElement)
    if (current < 0) return
    e.preventDefault()
    const next = e.key === 'Home' ? 0 : e.key === 'End' ? tabs.length - 1 : (current + (e.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length
    tabs[next]?.focus()
    props.onSelect(props.tabs[next]!.key)
  }
  return (
    <div ref={list} role="tablist" aria-label={props.t('Screen.Group.Label')} onKeyDown={onKeyDown} onScroll={measure} style={fade()}
      class="relative flex gap-1 overflow-x-auto overscroll-x-contain border-b border-subtle [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      data-testid="group-tabs">
      {/* Keyed by the group key, not the tab object: the counts change on every keystroke, and a
          remounted tab would lose the keyboard focus. */}
      <For each={props.tabs.map((x) => x.key)}>{(key, i) => {
        const tab = () => props.tabs[i()]!
        const selected = () => key === props.active
        return (
          <button type="button" role="tab" id={props.tabId(i())} aria-controls={props.panelId} aria-selected={selected()} tabIndex={selected() ? 0 : -1}
            class={`-mb-px inline-flex shrink-0 items-center gap-2 whitespace-nowrap rounded-t-md border-b-2 px-3 pb-2.5 pt-2 text-sm font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-primary-500 ${selected() ? 'border-brand text-100' : 'border-transparent text-200 hover:border-default hover:text-100'}`}
            onClick={() => props.onSelect(key)} data-testid="group-tab" data-group={key} data-count={tab().count}>
            <span>{tab().label}</span>
            <span class={`min-w-[1.5rem] rounded-full px-1.5 py-0.5 text-center text-xs font-medium tabular-nums ${selected() ? 'bg-primary-500 text-white' : 'bg-badge-gray text-200'}`} data-testid="group-tab-count">{tab().count}</span>
          </button>
        )
      }}</For>
    </div>
  )
}
