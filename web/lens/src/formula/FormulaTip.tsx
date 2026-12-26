import { createEffect, createSignal, createUniqueId, onCleanup, Show, untrack } from 'solid-js'
import { Portal } from 'solid-js/web'
import type { Formula } from '../contract'
import { FormulaMark } from '../icons'
import { useTranslate } from '../runtime'
import { followAnchorLayout, hoverBridgeDelay, useOverlayContainer } from '../panels/overlayContainer'
import { infoTipMaxHeight, infoTipTailOffset, positionInfoTip } from '../panels/InfoTip'
import { FormulaVariables, FormulaView } from './FormulaView'
import { formulaMode, setFormulaMode, type FormulaMode } from './mode'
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
  /** Set above the ƒ: the edge that stays put while the panel grows. */
  bottom?: number
  side: 'above' | 'below'
}

/**
 * The ƒ in a figure's header. Hover, focus or a single click opens the full
 * «How it is calculated» panel at once: the formula, the figure's value, every
 * variable with its value in this slice and its source, and the methodology
 * version — nothing waits behind a second click. A click pins the panel so it
 * outlives the pointer (and is how a touch screen opens it); a second click,
 * Escape or a press outside closes it. A touch never opens it as a hover: a
 * hover that changes the page makes a mobile browser swallow the tap.
 */
export function FormulaTip(props: FormulaTipProps) {
  const translate = useTranslate()
  const [pinned, setPinned] = createSignal(false)
  const [hovered, setHovered] = createSignal(false)
  const [placement, setPlacement] = createSignal<Placement>()
  const [tail, setTail] = createSignal(14)
  const [bubbleRef, setBubbleRef] = createSignal<HTMLElement>()
  // The variable a reader is looking at, from either side: its symbol in the
  // formula or its row in the list. Both are marked, so the two read as one.
  const [activeKey, setActiveKey] = createSignal<string>()
  let wrapper: HTMLSpanElement | undefined
  let button: HTMLButtonElement | undefined
  let closeTimer: ReturnType<typeof globalThis.setTimeout> | undefined
  // Focus returned to the trigger by Escape must not reopen what it closed.
  let suppressFocus = false
  // A pointer that closed the panel (second click, Escape) stays out of hover
  // until it leaves the ƒ, or it would reopen what it just closed.
  let dismissedPointer = false
  let pointerInside = false
  let clearDismissListener: (() => void) | undefined
  const bubbleId = createUniqueId()
  const noteId = createUniqueId()
  const open = () => pinned() || hovered()
  const container = useOverlayContainer(open, () => wrapper, 'lens-info-tip-overlay-root')

  const reposition = () => {
    const anchor = button?.getBoundingClientRect()
    const element = bubbleRef()
    if (!anchor || !element) return
    const viewport = { width: globalThis.innerWidth || 1024, height: globalThis.innerHeight || 768 }
    // The full panel opens on hover, so it must never cover the ƒ: the click
    // that pins it would land on the panel instead. Cap it to the roomier side
    // of the trigger (its body scrolls) before measuring.
    element.style.maxHeight = `${infoTipMaxHeight(anchor, viewport.height)}px`
    const bubble = element.getBoundingClientRect()
    const next = positionInfoTip(anchor, bubble, viewport)
    // Above the ƒ the panel is held by its bottom edge. Held by the top it
    // grew down over the ƒ when the formula was typeset, until the next frame
    // moved it, and swallowed a click that landed in between.
    const hostBottom = container()?.getBoundingClientRect().bottom || viewport.height
    setPlacement(next.side === 'above' ? { ...next, bottom: hostBottom - next.top - bubble.height } : next)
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
  const cancelClose = () => {
    if (closeTimer !== undefined) globalThis.clearTimeout(closeTimer)
    closeTimer = undefined
  }
  const clearDismissedPointer = () => {
    dismissedPointer = false
    clearDismissListener?.()
    clearDismissListener = undefined
  }
  const dismissPointer = () => {
    clearDismissedPointer()
    dismissedPointer = true
    const onMove = (event: PointerEvent) => {
      if (wrapper?.contains(event.target as Node)) return
      clearDismissedPointer()
    }
    document.addEventListener('pointermove', onMove, { passive: true })
    clearDismissListener = () => document.removeEventListener('pointermove', onMove)
  }
  const close = () => {
    cancelClose()
    pointerInside = false
    setPinned(false)
    setHovered(false)
  }
  onCleanup(() => {
    cancelClose()
    clearDismissedPointer()
  })

  // A touch has no hover: its emulated enter would open the panel before the
  // click and make the tap a no-op on iOS. Touch opens through the click alone.
  const isTouch = (event: PointerEvent) => event.pointerType === 'touch'
  const preview = () => {
    if (dismissedPointer) return
    cancelClose()
    setHovered(true)
  }
  const leaving = (event: PointerEvent, other: HTMLElement | null | undefined) => {
    if (isTouch(event)) return
    const next = event.relatedTarget
    if (next instanceof Node && other?.contains(next)) return
    pointerInside = false
    cancelClose()
    closeTimer = globalThis.setTimeout(() => {
      if (!pointerInside) setHovered(false)
    }, hoverBridgeDelay)
  }
  const onSurfaceFocusOut = (event: FocusEvent) => {
    const next = event.relatedTarget
    if (next instanceof Node && (wrapper?.contains(next) || bubbleRef()?.contains(next))) return
    if (!pinned() && !pointerInside) setHovered(false)
  }
  const toggle = (event: MouseEvent) => {
    // A ƒ inside a clickable row, card or link explains the figure; it never
    // activates what it sits in.
    event.preventDefault()
    event.stopPropagation()
    if (pinned()) {
      dismissPointer()
      close()
      return
    }
    clearDismissedPointer()
    cancelClose()
    setPinned(true)
    setHovered(true)
  }

  createEffect(() => {
    if (!open()) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      // The popover is the innermost layer: this Escape is its own and must
      // not also close the drawer or dialog the ƒ sits in.
      event.preventDefault()
      event.stopPropagation()
      // A bubble clamped over the ƒ re-exposes it under a still pointer when it
      // unmounts, and the browser re-fires enter; that must not reopen it.
      dismissPointer()
      close()
      if (button && document.activeElement !== button) {
        suppressFocus = true
        button.focus()
        suppressFocus = false
      }
    }
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node
      if (wrapper?.contains(target) || bubbleRef()?.contains(target)) return
      close()
    }
    globalThis.addEventListener('keydown', onKeyDown, true)
    document.addEventListener('pointerdown', onPointerDown)
    onCleanup(() => {
      globalThis.removeEventListener('keydown', onKeyDown, true)
      document.removeEventListener('pointerdown', onPointerDown)
    })
  })

  // The values view only exists when there is something to substitute: a
  // definition (a column header) has no values, and a formula none of whose
  // operands resolved would show the same symbols under a different name.
  const canSubstitute = () => !props.definitionOnly && (props.variables ?? []).some((entry) => entry.value !== undefined)
  const mode = (): FormulaMode => canSubstitute() ? formulaMode() : 'symbols'
  const chooseMode = (next: FormulaMode) => {
    setFormulaMode(next)
    // Choosing how to read the formula is working with the panel: it stays
    // open after the pointer leaves, as a click on the ƒ would keep it.
    setPinned(true)
  }

  const label = () => translate('panel.formula.show', 'Show how {name} is calculated', { name: props.subject })
  return (
    // eslint-disable-next-line jsx-a11y/no-static-element-interactions -- contains the ƒ's own button; this wrapper only keeps its events from reaching the row, card or link it sits in.
    <span
      class={`lens-info-tip${props.inline ? ' lens-info-tip-inline' : ''} lens-formula-tip-wrap${props.class ? ` ${props.class}` : ''}`}
      onClick={(event) => event.stopPropagation()}
      onKeyDown={(event) => {
        if (event.key === 'Enter' || event.key === ' ') event.stopPropagation()
      }}
      onPointerEnter={(event) => {
        if (isTouch(event)) return
        pointerInside = true
        preview()
      }}
      onPointerLeave={(event) => {
        clearDismissedPointer()
        leaving(event, bubbleRef())
      }}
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
        onBlur={onSurfaceFocusOut}
        onClick={toggle}
        onFocus={() => {
          if (suppressFocus) return
          clearDismissedPointer()
          preview()
        }}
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
          {/* eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-noninteractive-element-interactions -- the click handler only keeps a click inside the portaled panel from reaching the ƒ's row through Solid's portal host. */}
          <section
            aria-label={translate('panel.formula', 'How it is calculated')}
            class="lens-info-tip-bubble lens-formula-bubble"
            data-detailed={pinned() || undefined}
            data-side={placement()?.side ?? 'below'}
            id={bubbleId}
            onClick={(event) => event.stopPropagation()}
            onFocusOut={onSurfaceFocusOut}
            onPointerEnter={(event) => {
              if (isTouch(event)) return
              pointerInside = true
              preview()
            }}
            onPointerLeave={(event) => leaving(event, wrapper)}
            ref={setBubbleRef}
            style={{
              left: `${placement()?.left ?? 0}px`,
              top: placement()?.bottom === undefined ? `${placement()?.top ?? 0}px` : 'auto',
              bottom: placement()?.bottom === undefined ? 'auto' : `${placement()!.bottom}px`,
              'pointer-events': 'auto',
              visibility: placement() ? 'visible' : 'hidden',
              '--lens-info-tip-tail': `${tail()}px`,
            }}
          >
            <span aria-hidden="true" class="lens-info-tip-tail" />
            <span class="lens-info-tip-body lens-formula-body">
              <span class="lens-formula-head">
                <strong class="lens-formula-title">{translate('panel.formula', 'How it is calculated')}</strong>
                <Show when={canSubstitute()}>
                  <span
                    aria-label={translate('panel.formula.view', 'Formula view')}
                    class="lens-formula-mode"
                    data-testid="lens-formula-mode"
                    role="group"
                  >
                    <button
                      aria-pressed={mode() === 'symbols'}
                      class="lens-formula-mode-option"
                      onClick={() => chooseMode('symbols')}
                      type="button"
                    >
                      {translate('panel.formula.viewSymbols', 'Formula')}
                    </button>
                    <button
                      aria-pressed={mode() === 'values'}
                      class="lens-formula-mode-option"
                      onClick={() => chooseMode('values')}
                      type="button"
                    >
                      {translate('panel.formula.viewValues', 'Values')}
                    </button>
                  </span>
                </Show>
              </span>
              <FormulaView
                activeKey={activeKey()}
                definitionOnly={props.definitionOnly}
                formula={props.formula}
                mode={mode()}
                onActiveKey={setActiveKey}
                result={props.value}
                variables={props.variables}
              />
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
              <FormulaVariables
                activeKey={activeKey()}
                definitionOnly={props.definitionOnly}
                onActiveKey={setActiveKey}
                variables={props.variables ?? []}
              />
            </span>
          </section>
        </Portal>
      </Show>
    </span>
  )
}
