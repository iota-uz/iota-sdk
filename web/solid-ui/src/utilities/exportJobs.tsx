import { createEffect, createSignal, onCleanup, Show } from 'solid-js'
import { Loader } from '../data/Loader'
import { classes } from '../internal/classes'
import { CheckCircleIcon, DownloadSimpleIcon, WarningCircleIcon, XIcon } from '../internal/icons'
import type { RegisterMessages } from '../internal/messages'

const POLL_MS = 3000

/** A background export as the user sees it; the JSON of `export.Job` in Go. */
export interface ExportJob {
  id: string
  fileName: string
  status: 'pending' | 'running' | 'ready' | 'failed'
  createdAt?: string
  rows?: number
  error?: string
  statusUrl: string
  downloadUrl?: string
}

const inProgress = (job: ExportJob) => job.status === 'pending' || job.status === 'running'

export interface ExportJobCardProps {
  job: ExportJob
  messages: RegisterMessages
  lang: string
  /** The card in the corner: it can be dismissed and downloads the file itself. */
  floating?: boolean
  onDismiss?: () => void
}

/** One background export; it asks for the status until the file is ready. */
export function ExportJobCard(props: ExportJobCardProps) {
  const [job, setJob] = createSignal(props.job)
  let link: HTMLAnchorElement | undefined
  let started = false
  createEffect(() => setJob(props.job))
  createEffect(() => {
    const current = job()
    if (!inProgress(current)) {
      if (current.status === 'ready' && props.floating && !started) { started = true; link?.click() }
      return
    }
    const request = new AbortController()
    const timer = setTimeout(() => {
      fetch(current.statusUrl, { credentials: 'same-origin', headers: { Accept: 'application/json' }, signal: request.signal })
        .then(async (response) => {
          if (!response.ok) throw new Error(`export status failed: ${response.status}`)
          return await response.json() as ExportJob
        })
        // A lost poll is asked again: a new object restarts this effect.
        .catch(() => ({ ...current }))
        .then((next) => { if (!request.signal.aborted) setJob(next) })
    }, POLL_MS)
    onCleanup(() => { clearTimeout(timer); request.abort() })
  })
  return (
    <div class={classes('flex flex-col gap-1 rounded-lg border border-secondary px-3 py-2 text-sm', props.floating && 'bg-surface-300 shadow-lg')} role={props.floating ? 'status' : 'group'} data-export-job={job().id} data-status={job().status}>
      <div class="flex items-center gap-2">
        <Show when={inProgress(job())} fallback={job().status === 'ready' ? <CheckCircleIcon size={18} class="shrink-0 text-green-600" /> : <WarningCircleIcon size={18} class="shrink-0 text-red-500" />}>
          <Loader role="presentation" spinnerClass="!w-4 !h-4" label={props.messages.loading} />
        </Show>
        <span class="min-w-0 flex-1 truncate" title={job().fileName}>{job().fileName}</span>
        <Show when={props.floating}>
          <button type="button" class="shrink-0 cursor-pointer text-200 hover:text-100" aria-label={props.messages.close} onClick={() => props.onDismiss?.()}><XIcon size={16} /></button>
        </Show>
      </div>
      <div class="flex items-center justify-between gap-2 text-xs text-200">
        <span>{job().createdAt}</span>
        {job().status === 'pending' && <span>{props.messages.jobPending}</span>}
        {job().status === 'running' && <span>{props.messages.jobRunning}</span>}
        {job().status === 'ready' && job().rows !== undefined && <span class="tabular-nums">{props.messages.jobRows} {formatCount(job().rows!, props.lang)}</span>}
        {job().status === 'failed' && <span class="text-red-500">{props.messages.jobFailed}</span>}
      </div>
      <Show when={job().status === 'failed' && job().error}><p class="text-xs text-red-500">{job().error}</p></Show>
      <Show when={props.floating && inProgress(job())}><p class="text-xs text-200">{props.messages.jobHint}</p></Show>
      <Show when={job().status === 'ready' && job().downloadUrl}>
        <a ref={link} href={job().downloadUrl} download={job().fileName} class="btn btn-secondary btn-sm btn-with-icon mt-1 flex items-center justify-center gap-2"><DownloadSimpleIcon size={16} />{props.messages.jobDownload}</a>
      </Show>
    </div>
  )
}

export const formatCount = (count: number, lang: string) => new Intl.NumberFormat(lang).format(count)
