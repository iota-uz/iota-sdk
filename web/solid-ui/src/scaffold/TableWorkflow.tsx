import { createEffect, createMemo, createSignal, createUniqueId, For, onCleanup, onMount, Show, splitProps, untrack, type JSX } from 'solid-js'
import { Body, Cell, Head, Header, Row, Table as BaseTable } from '../data/Table'
import { EmptyState } from '../data/EmptyState'
import { Loader } from '../data/Loader'
import { Button, type ButtonProps } from '../forms/Button'
import { Input } from '../forms/Input'
import { Switch } from '../forms-advanced/Switch'
import { Drawer } from '../overlays/Drawer'
import { classes } from '../internal/classes'
import { GearIcon, MagnifyingGlassIcon, XIcon } from '../internal/icons'
import { createMessages } from '../internal/messages'

export type ScaffoldSortDirection = 'asc' | 'desc'
export interface ScaffoldTableQuery { search: string; page: number; limit: number; sort?: string; order?: ScaffoldSortDirection; [key: string]: string | number | readonly string[] | undefined }
/** The part a column plays in the card a row becomes below 640px, as MobileRole of the templ table. */
export type ScaffoldMobileRole = 'primary' | 'amount' | 'secondary' | 'hidden-mobile'
export interface ScaffoldTableColumn { key: string; label: JSX.Element; sortable?: boolean; priority?: number; sticky?: 'left' | 'right'; visible?: boolean; class?: string; headerClass?: string; mobileRole?: ScaffoldMobileRole }
export interface ScaffoldTableRow { key: string; cells: Readonly<Record<string, JSX.Element>>; onSelect?: (row: ScaffoldTableRow, event: MouseEvent | KeyboardEvent) => void; class?: string }
export interface ScaffoldTableResult { rows: readonly ScaffoldTableRow[]; hasMore?: boolean; total?: number; footer?: Readonly<Record<string, JSX.Element>> }
/** `offset` is the number of rows the adapter has returned for this query, for adapters that page by offset; the kit always sets it. */
export interface ScaffoldTableLoadRequest { query: Readonly<ScaffoldTableQuery>; append: boolean; offset?: number; signal: AbortSignal }
export interface ScaffoldTableAdapter { load(request: ScaffoldTableLoadRequest): Promise<ScaffoldTableResult> }

export function DateTime(props: { value: Date | string; locale?: string; options?: Intl.DateTimeFormatOptions; class?: string }) {
  const date = () => typeof props.value === 'string' ? new Date(props.value) : props.value
  const formatted = () => Number.isNaN(date().getTime()) ? String(props.value) : new Intl.DateTimeFormat(props.locale, props.options ?? { dateStyle: 'medium', timeStyle: 'short' }).format(date())
  return <div class={props.class}><time dateTime={Number.isNaN(date().getTime()) ? undefined : date().toISOString()}>{formatted()}</time></div>
}

export interface SearchClearButtonProps extends JSX.ButtonHTMLAttributes<HTMLButtonElement> { visible?: boolean; onClear?: () => void }
export function SearchClearButton(props: SearchClearButtonProps) {
  const [local, native] = splitProps(props, ['visible', 'onClear', 'class', 'children', 'onClick'])
  let button!: HTMLButtonElement
  const messages = createMessages(() => undefined, () => button)
  return <button {...native} ref={button} type="button" hidden={local.visible === false} aria-label={native['aria-label'] ?? messages.t().clearSearch} class={classes('w-4.5 h-4.5 flex items-center justify-center rounded-full text-gray-400 hover:text-white hover:bg-gray-400 transition-all duration-150 cursor-pointer', local.class)} onClick={(event) => { local.onClear?.(); if (typeof local.onClick === 'function') local.onClick(event) }}>{local.children ?? <XIcon size={10} />}</button>
}

function primaryColumnKey(columns: readonly ScaffoldTableColumn[]): string | undefined {
  const plain = (column: ScaffoldTableColumn) => !column.mobileRole && !column.sticky && (column.priority ?? 0) < 2 && column.key.toLowerCase() !== 'actions'
  return (columns.find((column) => column.mobileRole === 'primary') ?? columns.find(plain))?.key
}

function mobileRole(column: ScaffoldTableColumn, primary: string | undefined): string {
  if (column.mobileRole) return column.mobileRole
  if (column.sticky === 'right' || column.key.toLowerCase() === 'actions') return 'actions'
  if (column.key === primary) return 'primary'
  return (column.priority ?? 0) >= 2 ? 'hidden-mobile' : 'secondary'
}

export interface RowsProps { columns: readonly ScaffoldTableColumn[]; rows: readonly ScaffoldTableRow[]; emptyTitle?: JSX.Element; emptyDescription?: JSX.Element; pending?: boolean; children?: JSX.Element }
export function Rows(props: RowsProps) {
  const primary = createMemo(() => primaryColumnKey(props.columns))
  return (
    <Body>
      <Show when={props.rows.length > 0} fallback={<Row class="h-full" data-empty-state><Cell colSpan={props.columns.length} class="!p-0 !border-0 h-full"><Show when={!props.pending}><EmptyState title={props.emptyTitle ?? 'No data'} description={props.emptyDescription} class="h-full" /></Show></Cell></Row>}>
        <For each={props.rows}>{(row) => (
          <Row
            class={row.class}
            tabIndex={row.onSelect ? 0 : undefined}
            data-row-link={row.onSelect ? 'true' : undefined}
            onClick={(event) => row.onSelect?.(row, event)}
            onKeyDown={(event) => { if (row.onSelect && event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) { event.preventDefault(); row.onSelect(row, event) } }}
          >
            <For each={props.columns.filter((column) => column.visible !== false)}>{(column) => <Cell priority={column.priority} class={classes(column.sticky && 'sticky bg-surface-600', column.sticky === 'right' && 'right-0 border-l border-default', column.sticky === 'left' && 'left-0 border-r border-default', column.class)} data-col={column.key} data-mobile-role={mobileRole(column, primary())}>{row.cells[column.key]}</Cell>}</For>
          </Row>
        )}</For>
      </Show>
      {props.children}
    </Body>
  )
}

export interface InfiniteScrollSpinnerProps extends JSX.HTMLAttributes<HTMLTableRowElement> { columnCount: number; hasMore?: boolean; loading?: boolean; error?: unknown; onLoadMore?: () => void; lang?: string }
/**
 * The row that closes an unfinished table: it asks for the next rows when it
 * scrolls into view, shows a spinner while they load, and after an error the
 * reason with a retry.
 */
export function InfiniteScrollSpinner(props: InfiniteScrollSpinnerProps) {
  const [local, native] = splitProps(props, ['columnCount', 'hasMore', 'loading', 'error', 'onLoadMore', 'class', 'lang'])
  let row!: HTMLTableRowElement
  const messages = createMessages(() => local.lang, () => row)
  const idle = () => Boolean(local.hasMore) && !local.loading && !local.error
  onMount(() => {
    if (typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver((entries) => { if (idle() && entries.some((entry) => entry.isIntersecting)) local.onLoadMore?.() })
    // Observing again after each page reports the row even when it stayed in view.
    createEffect(() => { observer.unobserve(row); if (idle()) observer.observe(row) })
    onCleanup(() => observer.disconnect())
  })
  return (
    <tr {...native} ref={row} class={classes(!local.hasMore && 'hidden', local.class)} data-infinite-scroll>
      <td colSpan={local.columnCount} class="!p-0 !border-b-0">
        <div class="sticky left-0 flex min-h-16 w-full max-w-[calc(100vw-3rem)] flex-wrap items-center justify-center gap-3 px-4 py-4 text-sm">
          <Show when={local.error} fallback={<Loader class={classes(!local.loading && 'invisible')} label={messages.t().loading} />}>
            <span role="alert" class="text-red-500">{messages.t().loadMoreFailed}</span>
            <Button type="button" variant="secondary" size="sm" onClick={() => local.onLoadMore?.()}>{messages.t().retry}</Button>
          </Show>
        </div>
      </td>
    </tr>
  )
}

export interface FillerRowsWrapperProps extends JSX.HTMLAttributes<HTMLDivElement> { stickyHeader?: boolean; noWrap?: boolean; rowHeight?: number }
export function FillerRowsWrapper(props: FillerRowsWrapperProps) { const [local, native] = splitProps(props, ['stickyHeader', 'noWrap', 'rowHeight', 'class', 'children']); return <div {...native} class={classes('table-filler-rows', local.stickyHeader && 'table-filler-container', local.noWrap && 'table-nowrap', local.class)} style={{ '--filler-row-height': `${local.rowHeight ?? 48}px` }}>{local.children}</div> }

export interface TableProps extends JSX.HTMLAttributes<HTMLDivElement> {
  columns: readonly ScaffoldTableColumn[]
  result: ScaffoldTableResult
  query?: ScaffoldTableQuery
  /** The rows are being replaced: they are dimmed under a spinner. */
  loading?: boolean
  /** The next rows are loading: the spinner is below the rows. */
  loadingMore?: boolean
  /** The next rows failed to load: a retry is shown below the rows. */
  loadMoreError?: unknown
  /** Nothing has been loaded yet, so no rows does not mean "no data". */
  pending?: boolean
  fillerRows?: boolean
  fillerCount?: number
  stickyHeader?: boolean
  noWrap?: boolean
  /** Draws rows as cards below 640px, as the templ table does. */
  cards?: boolean
  onSort?: (key: string, direction: ScaffoldSortDirection) => void
  onLoadMore?: () => void
  emptyTitle?: JSX.Element
  emptyDescription?: JSX.Element
}
export function Table(props: TableProps) {
  const [local, native] = splitProps(props, ['columns', 'result', 'query', 'loading', 'loadingMore', 'loadMoreError', 'pending', 'fillerRows', 'fillerCount', 'stickyHeader', 'noWrap', 'cards', 'onSort', 'onLoadMore', 'emptyTitle', 'emptyDescription', 'class'])
  const columns = () => local.columns.filter((column) => column.visible !== false)
  const content = () => (
    <div {...native} class={classes('relative', local.cards && 'table-cards', local.class)} data-scaffold-table aria-busy={local.loading || undefined}>
      <BaseTable wrapperClass={local.stickyHeader ? 'h-full' : undefined} class={local.stickyHeader ? 'h-full' : undefined}>
        <Header class={classes(local.stickyHeader && 'sticky top-0 z-10 shadow-lg')}>
          <Row>
            <For each={columns()}>{(column) => <Head priority={column.priority} sortable={Boolean(column.sortable)} sortDirection={local.query?.sort === column.key ? local.query.order : undefined} onSort={(direction) => { if (direction !== 'none') local.onSort?.(column.key, direction) }} class={classes(column.sticky && 'sticky bg-surface-500', column.sticky === 'right' && 'right-0', column.sticky === 'left' && 'left-0', column.class, column.headerClass)} data-col={column.key}>{column.label}</Head>}</For>
          </Row>
        </Header>
        <Rows columns={columns()} rows={local.result.rows} emptyTitle={local.emptyTitle} emptyDescription={local.emptyDescription} pending={local.pending}>
          <Show when={local.result.hasMore}><InfiniteScrollSpinner columnCount={columns().length} hasMore loading={local.loading || local.loadingMore} error={local.loadMoreError} onLoadMore={local.onLoadMore} /></Show>
        </Rows>
        <Show when={local.result.footer}>{(footer) => <tfoot><Row class="bg-surface-300 text-100"><For each={columns()}>{(column) => <Cell class="bg-surface-300 font-bold border-t-2 border-strong">{footer()[column.key]}</Cell>}</For></Row></tfoot>}</Show>
      </BaseTable>
      <Show when={local.loading}><div class="table-loading-overlay" style={{ display: 'flex' }} aria-hidden="true"><div class="table-loading-overlay__card"><Loader /></div></div></Show>
    </div>
  )
  return <Show when={local.fillerRows} fallback={content()}><FillerRowsWrapper stickyHeader={local.stickyHeader} noWrap={local.noWrap}>{content()}{Array.from({ length: local.fillerCount ?? 0 }, () => <div class="grid-filler" />)}</FillerRowsWrapper></Show>
}

export interface TableSettingsDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  columns: readonly ScaffoldTableColumn[]
  gridVertical?: boolean
  gridHorizontal?: boolean
  onToggleColumn: (key: string) => void
  onGridChange?: (grid: { vertical: boolean; horizontal: boolean }) => void
  /** Adds the "Reset settings" button. */
  onReset?: () => void
  lang?: string
}
/** The drawer behind the settings gear: visible columns and grid lines. */
export function TableSettingsDrawer(props: TableSettingsDrawerProps) {
  const instance = createUniqueId()
  let panel!: HTMLDivElement
  const messages = createMessages(() => props.lang, () => panel)
  const setGrid = (patch: Partial<{ vertical: boolean; horizontal: boolean }>) => props.onGridChange?.({ vertical: props.gridVertical ?? true, horizontal: props.gridHorizontal ?? true, ...patch })
  const setting = (id: string, label: JSX.Element, checked: () => boolean, onChange: (checked: boolean) => void) => <li class="flex items-center justify-between gap-2"><label for={`${instance}-${id}`} class="text-sm font-medium">{label}</label><Switch id={`${instance}-${id}`} size="sm" checked={checked()} onChange={(event) => onChange(event.currentTarget.checked)} /></li>
  return (
    <Drawer open={props.open} onOpenChange={props.onOpenChange} direction="rtl" class="!max-w-96 !ml-auto flex items-stretch">
      <div ref={panel} class="p-4 w-full">
        <div class="flex flex-col h-full bg-surface-300 rounded-lg">
          <div class="flex justify-between px-4 py-3 border-b border-subtle">
            <h3 class="font-medium">{messages.t().tableSettings}</h3>
            <button type="button" class="cursor-pointer" aria-label={messages.t().close} onClick={() => props.onOpenChange(false)}><XIcon size={20} /></button>
          </div>
          <div class="flex-1 min-h-0 overflow-y-auto">
            <div class="p-4 flex flex-col gap-4">
              <div>
                <h4 class="text-sm font-medium text-100 mb-2">{messages.t().columns}</h4>
                <ul class="flex flex-col gap-2"><For each={props.columns.filter((column) => !column.sticky)}>{(column) => setting(`col-${column.key}`, column.label, () => column.visible !== false, () => props.onToggleColumn(column.key))}</For></ul>
              </div>
              <div>
                <h4 class="text-sm font-medium text-100 mb-2">{messages.t().grid}</h4>
                <ul class="flex flex-col gap-2">
                  {setting('grid-vertical', messages.t().gridVertical, () => props.gridVertical ?? true, (vertical) => setGrid({ vertical }))}
                  {setting('grid-horizontal', messages.t().gridHorizontal, () => props.gridHorizontal ?? true, (horizontal) => setGrid({ horizontal }))}
                </ul>
              </div>
            </div>
          </div>
          <Show when={props.onReset}><div class="px-4 py-3 border-t border-subtle"><button type="button" class="w-full text-sm text-center py-2 px-3 rounded-md border border-default hover:border-brand hover:bg-surface-400 transition-colors cursor-pointer" onClick={() => props.onReset?.()}>{messages.t().resetSettings}</button></div></Show>
        </div>
      </div>
    </Drawer>
  )
}

export interface TableContentProps extends TableProps { search?: string; searchPlaceholder?: string; withoutSearch?: boolean; searchClearable?: boolean; filters?: JSX.Element; actions?: JSX.Element; configurable?: boolean; stackedToolbar?: boolean; fullHeight?: boolean; gridVertical?: boolean; gridHorizontal?: boolean; onSearchChange?: (value: string) => void; onOpenSettings?: () => void; onColumnsChange?: (columns: ScaffoldTableColumn[]) => void; onGridChange?: (grid: { vertical: boolean; horizontal: boolean }) => void }
export function TableContent(props: TableContentProps) {
  const [local, tableProps] = splitProps(props, ['search', 'searchPlaceholder', 'withoutSearch', 'searchClearable', 'filters', 'actions', 'configurable', 'stackedToolbar', 'fullHeight', 'gridVertical', 'gridHorizontal', 'onSearchChange', 'onOpenSettings', 'onColumnsChange', 'onGridChange'])
  const [settingsOpen, setSettingsOpen] = createSignal(false)
  const [columns, setColumns] = createSignal([...tableProps.columns])
  createEffect(() => setColumns([...tableProps.columns]))
  const toggleColumn = (key: string) => { const next = columns().map((column) => column.key === key ? { ...column, visible: column.visible === false } : column); setColumns(next); local.onColumnsChange?.(next) }
  const hasToolbarControls = () => !local.withoutSearch || Boolean(local.filters) || Boolean(local.actions)
  const hasHeaderSettingsOverlay = () => Boolean(local.configurable) && !hasToolbarControls()
  const tableColumns = createMemo(() => {
    const current = columns()
    if (!hasHeaderSettingsOverlay()) return current
    const lastVisibleAt = (maxPriority?: number) => {
      for (let index = current.length - 1; index >= 0; index--) {
        const col = current[index]
        if (!col || col.visible === false) continue
        if (maxPriority !== undefined && (col.priority ?? 0) >= maxPriority) continue
        return index
      }
      return -1
    }
    const lastSm = lastVisibleAt(2)
    const lastMd = lastVisibleAt(3)
    const lastLg = lastVisibleAt()
    return current.map((column, index) => {
      const sm = index === lastSm
      const md = index === lastMd
      const lg = index === lastLg
      let clearance: string | undefined
      if (sm && md && lg) clearance = 'pr-11'
      else if (sm && md) clearance = 'max-lg:pr-11'
      else if (md && lg) clearance = 'md:pr-11'
      else if (sm) clearance = 'max-md:pr-11'
      else if (md) clearance = 'md:max-lg:pr-11'
      else if (lg) clearance = 'lg:pr-11'
      return clearance ? { ...column, headerClass: classes(column.headerClass, clearance) } : column
    })
  })
  const openSettings = () => { setSettingsOpen(true); local.onOpenSettings?.() }
  return <div class={classes('bg-surface-600 border border-subtle rounded-lg', local.fullHeight && 'flex flex-col h-full min-h-0 overflow-hidden')}><Show when={hasToolbarControls()}><div data-table-toolbar class={classes('p-4 flex gap-3', local.stackedToolbar ? 'flex-col' : 'flex-col md:flex-row items-center', local.fullHeight && 'shrink-0')}><Show when={!local.withoutSearch}><div class={classes('flex items-center gap-3', !local.stackedToolbar && 'flex-1')}><div class="flex-1 min-w-0"><Input name="Search" value={local.search ?? ''} placeholder={local.searchPlaceholder ?? 'Search'} addonLeft={<MagnifyingGlassIcon size={20} />} addonRight={local.searchClearable ? <SearchClearButton visible={Boolean(local.search)} onClear={() => local.onSearchChange?.('')} /> : undefined} onInput={(event) => local.onSearchChange?.(event.currentTarget.value)} /></div>{local.stackedToolbar && local.configurable && <TableSettingsTrigger onClick={openSettings} />}</div></Show><Show when={local.stackedToolbar && local.withoutSearch} fallback={<>{local.filters && <div class="hidden md:flex gap-3 h-full">{local.filters}</div>}{local.actions && <div class="hidden md:flex gap-3 ml-auto h-full">{local.actions}</div>}{!local.stackedToolbar && local.configurable && <TableSettingsTrigger onClick={openSettings} />}</>}><div class="flex items-center gap-3">{local.filters && <div class="hidden md:flex gap-3 flex-1 min-w-0">{local.filters}</div>}{local.actions && <div class="hidden md:flex gap-3 ml-auto">{local.actions}</div>}{local.configurable && <TableSettingsTrigger onClick={openSettings} />}</div></Show></div></Show><div class={classes('relative', local.fullHeight ? 'flex-1 min-h-0' : 'overflow-x-auto')}>{hasHeaderSettingsOverlay() && <div data-header-table-settings class="absolute top-1.5 right-2 z-20"><TableSettingsTrigger class="!h-7 !w-7 !p-0 !min-w-0 justify-center" onClick={openSettings} /></div>}<Table {...tableProps} columns={tableColumns()} /></div><Show when={local.configurable}><TableSettingsDrawer open={settingsOpen()} onOpenChange={setSettingsOpen} columns={columns()} gridVertical={local.gridVertical} gridHorizontal={local.gridHorizontal} onToggleColumn={toggleColumn} onGridChange={local.onGridChange} /></Show></div>
}

export interface TableSectionProps extends TableContentProps { query: ScaffoldTableQuery; sideFilter?: JSX.Element; deferredPanels?: readonly DeferredPanelSpec[]; contentId?: string; onRetryLoadMore?: () => void; onQueryChange?: (query: ScaffoldTableQuery) => void }
export function TableSection(props: TableSectionProps) {
  const [local, contentProps] = splitProps(props, ['query', 'sideFilter', 'deferredPanels', 'contentId', 'onRetryLoadMore', 'onQueryChange', 'fullHeight'])
  const update = (patch: Partial<ScaffoldTableQuery>) => local.onQueryChange?.({ ...local.query, ...patch, page: patch.page ?? 1 })
  return <form class={local.fullHeight ? 'flex-1 min-h-0' : undefined} onSubmit={(event) => event.preventDefault()}><Show when={local.deferredPanels?.length}><DeferredPanels panels={local.deferredPanels!} query={local.query} /></Show><div class={classes('flex gap-5', local.fullHeight && 'h-full')}>{local.sideFilter && <div class="hidden md:block w-64 flex-shrink-0">{local.sideFilter}</div>}<div id={local.contentId} class={classes('flex-1 max-w-full', local.fullHeight && 'h-full min-h-0')}><TableContent {...contentProps} fullHeight={local.fullHeight} query={local.query} search={local.query.search} onSearchChange={(search) => update({ search })} onSort={(sort, order) => update({ sort, order })} onLoadMore={() => contentProps.loadMoreError && local.onRetryLoadMore ? local.onRetryLoadMore() : update({ page: local.query.page + 1 })} /></div></div></form>
}

export interface DeferredPanelSpec { id: string; class?: string; load: (request: { query: Readonly<ScaffoldTableQuery>; signal: AbortSignal }) => Promise<JSX.Element>; skeleton?: JSX.Element }
export function DeferredPanels(props: { panels: readonly DeferredPanelSpec[]; query: ScaffoldTableQuery; class?: string }) { return <div class={classes('flex flex-col gap-3 mb-3', props.class)}><For each={props.panels}>{(panel) => <DeferredPanel panel={panel} query={props.query} />}</For></div> }
function DeferredPanel(props: { panel: DeferredPanelSpec; query: ScaffoldTableQuery }) { const [content, setContent] = createSignal<JSX.Element>(); const [error, setError] = createSignal<unknown>(); createEffect(() => { const query = { ...props.query }; const controller = new AbortController(); setContent(undefined); setError(undefined); void props.panel.load({ query, signal: controller.signal }).then((value) => { if (!controller.signal.aborted) setContent(() => value) }, (cause) => { if (!controller.signal.aborted) setError(cause) }); onCleanup(() => controller.abort()) }); return <div id={props.panel.id} class={props.panel.class} aria-busy={content() === undefined && error() === undefined}>{error() ? <div role="alert">Failed to load panel</div> : content() ?? props.panel.skeleton ?? <DefaultPanelSkeleton />}</div> }
export function DefaultPanelSkeleton() { return <div class="flex flex-wrap gap-3" aria-busy="true" aria-live="polite">{Array.from({ length: 3 }, () => <div class="animate-pulse h-9 w-32 rounded-lg bg-surface-500" />)}</div> }

export function TableSettingsTrigger(props: JSX.ButtonHTMLAttributes<HTMLButtonElement> & Pick<ButtonProps, 'size' | 'fixed'>) {
  const [local, native] = splitProps(props, ['class', 'children', 'size', 'fixed'])
  let button!: HTMLButtonElement
  const messages = createMessages(() => undefined, () => button)
  return <Button {...native} ref={button} type="button" variant="secondary" size={local.size} fixed={local.fixed} class={classes('ml-auto', local.class)} aria-label={native['aria-label'] ?? messages.t().tableSettings} title={native.title ?? messages.t().tableSettings}>{local.children ?? <GearIcon size={20} />}</Button>
}

export interface EmbeddedContentProps extends TableSectionProps { drawer?: JSX.Element }
export function EmbeddedContent(props: EmbeddedContentProps) { const [local, sectionProps] = splitProps(props, ['drawer']); return <><TableSection {...sectionProps} /><div>{local.drawer}</div></> }
export interface ContentProps extends Omit<EmbeddedContentProps, 'title'> { title: JSX.Element; mobileFiltersLabel?: JSX.Element }
export function Content(props: ContentProps) { const [local, embedded] = splitProps(props, ['title', 'mobileFiltersLabel', 'actions']); return <div class="m-6"><div class="flex flex-wrap gap-y-3 justify-between"><h1 class="text-2xl font-medium min-w-0">{local.title}</h1><div class="flex md:hidden flex-wrap justify-end gap-2"><Button variant="secondary">{local.mobileFiltersLabel ?? 'Filters'}</Button>{local.actions}</div></div><div class="mt-5"><EmbeddedContent {...embedded} actions={local.actions} /></div></div> }
export interface PageProps extends ContentProps { pageTitle?: string }
export function Page(props: PageProps) { const [local, content] = splitProps(props, ['pageTitle']); return <main aria-label={local.pageTitle ?? (typeof content.title === 'string' ? content.title : 'Table page')}><Content {...content} /></main> }

export interface ContentHTMXProps extends Omit<TableSectionProps, 'query' | 'result' | 'loading' | 'onQueryChange'> { adapter: ScaffoldTableAdapter; query?: ScaffoldTableQuery; defaultQuery?: Partial<ScaffoldTableQuery>; onQueryChange?: (query: ScaffoldTableQuery) => void; autoLoad?: boolean; errorFallback?: (error: unknown, retry: () => void) => JSX.Element }
export function ContentHTMX(props: ContentHTMXProps) {
  const [local, sectionProps] = splitProps(props, ['adapter', 'query', 'defaultQuery', 'onQueryChange', 'autoLoad', 'errorFallback'])
  const initial: ScaffoldTableQuery = { search: '', page: 1, limit: 25, ...local.defaultQuery }
  const [internalQuery, setInternalQuery] = createSignal(initial)
  const [result, setResult] = createSignal<ScaffoldTableResult>({ rows: [] })
  const [loading, setLoading] = createSignal<'first' | 'more'>()
  const [error, setError] = createSignal<unknown>()
  const [moreError, setMoreError] = createSignal<unknown>()
  let controller: AbortController | undefined
  let revision = 0
  let initialized = false
  const query = () => local.query ?? internalQuery()
  const load = async (next: ScaffoldTableQuery) => {
    const append = next.page > 1
    controller?.abort(); controller = new AbortController(); const current = ++revision; setLoading(append ? 'more' : 'first'); setError(undefined); setMoreError(undefined)
    try { const loaded = await local.adapter.load({ query: next, append, offset: append ? untrack(result).rows.length : 0, signal: controller.signal }); if (current === revision && !controller.signal.aborted) setResult((previous) => append ? { ...loaded, rows: [...previous.rows, ...loaded.rows] } : loaded) }
    // A failed next page keeps the rows already loaded and offers a retry below them.
    catch (cause) { if (current === revision && !controller.signal.aborted) (append && untrack(result).rows.length > 0 ? setMoreError : setError)(() => cause ?? new Error('Loading rows failed')) }
    finally { if (current === revision) setLoading(undefined) }
  }
  const change = (next: ScaffoldTableQuery) => { if (local.query === undefined) setInternalQuery(next); local.onQueryChange?.(next) }
  createEffect(() => {
    const next = { ...query() }
    JSON.stringify(next)
    if (!initialized) { initialized = true; if (!(local.autoLoad ?? true)) return }
    void load(next)
  })
  onCleanup(() => controller?.abort())
  return <Show when={!error()} fallback={local.errorFallback?.(error(), () => void load(query())) ?? <div role="alert"><button type="button" onClick={() => void load(query())}>Retry table</button></div>}><TableSection {...sectionProps} query={query()} result={result()} loading={loading() === 'first'} loadingMore={loading() === 'more'} loadMoreError={moreError()} onRetryLoadMore={() => void load(query())} onQueryChange={change} /></Show>
}
