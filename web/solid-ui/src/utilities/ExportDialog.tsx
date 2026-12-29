import { createSignal, createUniqueId, For, onCleanup, Show, type JSX } from 'solid-js'
import { Loader } from '../data/Loader'
import { Button, type ButtonSize } from '../forms/Button'
import { Checkbox } from '../forms/Checkbox'
import { ClockCounterClockwiseIcon, DownloadSimpleIcon, FileCsvIcon, FileDocIcon, FileXlsIcon, XIcon } from '../internal/icons'
import { createMessages } from '../internal/messages'
import { Dialog } from '../overlays/Dialog'
import { collectExportParams, saveExportFile, type ExportFile, type ExportFormat } from './ExportDropdown'
import { ExportJobCard, formatCount, type ExportJob } from './exportJobs'

export type { ExportJob } from './exportJobs'

/** Query parameters of the chosen columns; `export.SelectedColumns` reads them in Go. */
export const EXPORT_COLUMNS_PARAM = 'ExportColumns'
export const EXPORT_COLUMNS_MODE_PARAM = 'ExportColumnsMode'

export interface ExportColumn {
  key: string
  label: JSX.Element
  /** Leaves the column unchecked until the user picks it. */
  unselected?: boolean
}

export interface ExportDialogRequest {
  format: ExportFormat
  /** The chosen column keys, in the offered order; undefined without a column choice. */
  columns?: string[]
  /** `url` with the filters, the format and the columns. */
  url: string
  params: URLSearchParams
}

export interface ExportDialogProps {
  /** Names the register: the remembered choice belongs to it and the user. */
  id: string
  /** Separates the remembered choices of people who share a browser, e.g. the user id. */
  userKey: string
  /** Offered in this order; the first one is the default. */
  formats: readonly ExportFormat[]
  /** Columns the user may choose; without them the block is not shown. */
  columns?: readonly ExportColumn[]
  /** Answers with the file; with `background` queues an export instead. */
  url: string
  /** POST to `url`, which answers with an ExportJob. */
  background?: boolean
  /** Lists the user's ExportJobs and adds the "My exports" view. */
  jobsURL?: string
  /** Answers `{"count": n}` for the current filters. */
  countURL?: string
  /** The number of rows, for a host that knows it; takes the place of `countURL`. */
  rowCount?: number
  /** The current filters; by default the address, overlaid with `paramsFormID`. */
  params?: () => URLSearchParams
  paramsFormID?: string
  /** Runs the export instead of the built-in request; a returned file is saved. */
  onExport?: (request: ExportDialogRequest) => Promise<ExportFile | void>
  onError?: (error: unknown) => void
  /** "Export" in the user's language by default. */
  label?: string
  size?: ButtonSize
  disabled?: boolean
  class?: string
  testID?: string
  lang?: string
}

interface Choice { format: ExportFormat; columns: string[] }

const choiceKey = (props: ExportDialogProps) => `iota-export-${props.userKey || 'anonymous'}-${props.id}`

// Same keys and shape as exportChoice in alpine.js.
function loadChoice(props: ExportDialogProps): Choice {
  const columns = props.columns ?? []
  const choice: Choice = { format: props.formats[0]!, columns: columns.filter((column) => !column.unselected).map((column) => column.key) }
  try {
    const saved = JSON.parse(window.localStorage.getItem(choiceKey(props)) ?? 'null') as { format?: ExportFormat; columns?: string[]; known?: string[] } | null
    if (!saved) return choice
    if (saved.format && props.formats.includes(saved.format)) choice.format = saved.format
    if (Array.isArray(saved.columns) && Array.isArray(saved.known)) {
      // A column added to the register after the choice was saved keeps its default.
      choice.columns = columns.filter(({ key, unselected }) => saved.known!.includes(key) ? saved.columns!.includes(key) : !unselected).map((column) => column.key)
    }
  } catch (error) {
    console.warn('Failed to read the saved export choice:', error)
  }
  return choice
}

function saveChoice(props: ExportDialogProps, choice: Choice): void {
  try {
    window.localStorage.setItem(choiceKey(props), JSON.stringify({ ...choice, known: (props.columns ?? []).map((column) => column.key) }))
  } catch (error) {
    console.warn('Failed to save the export choice:', error)
  }
}

/** The file name of a Content-Disposition header, RFC 5987 form first. */
export function exportFileName(disposition: string | null): string | undefined {
  const encoded = disposition?.match(/filename\*=utf-8''([^;]+)/i)?.[1]?.trim()
  if (!encoded) return (disposition?.match(/filename="([^"]*)"/i) ?? disposition?.match(/filename=([^;]+)/i))?.[1]?.trim() || undefined
  try { return decodeURIComponent(encoded) } catch { return encoded }
}

/** A failure whose text the server wrote for the user. */
class ExportRequestError extends Error {
  constructor(message: string, readonly userMessage?: string) { super(message) }
}

async function send(url: string, init: RequestInit): Promise<Response> {
  const response = await fetch(url, { credentials: 'same-origin', ...init })
  if (response.ok) return response
  const text = response.headers.get('content-type')?.startsWith('text/plain') ? (await response.text()).trim() : ''
  throw new ExportRequestError(`export request failed: ${response.status}`, text.length <= 300 ? text : undefined)
}

function withQuery(url: string, params: URLSearchParams): string {
  const target = new URL(url, window.location.href)
  for (const key of new Set(params.keys())) target.searchParams.delete(key)
  params.forEach((value, key) => target.searchParams.append(key, value))
  return target.origin === window.location.origin ? target.pathname + target.search + target.hash : target.href
}

const formatNames: Record<ExportFormat, string> = { excel: 'Excel', csv: 'CSV', json: 'JSON', txt: 'TXT' }

function FormatIcon(props: { format: ExportFormat }) {
  return props.format === 'excel' ? <FileXlsIcon size={16} /> : props.format === 'csv' ? <FileCsvIcon size={16} /> : <FileDocIcon size={16} />
}

/**
 * The "Export" button of a register and the window it opens, the same as the
 * templ `export.Dialog`: the format, the columns, the number of rows and the
 * user's earlier exports. The format and the columns are remembered per
 * register and user.
 */
export function ExportDialog(props: ExportDialogProps) {
  const instance = createUniqueId()
  const [open, setOpen] = createSignal(false)
  const [view, setView] = createSignal<'export' | 'jobs'>('export')
  const [format, setFormat] = createSignal<ExportFormat>(props.formats[0]!)
  const [selected, setSelected] = createSignal<readonly string[]>([])
  const [busy, setBusy] = createSignal(false)
  const [error, setError] = createSignal<string>()
  const [counted, setCounted] = createSignal<number>()
  const [countFailed, setCountFailed] = createSignal(false)
  const [queued, setQueued] = createSignal<readonly ExportJob[]>([])
  const [jobs, setJobs] = createSignal<readonly ExportJob[]>()
  const [jobsFailed, setJobsFailed] = createSignal(false)
  let root!: HTMLDivElement
  let countRequest: AbortController | undefined
  let jobsRequest: AbortController | undefined
  let alive = true
  const messages = createMessages(() => props.lang, () => root)
  const t = messages.t
  const label = () => props.label ?? t().export
  const columns = () => props.columns ?? []
  const showsCount = () => props.rowCount !== undefined || props.countURL !== undefined
  const count = () => props.rowCount ?? counted()
  const canSubmit = () => !busy() && count() !== 0 && (columns().length === 0 || selected().length > 0)
  onCleanup(() => { alive = false; countRequest?.abort(); jobsRequest?.abort() })

  const filters = () => {
    if (!props.params) return collectExportParams(props.paramsFormID)
    const params = new URLSearchParams(props.params())
    for (const key of ['page', 'limit', 'per_page']) params.delete(key)
    return params
  }

  const loadCount = async () => {
    if (!props.countURL || props.rowCount !== undefined) return
    countRequest?.abort()
    const request = new AbortController()
    countRequest = request
    setCounted(undefined)
    setCountFailed(false)
    try {
      const response = await send(withQuery(props.countURL, filters()), { headers: { Accept: 'application/json' }, signal: request.signal })
      const { count: value } = await response.json() as { count: unknown }
      if (typeof value !== 'number') throw new Error('row count is not a number')
      if (!request.signal.aborted) setCounted(value)
    } catch (cause) {
      if (request.signal.aborted) return
      setCountFailed(true)
      props.onError?.(cause)
    }
  }

  const show = () => {
    if (!busy()) {
      const choice = loadChoice(props)
      setFormat(choice.format)
      setSelected(choice.columns)
      setError(undefined)
    }
    setView('export')
    setOpen(true)
    void loadCount()
  }

  const queue = async (url: string) => {
    const response = await send(url, { method: 'POST', headers: { Accept: 'application/json' } })
    const job = await response.json() as ExportJob
    setQueued((current) => [job, ...current])
  }

  const download = async (url: string, requested: ExportFormat) => {
    const response = await send(url, {})
    // An expired session answers with the sign-in page.
    if (response.headers.get('content-type')?.startsWith('text/html')) throw new Error('export answered with a page instead of a file')
    const blob = await response.blob()
    saveExportFile({ blob, filename: exportFileName(response.headers.get('content-disposition')) ?? `export.${requested === 'excel' ? 'xlsx' : requested}` })
  }

  const submit = async () => {
    if (!canSubmit()) return
    const chosen = columns().filter((column) => selected().includes(column.key)).map((column) => column.key)
    saveChoice(props, { format: format(), columns: chosen })
    setError(undefined)
    setBusy(true)
    // The user may pick another format while the file is being prepared.
    const requested = format()
    try {
      const params = filters()
      params.set('format', requested)
      if (columns().length > 0) {
        params.set(EXPORT_COLUMNS_MODE_PARAM, 'selected')
        params.delete(EXPORT_COLUMNS_PARAM)
        for (const key of chosen) params.append(EXPORT_COLUMNS_PARAM, key)
      }
      const url = withQuery(props.url, params)
      if (props.onExport) {
        const file = await props.onExport({ format: requested, columns: columns().length > 0 ? chosen : undefined, url, params })
        if (file) saveExportFile(file)
      } else if (props.background) await queue(url)
      else await download(url, requested)
      if (alive) setOpen(false)
    } catch (cause) {
      if (!alive) return
      setError((cause instanceof ExportRequestError && cause.userMessage) || t().exportFailed)
      // Closed while the file was being prepared: the error needs the window.
      setView('export')
      setOpen(true)
      props.onError?.(cause)
    } finally {
      if (alive) setBusy(false)
    }
  }

  const showJobs = async () => {
    jobsRequest?.abort()
    const request = new AbortController()
    jobsRequest = request
    setView('jobs')
    setJobs(undefined)
    setJobsFailed(false)
    try {
      const response = await send(props.jobsURL!, { headers: { Accept: 'application/json' }, signal: request.signal })
      const list = await response.json() as ExportJob[]
      if (!request.signal.aborted) setJobs(list)
    } catch (cause) {
      if (request.signal.aborted) return
      setJobsFailed(true)
      props.onError?.(cause)
    }
  }

  const toggle = (key: string, checked: boolean) => setSelected((current) => checked ? [...current, key] : current.filter((item) => item !== key))
  const submitOnEnter = (event: KeyboardEvent) => {
    if (event.key !== 'Enter' || !(event.target instanceof HTMLInputElement)) return
    event.preventDefault()
    void submit()
  }
  // The window may sit inside the host's filter form: its fields stay private.
  const isolate = (event: Event) => event.stopPropagation()

  return (
    <div ref={root} class="shrink-0" data-export-dialog={props.id}>
      <Button type="button" variant="secondary" size={props.size ?? 'sm'} class={props.class} icon={<DownloadSimpleIcon size={18} />} title={label()} aria-haspopup="dialog" disabled={props.disabled} data-testid={props.testID} onClick={show}><span class="max-sm:sr-only">{label()}</span></Button>
      <Dialog open={open()} onOpenChange={setOpen} aria-labelledby={`${instance}-title`} canonicalClass="dialog dialog-rounded dialog-btt mb-0 w-full rounded-b-none shadow-lg md:mb-auto md:rounded-b-lg">
        <div class="flex max-h-[85dvh] flex-col" onInput={isolate} onChange={isolate} onKeyDown={submitOnEnter}>
          <header class="flex shrink-0 items-center justify-between gap-3 border-b border-subtle py-1 pl-4 pr-2">
            <h3 id={`${instance}-title`} class="font-medium" data-dialog-title tabindex="-1">{view() === 'jobs' ? t().exportJobs : label()}</h3>
            <button type="button" class="drawer-close" aria-label={t().close} onClick={() => setOpen(false)}><XIcon size={20} /></button>
          </header>
          <Show when={view() === 'export'} fallback={
            <div class="min-h-40 flex-1 overflow-y-auto p-4">
              <Show when={!jobsFailed()} fallback={
                <div class="flex flex-wrap items-center gap-3 text-sm" role="alert"><span class="text-red-500">{t().exportJobsFailed}</span><Button type="button" variant="secondary" size="sm" onClick={() => void showJobs()}>{t().retry}</Button></div>
              }>
                <Show when={jobs()} fallback={<Loader class="flex justify-center py-6" spinnerClass="!w-6 !h-6" label={t().loading} />}>{(list) => (
                  <div class="flex flex-col gap-2">
                    <For each={list()} fallback={<p class="py-6 text-center text-sm text-200">{t().jobsEmpty}</p>}>{(job) => <ExportJobCard job={job} messages={t()} lang={messages.lang()} />}</For>
                  </div>
                )}</Show>
              </Show>
            </div>
          }>
            <div class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-4">
              <div role="radiogroup" aria-labelledby={`${instance}-format`} class="flex flex-col gap-2">
                <div id={`${instance}-format`} class="text-sm font-medium text-100">{t().exportFormat}</div>
                <div class="flex flex-wrap gap-2">
                  <For each={props.formats}>{(item) => (
                    <label class="relative flex min-h-10 cursor-pointer items-center gap-2 rounded-lg border border-default px-3 py-2 text-sm duration-150 hover:border-brand has-[:checked]:border-brand has-[:checked]:bg-surface-400 has-[:checked]:font-medium has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-brand">
                      <input type="radio" form="" name={`${instance}-format`} value={item} checked={format() === item} class="sr-only" onChange={() => setFormat(item)} />
                      <FormatIcon format={item} />{formatNames[item]}
                    </label>
                  )}</For>
                </div>
              </div>
              <Show when={columns().length > 0}>
                <div role="group" aria-labelledby={`${instance}-columns`} class="flex min-h-0 flex-col gap-2">
                  <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <div id={`${instance}-columns`} class="text-sm font-medium text-100">{t().exportColumns} <span class="font-normal tabular-nums text-200">{selected().length} / {columns().length}</span></div>
                    <div class="ml-auto flex gap-4 text-sm">
                      <TextButton disabled={selected().length === columns().length} onClick={() => setSelected(columns().map((column) => column.key))}>{t().exportSelectAll}</TextButton>
                      <TextButton disabled={selected().length === 0} onClick={() => setSelected([])}>{t().exportClearAll}</TextButton>
                    </div>
                  </div>
                  <div class="grid max-h-60 min-h-24 grid-cols-1 gap-x-4 gap-y-2.5 overflow-y-auto rounded-lg border border-subtle p-3 sm:grid-cols-2">
                    <For each={columns()}>{(column) => <Checkbox form="" class="text-sm" label={column.label} checked={selected().includes(column.key)} onChange={(event) => toggle(column.key, event.currentTarget.checked)} />}</For>
                  </div>
                  <Show when={selected().length === 0}><p class="text-sm text-200">{t().exportNoColumns}</p></Show>
                </div>
              </Show>
              <Show when={showsCount()}>
                <p class="text-sm text-200" aria-live="polite">
                  {countFailed() ? t().exportCountFailed : count() === undefined ? t().exportCounting : count() === 0 ? t().exportNoRows : <>{t().exportRowCount} <span class="font-medium tabular-nums text-100">{formatCount(count()!, messages.lang())}</span></>}
                </p>
              </Show>
              <Show when={error()}><p class="text-sm text-red-500" role="alert">{error()}</p></Show>
            </div>
          </Show>
          <footer class="flex shrink-0 flex-col-reverse gap-3 border-t border-subtle px-4 py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] sm:flex-row sm:items-center sm:justify-end">
            <Show when={view() === 'export'} fallback={<Button type="button" variant="secondary" class="min-h-11 justify-center" onClick={() => setView('export')}>{t().exportBack}</Button>}>
              <Show when={props.jobsURL}><Button type="button" variant="ghost" class="min-h-11 justify-center sm:mr-auto" icon={<ClockCounterClockwiseIcon size={18} />} onClick={() => void showJobs()}>{t().exportJobs}</Button></Show>
              <Button type="button" variant="secondary" class="min-h-11 justify-center" onClick={() => setOpen(false)}>{t().cancel}</Button>
              <Button type="button" class="min-h-11 justify-center" loading={busy()} disabled={!canSubmit()} onClick={() => void submit()}>{t().export}</Button>
            </Show>
          </footer>
        </div>
      </Dialog>
      <div class="fixed bottom-4 right-4 z-50 flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2">
        <Show when={busy() && !open()}>
          <div class="flex items-center gap-3 rounded-lg border border-secondary bg-surface-300 px-4 py-3 text-sm shadow-lg" role="status"><Loader role="presentation" spinnerClass="!w-5 !h-5" label="" /><span>{t().exportPreparing}</span></div>
        </Show>
        <For each={queued()}>{(job) => <ExportJobCard floating job={job} messages={t()} lang={messages.lang()} onDismiss={() => setQueued((current) => current.filter((item) => item !== job))} />}</For>
      </div>
    </div>
  )
}

function TextButton(props: { disabled: boolean; onClick: () => void; children: JSX.Element }) {
  return <button type="button" class="cursor-pointer text-200 underline decoration-dotted underline-offset-4 hover:text-100 disabled:cursor-default disabled:no-underline disabled:opacity-50" disabled={props.disabled} onClick={() => props.onClick()}>{props.children}</button>
}
