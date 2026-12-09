import { For, Show, createEffect, createMemo, createSignal, onCleanup, onMount, type Component, type JSX } from 'solid-js'
import { useClientHost, type SolidRouteProps } from '@iota-uz/sdk/solid'
import { Button, EmptyState, ErrorAlert, Input, Select, Skeleton, ToastProvider, useToast } from '@iota-uz/sdk/solid-ui'
import type { Props } from './RuntimeSettings.solid.generated'
import { ApiError, createApi, type RuntimeSettingsApi } from './api'
import { ChangeDialog, type ChangeRequest, type SubmitOutcome } from './ChangeDialog'
import { HistoryDrawer } from './HistoryDrawer'
import {
  explainProblem, filterSettings, formatValue, groupSettings, readViewState, translator, writeViewState,
  type Draft, type ExplainedError, type Setting, type SettingsList, type SourceFilter, type Translator, type ViewState,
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
  const unknownGroup = createMemo(() => {
    const g = view().group
    return g !== '' && data() !== undefined && !groups().some((x) => x.key === g) && !items().some((s) => s.group === g)
  })
  const effectiveView = createMemo<ViewState>(() => unknownGroup() ? { ...view(), group: '' } : view())
  const visible = createMemo(() => filterSettings(items(), effectiveView()))
  const sections = createMemo(() => groupSettings(groups(), visible(), items()))
  const overriddenTotal = createMemo(() => items().filter((s) => s.is_overridden).length)
  const byKey = createMemo(() => new Map(items().map((s) => [s.key, s])))
  const sectionByKey = createMemo(() => new Map(sections().map((sec) => [sec.group.key, sec])))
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
            <Toolbar t={t} view={view()} effective={effectiveView()} groups={groups()} items={items()} onChange={patchView} />
            <p class="-mt-3 text-sm text-200" data-testid="summary" aria-live="polite">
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
  effective: ViewState
  groups: SettingsList['groups']
  items: Setting[]
  onChange: (patch: Partial<ViewState>) => void
}): JSX.Element {
  const t = props.t
  const sources: Array<{ value: SourceFilter; label: () => string }> = [
    { value: 'all', label: () => t('Screen.Filter.All') },
    { value: 'overridden', label: () => t('Screen.Filter.Overridden') },
  ]
  const groupOptions = () => [
    { value: '', label: t('Screen.Group.All', { count: props.items.length }) },
    ...props.groups.map((g) => ({ value: g.key, label: `${g.label} (${props.items.filter((s) => s.group === g.key).length})` })),
  ]
  return (
    <div class="flex flex-col gap-3 lg:flex-row lg:items-end" role="search" data-testid="toolbar">
      <Input
        type="text"
        wrapperClass="lg:max-w-md"
        value={props.view.query}
        placeholder={t('Screen.Search.Placeholder')}
        aria-label={t('Screen.Search.Label')}
        addonLeft={<SearchIcon />}
        onInput={(e) => props.onChange({ query: e.currentTarget.value })}
        onKeyDown={(e) => { if (e.key === 'Escape' && props.view.query) { e.preventDefault(); props.onChange({ query: '' }) } }}
        data-testid="search"
      />
      <Select
        wrapperClass="lg:w-64"
        aria-label={t('Screen.Group.Label')}
        value={props.effective.group}
        options={groupOptions()}
        onChange={(e) => props.onChange({ group: e.currentTarget.value })}
        data-testid="group-filter"
      />
      <div class="inline-flex h-[2.6875rem] shrink-0 items-stretch rounded-lg border border-default bg-surface-300 p-1" role="group" aria-label={t('Screen.Filter.Label')} data-testid="source-filter">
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
