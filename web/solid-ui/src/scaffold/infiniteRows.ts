import { batch, createEffect, createSignal, on, onCleanup, untrack } from 'solid-js'
import type { ScaffoldTableAdapter, ScaffoldTableQuery, ScaffoldTableResult } from './TableWorkflow'

export interface InfiniteRowsOptions {
  adapter: ScaffoldTableAdapter
  /** Search, filters and sort. A change loads the first page again; `page` is ignored. */
  query: () => ScaffoldTableQuery
  /** A first page the host already has; nothing is loaded until the query changes. */
  initialResult?: ScaffoldTableResult
}

export interface InfiniteRows {
  result: () => ScaffoldTableResult
  /** The first page is loading; earlier rows stay visible meanwhile. */
  loading: () => boolean
  loadingMore: () => boolean
  error: () => unknown
  loadMoreError: () => unknown
  loadMore: () => void
  /** Loads the first page again, keeping the query. */
  reload: () => void
}

/**
 * Rows that load as the user scrolls. Every request carries the current
 * search, filters and sort; a changed query aborts the request in flight, and
 * a failed next page keeps the loaded rows until `loadMore` succeeds.
 */
export function createInfiniteRows(options: InfiniteRowsOptions): InfiniteRows {
  const [result, setResult] = createSignal<ScaffoldTableResult>(options.initialResult ?? { rows: [] })
  const [phase, setPhase] = createSignal<'idle' | 'first' | 'more'>('idle')
  const [error, setError] = createSignal<unknown>()
  const [loadMoreError, setLoadMoreError] = createSignal<unknown>()
  let page = 1
  // Rows the adapter returned, repeated ones included: the offset of the next page.
  let received = options.initialResult?.rows.length ?? 0
  let request: AbortController | undefined

  const load = async (next: number) => {
    request?.abort()
    const controller = new AbortController()
    request = controller
    const append = next > 1
    const current = untrack(() => ({ ...options.query(), page: next }))
    batch(() => {
      setPhase(append ? 'more' : 'first')
      setError(undefined)
      setLoadMoreError(undefined)
    })
    try {
      const offset = append ? received : 0
      const loaded = await options.adapter.load({ query: current, append, offset, signal: controller.signal })
      if (controller.signal.aborted) return
      page = next
      received = offset + loaded.rows.length
      batch(() => {
        setResult((previous) => {
          if (!append) return loaded
          // A record added meanwhile shifts the pages, so a row may come twice.
          const known = new Set(previous.rows.map((row) => row.key))
          return { ...previous, ...loaded, rows: [...previous.rows, ...loaded.rows.filter((row) => !known.has(row.key))] }
        })
        setPhase('idle')
      })
    } catch (cause) {
      if (controller.signal.aborted) return
      const failure = cause ?? new Error('Loading rows failed')
      batch(() => {
        if (append) setLoadMoreError(() => failure)
        else setError(() => failure)
        setPhase('idle')
      })
    }
  }

  const queryKey = () => JSON.stringify({ ...options.query(), page: undefined })
  // The first page the host has belongs to the query it was created with.
  let initialKey = options.initialResult === undefined ? undefined : untrack(queryKey)
  createEffect(on(queryKey, (key) => {
    const loaded = key === initialKey
    initialKey = undefined
    if (!loaded) void load(1)
  }))
  onCleanup(() => request?.abort())

  return {
    result,
    loading: () => phase() === 'first',
    loadingMore: () => phase() === 'more',
    error,
    loadMoreError,
    loadMore: () => { if (untrack(phase) === 'idle' && untrack(error) === undefined && untrack(result).hasMore) void load(page + 1) },
    reload: () => void load(1),
  }
}
