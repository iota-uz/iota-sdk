import { createEffect, createMemo, createSignal, createUniqueId, For, on, onCleanup, Show, untrack, type JSX } from 'solid-js'
import { renderMath } from '@iota-uz/sdk-math-internal'
import type { Formula } from '../contract'
import { followAnchorLayout } from '../panels/overlayContainer'
import { useTranslate } from '../runtime'
import { copyText } from '../runtime/clipboard'
import type { FormulaMode } from './mode'
import { substituteFormulaValues, type FormulaVariableView } from './values'

export interface FormulaViewProps {
  formula: Formula
  /** Variables with their values in this calculation. Without them the symbols are plain. */
  variables?: ReadonlyArray<FormulaVariableView>
  /** Called once when the formula cannot be shown; the report keeps working. */
  onError?: (error: unknown) => void
  /** Holds the view in its loading state; for stories that show the wait. */
  holdLoading?: boolean
  /**
   * The formula as a definition, bound to no row (a table column's header):
   * symbols name their variable and its source and state no value, rather than
   * reporting every operand as missing.
   */
  definitionOnly?: boolean
  /**
   * `values` typesets the formula with this calculation's numbers in place of
   * the symbols that have one (see substituteFormulaValues). Ignored for a
   * definition, which has no values. Default `symbols`.
   */
  mode?: FormulaMode
  /** The figure the formula produces; closes the substituted line in `values` mode. */
  result?: string
  /**
   * The variable highlighted from outside the formula (its row in the
   * variable list is hovered). Its symbol is marked so the two are read as one.
   */
  activeKey?: string
  /** Reports the variable whose symbol is hovered or focused, and undefined when none is. */
  onActiveKey?: (key: string | undefined) => void
}

/**
 * How long a symbol's tip outlives the pointer. Symbols are small and sit
 * close together: without the grace a pointer crossing the gap between a
 * fraction's numerator and its bar blinks the tip off and on.
 */
const tipHideDelay = 120

/** How long «Copied» stands in the tip after a click on an operand. */
const copiedFor = 1400

/**
 * The smallest a substituted line is scaled to fit its panel. Below it the
 * digits stop being comfortable to read, and the line scrolls instead.
 */
const minFitScale = 0.7

type RenderState = 'loading' | 'ready' | 'error'

interface Hover {
  key: string
  element: HTMLElement
}

interface TipPosition {
  left: number
  top: number
}

/**
 * Reports a formula that could not be typeset. It is an event, not an
 * exception: the panel shows a message and the rest of the report is untouched.
 */
export function reportFormulaError(error: unknown, formula: Formula): void {
  console.error('[lens] formula could not be rendered', { error, version: formula.version })
}

/**
 * A methodology formula in typeset form.
 *
 * KaTeX is fetched on first use as its own chunk; until it arrives the server's
 * MathML stands in, so there is never an empty hole and a page without script
 * still reads. The LaTeX source is never printed or offered for copying — the
 * reader gets the rendered formula and its text alternative.
 *
 * A symbol the author tagged with `\htmlData{var=KEY}{…}` becomes focusable: hover
 * or Tab shows what that variable is and its value in this calculation.
 */
export function FormulaView(props: FormulaViewProps): JSX.Element {
  const translate = useTranslate()
  const [state, setState] = createSignal<RenderState>(props.formula.error ? 'error' : 'loading')
  const [hover, setHover] = createSignal<Hover>()
  const [position, setPosition] = createSignal<TipPosition>()
  // Bumped each time KaTeX's markup replaces the host's children, so the
  // symbol wiring below re-runs for a re-typeset that stays 'ready'.
  const [rendition, setRendition] = createSignal(0)
  const [copied, setCopied] = createSignal<string>()
  const tipId = createUniqueId()
  let host: HTMLDivElement | undefined
  let mathBox: HTMLDivElement | undefined
  let copiedTimer: ReturnType<typeof globalThis.setTimeout> | undefined
  onCleanup(() => { if (copiedTimer !== undefined) globalThis.clearTimeout(copiedTimer) })
  let hideTimer: ReturnType<typeof globalThis.setTimeout> | undefined
  const cancelHide = () => {
    if (hideTimer !== undefined) globalThis.clearTimeout(hideTimer)
    hideTimer = undefined
  }
  onCleanup(cancelHide)

  const substituted = () => props.mode === 'values' && !props.definitionOnly
  const latex = createMemo(() => substituted()
    ? substituteFormulaValues(props.formula.latex, props.variables ?? [], props.result)
    : props.formula.latex)

  const alt = () => props.formula.alt?.trim() || ''
  const variable = (key: string) => props.variables?.find((candidate) => candidate.key === key)
  const valueText = (entry: FormulaVariableView | undefined) => entry?.value ?? missingText(translate, entry)
  // The tip states the operand in full: the formula may show it abbreviated.
  const fullText = (entry: FormulaVariableView | undefined) => entry?.exact ?? valueText(entry)
  const copyable = (entry: FormulaVariableView | undefined) => !props.definitionOnly && (entry?.raw ?? entry?.value) !== undefined
  const copy = (key: string) => {
    const entry = variable(key)
    const text = entry?.raw ?? entry?.value
    if (props.definitionOnly || text === undefined) return
    void copyText(text)
    setCopied(key)
    if (copiedTimer !== undefined) globalThis.clearTimeout(copiedTimer)
    copiedTimer = globalThis.setTimeout(() => setCopied(undefined), copiedFor)
  }

  // A substituted line wider than its panel is scaled down to fit (not below
  // minFitScale) rather than scrolled or wrapped: a formula broken across two
  // lines at an operator, or hidden behind a scrollbar, no longer reads as one
  // equation.
  const fit = () => {
    if (!host || !mathBox) return
    host.style.fontSize = ''
    if (!substituted()) return
    const available = mathBox.clientWidth
    if (available <= 0) return
    // Not every part of the line scales with the font (KaTeX's struts and
    // spacing do not), so one ratio lands a few pixels short: refine twice.
    let scale = 1
    for (let pass = 0; pass < 3 && host.scrollWidth > available && scale > minFitScale; pass++) {
      scale = Math.max(minFitScale, scale * (available / host.scrollWidth) - 0.01)
      host.style.fontSize = `${scale}em`
    }
  }
  const symbolLabel = (key: string, entry: FormulaVariableView | undefined) => {
    const name = entry?.label ?? key
    if (!props.definitionOnly) return `${name}: ${fullText(entry)}`
    return entry?.source ? `${name}: ${entry.source}` : name
  }

  createEffect(() => {
    const formula = props.formula
    const source = latex()
    if (formula.error) {
      setState('error')
      reportFormulaError(new Error('invalid formula markup'), formula)
      props.onError?.(new Error('invalid formula markup'))
      return
    }
    // A re-typeset of a formula already on screen (the symbols/values switch)
    // keeps the current rendering until the new one is ready: dropping back to
    // the loading fallback would flash the symbols between two renderings.
    if (untrack(state) !== 'ready' || props.holdLoading) setState('loading')
    if (props.holdLoading) return
    let cancelled = false
    onCleanup(() => { cancelled = true })
    renderMath(source, { displayMode: true, interactive: true }).then(({ html }) => {
      if (cancelled || !host) return
      host.innerHTML = html
      fit()
      // KaTeX's own faces widen the line once they arrive; measure again then.
      void (globalThis.document as Document & { fonts?: FontFaceSet }).fonts?.ready?.then(() => {
        if (!cancelled) fit()
      })
      setHover(undefined)
      setRendition((count) => count + 1)
      setState('ready')
    }, (error: unknown) => {
      if (cancelled) return
      setState('error')
      reportFormulaError(error, formula)
      props.onError?.(error)
    })
  })

  // Wire the tagged symbols once KaTeX has painted them, and again when the
  // variables (and so their values) change under the same markup.
  createEffect(() => {
    if (state() !== 'ready' || !host) return
    void rendition()
    const variables = props.variables ?? []
    const known = new Set(variables.map((entry) => entry.key))
    const cleanups: Array<() => void> = []
    host.querySelectorAll<HTMLElement>('[data-var]').forEach((element) => {
      const key = element.dataset.var ?? ''
      if (!known.has(key)) return
      const entry = variable(key)
      element.tabIndex = 0
      element.classList.add('lens-formula-var')
      element.setAttribute('role', 'button')
      element.setAttribute('aria-label', symbolLabel(key, entry))
      element.setAttribute('aria-describedby', tipId)
      element.toggleAttribute('data-copyable', copyable(entry))
      const show = () => {
        cancelHide()
        setHover({ key, element })
        props.onActiveKey?.(key)
      }
      const hideNow = () => {
        cancelHide()
        setHover((current) => current?.key === key ? undefined : current)
        props.onActiveKey?.(undefined)
      }
      const hide = () => {
        cancelHide()
        hideTimer = globalThis.setTimeout(hideNow, tipHideDelay)
      }
      const onKey = (event: KeyboardEvent) => {
        if (event.key === 'Escape') hideNow()
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault()
          copy(key)
        }
      }
      const onClick = (event: MouseEvent) => {
        // The operand sits inside a popover that a click elsewhere closes, and
        // possibly inside a clickable row; copying is all this click does.
        event.preventDefault()
        event.stopPropagation()
        show()
        copy(key)
      }
      element.addEventListener('click', onClick)
      element.addEventListener('mouseenter', show)
      element.addEventListener('focus', show)
      element.addEventListener('mouseleave', hide)
      element.addEventListener('blur', hideNow)
      element.addEventListener('keydown', onKey)
      cleanups.push(() => {
        element.removeEventListener('mouseenter', show)
        element.removeEventListener('focus', show)
        element.removeEventListener('mouseleave', hide)
        element.removeEventListener('blur', hideNow)
        element.removeEventListener('keydown', onKey)
        element.removeEventListener('click', onClick)
      })
    })
    onCleanup(() => cleanups.forEach((cleanup) => cleanup()))
  })

  // A variable list row under the pointer marks its symbol in the formula.
  createEffect(() => {
    if (state() !== 'ready' || !host) return
    void rendition()
    const active = props.activeKey
    host.querySelectorAll<HTMLElement>('.lens-formula-var').forEach((element) => {
      element.classList.toggle('lens-formula-var-active', active !== undefined && element.dataset.var === active)
    })
  })

  // The tip is fixed to the viewport, so it is measured from its symbol while
  // it is shown, not once on focus: the symbol moves when KaTeX's own faces
  // replace the fallback glyphs, when the formula reflows and on scroll.
  createEffect(on(() => hover()?.element, (element) => {
    if (!element) {
      setPosition(undefined)
      return
    }
    const measure = () => {
      const rect = element.getBoundingClientRect()
      const left = rect.left + rect.width / 2
      const top = rect.bottom
      setPosition((current) => current?.left === left && current.top === top ? current : { left, top })
    }
    measure()
    followAnchorLayout(measure, [host, element])
  }))

  const active = () => {
    const current = hover()
    const at = position()
    return current && at ? { key: current.key, ...at, entry: variable(current.key) } : undefined
  }

  return (
    <div class="lens-formula" data-mode={substituted() ? 'values' : 'symbols'} data-state={state()}>
      <Show when={state() === 'error'}>
        <p class="lens-formula-error" role="alert">
          {translate('panel.formula.error', 'The formula could not be displayed.')}
        </p>
      </Show>
      {/* The typeset formula. The wrapper carries the text alternative; KaTeX's
          own hidden MathML twin is not announced a second time. */}
      <div
        aria-label={alt() || undefined}
        class="lens-formula-math"
        hidden={state() === 'error'}
        ref={(el) => { mathBox = el }}
        role="math"
      >
        {/* KaTeX owns this node's children; Solid never renders into it. */}
        <div class="lens-formula-typeset" ref={(el) => { host = el }} />
        {/* Fallback while KaTeX loads: the server-rendered MathML. */}
        <Show when={state() === 'loading'}>
          <Show
            fallback={<span aria-hidden="true" class="lens-shimmer lens-formula-shimmer" />}
            when={props.formula.markup}
          >
            <div class="lens-formula-fallback" innerHTML={props.formula.markup} />
          </Show>
        </Show>
      </div>
      <Show when={active()}>
        {(current) => (
          <div
            class="lens-formula-tip"
            id={tipId}
            role="tooltip"
            style={{ left: `${current().left}px`, top: `${current().top + 6}px` }}
          >
            <span class="lens-formula-tip-label">{current().entry?.label ?? current().key}</span>
            <Show when={!props.definitionOnly}>
              <span class="lens-formula-tip-value" data-missing={current().entry?.value === undefined || undefined}>{fullText(current().entry)}</span>
            </Show>
            <Show when={current().entry?.source}>
              <span class="lens-formula-tip-source">{current().entry?.source}</span>
            </Show>
            <Show when={copyable(current().entry)}>
              <span class="lens-formula-tip-hint" data-copied={copied() === current().key || undefined}>
                {copied() === current().key
                  ? translate('panel.formula.copied', 'Copied')
                  : translate('panel.formula.copyHint', 'Click to copy the full value')}
              </span>
            </Show>
          </div>
        )}
      </Show>
    </div>
  )
}

/**
 * What a variable without a value says: the reason when the data gives one
 * («Требуется настройка»), otherwise a plain «no data».
 */
function missingText(translate: ReturnType<typeof useTranslate>, entry: FormulaVariableView | undefined): string {
  switch (entry?.availability) {
    case 'config_required': return translate('availability.config_required', 'Configuration required')
    case 'empty_source': return translate('availability.empty_source', 'No source data')
    case 'unavailable': return translate('availability.unavailable', 'Unavailable')
    default: return translate('panel.formula.noValue', 'no data')
  }
}

/** The variable list of the «How it is calculated» panel. */
export function FormulaVariables(props: {
  variables: ReadonlyArray<FormulaVariableView>
  definitionOnly?: boolean
  /** The variable whose symbol is hovered in the formula; its row is marked. */
  activeKey?: string
  /** Reports the row under the pointer, so the formula can mark its symbol. */
  onActiveKey?: (key: string | undefined) => void
}): JSX.Element {
  const translate = useTranslate()
  return (
    <Show when={props.variables.length > 0}>
      <section class="lens-formula-variables">
        <h4 class="lens-formula-subtitle">{translate('panel.formula.variables', 'Variables')}</h4>
        <dl class="lens-formula-variable-list">
          <For each={props.variables}>
            {(entry) => (
              <div
                class="lens-formula-variable"
                data-active={props.activeKey === entry.key || undefined}
                data-definition={props.definitionOnly || undefined}
                onMouseEnter={() => props.onActiveKey?.(entry.key)}
                onMouseLeave={() => props.onActiveKey?.(undefined)}
              >
                <dt>{entry.label}</dt>
                <Show when={!props.definitionOnly}>
                  <dd class="lens-formula-variable-value" data-missing={entry.value === undefined || undefined}>
                    {entry.exact ?? entry.value ?? missingText(translate, entry)}
                  </dd>
                </Show>
                <Show when={entry.source}>
                  <dd class="lens-formula-variable-source">
                    {translate('panel.formula.source', 'Source')}: {entry.source}
                  </dd>
                </Show>
              </div>
            )}
          </For>
        </dl>
      </section>
    </Show>
  )
}
