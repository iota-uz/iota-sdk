import type { Availability, FieldFormat, Frame, Panel, Formula } from '../contract'
import { buildKeyedJoin, columnIndex, finiteNumber, panelField } from '../panels/data'
import { elementQuality } from '../panels/metricViews'
import { formatFieldValue, formatFieldValueExact, rawValueText } from '../runtime/format'
import { numberFormat } from '../runtime/intl'

/** One variable of a formula, ready to show: its text, source and value. */
export interface FormulaVariableView {
  key: string
  label: string
  source?: string
  /** Formatted value in the figure's own slice; undefined when it is not there. */
  value?: string
  /**
   * The same value unabbreviated («4 213 507 880 UZS» for «4,2 млрд UZS»), for
   * the pinned variable list: compact figures round, and a reader checking the
   * arithmetic needs the operands that actually add up. Undefined when the
   * value is not compacted.
   */
  exact?: string
  /**
   * The value abbreviated («3,46 млрд сум» for 3 457 697 705,10 сум), for the
   * formula typeset with values: a ten-digit operand on each side of every
   * operator is a line no panel can hold. Undefined when the value is short
   * already or is not a number.
   */
  short?: string
  /** The value as a spreadsheet takes it (see rawValueText): what a click on the operand copies. */
  raw?: string
  /** Why there is no value, when the data says so (not configured, no source). */
  availability?: Exclude<Availability, 'available'>
}

const AVAILABILITY_STATES = new Set<string>(['unavailable', 'config_required', 'empty_source'])

/**
 * Resolves each variable's value from the frame that already carries the
 * figure — same filters, period and row — so hovering a symbol can never show a
 * number from a different slice than the one printed next to it. A variable
 * with no reachable value keeps its place in the list without one; a host that
 * rendered the page on the server may hand the text over in `variable.value`.
 */
export function resolveFormulaVariables(
  formula: Formula,
  panel: Panel,
  frame: Frame | undefined,
  locale: string,
  row = 0,
): FormulaVariableView[] {
  let join: ReturnType<typeof buildKeyedJoin> | undefined
  const stageJoin = () => {
    if (!frame) return undefined
    join ??= buildKeyedJoin(panel, frame, { missingColumn: String, duplicateKey: String })
    return join
  }
  return (formula.variables ?? []).map((variable) => withTextForms(resolveVariable(variable), locale))

  function resolveVariable(variable: NonNullable<Formula['variables']>[number]): FormulaVariableView {
    const view: FormulaVariableView = { key: variable.key, label: variable.label, source: variable.source, value: variable.value || undefined }
    const ref = variable.ref
    if (!ref || !frame) return view
    if (ref.kind === 'stage') {
      const resolved = stageJoin()
      if (resolved?.kind === 'ok') {
        const element = resolved.resolve(ref.name)
        const structural = panel.metricFlow?.stages.find((stage) => stage.key === ref.name)
          ?? panel.metricHierarchy?.rows.find((row) => row.key === ref.name)
          ?? {}
        // An unavailable stage prints a dash on the panel; it must not print a
        // number here.
        const quality = elementQuality(element, structural, panel)
        if (quality.showDash) {
          // Unavailable in this slice: neither the frame nor a server-supplied
          // fallback may state a number for it.
          view.value = undefined
          if (quality.availability && quality.availability !== 'available') view.availability = quality.availability
        } else if (element.value.kind === 'value') {
          const field = panelField(panel, 'value')
          const spec = field ? panel.format[field] : undefined
          Object.assign(view, numericForms(element.value.value, spec, locale))
        }
      }
      return view
    }
    const state = ref.availability ? frame.rows[row]?.[columnIndex(frame, ref.availability)] : undefined
    if (typeof state === 'string' && AVAILABILITY_STATES.has(state)) {
      // The row says this figure cannot be stated here; a fallback must not.
      view.value = undefined
      view.availability = state as FormulaVariableView['availability']
      return view
    }
    const index = columnIndex(frame, ref.name)
    const cell = index >= 0 ? frame.rows[row]?.[index] : undefined
    if (cell === undefined || cell === null) return view
    const numeric = finiteNumber(cell)
    const spec = variable.format ?? panel.format[ref.name]
    Object.assign(view, numericForms(numeric ?? cell, spec, locale))
    return view
  }
}

/**
 * A plain localized number read back from its text — «3 457 697 705,10»,
 * «-1,234.5» — or undefined for anything else (a unit, a percent, a word).
 * A host that renders the page on the server hands variables over as
 * formatted text only; this is what lets such an operand still be
 * abbreviated in the formula and copied in full.
 */
export function parseLocalizedNumber(text: string, locale: string): number | undefined {
  const trimmed = text.trim()
  if (!/^[-\u2212]?[\d\s\u00a0\u202f.,]+$/.test(trimmed) || !/\d/.test(trimmed)) return undefined
  const parts = numberFormat(locale).formatToParts(1234567.5)
  const decimal = parts.find((part) => part.type === 'decimal')?.value ?? '.'
  const group = parts.find((part) => part.type === 'group')?.value ?? ','
  let body = trimmed.replace(/[\s\u00a0\u202f]/g, '').replace('\u2212', '-')
  if (!/^\s$/.test(group)) body = body.split(group).join('')
  body = body.replace(decimal, '.')
  if (!/^-?\d+(\.\d+)?$/.test(body)) return undefined
  const number = Number(body)
  return Number.isFinite(number) ? number : undefined
}

/** Derives the abbreviated and clipboard forms of an operand that arrived as text only. */
function withTextForms(view: FormulaVariableView, locale: string): FormulaVariableView {
  if (view.value === undefined || view.raw !== undefined) return view
  const number = parseLocalizedNumber(view.value, locale)
  if (number === undefined) return view
  view.raw = String(number)
  const short = formatFieldValue(number, { kind: 'number', minorUnits: false, compact: true }, locale)
  if (short !== view.value) view.short = short
  return view
}

/** Every written form of one operand: as displayed, unabbreviated, abbreviated, and for the clipboard. */
function numericForms(value: unknown, spec: FieldFormat | undefined, locale: string): Pick<FormulaVariableView, 'value' | 'exact' | 'short' | 'raw'> {
  const shown = formatFieldValue(value, spec, locale)
  const forms: Pick<FormulaVariableView, 'value' | 'exact' | 'short' | 'raw'> = {
    value: shown,
    exact: formatFieldValueExact(value, spec, locale),
    raw: rawValueText(value, spec),
  }
  const numericKind = !spec || spec.kind === 'money' || spec.kind === 'number'
  if (numericKind && !spec?.compact && typeof value === 'number') {
    const compactSpec: FieldFormat = spec ? { ...spec, compact: true } : { kind: 'number', minorUnits: false, compact: true }
    const short = formatFieldValue(value, compactSpec, locale)
    if (short !== shown) forms.short = short
  }
  return forms
}

/** The figure itself, formatted — the line shown under the formula. */
export function formulaValueLine(panel: Panel, frame: Frame | undefined, locale: string, row = 0): string | undefined {
  const field = panelField(panel, 'value')
  if (!frame || !field) return undefined
  // A flow's figure is its declared result stage, not whichever row comes
  // first; with none (or several) there is no single figure to state.
  if (panel.kind === 'metric_flow') {
    const results = panel.metricFlow?.stages.filter((stage) => stage.role === 'result') ?? []
    if (results.length !== 1) return undefined
    const join = buildKeyedJoin(panel, frame, { missingColumn: String, duplicateKey: String })
    if (join.kind !== 'ok') return undefined
    const element = join.resolve(results[0]!.key)
    if (element.value.kind !== 'value' || elementQuality(element, results[0]!, panel).showDash) return undefined
    return formatFieldValue(element.value.value, panel.format[field], locale)
  }
  if (panel.kind === 'metric_hierarchy' || panel.kind === 'metric_relationship') return undefined
  const index = columnIndex(frame, field)
  const cell = index >= 0 ? frame.rows[row]?.[index] : undefined
  if (cell === undefined || cell === null) return undefined
  return formatFieldValue(finiteNumber(cell) ?? cell, panel.format[field], locale)
}

/**
 * A formula's variables as a definition: what each symbol is and where it comes
 * from, bound to no row. A table column's header explains the rule its cells
 * apply; stating «no data» for every operand there would read as missing data.
 */
export function formulaDefinitionVariables(formula: Formula): FormulaVariableView[] {
  return (formula.variables ?? []).map((variable) => ({ key: variable.key, label: variable.label, source: variable.source }))
}

const textEscapes: Readonly<Record<string, string>> = {
  '\\': '\\textbackslash{}',
  '{': '\\{',
  '}': '\\}',
  $: '\\$',
  '&': '\\&',
  '#': '\\#',
  '%': '\\%',
  _: '\\_',
  '^': '\\textasciicircum{}',
  '~': '\\textasciitilde{}',
}

/**
 * A formatted value as KaTeX text: special characters escaped, and every
 * space — including the no-break and narrow no-break spaces `Intl` groups
 * digits with — made a tie, so «4 213 507» neither breaks nor falls back to a
 * glyph KaTeX has no metrics for.
 */
export function latexText(value: string, command: 'text' | 'textbf' = 'text'): string {
  const escaped = value.replace(/[\\{}$&#%_^~]/g, (char) => textEscapes[char] ?? char)
  return `\\${command}{${escaped.replace(/[\s\u00a0\u202f\u2007\u2009]+/g, '~')}}`
}

const htmlDataPrefix = '\\htmlData{'

/** Index just past the brace group that opens at `open`, or -1 when unbalanced. */
function groupEnd(latex: string, open: number): number {
  if (latex[open] !== '{') return -1
  let depth = 0
  for (let index = open; index < latex.length; index++) {
    const char = latex[index]
    if (char === '\\') {
      index++
      continue
    }
    if (char === '{') depth++
    else if (char === '}') {
      depth--
      if (depth === 0) return index + 1
    }
  }
  return -1
}

/**
 * The formula with this calculation's numbers in place of its symbols: every
 * `\htmlData{var=KEY}{…}` whose variable has a value keeps its tag (so it is
 * still hoverable and still names its variable) and swaps its body for the
 * value. A negative operand is bracketed so «RP − (−4,2)» does not read as a
 * double minus. A variable without a value keeps its symbol: a hole in the
 * arithmetic stays visible as the quantity that is missing. When the figure
 * itself is known it closes the line, so the substituted formula reads to its
 * own result.
 *
 * Returns the source unchanged when it cannot be read safely (an unbalanced
 * group): showing the symbols is always correct, a half-substituted line is not.
 */
export function substituteFormulaValues(
  latex: string,
  variables: ReadonlyArray<FormulaVariableView>,
  result?: string,
): string {
  // The abbreviated form when there is one: the full figure is a hover (and a
  // click to copy) away, and the line has to fit the panel.
  const values = new Map(variables.filter((entry) => entry.value !== undefined).map((entry) => [entry.key, entry.short ?? entry.value!]))
  let output = ''
  let cursor = 0
  for (let start = latex.indexOf(htmlDataPrefix); start >= 0; start = latex.indexOf(htmlDataPrefix, cursor)) {
    const attrsOpen = start + htmlDataPrefix.length - 1
    const attrsEnd = groupEnd(latex, attrsOpen)
    if (attrsEnd < 0) return latex
    const bodyEnd = groupEnd(latex, attrsEnd)
    if (bodyEnd < 0) return latex
    const attrs = latex.slice(attrsOpen + 1, attrsEnd - 1)
    const key = /(?:^|,)\s*var=([A-Za-z0-9-]+)/.exec(attrs)?.[1]
    const value = key ? values.get(key) : undefined
    if (value === undefined) {
      output += latex.slice(cursor, bodyEnd)
    } else {
      const text = latexText(value.trim())
      const body = /^[-\u2212]/.test(value.trim()) ? `\\left(${text}\\right)` : text
      output += `${latex.slice(cursor, start)}\\htmlData{${attrs},filled=true}{${body}}`
    }
    cursor = bodyEnd
  }
  output += latex.slice(cursor)
  return result ? `${output}=${latexText(result.trim(), 'textbf')}` : output
}
