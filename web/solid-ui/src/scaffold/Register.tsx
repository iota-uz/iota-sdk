import { createEffect, createSignal, on, onCleanup, Show, splitProps, type JSX } from 'solid-js'
import { Button } from '../forms/Button'
import { Input } from '../forms/Input'
import { classes } from '../internal/classes'
import { ArrowsDownUpIcon, CaretDownIcon, MagnifyingGlassIcon, PlusIcon } from '../internal/icons'
import { createMessages } from '../internal/messages'
import { ActionMenu, type MenuAction } from './Actions'
import { createColumnSettings } from './columnSettings'
import { createInfiniteRows, type InfiniteRows } from './infiniteRows'
import { SearchClearButton, Table, TableSettingsDrawer, TableSettingsTrigger, type ScaffoldSortDirection, type ScaffoldTableAdapter, type ScaffoldTableColumn, type ScaffoldTableQuery, type ScaffoldTableResult } from './TableWorkflow'

const SEARCH_DELAY_MS = 300

/** The same list as registerBodyClass of the templ register: the rows scroll inside the panel, under the sticky header. */
const REGISTER_BODY_CLASS = [
  'flex min-h-0 flex-1 flex-col',
  '[&_:is(.table-filler-rows,#sortable-table-container,[data-scaffold-table])]:flex [&_:is(.table-filler-rows,#sortable-table-container,[data-scaffold-table])]:min-h-0 [&_:is(.table-filler-rows,#sortable-table-container,[data-scaffold-table])]:flex-1 [&_:is(.table-filler-rows,#sortable-table-container,[data-scaffold-table])]:flex-col',
  '[&_.table-scroll-wrap]:min-h-0 [&_.table-scroll-wrap]:flex-1 [&_.table-scroll-wrap>.overflow-x-auto]:h-full',
  '[&_tbody_td]:border-b [&_tbody_td]:border-b-subtle [&_.table-grid-no-horizontal_tbody_td]:border-b-transparent [&_.table-grid-no-vertical_:is(td,th)]:border-r-transparent',
  '[&>:not(.table-filler-rows)_table:not(:has([data-empty-state]))]:h-auto',
].join(' ')

export interface AddButtonProps {
  /** "Add" in the user's language by default. */
  label?: string
  href?: string
  onClick?: () => void
  /** Turns the button into a menu. */
  items?: readonly MenuAction[]
  disabled?: boolean
  testID?: string
  lang?: string
}

/** The primary "Add" action of a register: a link, a button or a menu. */
export function AddButton(props: AddButtonProps) {
  let root!: HTMLDivElement
  const messages = createMessages(() => props.lang, () => root)
  const label = () => props.label ?? messages.t().add
  return (
    <div ref={root} class="contents">
      <Show when={props.items?.length && !props.disabled} fallback={
        props.href && !props.disabled
          ? <Button size="sm" href={props.href} icon={<PlusIcon size={16} />} data-testid={props.testID}>{label()}</Button>
          : <Button size="sm" type="button" disabled={props.disabled} icon={<PlusIcon size={16} />} data-testid={props.testID} onClick={() => props.onClick?.()}>{label()}</Button>
      }>
        <ActionMenu primary label={label()} icon={<PlusIcon size={16} />} actions={props.items!} lang={props.lang} />
      </Show>
    </div>
  )
}

export interface RegisterSearch {
  value: string
  /** Called after a pause in typing, at once on Enter and on clear. */
  onChange: (value: string) => void
  placeholder?: string
  delay?: number
}

export interface RegisterPanelProps extends Omit<JSX.HTMLAttributes<HTMLElement>, 'title'> {
  /** The search over all free width; without it the row holds only the actions. */
  search?: RegisterSearch
  /** Extra buttons before the settings gear. */
  actions?: JSX.Element
  /** Opens the table settings; without it there is no gear. */
  onOpenSettings?: () => void
  /** The export control, usually ExportDialog. */
  export?: JSX.Element
  /** The primary action, usually AddButton. */
  add?: JSX.Element
  /** The remaining actions, folded into the "More actions" menu. */
  more?: readonly MenuAction[]
  /** The filter chips, usually FilterBuilder. */
  filters?: JSX.Element
  /** The totals band between the filters and the table. */
  totals?: JSX.Element
  /** Shown above the table, for example a load error. */
  alert?: JSX.Element
  lang?: string
  /** The table. It gets the height left and scrolls inside. */
  children: JSX.Element
}

/**
 * The frame of a register screen, the same as the templ `Register`: the
 * search, the settings, the export and add buttons, the filter chips, the
 * totals and the table in one panel. It fills the height of its container.
 */
export function RegisterPanel(props: RegisterPanelProps) {
  const [local, native] = splitProps(props, ['search', 'actions', 'onOpenSettings', 'export', 'add', 'more', 'filters', 'totals', 'alert', 'lang', 'children', 'class'])
  return (
    <section {...native} lang={local.lang} class={classes('flex h-full min-h-0 flex-col overflow-hidden rounded-lg border border-subtle bg-surface-600', local.class)} data-register-panel>
      {/* Above the sticky table header, which the menus of the toolbar overlap. */}
      <div class="relative z-20 flex shrink-0 flex-col gap-2 px-3 py-2.5" data-table-toolbar>
        <div class="flex flex-col gap-2 md:flex-row md:items-center">
          <Show when={local.search}>{(search) => <RegisterSearchField search={search()} lang={local.lang} />}</Show>
          <div class="flex shrink-0 flex-wrap items-center gap-2 md:ml-auto" data-register-actions>
            {local.actions}
            <Show when={local.onOpenSettings}><TableSettingsTrigger size="sm" fixed class="!ml-0" onClick={() => local.onOpenSettings?.()} /></Show>
            {local.export}
            {local.add}
            <Show when={local.more?.length}><ActionMenu actions={local.more!} lang={local.lang} /></Show>
          </div>
        </div>
        <Show when={local.filters}><div data-filter-bar>{local.filters}</div></Show>
      </div>
      <Show when={local.totals}><div class="shrink-0" data-table-panels>{local.totals}</div></Show>
      <Show when={local.alert}><div class="shrink-0 px-3 pb-2" role="alert">{local.alert}</div></Show>
      <div class={REGISTER_BODY_CLASS} data-register-body>{local.children}</div>
    </section>
  )
}

function RegisterSearchField(props: { search: RegisterSearch; lang?: string }) {
  const [text, setText] = createSignal(props.search.value)
  let root!: HTMLDivElement
  let timer: ReturnType<typeof setTimeout> | undefined
  const messages = createMessages(() => props.lang, () => root)
  const flush = () => {
    clearTimeout(timer)
    timer = undefined
    if (text() !== props.search.value) props.search.onChange(text())
  }
  // The host changed the search (Back, "clear all"): show it, unless the user is typing.
  createEffect(on(() => props.search.value, (value) => { if (timer === undefined) setText(value) }))
  onCleanup(() => clearTimeout(timer))
  const type = (value: string) => {
    setText(value)
    clearTimeout(timer)
    timer = setTimeout(flush, props.search.delay ?? SEARCH_DELAY_MS)
  }
  const clear = () => {
    setText('')
    flush()
    root.querySelector('input')?.focus()
  }
  return (
    <div ref={root} class="w-full min-w-0 md:flex-1">
      <Input
        name="Search"
        autocomplete="off"
        value={text()}
        placeholder={props.search.placeholder ?? messages.t().search}
        aria-label={props.search.placeholder ?? messages.t().search}
        addonLeft={<MagnifyingGlassIcon size={20} />}
        addonRight={<SearchClearButton visible={text() !== ''} aria-label={messages.t().clearSearch} title={messages.t().clearSearch} onClear={clear} />}
        onInput={(event) => type(event.currentTarget.value)}
        onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); flush() } }}
      />
    </div>
  )
}

export interface RegisterProps extends Omit<RegisterPanelProps, 'search' | 'onOpenSettings' | 'alert' | 'children' | 'id'> {
  /** Names the register: the saved column settings belong to it. */
  id: string
  columns: readonly ScaffoldTableColumn[]
  /** Loads rows for the search, filters and sort of the query, page by page. */
  adapter: ScaffoldTableAdapter
  /** Controlled search, filters and sort, for a host that keeps them in the address. */
  query?: ScaffoldTableQuery
  defaultQuery?: Partial<ScaffoldTableQuery>
  onQueryChange?: (query: ScaffoldTableQuery) => void
  /** The first page the host already has. */
  initialResult?: ScaffoldTableResult
  withoutSearch?: boolean
  searchPlaceholder?: string
  searchDelay?: number
  /** Shows the settings gear; true by default. */
  configurable?: boolean
  emptyTitle?: JSX.Element
  emptyDescription?: JSX.Element
  /** Receives the rows, to reload them after a change. */
  onReady?: (rows: InfiniteRows) => void
}

/**
 * A register screen: RegisterPanel with a table that loads rows while the user
 * scrolls, keeps the search, filters and sort in every request, and remembers
 * the column settings.
 */
export function Register(props: RegisterProps) {
  const [local, panel] = splitProps(props, ['id', 'columns', 'adapter', 'query', 'defaultQuery', 'onQueryChange', 'initialResult', 'withoutSearch', 'searchPlaceholder', 'searchDelay', 'configurable', 'emptyTitle', 'emptyDescription', 'onReady'])
  const [internal, setInternal] = createSignal<ScaffoldTableQuery>({ search: '', page: 1, limit: 25, ...local.defaultQuery })
  const [settingsOpen, setSettingsOpen] = createSignal(false)
  let root!: HTMLElement
  const messages = createMessages(() => panel.lang, () => root)
  const query = () => local.query ?? internal()
  const change = (patch: Partial<ScaffoldTableQuery>) => {
    const next = { ...query(), ...patch, page: 1 }
    if (local.query === undefined) setInternal(next)
    local.onQueryChange?.(next)
  }
  const rows = createInfiniteRows({ adapter: local.adapter, query, initialResult: local.initialResult })
  local.onReady?.(rows)
  const settings = createColumnSettings(() => local.id, () => local.columns)
  // Ascending, descending, then no sort, as the templ headers cycle.
  const sort = (key: string, direction: ScaffoldSortDirection) => {
    const current = query()
    if (current.sort === key && current.order === 'desc') change({ sort: undefined, order: undefined })
    else change({ sort: key, order: direction })
  }
  // The card layout of a phone has no headers to sort by.
  const sortable = () => settings.columns().filter((column) => column.sortable && column.visible !== false)
  const sorted = () => {
    const label = sortable().find((column) => column.key === query().sort)?.label
    return typeof label === 'string' ? label : undefined
  }
  const sortLabel = () => sorted() ? `${messages.t().sortBy}: ${sorted()}` : messages.t().sortBy
  const narrowed = () => {
    const { search, page: _page, limit: _limit, sort: _sort, order: _order, ...filters } = query()
    return search !== '' || Object.values(filters).some((value) => Array.isArray(value) ? value.length > 0 : value !== undefined && value !== '')
  }
  // Before the first answer there is nothing to call empty yet.
  const pristine = () => rows.result().rows.length === 0 && (rows.loading() || rows.error() !== undefined)
  return (
    <>
      <RegisterPanel
        {...panel}
        ref={root}
        search={local.withoutSearch ? undefined : { value: query().search, onChange: (search) => change({ search }), placeholder: local.searchPlaceholder, delay: local.searchDelay }}
        onOpenSettings={local.configurable === false ? undefined : () => setSettingsOpen(true)}
        alert={rows.error() === undefined ? undefined : (
          <div class="flex flex-wrap items-center gap-3 text-sm">
            <span class="text-red-500">{messages.t().loadFailed}</span>
            <Button type="button" variant="secondary" size="sm" onClick={rows.reload}>{messages.t().retry}</Button>
          </div>
        )}
      >
        <Show when={sortable().length > 0}>
          <div class="relative z-10 shrink-0 border-b border-subtle px-4 py-2.5 sm:hidden" data-mobile-sort>
            <ActionMenu
              class="[&_summary[aria-haspopup]]:w-fit [&_summary]:list-none"
              label={sortLabel()}
              lang={panel.lang}
              trigger={
                <span class="inline-flex h-9 max-w-full cursor-pointer items-center gap-1.5 rounded-lg border border-default bg-surface-500 px-3 text-sm font-medium text-100 transition-colors hover:bg-surface-400">
                  <ArrowsDownUpIcon size={15} class="shrink-0 text-200" />
                  <span class="truncate">{sortLabel()}</span>
                  <CaretDownIcon size={14} class={classes('shrink-0', sorted() ? query().order === 'desc' && 'rotate-180' : 'text-200')} />
                </span>
              }
              actions={sortable().map((column) => ({
                class: 'flex min-h-9 w-full items-center justify-between gap-2 text-left',
                label: <><span class="truncate">{column.label}</span><Show when={query().sort === column.key}><CaretDownIcon size={14} class={classes('shrink-0', query().order === 'desc' && 'rotate-180')} /></Show></>,
                onSelect: () => sort(column.key, query().sort === column.key && query().order === 'asc' ? 'desc' : 'asc'),
              }))}
            />
          </div>
        </Show>
        <Table
          columns={settings.columns()}
          result={rows.result()}
          query={query()}
          loading={rows.loading()}
          loadingMore={rows.loadingMore()}
          loadMoreError={rows.loadMoreError()}
          onLoadMore={rows.loadMore}
          onSort={sort}
          stickyHeader
          cards
          pending={pristine()}
          emptyTitle={narrowed() ? messages.t().nothingFound : local.emptyTitle ?? messages.t().noData}
          emptyDescription={narrowed() ? messages.t().nothingFoundHint : local.emptyDescription ?? messages.t().noDataHint}
          class={classes(!settings.grid().vertical && 'table-grid-no-vertical', !settings.grid().horizontal && 'table-grid-no-horizontal')}
        />
      </RegisterPanel>
      <Show when={local.configurable !== false}>
        <TableSettingsDrawer open={settingsOpen()} onOpenChange={setSettingsOpen} columns={settings.columns()} gridVertical={settings.grid().vertical} gridHorizontal={settings.grid().horizontal} onToggleColumn={settings.toggleColumn} onGridChange={settings.setGrid} onReset={settings.reset} lang={panel.lang} />
      </Show>
    </>
  )
}
