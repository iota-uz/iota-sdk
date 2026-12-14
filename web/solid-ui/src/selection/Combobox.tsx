import { children, createEffect, createMemo, createSignal, createUniqueId, For, onCleanup, onMount, Show, splitProps, type JSX } from 'solid-js'
import { hasFieldSlot } from '../forms/Field'
import { classes } from '../internal/classes'
import { callHandler } from '../internal/events'
import { CaretDownIcon, CheckIcon } from '../internal/icons'
import { createFloatingPlacement, floatingPlacementClasses } from '../internal/floating'
import { HelpHint } from '../utilities/Help'

export interface ComboboxOption {
  value: string
  label: string
  disabled?: boolean
  count?: number
  groupHeader?: boolean
}

export interface ComboboxLabels {
  notFound: string
  loading: string
  remove: (label: string) => string
  create: (query: string) => string
}

export interface ComboboxProps extends Omit<JSX.HTMLAttributes<HTMLDivElement>, 'onChange'> {
  options?: readonly ComboboxOption[]
  value?: string | readonly string[]
  defaultValue?: string | readonly string[]
  onValueChange?: (value: string | string[]) => void
  onCreate?: (query: string) => void
  loadOptions?: (query: string, signal: AbortSignal) => Promise<readonly ComboboxOption[]>
  endpoint?: string
  multiple?: boolean
  searchable?: boolean
  canCreateNew?: boolean
  placeholder?: string
  label?: JSX.Element
  description?: JSX.Element
  helpLabel?: string
  hint?: JSX.Element
  error?: JSX.Element
  open?: boolean
  onOpenChange?: (open: boolean) => void
  name?: string
  form?: string
  required?: boolean
  disabled?: boolean
  readOnly?: boolean
  listClass?: string
  labels?: Partial<ComboboxLabels>
}

const defaultLabels: ComboboxLabels = {
  notFound: 'No results found.',
  loading: 'Loading…',
  remove: (label) => `Remove ${label}`,
  create: (query) => `Create “${query}”`,
}

function normalizeValue(value: string | readonly string[] | undefined, multiple: boolean): string[] {
  if (typeof value === 'string') return value ? [value] : []
  if (value) return multiple ? [...value] : value.slice(0, 1)
  return []
}

export function Combobox(props: ComboboxProps) {
  const generatedID = createUniqueId()
  const [local, native] = splitProps(props, [
    'options', 'value', 'defaultValue', 'onValueChange', 'onCreate', 'loadOptions', 'endpoint', 'multiple', 'searchable',
    'canCreateNew', 'placeholder', 'label', 'description', 'helpLabel', 'hint', 'error', 'open', 'onOpenChange',
    'name', 'form', 'required', 'disabled', 'readOnly', 'listClass', 'labels', 'class', 'ref', 'onFocusOut',
  ])
  const [internalValue, setInternalValue] = createSignal(normalizeValue(local.defaultValue, Boolean(local.multiple)))
  const [query, setQuery] = createSignal('')
  const [internalOpen, setInternalOpen] = createSignal(false)
  const [activeIndex, setActiveIndex] = createSignal(-1)
  const [remoteOptions, setRemoteOptions] = createSignal<readonly ComboboxOption[] | undefined>()
  const [loading, setLoading] = createSignal(false)
  let root!: HTMLDivElement
  let input!: HTMLInputElement
  let control!: HTMLDivElement
  let list!: HTMLUListElement
  let debounceTimer: ReturnType<typeof setTimeout> | undefined
  let request: AbortController | undefined
  let suppressFocusOpen = false
  const id = () => native.id ?? generatedID
  const listID = () => `${id()}-listbox`
  const hintID = () => `${id()}-hint`
  const errorID = () => `${id()}-error`
  const resolvedHint = children(() => local.hint)
  const hasHint = () => hasFieldSlot(resolvedHint())
  const open = () => local.open ?? internalOpen()
  const setOpen = (next: boolean | ((previous: boolean) => boolean)) => {
    const previous = open()
    const resolved = typeof next === 'function' ? next(previous) : next
    if (local.open === undefined) setInternalOpen(resolved)
    if (resolved !== previous || local.open !== undefined) local.onOpenChange?.(resolved)
  }
  const focusInputWithoutOpen = () => {
    if (!input || !input.isConnected) return
    if (document.activeElement === input) return
    suppressFocusOpen = true
    try {
      input.focus()
    } finally {
      suppressFocusOpen = false
    }
  }
  const labels = () => ({ ...defaultLabels, ...local.labels })
  const selected = createMemo(() => normalizeValue(local.value === undefined ? internalValue() : local.value, Boolean(local.multiple)))
  const sourceOptions = () => remoteOptions() ?? local.options ?? []
  const formOptions = createMemo<ComboboxOption[]>(() => {
    const options = sourceOptions().filter((option) => !option.groupHeader)
    const known = new Set(options.map((option) => option.value))
    return [
      ...options,
      ...selected().filter((value) => !known.has(value)).map((value): ComboboxOption => ({ value, label: value })),
    ]
  })
  const visibleOptions = createMemo(() => {
    if (local.loadOptions || local.endpoint) return sourceOptions()
    const needle = query().trim().toLocaleLowerCase()
    if (!needle) return sourceOptions()
    return sourceOptions().filter((item) => item.groupHeader || item.label.toLocaleLowerCase().includes(needle))
  })
  const selectedOptions = createMemo(() => selected().map((value) => sourceOptions().find((item) => item.value === value) ?? { value, label: value }))
  const inactive = () => Boolean(local.disabled || local.readOnly)
  const floating = createFloatingPlacement(open, () => control, () => list)

  const update = (values: string[]) => {
    if (local.value === undefined) setInternalValue(values)
    local.onValueChange?.(local.multiple ? values : (values[0] ?? ''))
  }
  const select = (option: ComboboxOption) => {
    if (option.disabled || option.groupHeader || inactive()) return
    if (local.multiple) {
      update(selected().includes(option.value) ? selected().filter((value) => value !== option.value) : [...selected(), option.value])
      setQuery('')
      input.focus()
    } else {
      update([option.value])
      setQuery('')
      setOpen(false)
      focusInputWithoutOpen()
    }
  }
  const createFromQuery = () => {
    const trimmed = query().trim()
    if (!trimmed || inactive()) return
    local.onCreate?.(trimmed)
    setQuery('')
    if (!local.multiple) {
      setOpen(false)
      focusInputWithoutOpen()
    }
  }
  const remove = (value: string) => update(selected().filter((item) => item !== value))
  const selectableIndices = () => visibleOptions().map((item, index) => !item.disabled && !item.groupHeader ? index : -1).filter((index) => index >= 0)
  const move = (delta: number) => {
    const indices = selectableIndices()
    if (!indices.length) return
    const position = indices.indexOf(activeIndex())
    setActiveIndex(indices[(position + delta + indices.length) % indices.length]!)
  }
  const fetchOptions = async (nextQuery: string) => {
    request?.abort()
    const controller = new AbortController()
    request = controller
    setLoading(true)
    try {
      const result = local.loadOptions
        ? await local.loadOptions(nextQuery, controller.signal)
        : await fetch(`${local.endpoint}${local.endpoint!.includes('?') ? '&' : '?'}q=${encodeURIComponent(nextQuery)}`, { signal: controller.signal }).then((response) => {
          if (!response.ok) throw new Error(`Combobox request failed: ${response.status}`)
          return response.json() as Promise<readonly ComboboxOption[]>
        })
      if (!controller.signal.aborted && request === controller) setRemoteOptions(result)
    } catch (error) {
      if (!controller.signal.aborted && request === controller && !(error instanceof DOMException && error.name === 'AbortError')) setRemoteOptions([])
    } finally {
      if (!controller.signal.aborted && request === controller) setLoading(false)
    }
  }
  const search = (value: string) => {
    setQuery(value)
    setOpen(true)
    if (local.loadOptions || local.endpoint) {
      clearTimeout(debounceTimer)
      debounceTimer = setTimeout(() => void fetchOptions(value), 250)
    }
  }
  const keydown: JSX.EventHandler<HTMLInputElement, KeyboardEvent> = (event) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      setOpen(true)
      move(event.key === 'ArrowDown' ? 1 : -1)
    } else if (event.key === 'Enter' && open()) {
      event.preventDefault()
      const option = visibleOptions()[activeIndex()]
      if (option) select(option)
      else if (local.canCreateNew && query().trim()) createFromQuery()
    } else if (event.key === 'Escape' && open()) {
      // Only the list closes: the dialog or drawer around it keeps the Escape for when the list is closed.
      event.preventDefault()
      event.stopPropagation()
      setOpen(false)
    }
  }

  createEffect(() => {
    visibleOptions()
    const first = selectableIndices()[0]
    setActiveIndex(first ?? -1)
  })
  onMount(() => {
    const outside = (event: PointerEvent) => {
      if (!root.contains(event.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    onCleanup(() => document.removeEventListener('pointerdown', outside))
  })
  onCleanup(() => {
    clearTimeout(debounceTimer)
    request?.abort()
  })

  return (
    <div
      {...native}
      ref={(element) => { root = element; if (typeof local.ref === 'function') local.ref(element) }}
      id={id()}
      class={classes('w-full flex flex-col', local.class)}
      data-required={local.required || undefined}
      onFocusOut={(event) => {
        const next = event.relatedTarget as Node | null
        if (!next || !root.contains(next)) {
          if (open()) setOpen(false)
        }
        callHandler(local.onFocusOut, event)
      }}
    >
      <Show when={local.label}>
        <Show
          when={local.description !== undefined && local.description !== ''}
          fallback={<label class="form-control-label mb-2" for={`${id()}-input`}>{local.label}</label>}
        >
          <div class="mb-2 flex items-center gap-1.5">
            <label class="form-control-label mb-0!" for={`${id()}-input`}>{local.label}</label>
            <HelpHint
              data-field-help
              title={local.label}
              description={local.description}
              label={local.helpLabel ?? (typeof local.label === 'string' ? `More information about ${local.label}` : 'More information')}
            />
          </div>
        </Show>
      </Show>
      <select class="hidden" aria-hidden="true" tabindex="-1" multiple={local.multiple} name={local.name} form={local.form} disabled={inactive()} value={local.multiple ? selected() : selected()[0]}>
        <For each={formOptions()}>{(option) => <option value={option.value} selected={selected().includes(option.value)} disabled={option.disabled}>{option.label}</option>}</For>
      </select>
      <div ref={control} class="relative h-full">
        <div class="flex items-center w-full relative form-control flex-wrap gap-1 py-1">
          <ul class="contents">
            <For each={selectedOptions()}>{(item) => (
              <li class="flex min-w-0 items-center gap-1.5 px-1.5 py-1 rounded-md bg-surface-100">
                <span class="block max-w-48 truncate" title={item.label}>{item.label}</span>
                <button class="text-brand-500 cursor-pointer flex-shrink-0" type="button" aria-label={labels().remove(item.label)} disabled={inactive()} onMouseDown={(event) => event.preventDefault()} onClick={() => remove(item.value)}>×</button>
              </li>
            )}</For>
          </ul>
          <input
            ref={input}
            id={`${id()}-input`}
            type="text"
            role="combobox"
            autocomplete="off"
            class={classes('form-control-input outline-none min-w-0', selected().length ? '!w-auto flex-1' : 'w-full')}
            placeholder={selected().length ? '' : local.placeholder}
            value={query()}
            disabled={local.disabled}
            readOnly={local.readOnly || (!local.searchable && !local.loadOptions && !local.endpoint)}
            aria-expanded={open() && !inactive()}
            aria-controls={listID()}
            aria-activedescendant={open() && !inactive() && activeIndex() >= 0 ? `${id()}-option-${activeIndex()}` : undefined}
            aria-autocomplete={local.searchable || local.loadOptions || local.endpoint ? 'list' : 'none'}
            aria-invalid={local.error ? true : undefined}
            aria-describedby={[hasHint() ? hintID() : undefined, local.error ? errorID() : undefined].filter(Boolean).join(' ') || undefined}
            onFocus={() => {
              if (suppressFocusOpen) {
                suppressFocusOpen = false
                return
              }
              if (!inactive()) setOpen(true)
            }}
            onClick={() => !inactive() && setOpen(true)}
            onInput={(event) => search(event.currentTarget.value)}
            onKeyDown={keydown}
          />
          <button
            class={classes('inline-flex duration-200 cursor-pointer ml-auto', open() && 'rotate-180')}
            tabindex="-1"
            type="button"
            aria-label="Toggle options"
            disabled={inactive()}
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => {
              if (inactive()) return
              const nextOpen = !open()
              setOpen(nextOpen)
              if (nextOpen) focusInputWithoutOpen()
            }}
          >
            <CaretDownIcon size={16} />
          </button>
        </div>
        <Show when={open() && !inactive()}>
          <ul
            ref={list}
            id={listID()}
            role="listbox"
            aria-multiselectable={local.multiple || undefined}
            onMouseDown={(event) => event.preventDefault()}
            class={classes('combobox-dropdown absolute z-10 m-0 flex max-h-[min(20rem,calc(100vh-1rem))] w-full max-w-[calc(100vw-1rem)] flex-col gap-0.5 overflow-x-hidden overflow-y-auto rounded-md border border-secondary bg-surface-300 p-1.5 drop-shadow-sm', ...floatingPlacementClasses(floating.placement(), 'mt-1'), local.listClass)}
          >
            <Show when={loading()}><li class="px-4 py-2 text-sm text-200" role="status">{labels().loading}</li></Show>
            <For each={visibleOptions()}>{(item, index) => (
              <li
                id={`${id()}-option-${index()}`}
                role="option"
                aria-selected={selected().includes(item.value)}
                aria-disabled={item.disabled || item.groupHeader || undefined}
                tabindex={item.disabled || item.groupHeader ? -1 : 0}
                class={classes(
                  'combobox-option inline-flex cursor-pointer items-center justify-between gap-6 px-3 py-1.5 min-h-8 text-sm text-100 rounded-md duration-100 hover:bg-surface-400 focus-visible:bg-surface-400 focus-visible:outline-none',
                  activeIndex() === index() && 'bg-surface-400',
                  item.groupHeader ? '!cursor-default !px-3 !pt-2 !pb-1 first:!pt-1 text-[11px] font-semibold uppercase tracking-wide text-200 pointer-events-none hover:bg-transparent' : item.disabled && 'opacity-40 !cursor-not-allowed hover:bg-transparent',
                )}
                onMouseEnter={() => !item.disabled && !item.groupHeader && setActiveIndex(index())}
                onClick={() => select(item)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); select(item) }
                  else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); move(event.key === 'ArrowDown' ? 1 : -1) }
                  else if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); setOpen(false); focusInputWithoutOpen() }
                }}
              >
                <span class="inline-flex min-w-0 items-baseline gap-1.5"><span class="whitespace-nowrap">{item.label}</span><Show when={item.count !== undefined}><span class="text-xs text-200 whitespace-nowrap">({item.count!.toLocaleString()})</span></Show></span>
                <Show when={selected().includes(item.value)}><CheckIcon size={16} /></Show>
              </li>
            )}</For>
            <Show when={!loading() && visibleOptions().length === 0 && local.canCreateNew && query().trim()}>
              <li role="option" tabindex="0" class="cursor-pointer px-4 py-2 text-sm rounded-md duration-100 hover:bg-surface-400 focus-visible:bg-surface-400 focus-visible:outline-none" onClick={() => createFromQuery()}>
                <input type="hidden" name="_SearchQuery" value={query()} />{labels().create(query().trim())}
              </li>
            </Show>
            <Show when={!loading() && visibleOptions().length === 0 && !local.canCreateNew}><li class="px-4 py-2 text-sm text-200">{labels().notFound}</li></Show>
          </ul>
        </Show>
      </div>
      <Show when={hasHint()}>
        <p id={hintID()} class="text-xs text-200 mt-1 leading-4" data-field-hint>{resolvedHint()}</p>
      </Show>
      <Show when={local.error}>
        <small id={errorID()} class="text-xs text-red-500 mt-1" data-testid="field-error" data-field-id={`${id()}-input`} role="alert">{local.error}</small>
      </Show>
    </div>
  )
}
