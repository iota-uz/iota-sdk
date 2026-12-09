import { createEffect, createSignal, createUniqueId, onCleanup, Show, untrack } from 'solid-js'
import { Portal } from 'solid-js/web'
import type { Formula } from '../contract'
import { FormulaMark } from '../icons'
import { useTranslate } from '../runtime'
import { followAnchorLayout, hoverBridgeDelay, useOverlayContainer } from '../panels/overlayContainer'
import { infoTipTailOffset, positionInfoTip } from '../panels/InfoTip'
import { FormulaVariables, FormulaView } from './FormulaView'
import type { FormulaVariableView } from './values'

export interface FormulaTipProps {
  formula: Formula
  /** The figure's name; names the trigger for a reader who cannot see what it sits beside. */
  subject: string
  /** The figure in this calculation, formatted — shown under the formula. */
  value?: string
  variables?: ReadonlyArray<FormulaVariableView>
  /**
   * The panel's own explanation. A figure with a formula shows no separate ⓘ:
   * its note is said here, under the formula, so one control explains it.
   */
  note?: string
  /** Compact form for a metric strip cell (see InfoTip). */
  inline?: boolean
  /**
   * The formula bound to no figure — a table column's header, whose rows each
   * carry their own values. Variables show their name and source only.
   */
  definitionOnly?: boolean
  /** Extra class on the trigger wrapper, for the host's placement. */
  class?: string
}

interface Placement {
  left: number
  top: number
  side: 'above' | 'below'
}

/**
 * The ƒ in a figure's header. Hover or focus previews the formula with the
 * figure's value under it; a click pins the full «How it is calculated» panel
 * with every variable, its value in this slice, its source and the methodology
 * version. Same interaction model as ⓘ, so one muscle memory serves both.
 */
export function FormulaTip(props: FormulaTipProps) {
  const translate = useTranslate()
  const [pinned, setPinned] = createSignal(false)
  const [hovered, setHovered] = createSignal(false)
  const [placement, setPlacement] = createSignal<Placement>()
  const [tail, setTail] = createSignal(14)
  const [bubbleRef, setBubbleRef] = createSignal<HTMLElement>()
  let wrapper: HTMLSpanElement | undefined
  let button: HTMLButtonElement | undefined
  let closeTimer: ReturnType<typeof globalThis.setTimeout> | undefined
  const bubbleId = createUniqueId()
  const noteId = createUniqueId()
  const open = () => pinned() || hovered()
  const container = useOverlayContainer(open, () => wrapper, 'lens-info-tip-overlay-root')

  const reposition = () => {
    const anchor = button?.getBoundingClientRect()
    const bubble = bubbleRef()?.getBoundingClientRect()
    if (!anchor || !bubble) return
    const next = positionInfoTip(anchor, bubble, { width: globalThis.innerWidth || 1024, height: globalThis.innerHeight || 768 })
    setPlacement(next)
    setTail(infoTipTailOffset((anchor.left + anchor.right) / 2, next.left, bubble.width))
  }

  createEffect(() => { if (!open()) setPlacement(undefined) })
  createEffect(() => {
    if (container() && bubbleRef()) untrack(reposition)
  })
  // The bubble grows when KaTeX replaces the fallback and when the variable
  // list opens; keep it on screen as it does.
  createEffect(() => {
    if (!container()) return
    followAnchorLayout(reposition, [bubbleRef(), button])
  })
  createEffect(() => {
    if (!open()) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        // Focus first: the trigger's onFocus opens the preview, and the reset
        // below must be the last word.
        button?.focus()
        setPinned(false)
        setHovered(false)
      }
    }
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node
      if (!wrapper?.contains(target) && !bubbleRef()?.contains(target)) setPinned(false)
    }
    document.addEventListener('keydown', onKeyDown)
    document.addEventListener('pointerdown', onPointerDown)
    onCleanup(() => {
      document.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('pointerdown', onPointerDown)
    })
  })

  const cancelClose = () => {
    if (closeTimer !== undefined) globalThis.clearTimeout(closeTimer)
    closeTimer = undefined
  }
  const leaving = (event: MouseEvent, other: HTMLElement | null | undefined) => {
    const next = event.relatedTarget
    if (next instanceof Node && other?.contains(next)) return
    cancelClose()
    closeTimer = globalThis.setTimeout(() => setHovered(false), hoverBridgeDelay)
  }
  onCleanup(cancelClose)

  const label = () => translate('panel.formula.show', 'Show how {name} is calculated', { name: props.subject })
  const version = () => {
    const { version: v, date } = props.formula
    if (!v && !date) return ''
    return translate('panel.formula.version', 'Methodology v{version} · {date}', { version: v ?? '', date: date ?? '' })
      .replace(/\s*·\s*$/, '')
  }

  return (
    <span
      class={`lens-info-tip${props.inline ? ' lens-info-tip-inline' : ''} lens-formula-tip-wrap${props.class ? ` ${props.class}` : ''}`}
      onMouseEnter={() => { cancelClose(); setHovered(true) }}
      onMouseLeave={(event) => leaving(event, bubbleRef())}
      ref={(el) => { wrapper = el }}
    >
      <button
        aria-controls={open() ? bubbleId : undefined}
        aria-describedby={props.note ? noteId : undefined}
        aria-expanded={open()}
        aria-label={label()}
        class={props.inline
          ? `lens-export-button lens-icon-button lens-info-tip-button lens-info-tip-button-inline lens-formula-button${open() ? ' lens-info-tip-button-open' : ''}`
          : `lens-export-button lens-icon-button lens-info-tip-button lens-formula-button${open() ? ' lens-info-tip-button-open' : ''}`}
        data-testid="lens-formula-button"
        onBlur={() => setHovered(false)}
        onClick={() => setPinned((current) => !current)}
        onFocus={() => setHovered(true)}
        ref={(el) => { button = el }}
        type="button"
      >
        <FormulaMark />
      </button>
      {/* The note an ⓘ used to announce: described on the trigger itself, so
          a screen reader hears it on focus without opening the popover. */}
      <Show when={props.note}>
        <span hidden id={noteId}>{props.note}</span>
      </Show>
      <Show when={open() && container()}>
        <Portal mount={container()}>
          <section
            aria-label={translate('panel.formula', 'How it is calculated')}
            class="lens-info-tip-bubble lens-formula-bubble"
            data-detailed={pinned() || undefined}
            data-side={placement()?.side ?? 'below'}
            id={bubbleId}
            onMouseEnter={() => { cancelClose(); setHovered(true) }}
            onMouseLeave={(event) => leaving(event, wrapper)}
            ref={setBubbleRef}
            style={{
              left: `${placement()?.left ?? 0}px`,
              top: `${placement()?.top ?? 0}px`,
              'pointer-events': 'auto',
              visibility: placement() ? 'visible' : 'hidden',
              '--lens-info-tip-tail': `${tail()}px`,
            }}
          >
            <span aria-hidden="true" class="lens-info-tip-tail" />
            <span class="lens-info-tip-body lens-formula-body">
              <strong class="lens-formula-title">{translate('panel.formula', 'How it is calculated')}</strong>
              <FormulaView definitionOnly={props.definitionOnly} formula={props.formula} variables={props.variables} />
              <Show when={props.value && !props.definitionOnly}>
                <p class="lens-formula-value-line" data-testid="lens-formula-value">
                  <span>{props.subject}</span> = <strong>{props.value}</strong>
                </p>
              </Show>
              <Show when={props.note}>
                <p class="lens-formula-note" data-testid="lens-formula-note">{props.note}</p>
              </Show>
              <Show when={props.definitionOnly}>
                <p class="lens-formula-hint" data-testid="lens-formula-per-row">
                  {translate('panel.formula.perRow', "Each row's ƒ shows the values behind that row")}
                </p>
              </Show>
              <Show when={!pinned() && (props.variables?.length ?? 0) > 0}>
                <p class="lens-formula-hint" data-testid="lens-formula-hint">
                  {translate('panel.formula.more', 'Click ƒ to see the variables and their sources')}
                </p>
              </Show>
              <Show when={pinned()}>
                <FormulaVariables definitionOnly={props.definitionOnly} variables={props.variables ?? []} />
                <Show when={version()}><p class="lens-formula-version">{version()}</p></Show>
              </Show>
            </span>
          </section>
        </Portal>
      </Show>
    </span>
  )
}
