import { For, Show, createEffect, createSignal, createUniqueId, on, onCleanup, onMount, type JSX } from 'solid-js'
import { useApp } from './context'
import { Icon } from './Icon'
import { errorText, type RecipientKind } from './model'

type Option = { id: string; label: string; hint?: string }
/** A page of people found and the query that found them: paging and Enter use only the input's own results. */
type Found = { query: string; items: Option[]; more: boolean }

/** The most ids one `automations.recipients` call resolves (the server refuses more). */
const IDS_PER_CALL = 200

/** The label split around the query's first match, the match marked (K5). */
function Highlight(props: { text: string; query: string }): JSX.Element {
  const parts = () => {
    const q = props.query.trim()
    const at = q ? props.text.toLocaleLowerCase().indexOf(q.toLocaleLowerCase()) : -1
    return at < 0 ? { before: props.text, match: '', after: '' } : { before: props.text.slice(0, at), match: props.text.slice(at, at + q.length), after: props.text.slice(at + q.length) }
  }
  return <>{parts().before}<Show when={parts().match}><mark class="bg-transparent font-semibold text-brand">{parts().match}</mark></Show>{parts().after}</>
}

/**
 * A picker of the people, groups or roles a notification goes to (NP3, K5): a search with ↑ ↓, Enter and
 * Esc, a counter and the match marked; people are searched on the server a page at a time, groups and roles
 * are read once and filtered here. What is chosen shows as chips with names, never ids (C1).
 */
export function RecipientPicker(props: {
  kind: RecipientKind
  value: string[]
  onChange(ids: string[]): void
  label: string
  readOnly?: boolean
  /** For a while (a save running): nothing can be chosen or taken off; the search stays in place. */
  disabled?: boolean
  testid?: string
}): JSX.Element {
  const app = useApp()
  const t = app.t
  const id = createUniqueId()
  const [names, setNames] = createSignal<Record<string, string>>({})
  const [missing, setMissing] = createSignal<Set<string>>(new Set())
  // Ids whose name lookup failed (not found is `missing`): they show as such, with a retry.
  const [unresolved, setUnresolved] = createSignal<Set<string>>(new Set())
  const [all, setAll] = createSignal<Option[]>()
  const [found, setFound] = createSignal<Found>({ query: '', items: [], more: false })
  const [query, setQuery] = createSignal('')
  const [open, setOpen] = createSignal(false)
  const [active, setActive] = createSignal(0)
  const [loading, setLoading] = createSignal(false)
  const [failed, setFailed] = createSignal<string>()
  let root: HTMLDivElement | undefined
  let input: HTMLInputElement | undefined
  let seq = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  onCleanup(() => clearTimeout(timer))

  const remember = (items: Option[]) => setNames((cur) => ({ ...cur, ...Object.fromEntries(items.map((o) => [o.id, o.label])) }))
  const users = () => props.kind === 'users'

  /** Groups and roles: read once, filtered here (the counter knows the total). */
  const loadAll = async () => {
    if (all()) return
    const mine = ++seq
    setLoading(true)
    setFailed(undefined)
    try {
      const res = await app.call('automations.recipients', { kind: props.kind, query: '', offset: 0, ids: [] })
      setAll(res.items)
      remember(res.items)
    } catch (e) {
      if (mine === seq) setFailed(errorText(t, e, t('Recipients.Load')))
    } finally {
      if (mine === seq) setLoading(false)
    }
  }
  /** Whether the people listed are the results of what the input holds (not of a query typed over). */
  const fresh = () => !users() || found().query === query()
  /** People: a page of the search; `append` reads the next page of the query that found those listed. */
  const search = async (append = false) => {
    const mine = ++seq
    const before = found()
    const q = append ? before.query : query()
    setLoading(true)
    setFailed(undefined)
    try {
      const res = await app.call('automations.recipients', { kind: 'users', query: q, offset: append ? before.items.length : 0, ids: [] })
      // The answer to an older query never replaces a newer one (S6).
      if (mine !== seq) return
      setFound({ query: q, items: append ? [...before.items, ...res.items] : res.items, more: res.has_more })
      remember(res.items)
      if (!append) setActive(0)
    } catch (e) {
      if (mine === seq) setFailed(errorText(t, e, t('Recipients.Load')))
    } finally {
      if (mine === seq) setLoading(false)
    }
  }
  const options = (): Option[] => {
    if (users()) return found().items
    const q = query().trim().toLocaleLowerCase()
    return (all() ?? []).filter((o) => !q || o.label.toLocaleLowerCase().includes(q))
  }

  // Chips name what is chosen: people by their ids (at most IDS_PER_CALL a call), groups and roles from the
  // whole list. A failed lookup marks its ids so; Retry asks for them again.
  const asking = new Set<string>()
  const lookup = (ids: string[]) => {
    const unknown = ids.filter((v) => !(v in names()) && !missing().has(v) && !asking.has(v))
    if (unknown.length === 0) return
    for (const v of unknown) asking.add(v)
    setUnresolved((cur) => new Set([...cur].filter((v) => !unknown.includes(v))))
    for (let at = 0; at < unknown.length; at += IDS_PER_CALL) {
      const batch = unknown.slice(at, at + IDS_PER_CALL)
      void app.call('automations.recipients', { kind: 'users', query: '', offset: 0, ids: batch })
        .then((res) => {
          remember(res.items)
          const got = new Set(res.items.map((o) => o.id))
          setMissing((cur) => new Set([...cur, ...batch.filter((u) => !got.has(u))]))
        })
        .catch((e) => {
          console.warn('automations: recipient names did not load', e)
          setUnresolved((cur) => new Set([...cur, ...batch]))
        })
        .finally(() => { for (const v of batch) asking.delete(v) })
    }
  }
  createEffect(on(() => props.value.join(','), () => {
    if (!users()) {
      if (props.value.length > 0) void loadAll()
      return
    }
    lookup(props.value.filter((v) => !unresolved().has(v)))
  }))
  const retryNames = () => lookup(props.value.filter((v) => unresolved().has(v)))
  const unresolvedChosen = () => users() && props.value.some((v) => unresolved().has(v) && !(v in names()))
  const nameOf = (v: string) => {
    const known = names()[v]
    if (known) return known
    if (users() && unresolved().has(v)) return t('Recipients.NameFailed')
    const gone = users() ? missing().has(v) : Boolean(all())
    return gone ? t(`Recipients.Unknown.${props.kind}`) : t('Recipients.Resolving')
  }

  // Disabled, the list closes and nothing changes what is chosen.
  createEffect(() => { if (props.disabled) setOpen(false) })
  const show = () => {
    if (props.readOnly || props.disabled) return
    setOpen(true)
    if (users()) { if ((found().items.length === 0 || !fresh()) && !loading()) void search() } else void loadAll()
  }
  const onInput = (value: string) => {
    setQuery(value)
    setOpen(true)
    setActive(0)
    if (!users()) { void loadAll(); return }
    clearTimeout(timer)
    timer = setTimeout(() => void search(), 250)
  }
  const toggle = (o: Option) => {
    if (props.readOnly || props.disabled) return
    remember([o])
    props.onChange(props.value.includes(o.id) ? props.value.filter((v) => v !== o.id) : [...props.value, o.id])
  }
  const onKey = (e: KeyboardEvent) => {
    const list = options()
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      if (!open()) { show(); return }
      if (list.length === 0) return
      setActive((i) => (i + (e.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length)
      // The active option stays in sight within the list; the input keeps the focus.
      document.getElementById(`${id}-o-${active()}`)?.scrollIntoView?.({ block: 'nearest' })
    } else if (e.key === 'Enter' && open()) {
      e.preventDefault()
      // People listed for a query typed over are not what the input asks for: Enter waits for its results.
      if (!fresh()) return
      const o = list[active()]
      if (o) toggle(o)
    } else if (e.key === 'Escape' && open()) {
      // Only the list closes: the dialog around it keeps the Escape for when the list is closed (K3).
      e.preventDefault()
      e.stopPropagation()
      setOpen(false)
    }
  }
  onMount(() => {
    // K4: any press outside closes the list.
    const outside = (e: PointerEvent) => { if (root && !root.contains(e.target as Node)) setOpen(false) }
    document.addEventListener('pointerdown', outside, true)
    onCleanup(() => document.removeEventListener('pointerdown', outside, true))
  })
  const counter = () => {
    const shown = options().length
    if (users()) return found().more ? t('Recipients.CountMore', { shown }) : t('Recipients.Count', { shown })
    return t('Recipients.CountOf', { shown, total: all()?.length ?? 0 })
  }

  return (
    <div ref={root} class="flex min-w-0 flex-col gap-1.5" data-testid={props.testid ?? `picker-${props.kind}`}>
      <label class="text-sm font-medium" for={`${id}-input`}>{props.label}</label>
      <Show when={props.value.length > 0} fallback={<Show when={props.readOnly}><p class="text-sm text-300">{t('Recipients.Nobody')}</p></Show>}>
        <ul class="flex flex-wrap gap-1.5" aria-label={t('Recipients.Chosen', { label: props.label })}>
          <For each={props.value}>
            {(v) => (
              <li class="flex min-h-8 max-w-full items-center gap-1 rounded-md border border-subtle bg-surface-500 pl-2 pr-1 text-sm [@media(pointer:coarse)]:min-h-11" data-testid="chip">
                <span class="truncate" title={nameOf(v)}>{nameOf(v)}</span>
                <Show when={!props.readOnly}>
                  <button
                    type="button" class="iota-press inline-flex size-7 shrink-0 items-center justify-center rounded text-300 hover:text-100"
                    aria-label={t('Recipients.Remove', { name: nameOf(v) })} disabled={props.disabled} onClick={() => props.onChange(props.value.filter((x) => x !== v))}
                  ><Icon name="x" size={14} /></button>
                </Show>
              </li>
            )}
          </For>
        </ul>
      </Show>
      <Show when={unresolvedChosen()}>
        <p role="alert" class="flex flex-wrap items-center gap-2 text-sm" data-testid="picker-names-failed">
          <span>{t('Recipients.NamesFailed')}</span>
          <button type="button" class="text-brand underline" onClick={retryNames}>{t('Common.Retry')}</button>
        </p>
      </Show>
      <Show when={!props.readOnly}>
        <div class="relative">
        <div class="relative flex w-full items-center form-control">
          <div class="flex pl-2.5"><Icon name="search" class="text-300" /></div>
          <input
            ref={input}
            id={`${id}-input`}
            type="text" role="combobox" autocomplete="off"
            class="form-control-input w-full outline-none"
            placeholder={t(`Recipients.Search.${props.kind}`)}
            value={query()}
            disabled={props.disabled}
            aria-expanded={open()}
            aria-controls={`${id}-list`}
            aria-autocomplete="list"
            aria-activedescendant={open() && options().length > 0 ? `${id}-o-${active()}` : undefined}
            onFocus={show}
            onClick={show}
            onInput={(e) => onInput(e.currentTarget.value)}
            onKeyDown={onKey}
            data-testid="picker-search"
          />
        </div>
        {/* Over the content below, not in its flow: closing the list moves nothing under the pointer (K4). */}
        <Show when={open()}>
          <div class="iota-enter absolute inset-x-0 top-full z-20 mt-1 flex flex-col rounded-md border border-subtle bg-surface-300 shadow-lg">
            <p class="flex items-center justify-between gap-2 border-b border-subtle px-3 py-1.5 text-xs text-300 tabular-nums" aria-live="polite" data-testid="picker-count">
              <span>{loading() && options().length === 0 ? t('Common.Loading') : counter()}</span>
            </p>
            <Show when={failed()}>
              <p role="alert" class="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
                <span>{failed()}</span>
                <button type="button" class="text-brand underline" onClick={() => (users() ? void search() : void loadAll())}>{t('Common.Retry')}</button>
              </p>
            </Show>
            <ul id={`${id}-list`} role="listbox" aria-multiselectable="true" aria-label={props.label} class="max-h-56 overflow-y-auto overscroll-contain p-1">
              <For each={options()}>
                {(o, i) => (
                  <li
                    id={`${id}-o-${i()}`} role="option" aria-selected={props.value.includes(o.id)}
                    class="flex min-h-9 cursor-pointer items-center justify-between gap-3 rounded px-2 text-sm [@media(pointer:coarse)]:min-h-11"
                    classList={{ 'bg-surface-400': active() === i() }}
                    onPointerEnter={() => setActive(i())}
                    // The input keeps the focus: the list is driven from it.
                    onPointerDown={(e) => e.preventDefault()}
                    onClick={() => toggle(o)}
                    data-testid="picker-option"
                  >
                    <span class="flex min-w-0 flex-col">
                      <span class="truncate"><Highlight text={o.label} query={query()} /></span>
                      <Show when={o.hint}><span class="truncate text-xs text-300">{o.hint}</span></Show>
                    </span>
                    <Show when={props.value.includes(o.id)}><Icon name="check" class="text-brand" label={t('Recipients.Selected')} /></Show>
                  </li>
                )}
              </For>
              <Show when={!loading() && !failed() && options().length === 0}>
                <li class="px-2 py-2 text-sm text-300" data-testid="picker-empty">{query().trim() ? t('Recipients.NothingFor', { query: query().trim() }) : t(`Recipients.None.${props.kind}`)}</li>
              </Show>
            </ul>
            <Show when={users() && found().more}>
              <button type="button" class="iota-press min-h-9 border-t border-subtle px-3 text-left text-sm text-brand [@media(pointer:coarse)]:min-h-11" disabled={loading() || !fresh()} onPointerDown={(e) => e.preventDefault()} onClick={() => { void search(true); input?.focus() }} data-testid="picker-more">
                {loading() ? t('Common.Loading') : t('Recipients.More')}
              </button>
            </Show>
          </div>
        </Show>
        </div>
      </Show>
    </div>
  )
}
