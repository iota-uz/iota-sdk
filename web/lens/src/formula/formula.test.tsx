import { render, screen, waitFor, fireEvent } from '@solidjs/testing-library'
import { describe, expect, it, vi } from 'vitest'
import type { Formula, Frame, Panel } from '../contract'
import { FormulaView } from './FormulaView'
import { PanelFormula } from './PanelFormula'
import { formulaMode, setFormulaMode } from './mode'
import { formulaValueLine, latexText, parseLocalizedNumber, resolveFormulaVariables, substituteFormulaValues } from './values'

const formula: Formula = {
  latex: String.raw`\frac{\htmlData{var=N}{N}}{E}`,
  alt: 'N divided by E',
  variables: [
    { key: 'N', label: 'Net profit', ref: { kind: 'field', name: 'net' }, source: 'GL' },
    { key: 'E', label: 'Equity', ref: { kind: 'field', name: 'missing' } },
  ],
}
const panel = {
  id: 'roe', kind: 'stat', title: 'ROE', semantics: 'series', frame: 'f',
  encoding: { id: 'id', value: 'roe' }, format: {}, actions: [], formula,
} as unknown as Panel
const frame: Frame = { columns: [{ name: 'roe', type: 'number' }, { name: 'net', type: 'number' }], rows: [[12.5, 300]] }

// jsdom has no PointerEvent, so the pointer's kind is set on a plain event.
function pointer(target: Element, type: 'pointerenter' | 'pointerleave', pointerType: 'mouse' | 'touch', relatedTarget: Element | null = null) {
  const event = new MouseEvent(type, { relatedTarget })
  Object.defineProperty(event, 'pointerType', { value: pointerType })
  fireEvent(target, event)
}

describe('formula values', () => {
  it('reads variables from the figure frame, same row', () => {
    const vars = resolveFormulaVariables(formula, panel, frame, 'en')
    expect(vars[0]?.value).toBe('300')
    expect(vars[1]?.value).toBeUndefined()
    expect(formulaValueLine(panel, frame, 'en')).toBe('12.5')
  })

  it('formats a variable read from another column with its own format', () => {
    // A stat declares a format only for its own figure. The other KPIs of the
    // row its formula names would otherwise print as bare numbers.
    const withFormat: Formula = {
      latex: 'a',
      variables: [{ key: 'N', label: 'Net profit', ref: { kind: 'field', name: 'net' }, format: { kind: 'money', currency: 'UZS', precision: 0, minorUnits: false } }],
    }
    expect(resolveFormulaVariables(withFormat, panel, frame, 'en')[0]?.value).toBe('UZS\u00a0300')
  })

  it('keeps the unabbreviated value of a compact figure for the variable list', () => {
    // «4.2B − 1.1B = 3.0B» reads as wrong arithmetic; the list states the
    // operands in full so a reader can check the sum.
    const compact: Formula = {
      latex: 'a',
      variables: [{ key: 'N', label: 'Net', ref: { kind: 'field', name: 'net' }, format: { kind: 'number', compact: true, minorUnits: false } }],
    }
    const big: Frame = { columns: [{ name: 'net', type: 'number' }], rows: [[4213507880]] }
    const [view] = resolveFormulaVariables(compact, panel, big, 'en')
    expect(view?.value).not.toBe(view?.exact)
    expect(view?.exact).toBe('4,213,507,880')
  })

  it('says why a field cannot be stated when its row says so', () => {
    const gated: Formula = {
      latex: 'a',
      variables: [{ key: 'N', label: 'Net', value: '99', ref: { kind: 'field', name: 'net', availability: 'net_state' } }],
    }
    const row: Frame = { columns: [{ name: 'net', type: 'number' }, { name: 'net_state', type: 'string' }], rows: [[null, 'config_required']] }
    const [view] = resolveFormulaVariables(gated, panel, row, 'en')
    expect(view?.value).toBeUndefined()
    expect(view?.availability).toBe('config_required')
  })
})

describe('substituted formula', () => {
  const latex = String.raw`\htmlData{var=RP}{RP}-\htmlData{var=RC}{RC}-\frac{\htmlData{var=FE}{F_{\mathrm{e}}}}{2}`

  it('swaps each tagged symbol that has a value and keeps the tag', () => {
    const out = substituteFormulaValues(latex, [
      { key: 'RP', label: 'Premium', value: '4,2 млрд сум' },
      { key: 'RC', label: 'Ceded', value: '-1 100' },
      { key: 'FE', label: 'Expense' },
    ], '3,1 млрд сум')
    expect(out).toBe(String.raw`\htmlData{var=RP,filled=true}{\text{4,2~млрд~сум}}-`
      + String.raw`\htmlData{var=RC,filled=true}{\left(\text{-1~100}\right)}-`
      + String.raw`\frac{\htmlData{var=FE}{F_{\mathrm{e}}}}{2}=\textbf{3,1~млрд~сум}`)
  })

  it('reads a server-formatted operand back into a number to abbreviate and copy it', () => {
    expect(parseLocalizedNumber('3 457 697 705,10', 'ru')).toBe(3457697705.1)
    expect(parseLocalizedNumber('-1,234.5', 'en')).toBe(-1234.5)
    expect(parseLocalizedNumber('12,5 %', 'ru')).toBeUndefined()
    expect(parseLocalizedNumber('нет данных', 'ru')).toBeUndefined()
    const supplied: Formula = { latex: 'a', variables: [{ key: 'N', label: 'Net', value: '3 457 697 705,10' }] }
    const [view] = resolveFormulaVariables(supplied, panel, undefined, 'ru')
    expect(view?.raw).toBe('3457697705.1')
    expect(view?.short).toMatch(/^3,46\s?млрд$/)
    expect(view?.value).toBe('3 457 697 705,10')
  })

  it('escapes what TeX would read as markup', () => {
    expect(latexText('12,5 %')).toBe(String.raw`\text{12,5~\%}`)
    expect(latexText('a_b{c}$')).toBe(String.raw`\text{a\_b\{c\}\$}`)
  })

  it('leaves a source it cannot read safely untouched', () => {
    const broken = String.raw`\htmlData{var=RP}{RP`
    expect(substituteFormulaValues(broken, [{ key: 'RP', label: 'Premium', value: '1' }])).toBe(broken)
  })
})

describe('FormulaView', () => {
  it('shows a variable value on focus and hides on blur', async () => {
    const vars = resolveFormulaVariables(formula, panel, frame, 'en')
    const { container } = render(() => <FormulaView formula={formula} variables={vars} />)
    await waitFor(() => expect(container.querySelector('[data-var="N"]')).not.toBeNull())
    const symbol = container.querySelector<HTMLElement>('[data-var="N"]')!
    expect(symbol.tabIndex).toBe(0)
    symbol.dispatchEvent(new FocusEvent('focus'))
    await waitFor(() => expect(container.querySelector('[role="tooltip"]')).not.toBeNull())
    expect(container.querySelector('[role="tooltip"]')).toHaveTextContent('Net profit')
    expect(container.querySelector('[role="tooltip"]')).toHaveTextContent('300')
    symbol.dispatchEvent(new FocusEvent('blur'))
    await waitFor(() => expect(container.querySelector('[role="tooltip"]')).toBeNull())
    expect(container.querySelector('[role="math"]')).toHaveAttribute('aria-label', 'N divided by E')
  })

  it('keeps the variable tip under its symbol when the symbol moves while shown', async () => {
    // KaTeX's faces arrive after the symbol is focused and move it; a tip
    // measured once on focus would stay where the fallback glyph was.
    const fonts = new EventTarget()
    const previous = Object.getOwnPropertyDescriptor(document, 'fonts')
    Object.defineProperty(document, 'fonts', { configurable: true, value: fonts })
    try {
      const vars = resolveFormulaVariables(formula, panel, frame, 'en')
      const { container } = render(() => <FormulaView formula={formula} variables={vars} />)
      await waitFor(() => expect(container.querySelector('[data-var="N"]')).not.toBeNull())
      const symbol = container.querySelector<HTMLElement>('[data-var="N"]')!
      let rect = { left: 100, width: 20, bottom: 50 }
      symbol.getBoundingClientRect = () => ({ ...rect, right: rect.left + rect.width, top: rect.bottom - 20, height: 20, x: rect.left, y: rect.bottom - 20, toJSON: () => rect }) as DOMRect
      symbol.dispatchEvent(new FocusEvent('focus'))
      const tip = () => container.querySelector<HTMLElement>('[role="tooltip"]')
      await waitFor(() => expect(tip()).not.toBeNull())
      expect(tip()!.style.left).toBe('110px')
      expect(tip()!.style.top).toBe('56px')

      rect = { left: 104, width: 22, bottom: 52 }
      fonts.dispatchEvent(new Event('loadingdone'))
      await waitFor(() => expect(tip()!.style.left).toBe('115px'))
      expect(tip()!.style.top).toBe('58px')

      rect = { left: 40, width: 22, bottom: 30 }
      globalThis.dispatchEvent(new Event('scroll'))
      await waitFor(() => expect(tip()!.style.left).toBe('51px'))

      symbol.dispatchEvent(new FocusEvent('blur'))
      await waitFor(() => expect(tip()).toBeNull())
    } finally {
      if (previous) Object.defineProperty(document, 'fonts', previous)
      else delete (document as { fonts?: unknown }).fonts
    }
  })

  it('reports invalid LaTeX and keeps rendering', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const onError = vi.fn()
    const { container } = render(() => <FormulaView formula={{ latex: String.raw`\frac{a}` }} onError={onError} />)
    await waitFor(() => expect(container.querySelector('[role="alert"]')).toHaveTextContent('could not be displayed'))
    expect(onError).toHaveBeenCalledTimes(1)
    expect(log).toHaveBeenCalled()
  })

  it('treats a server-flagged error as an error without rendering', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const { container } = render(() => <FormulaView formula={{ latex: 'x', error: true }} />)
    await waitFor(() => expect(container.querySelector('[role="alert"]')).not.toBeNull())
  })
})

describe('formula view switch', () => {
  it('re-typesets the formula with its values and remembers the choice', async () => {
    setFormulaMode('symbols')
    render(() => <PanelFormula frame={frame} panel={panel} />)
    fireEvent.click(screen.getByTestId('lens-formula-button'))
    const group = await screen.findByRole('group', { name: 'Formula view' })
    const values = screen.getByRole('button', { name: 'Values' })
    expect(screen.getByRole('button', { name: 'Formula' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(values)
    expect(values).toHaveAttribute('aria-pressed', 'true')
    expect(formulaMode()).toBe('values')
    expect(globalThis.localStorage.getItem('lens.formula.mode')).toBe('values')
    await waitFor(() => expect(document.querySelector('.lens-formula[data-mode="values"] [data-var="N"][data-filled]')).not.toBeNull())
    expect(document.querySelector('[data-var="N"][data-filled]')).toHaveTextContent('300')
    // The panel stays open: choosing a view is working with it.
    expect(group.closest('[data-detailed]')).not.toBeNull()
    setFormulaMode('symbols')
  })

  it('abbreviates large operands in the substituted line and copies the full value on click', async () => {
    const big: Frame = { columns: [{ name: 'roe', type: 'number' }, { name: 'net', type: 'number' }], rows: [[12.5, 3457697705.1]] }
    const vars = resolveFormulaVariables(formula, panel, big, 'en')
    expect(vars[0]?.short).toBe('3.46B')
    expect(vars[0]?.raw).toBe('3457697705.1')
    expect(substituteFormulaValues(formula.latex, vars)).toContain(String.raw`\text{3.46B}`)

    const writeText = vi.fn(() => Promise.resolve())
    Object.defineProperty(globalThis.navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { container } = render(() => <FormulaView formula={formula} mode="values" variables={vars} />)
    await waitFor(() => expect(container.querySelector('[data-var="N"][data-copyable]')).not.toBeNull())
    const operand = container.querySelector<HTMLElement>('[data-var="N"]')!
    fireEvent.click(operand)
    expect(writeText).toHaveBeenCalledWith('3457697705.1')
    const tip = await waitFor(() => {
      const element = container.querySelector('[role="tooltip"]')
      expect(element).not.toBeNull()
      return element!
    })
    expect(tip).toHaveTextContent('3,457,697,705.1')
    expect(tip).toHaveTextContent('Copied')
  })

  it('offers no switch when nothing could be substituted', async () => {
    render(() => <PanelFormula frame={undefined} panel={panel} />)
    fireEvent.click(screen.getByTestId('lens-formula-button'))
    await screen.findByRole('region', { name: 'How it is calculated' })
    expect(screen.queryByTestId('lens-formula-mode')).toBeNull()
  })

  it('marks a symbol while its variable row is hovered', async () => {
    render(() => <PanelFormula frame={frame} panel={panel} />)
    fireEvent.click(screen.getByTestId('lens-formula-button'))
    await waitFor(() => expect(document.querySelector('.lens-formula-var[data-var="N"]')).not.toBeNull())
    const row = screen.getByText('Net profit').closest('.lens-formula-variable')!
    fireEvent.mouseEnter(row)
    expect(row).toHaveAttribute('data-active', 'true')
    await waitFor(() => expect(document.querySelector('[data-var="N"]')).toHaveClass('lens-formula-var-active'))
    fireEvent.mouseLeave(row)
    await waitFor(() => expect(document.querySelector('[data-var="N"]')).not.toHaveClass('lens-formula-var-active'))
  })
})

describe('PanelFormula', () => {
  it('renders no ƒ without a formula', () => {
    render(() => <PanelFormula frame={frame} panel={{ ...panel, formula: undefined } as Panel} />)
    expect(screen.queryByTestId('lens-formula-button')).toBeNull()
  })

  it('opens a preview with the value line from the frame', async () => {
    render(() => <PanelFormula frame={frame} panel={panel} />)
    const button = screen.getByTestId('lens-formula-button')
    fireEvent.focus(button)
    expect(await screen.findByTestId('lens-formula-value')).toHaveTextContent('ROE = 12.5')
  })

  it('lists the variables as soon as hover opens it, with no second click', async () => {
    render(() => <PanelFormula frame={frame} panel={{ ...panel, formula: { ...formula, version: '2', date: '2026-01-01' } } as Panel} />)
    const button = screen.getByTestId('lens-formula-button')
    pointer(button.parentElement!, 'pointerenter', 'mouse')
    const bubble = await screen.findByRole('region', { name: 'How it is calculated' })
    expect(bubble).not.toHaveAttribute('data-detailed')
    expect(screen.getByText('Equity').nextElementSibling).toHaveTextContent('no data')
    expect(screen.getByText('Methodology v2 · 2026-01-01')).toBeInTheDocument()
    expect(screen.queryByTestId('lens-formula-hint')).toBeNull()
    expect(button).toHaveAttribute('aria-expanded', 'true')
    expect(button).toHaveAttribute('aria-controls', bubble.id)
  })

  it('pins on the first click over a hover and closes on the second', async () => {
    const row = vi.fn()
    render(() => (
      // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- a clickable row stand-in.
      <div onClick={row}><PanelFormula frame={frame} panel={panel} /></div>
    ))
    const button = screen.getByTestId('lens-formula-button')
    const wrapper = button.parentElement!
    pointer(wrapper, 'pointerenter', 'mouse')
    fireEvent.focus(button)
    await screen.findByText('Equity')
    fireEvent.click(button)
    const bubble = screen.getByRole('region', { name: 'How it is calculated' })
    expect(bubble).toHaveAttribute('data-detailed', 'true')
    // Leaving with the panel pinned keeps it open.
    pointer(wrapper, 'pointerleave', 'mouse', document.body)
    await new Promise((resolve) => globalThis.setTimeout(resolve, 200))
    expect(screen.getByText('Equity')).toBeInTheDocument()
    fireEvent.click(button)
    await waitFor(() => expect(screen.queryByText('Equity')).toBeNull())
    expect(button).toHaveAttribute('aria-expanded', 'false')
    // The pointer that closed it does not reopen it until it leaves the ƒ.
    pointer(wrapper, 'pointerenter', 'mouse')
    expect(screen.queryByText('Equity')).toBeNull()
    pointer(wrapper, 'pointerleave', 'mouse', document.body)
    pointer(wrapper, 'pointerenter', 'mouse')
    expect(await screen.findByText('Equity')).toBeInTheDocument()
    expect(row).not.toHaveBeenCalled()
  })

  it('opens the full panel on a single tap without a hover', async () => {
    render(() => <PanelFormula frame={frame} panel={panel} />)
    const button = screen.getByTestId('lens-formula-button')
    // A touch emits no hover that could open the panel ahead of the tap.
    pointer(button.parentElement!, 'pointerenter', 'touch')
    expect(screen.queryByText('Equity')).toBeNull()
    fireEvent.click(button)
    expect(await screen.findByText('Equity')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'How it is calculated' })).toHaveAttribute('data-detailed', 'true')
    pointer(button.parentElement!, 'pointerleave', 'touch')
    await new Promise((resolve) => globalThis.setTimeout(resolve, 200))
    expect(screen.getByText('Equity')).toBeInTheDocument()
  })

  it('closes on Escape and on a press outside', async () => {
    render(() => <PanelFormula frame={frame} panel={panel} />)
    const button = screen.getByTestId('lens-formula-button')
    fireEvent.click(button)
    await screen.findByText('Equity')
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByText('Equity')).toBeNull())
    expect(button).toHaveFocus()
    fireEvent.click(button)
    await screen.findByText('Equity')
    fireEvent.pointerDown(document.body)
    await waitFor(() => expect(screen.queryByText('Equity')).toBeNull())
  })

  it('says the panel note inside the formula', async () => {
    render(() => <PanelFormula frame={frame} note="Net of reinsurance." panel={panel} />)
    fireEvent.focus(screen.getByTestId('lens-formula-button'))
    expect(await screen.findByTestId('lens-formula-note')).toHaveTextContent('Net of reinsurance.')
  })

  it('describes the trigger with the note it replaced', () => {
    render(() => <PanelFormula frame={frame} note="Net of reinsurance." panel={panel} />)
    // The ⓘ named the note on focus; the ƒ must not make it silent.
    expect(screen.getByTestId('lens-formula-button')).toHaveAccessibleDescription('Net of reinsurance.')
  })

  it('closes the unpinned preview when focus leaves the portaled panel', async () => {
    render(() => (
      <div>
        <PanelFormula frame={frame} panel={panel} />
        <button data-testid="after-formula" type="button">After</button>
      </div>
    ))
    const trigger = screen.getByTestId('lens-formula-button')
    const after = screen.getByTestId('after-formula')
    fireEvent.focus(trigger)
    const bubble = screen.getByRole('region', { name: 'How it is calculated' })
    await waitFor(() => expect(bubble.querySelector('[data-var="N"]')).not.toBeNull())
    const symbol = bubble.querySelector<HTMLElement>('[data-var="N"]')!

    // Tabbing from the trigger into a symbol inside the portal keeps the preview open.
    fireEvent.blur(trigger, { relatedTarget: symbol })
    expect(trigger).toHaveAttribute('aria-expanded', 'true')

    // Tabbing out of the portal to an outside control closes the unpinned preview.
    fireEvent.focusOut(bubble, { relatedTarget: after })
    expect(trigger).toHaveAttribute('aria-expanded', 'false')

    // A pinned panel stays open when focus leaves.
    fireEvent.click(trigger)
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    const pinnedBubble = screen.getByRole('region', { name: 'How it is calculated' })
    fireEvent.focusOut(pinnedBubble, { relatedTarget: after })
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
  })
})

describe('value rules', () => {
  const flow = {
    ...panel, kind: 'metric_flow', encoding: { id: 'id', value: 'amount' },
    metricFlow: { stages: [
      { key: 'rev', label: 'Revenue', role: 'input' },
      { key: 'net', label: 'Net', role: 'result' },
      { key: 'gone', label: 'Gone', role: 'input', availability: 'unavailable' },
    ] },
    formula: { latex: 'a', variables: [
      { key: 'N', label: 'Net', ref: { kind: 'stage', name: 'net' } },
      { key: 'G', label: 'Gone', ref: { kind: 'stage', name: 'gone' } },
    ] },
  } as unknown as Panel
  const flowFrame: Frame = {
    columns: [{ name: 'id', type: 'string' }, { name: 'amount', type: 'number' }],
    rows: [['rev', 100], ['net', 30], ['gone', 0]],
  }

  it('states a flow by its result stage and dashes unavailable stages', () => {
    expect(formulaValueLine(flow, flowFrame, 'en')).toBe('30')
    const vars = resolveFormulaVariables(flow.formula!, flow, flowFrame, 'en')
    expect(vars[0]?.value).toBe('30')
    expect(vars[1]?.value).toBeUndefined()
    expect(vars[1]?.availability).toBe('unavailable')
  })
})

describe('supplied values', () => {
  const stageFormula: Formula = { latex: 'a', variables: [{ key: 'G', label: 'Gone', value: '99', ref: { kind: 'stage', name: 'gone' } }] }
  const base = {
    ...panel, kind: 'metric_flow', encoding: { id: 'id', value: 'amount' },
    metricFlow: { stages: [{ key: 'gone', label: 'Gone', role: 'input', availability: 'unavailable' }] },
    formula: stageFormula,
  } as unknown as Panel
  const f: Frame = { columns: [{ name: 'id', type: 'string' }, { name: 'amount', type: 'number' }], rows: [['gone', 0]] }

  it('clears a supplied value for an unavailable stage but keeps it without a frame', () => {
    expect(resolveFormulaVariables(stageFormula, base, f, 'en')[0]?.value).toBeUndefined()
    expect(resolveFormulaVariables(stageFormula, base, undefined, 'en')[0]?.value).toBe('99')
  })
})

describe('<lens-formula>', () => {
  it('says the note inside the ƒ', async () => {
    const { registerLensFormulaElement } = await import('./element')
    registerLensFormulaElement()
    const host = document.createElement('lens-formula')
    host.setAttribute('formula', JSON.stringify({ latex: 'a' }))
    host.setAttribute('label', 'ROE')
    host.setAttribute('note', 'Net of reinsurance.')
    document.body.append(host)
    fireEvent.focus(host.querySelector('[data-testid="lens-formula-button"]')!)
    expect(await screen.findByTestId('lens-formula-note')).toHaveTextContent('Net of reinsurance.')
    host.remove()
  })
})
