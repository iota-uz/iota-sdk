
import { createEffect, createMemo, createSignal, on, onCleanup, Show, For } from 'solid-js'
import { Portal } from 'solid-js/web'
import type { JSX } from 'solid-js'
import type { Filter, PeriodValue } from '../contract'
import {
  CalendarBlank,
  CaretDown,
  CaretLeft,
  CaretRight,
  ChartLine,
  Clock,
  InfinityLoop,
  type IconProps,
} from '../icons'
import { currentPeriodValue, useDashboard, useFilters, useTranslate } from '../runtime'
import { useOverlayContainer } from '../panels/overlayContainer'
import { isVisualRegression } from '../visualRegression'
import { Calendar } from './Calendar'
import {
  addDays,
  addMonths,
  clampDate,
  compactRangeLabel,
  compareDates,
  daysInMonth,
  defaultPeriodPresets,
  formatISODate,
  parseISODate,
  rangeHint,
  resolvePreset,
  shiftPeriodRange,
  type CalendarDate,
  type RangeDraft,
  type RangeSelection,
} from './model'

export interface PeriodFilterControlProps {
  filter: Filter
  onChange?: (value: PeriodValue, preset?: string) => void
  inheritLabel?: string
  /** Fixed "today" for deterministic stories and visual regression. */
  today?: CalendarDate
}

const popoverGap = 8
const viewportPadding = 12

interface PopoverPosition {
  left: number
  top: number
}

/**
 * Below the trigger, left edges aligned, falling back to right-aligned and then
 * clamped into the viewport.
 *
 * It aligned right edges while the trigger was the last segment of a ~600px
 * preset tray, where that kept a 640px card on screen. The trigger is ~150px
 * now and starts the scope row, so right-alignment threw the card 490px to the
 * left of it — over the host's sidebar, anchored to nothing a reader had
 * clicked. Left-aligned it hangs off the control it belongs to, and only a
 * trigger close to the right edge falls back.
 */
export function positionPopover(
  anchor: { left: number; right: number; bottom: number },
  size: { width: number; height: number },
  viewport: { width: number; height: number },
): PopoverPosition {
  const rightEdge = viewport.width - viewportPadding
  const preferred = anchor.left + size.width <= rightEdge ? anchor.left : anchor.right - size.width
  const left = Math.min(
    Math.max(viewportPadding, preferred),
    Math.max(viewportPadding, viewport.width - size.width - viewportPadding),
  )
  const top = Math.min(
    anchor.bottom + popoverGap,
    Math.max(viewportPadding, viewport.height - size.height - viewportPadding),
  )
  return { left, top }
}

function sameValue(left: PeriodValue, right: PeriodValue): boolean {
  return left.start === right.start && left.end === right.end
}

/** The viewer's wall-clock date, used only to resolve today-relative presets. */
export function localToday(): CalendarDate {
  const now = new Date()
  return { year: now.getFullYear(), month: now.getMonth() + 1, day: now.getDate() }
}

interface RenderablePreset {
  id: string
  label: string
  value: PeriodValue
  /** Completed past period — rendered after the rail's divider. */
  past?: boolean
  /** Leading glyph in the rail. Absent for the producer's own periods. */
  icon?: (props: IconProps) => JSX.Element
}

/**
 * What shape of period each built-in entry is, said in a glyph: a calendar for
 * the ones bounded by a named month, a clock for a rolling window of days, a
 * plot for a span long enough to have a trend. Three marks for six entries is
 * the point — the rail is scanned for a kind of period first and the exact one
 * second, and six distinct glyphs would be six things to learn.
 *
 * The producer's declared periods (the year chips) carry none: a year names
 * itself, and a glyph beside «2025» would only say "this is a date".
 */
const presetGlyphs: Readonly<Record<string, (props: IconProps) => JSX.Element>> = {
  thisMonth: CalendarBlank,
  lastMonth: CalendarBlank,
  last30days: Clock,
  last12months: ChartLine,
  thisQuarter: CalendarBlank,
  lastQuarter: CalendarBlank,
  yearToDate: ChartLine,
  lastYear: ChartLine,
}

/** The rail's leading glyph slot. Always rendered, so labels share one column. */
function PresetIcon(props: { glyph?: (props: IconProps) => JSX.Element }) {
  const Glyph = props.glyph
  return (
    <span aria-hidden="true" class="lens-filter-preset-icon">
      {Glyph ? <Glyph size={15} /> : null}
    </span>
  )
}

/**
 * The built-in relative catalog resolved against `today`. Entries whose bounds
 * fall outside the filter's min/max are dropped so a click can never produce a
 * value the declaration rejects. `allTime` is intentionally absent — the
 * control surfaces it through its own entry at the foot of the rail.
 */
function catalogPresets(
  period: NonNullable<Filter['period']>,
  today: CalendarDate,
  translate: (key: string, fallback: string) => string,
): Array<RenderablePreset> {
  const presets: Array<RenderablePreset> = []
  for (const def of defaultPeriodPresets) {
    const bounds = resolvePreset(def.id, today)
    if (!bounds) continue
    const value = { start: formatISODate(bounds.start), end: formatISODate(bounds.end) }
    if (period.min && value.start < period.min) continue
    if (period.max && value.end > period.max) continue
    presets.push({
      id: def.id,
      label: translate(def.labelKey, def.fallback),
      value,
      past: def.past,
      icon: presetGlyphs[def.id],
    })
  }
  return presets
}

/**
 * The document's own declared presets — the profitability year chips, i.e. the
 * scopes the producer decided this dashboard is read by.
 *
 * They used to be a chip row in the header, beside the trigger. Six of them
 * spent roughly 600px of the page's most contested strip restating the period
 * the trigger next to them was already printing, and the row still could not
 * hold them: at 1440px it clipped mid-word behind a gradient on an already-grey
 * tray. They render in the popover's rail now, ahead of the built-in catalogue,
 * where a list has room to be a list — and the relationship the year chips
 * really encoded, "the period before this one", is a pair of arrows on the
 * trigger itself.
 */
function declaredPresets(period: NonNullable<Filter['period']>): Array<RenderablePreset> {
  if (!period.presets || period.presets.length === 0) return []
  return period.presets
    // An open-ended declared preset is this control's own "All time", which it
    // already renders as the last entry of the rail's completed group.
    // Declared and built-in used to live in different surfaces — a header chip
    // and a rail entry — so the duplicate was invisible; in one list it is the
    // same word twice, and neither copy says which one a press would apply.
    .filter((preset) => !(period.allowEmpty && preset.value.start === '' && preset.value.end === ''))
    .map((preset) => ({ id: preset.id, label: preset.label, value: preset.value }))
}

/**
 * The relative presets surfaced inside the popover: the built-in catalog, i.e.
 * the legacy HTMX picker's quick ranges verbatim, minus anything the producer
 * already declared.
 *
 * A catalog entry can resolve to the same range as a declared one — "current
 * fiscal year" and the 2026 chip, "last fiscal year" and the 2025 chip. While
 * the two lists lived in different surfaces both simply reported the pressed
 * state, which was the legacy behaviour. In one rail that is two highlighted
 * rows for one applied period, and a reader cannot tell what distinguishes
 * them. The producer's own list wins: it named the period for this dashboard,
 * and the catalog fills in what it did not cover.
 */
function popoverPresets(
  period: NonNullable<Filter['period']>,
  today: CalendarDate,
  translate: (key: string, fallback: string) => string,
  declared: Array<RenderablePreset>,
): Array<RenderablePreset> {
  return catalogPresets(period, today, translate)
    .filter((preset) => !declared.some((other) => sameValue(other.value, preset.value)))
}

/**
 * Every one-click range this period offers, in rail order: the producer's
 * declared periods, then the built-in catalogue minus duplicates. Shared with
 * the chip presentation (PeriodChips) so both offer the same choices.
 */
export function periodChoices(
  period: NonNullable<Filter['period']>,
  today: CalendarDate,
  translate: (key: string, fallback: string) => string,
): Array<{ id: string; label: string; value: PeriodValue }> {
  const declared = declaredPresets(period)
  // A declared preset may reuse a catalogue id ("thisMonth") for another
  // range; ids must stay unique so a chip resolves to its own label.
  const taken = new Set<string>()
  return [...declared, ...popoverPresets(period, today, translate, declared)]
    .map((preset) => {
      let id = preset.id
      for (let n = 2; taken.has(id); n++) id = `${preset.id}-${n}`
      taken.add(id)
      return { id, label: preset.label, value: preset.value }
    })
}

function draftFromValue(value: PeriodValue): RangeDraft {
  const start = parseISODate(value.start)
  const end = parseISODate(value.end)
  if (start && end) return { start, end }
  return {}
}

const displayDatePattern = /^(\d{2})\.(\d{2})\.(\d{4})$/

/** Parses the typed `dd.mm.yyyy` display format, rejecting invalid dates. */
export function parseDisplayDate(raw: string): CalendarDate | undefined {
  const match = displayDatePattern.exec(raw.trim())
  if (!match) return undefined
  const day = Number(match[1])
  const month = Number(match[2])
  const year = Number(match[3])
  if (month < 1 || month > 12) return undefined
  if (day < 1 || day > daysInMonth(year, month)) return undefined
  return { year, month, day }
}

export function formatDisplayDate(date: CalendarDate): string {
  const day = String(date.day).padStart(2, '0')
  const month = String(date.month).padStart(2, '0')
  return `${day}.${month}.${String(date.year).padStart(4, '0')}`
}

/**
 * Input mask for the date fields: keeps digits only and re-inserts the two
 * dots of `dd.mm.yyyy` as the user types, so separators never have to be
 * typed and stray characters cannot enter the field.
 */
export function maskDisplayInput(raw: string): string {
  const digits = raw.replace(/\D/g, '').slice(0, 8)
  if (digits.length <= 2) return digits
  if (digits.length <= 4) return `${digits.slice(0, 2)}.${digits.slice(2)}`
  return `${digits.slice(0, 2)}.${digits.slice(2, 4)}.${digits.slice(4)}`
}

// One date as people actually paste it: `dd.mm.yyyy` and its `/`/`-` kin with
// one- or two-digit parts, a two-digit year, ISO `yyyy-mm-dd`, or eight bare
// digits. The ISO form is tried first so «2025-01-31» is never read as
// day 20, month 25.
const looseDatePattern = /\d{4}-\d{1,2}-\d{1,2}|\d{1,2}[./-]\d{1,2}[./-]\d{2,4}|(?<!\d)\d{8}(?!\d)/g

function looseDate(token: string): CalendarDate | undefined {
  let day: number
  let month: number
  let year: number
  const iso = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(token)
  if (iso) {
    year = Number(iso[1]); month = Number(iso[2]); day = Number(iso[3])
  } else if (/^\d{8}$/.test(token)) {
    day = Number(token.slice(0, 2)); month = Number(token.slice(2, 4)); year = Number(token.slice(4))
  } else {
    const parts = token.split(/[./-]/)
    day = Number(parts[0]); month = Number(parts[1]); year = Number(parts[2])
    if (parts[2]!.length === 2) year += 2000
    else if (parts[2]!.length !== 4) return undefined
  }
  if (month < 1 || month > 12 || day < 1 || day > daysInMonth(year, month)) return undefined
  return { year, month, day }
}

/**
 * Reads the dates out of pasted text — one date, or a range copied from a
 * report, a spreadsheet or a message («01.01.2025 – 31.12.2025»,
 * «2025-01-01..2025-12-31», «с 1.1.25 по 31.3.25»). Returns the valid dates in
 * the order they appear; anything that is not a date is ignored.
 */
export function parsePastedDates(text: string): Array<CalendarDate> {
  const dates: Array<CalendarDate> = []
  for (const match of text.matchAll(looseDatePattern)) {
    const date = looseDate(match[0])
    if (date) dates.push(date)
  }
  return dates
}

/** Which part of a masked `dd.mm.yyyy` the caret stands in. */
function dateSegment(caret: number): 'day' | 'month' | 'year' {
  if (caret <= 2) return 'day'
  if (caret <= 5) return 'month'
  return 'year'
}

const segmentRanges = { day: [0, 2], month: [3, 5], year: [6, 10] } as const

/**
 * ArrowUp/ArrowDown on a field: the part under the caret moves by one — a day,
 * a month (day clamped to the month's length) or a year — the way a native
 * date input steps, so «last year, same dates» is two key presses.
 */
export function stepDateSegment(date: CalendarDate, caret: number, direction: 1 | -1): CalendarDate {
  const segment = dateSegment(caret)
  if (segment === 'day') return addDays(date, direction)
  return addMonths(date, segment === 'month' ? direction : direction * 12)
}

interface DateFieldState {
  text: string
  invalid: boolean
}

function fieldFromDate(date: CalendarDate | undefined): DateFieldState {
  return { text: date ? formatDisplayDate(date) : '', invalid: false }
}

/**
 * The declared period control: preset chips plus a calendar popover. All
 * state it commits goes through the filters context, i.e. into the URL — the
 * control itself owns nothing but the open popover's in-progress range.
 */
export function PeriodFilterControl(props: PeriodFilterControlProps) {
  const { values, setPeriod } = useFilters()
  const { document: dashboardDocument } = useDashboard()
  const translate = useTranslate()
  const locale = dashboardDocument.meta.locale
  const period = props.filter.period
  const [open, setOpen] = createSignal(false)
  const [draft, setDraft] = createSignal<RangeDraft>({})
  const [fields, setFields] = createSignal<{ start: DateFieldState; end: DateFieldState }>({
    start: fieldFromDate(undefined),
    end: fieldFromDate(undefined),
  })
  const [position, setPosition] = createSignal<PopoverPosition>({ left: 0, top: 0 })
  // The month a typed date asks the calendar to show. A date typed into a field
  // is often far from the open window (another year), and a grid that does not
  // follow it leaves the reader unable to see what they just chose.
  const [reveal, setReveal] = createSignal<CalendarDate>()
  let triggerRef: HTMLButtonElement | undefined
  let dialogRef: HTMLDivElement | undefined
  let endInputRef: HTMLInputElement | undefined
  const container = useOverlayContainer(open, () => triggerRef)
  const animate = isVisualRegression()
    ? false
    : !globalThis.window?.matchMedia?.('(prefers-reduced-motion: reduce)').matches

  const value = () => period ? currentPeriodValue(period, values) : { start: '', end: '' }

  const close = (restoreFocus = true) => {
    setOpen(false)
    if (restoreFocus) triggerRef?.focus()
  }

  const openPopover = () => {
    const next = draftFromValue(period ? currentPeriodValue(period, values) : { start: '', end: '' })
    setDraft(next)
    // Reset explicitly: the draft may be unchanged since the last open, which
    // would leave a previously typed (possibly invalid) text in place.
    setFields({ start: fieldFromDate(next.start), end: fieldFromDate(next.end) })
    setOpen(true)
  }

  // The typed fields mirror the draft: any draft change (calendar pick, a
  // fresh open, a preset) rewrites both texts and clears the invalid marks.
  // While the user is typing the draft does not move, so nothing clobbers the
  // in-progress text — only a successful blur/Enter commit does.
  const draftStartISO = () => draft().start ? formatISODate(draft().start!) : ''
  const draftEndISO = () => draft().end ? formatISODate(draft().end!) : ''
  createEffect(() => {
    const startISO = draftStartISO()
    const endISO = draftEndISO()
    setFields({
      start: fieldFromDate(parseISODate(startISO)),
      end: fieldFromDate(parseISODate(endISO)),
    })
  })

  const reposition = () => {
    const dialog = dialogRef
    const trigger = triggerRef
    if (!dialog || !trigger) return
    const anchor = trigger.getBoundingClientRect()
    const rect = dialog.getBoundingClientRect()
    const next = positionPopover(
      anchor,
      { width: rect.width, height: rect.height },
      { width: globalThis.innerWidth || 1024, height: globalThis.innerHeight || 768 },
    )
    setPosition((current) => (current.left === next.left && current.top === next.top ? current : next))
  }

  createEffect(on(container, (current) => {
    if (current) reposition()
  }))

  createEffect(() => {
    const current = container()
    if (!current) return
    let frame = globalThis.requestAnimationFrame(() => {
      frame = globalThis.requestAnimationFrame(reposition)
    })
    const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(reposition)
    if (dialogRef) observer?.observe(dialogRef)
    globalThis.addEventListener('resize', reposition)
    const fonts = (globalThis.document as Document & { fonts?: FontFaceSet }).fonts
    void fonts?.ready.then(reposition)
    onCleanup(() => {
      globalThis.cancelAnimationFrame(frame)
      observer?.disconnect()
      globalThis.removeEventListener('resize', reposition)
    })
  })

  createEffect(on(container, (current) => {
    if (current) dialogRef?.focus()
  }))

  createEffect(() => {
    if (!open() || typeof document === 'undefined') return
    const onKeyDown = (event: globalThis.KeyboardEvent) => {
      // Ctrl/Cmd+Enter anywhere in the popover — the grid, a preset, the
      // footer — applies the draft, so a range drawn with the mouse does not
      // need a trip to the Apply button either. The fields handle it
      // themselves first, committing the text being typed.
      if (applyShortcut(event)) {
        event.preventDefault()
        event.stopPropagation()
        if (draftComplete()) applyDraft()
        return
      }
      if (event.key !== 'Escape') return
      event.stopPropagation()
      close()
    }
    document.addEventListener('keydown', onKeyDown, true)
    onCleanup(() => document.removeEventListener('keydown', onKeyDown, true))
  })

  // Calendar picks build the draft and nothing else: the popover has exactly
  // one commit path (Apply), so a mis-clicked start date costs a correction
  // rather than an applied period and a document refetch. The rail's presets
  // are the deliberate exception — a single unambiguous click.
  const onPick = (selection: RangeSelection) => {
    setDraft(selection.draft)
  }

  const cancel = () => {
    const applied = draftFromValue(period ? currentPeriodValue(period, values) : { start: '', end: '' })
    setDraft(applied)
    setFields({ start: fieldFromDate(applied.start), end: fieldFromDate(applied.end) })
    close()
  }

  const applyValue = (next: PeriodValue, preset?: string) => {
    if (props.onChange) props.onChange(next, preset)
    else setPeriod(props.filter, next)
    if (open()) close(false)
  }

  // Typed entry updates the in-progress draft only; the calendar commits on
  // its second click, typed edits commit through the explicit Apply button —
  // mirroring the legacy picker's From/To inputs plus Apply. A field's text
  // parses into the draft on blur or Enter; text that does not parse marks
  // the field invalid and leaves the draft (the last valid range) untouched.
  //
  // The mask runs on every keystroke (`input`, not `change`, which a browser
  // only fires on blur): the dots appear as the digits are typed, and a field
  // that reaches a full valid date moves the draft — and the grid — at once,
  // so Apply is ready without first having to leave the field.
  const onFieldInput = (edge: 'start' | 'end', input: HTMLInputElement) => {
    const text = maskDisplayInput(input.value)
    if (input.value !== text) input.value = text
    const complete = text.length === 10
    const parsed = complete ? parseDisplayDate(text) : undefined
    // A full but impossible date («31.02.2025») is flagged as soon as its last
    // digit lands, not only once the reader has moved on.
    setFields((current) => ({ ...current, [edge]: { text, invalid: complete && !parsed } }))
    if (parsed) placeDate(edge, parsed)
  }

  // A finished date that crosses the other bound is never an error. An end
  // before the start is the same range typed back to front, so the bounds
  // swap. A start after the end is a new range being typed from its first
  // date: the stale end clears and the To field asks for the new one.
  const placeDate = (edge: 'start' | 'end', date: CalendarDate) => {
    setDraft((current) => {
      if (edge === 'start') {
        return current.end && compareDates(date, current.end) > 0 ? { start: date } : { start: date, end: current.end }
      }
      return current.start && compareDates(date, current.start) < 0
        ? { start: date, end: current.start }
        : { start: current.start, end: date }
    })
    setReveal(date)
  }

  const syncFields = () => setFields({ start: fieldFromDate(draft().start), end: fieldFromDate(draft().end) })

  // A paste that holds dates is read as dates, not as keystrokes for the mask:
  // two of them fill the whole range whichever field took the paste, one fills
  // this field in any common spelling. Anything else pastes as typed digits.
  const onFieldPaste = (edge: 'start' | 'end') => (event: ClipboardEvent) => {
    const dates = parsePastedDates(event.clipboardData?.getData('text') ?? '')
    if (dates.length === 0) return
    event.preventDefault()
    if (dates.length >= 2) {
      const [first, second] = [dates[0]!, dates[1]!]
      const ordered = compareDates(first, second) <= 0 ? { start: first, end: second } : { start: second, end: first }
      setDraft(ordered)
      setReveal(ordered.start)
    } else {
      placeDate(edge, dates[0]!)
    }
    syncFields()
  }

  const commitField = (edge: 'start' | 'end') => {
    const text = fields()[edge].text.trim()
    if (text === '') {
      setDraft((current) => (edge === 'start' ? { end: current.end } : { start: current.start }))
      setFields((current) => ({ ...current, [edge]: { text: '', invalid: false } }))
      return
    }
    const parsed = parseDisplayDate(text)
    if (!parsed) {
      setFields((current) => ({ ...current, [edge]: { text, invalid: true } }))
      return
    }
    placeDate(edge, parsed)
    syncFields()
  }

  // ArrowUp/ArrowDown step the part of the date under the caret. The bounds
  // are set as stepped, without the swap rule: a key held through the other
  // bound should not flip the range under the reader's fingers.
  const stepField = (edge: 'start' | 'end', input: HTMLInputElement, direction: 1 | -1) => {
    const text = input.value.trim()
    const typed = parseDisplayDate(text)
    if (text !== '' && !typed) return false
    const caret = input.selectionStart === 0 && input.selectionEnd === input.value.length ? 0 : input.selectionStart ?? 0
    const base = typed ?? draft()[edge] ?? (edge === 'end' ? draft().start : draft().end) ?? resolvedToday()
    const next = clampDate(typed ? stepDateSegment(base, caret, direction) : base, min(), max())
    const nextText = formatDisplayDate(next)
    input.value = nextText
    setDraft((current) => (edge === 'start' ? { start: next, end: current.end } : { start: current.start, end: next }))
    setFields((current) => ({ ...current, [edge]: { text: nextText, invalid: false } }))
    setReveal(next)
    const [from, to] = segmentRanges[dateSegment(caret)]
    globalThis.requestAnimationFrame(() => input.setSelectionRange(from, to))
    return true
  }

  // Enter walks the form the way it reads: in From it moves on to To, in To it
  // applies — typing a range never needs the mouse. Ctrl/Cmd+Enter applies
  // from either field.
  const onFieldKeyDown = (edge: 'start' | 'end') => (event: KeyboardEvent) => {
    if (event.key === 'ArrowUp' || event.key === 'ArrowDown') {
      if (stepField(edge, event.currentTarget as HTMLInputElement, event.key === 'ArrowUp' ? 1 : -1)) event.preventDefault()
      return
    }
    if (event.key !== 'Enter') return
    event.preventDefault()
    event.stopPropagation()
    commitField(edge)
    if (fields()[edge].invalid) return
    if (edge === 'start' && !applyShortcut(event)) {
      endInputRef?.focus()
      return
    }
    if (draftComplete()) applyDraft()
  }

  const applyShortcut = (event: KeyboardEvent) => event.key === 'Enter' && (event.ctrlKey || event.metaKey)


  // Focus selects the whole date: the common edit is replacing it, and a caret
  // dropped mid-way through a masked «01.01.2025» makes that a chore.
  const selectOnFocus = (event: FocusEvent) => {
    const input = event.currentTarget as HTMLInputElement
    globalThis.requestAnimationFrame(() => {
      if (globalThis.document?.activeElement === input) input.select()
    })
  }

  const applyDraft = () => {
    // An invalid typed field reverts to the last valid draft value instead of
    // silently applying something other than what the field shows.
    if (fields().start.invalid || fields().end.invalid) {
      setFields({ start: fieldFromDate(draft().start), end: fieldFromDate(draft().end) })
      return
    }
    const current = draft()
    if (current.start && current.end && compareDates(current.start, current.end) <= 0) {
      applyValue({ start: formatISODate(current.start), end: formatISODate(current.end) })
    }
  }

  const resolvedToday = () => props.today ?? localToday()
  const presets = period ? declaredPresets(period) : []
  const relativePresets = () => period ? popoverPresets(period, resolvedToday(), translate, presets) : []
  const toDatePresets = () => relativePresets().filter((preset) => !preset.past)
  const pastPresets = () => relativePresets().filter((preset) => preset.past)
  const draftComplete = createMemo(() => {
    const current = draft()
    return Boolean(current.start && current.end && compareDates(current.start, current.end) <= 0)
  })

  const allTime = translate('filter.period.allTime', 'All time')
  const start = () => parseISODate(value().start)
  const end = () => parseISODate(value().end)
  const triggerLabel = () => value().start === '' && value().end === ''
    ? (props.inheritLabel || allTime)
    : start() && end()
      ? compactRangeLabel(start()!, end()!)
      : translate('filter.period.custom', 'Custom range')
  const min = () => period?.min ? parseISODate(period.min) : undefined
  const max = () => period?.max ? parseISODate(period.max) : undefined

  // A greyed-out day says why it is grey: the document has no data before its
  // first or after its last day. The footer states it while the pointer is on
  // such a day, so the reader is not left guessing whether the grid is broken.
  const [unavailable, setUnavailable] = createSignal<string>()
  const describeUnavailable = (date: CalendarDate) => {
    if (min() && compareDates(date, min()!) < 0) {
      return translate('calendar.availableFrom', 'Data is available from {date}', { date: formatDisplayDate(min()!) })
    }
    if (max() && compareDates(date, max()!) > 0) {
      return translate('calendar.availableUntil', 'Data is available until {date}', { date: formatDisplayDate(max()!) })
    }
    return undefined
  }

  // The rail marks the preset a typed or drawn draft happens to equal, so a
  // reader who typed 01.01.2025 – 31.12.2025 sees it is simply «Last year».
  const draftValue = () => draftComplete()
    ? { start: formatISODate(draft().start!), end: formatISODate(draft().end!) }
    : undefined
  const matchesDraft = (preset: RenderablePreset) => {
    const current = draftValue()
    return Boolean(current && sameValue(preset.value, current) && !sameValue(preset.value, value()))
  }
  const applyKeys = /Mac|iPhone|iPad/.test(globalThis.navigator?.platform ?? '') ? '⌘↵' : 'Ctrl+Enter'

  const presetButton = (preset: RenderablePreset) => (
    <button
      aria-pressed={sameValue(preset.value, value())}
      class="lens-filter-preset"
      data-match={matchesDraft(preset) || undefined}
      onClick={() => applyValue(preset.value, preset.id)}
      type="button"
    >
      <PresetIcon glyph={preset.icon} />
      <span class="lens-filter-preset-label">{preset.label}</span>
    </button>
  )

  // A step is offered only for a resolved range: "all time" has no length to
  // step by, and a step landing wholly outside the document's own bounds is not
  // a period this dashboard can show.
  const step = (direction: 1 | -1) => {
    if (!start() || !end()) return undefined
    const next = shiftPeriodRange(start()!, end()!, direction, resolvedToday())
    if (min() && compareDates(next.end, min()!) < 0) return undefined
    if (max() && compareDates(next.start, max()!) > 0) return undefined
    return next
  }
  const stepBack = () => step(-1)
  const stepForward = () => step(1)
  const stepLabel = (target: { start: CalendarDate; end: CalendarDate } | undefined, label: string) =>
    target ? `${label}: ${compactRangeLabel(target.start, target.end)}` : label

  return (
    <div
      aria-label={props.filter.label || translate('filter.bar.label', 'Dashboard filters')}
      class="lens-period-filter"
      data-filter-id={props.filter.id}
      role="group"
    >
      {/* One control that states the period and two that move it. The arrows
          carry what six year chips used to: the period before this one, in
          ~210px instead of ~600, and they keep working on a range a reader drew
          by hand or on a dashboard that declares no presets at all. */}
      <button
        aria-label={stepLabel(stepBack(), translate('filter.period.previous', 'Previous period'))}
        class="lens-filter-step"
        data-tip={stepBack() ? compactRangeLabel(stepBack()!.start, stepBack()!.end) : undefined}
        disabled={!stepBack()}
        onClick={() => stepBack() && applyValue({ start: formatISODate(stepBack()!.start), end: formatISODate(stepBack()!.end) })}
        type="button"
      >
        <CaretLeft size={12} />
      </button>
      <button
        aria-expanded={open()}
        aria-haspopup="dialog"
        aria-label={`${translate('filter.period.open', 'Change period')}: ${triggerLabel()}`}
        class="lens-filter-trigger"
        onClick={() => (open() ? close(false) : openPopover())}
        ref={(el) => { triggerRef = el }}
        type="button"
      >
        <CalendarBlank className="lens-filter-trigger-icon" size={14} />
        {/* The resolved range is always printed. It used to appear only for a
            custom range, so with a preset applied the one fact a report reader
            checks before quoting a number — which days these are — lived in the
            trigger's aria-label. «30 дней» is not a period; 03.07.2026 –
            01.08.2026 is. */}
        <span class="lens-filter-trigger-label">{triggerLabel()}</span>
        <CaretDown className="lens-filter-trigger-caret" size={11} />
      </button>
      <button
        aria-label={stepLabel(stepForward(), translate('filter.period.next', 'Next period'))}
        class="lens-filter-step"
        data-tip={stepForward() ? compactRangeLabel(stepForward()!.start, stepForward()!.end) : undefined}
        disabled={!stepForward()}
        onClick={() => stepForward() && applyValue({ start: formatISODate(stepForward()!.start), end: formatISODate(stepForward()!.end) })}
        type="button"
      >
        <CaretRight size={12} />
      </button>
      <Show when={open() && container()}>
        <Portal mount={container()}>
          <div aria-hidden="true" class="lens-filter-scrim" onMouseDown={() => close(false)} />
          <div
            aria-label={props.filter.label || translate('calendar.label', 'Calendar')}
            aria-modal="false"
            class={`lens-filter-popover${animate ? ' lens-filter-popover-enter' : ''}`}
            ref={(el) => { dialogRef = el }}
            role="dialog"
            style={{ left: `${position().left}px`, top: `${position().top}px` }}
            tabIndex={-1}
          >
            {(presets.length > 0 || relativePresets().length > 0 || period?.allowEmpty) && (
              // The rail leads with the producer's own periods, unheaded because
              // a list of years names itself, then two headed groups of relative
              // ones — still running, then completed. All time closes the
              // completed group as its last entry: it is the widest finished
              // period this dashboard can be read over, not a group of one.
              <div class="lens-filter-popover-side">
                <For each={presets}>{presetButton}</For>
                <Show when={toDatePresets().length > 0}>
                  <span class="lens-filter-preset-heading">
                    {translate('filter.period.quickSelect', 'Quick select')}
                  </span>
                </Show>
                <For each={toDatePresets()}>{presetButton}</For>
                <Show when={pastPresets().length > 0}>
                  <span class="lens-filter-preset-heading">
                    {translate('filter.period.completed', 'Completed')}
                  </span>
                </Show>
                <For each={pastPresets()}>{presetButton}</For>
                <Show when={period?.allowEmpty}>
                  <button
                    aria-pressed={value().start === '' && value().end === ''}
                    class="lens-filter-preset lens-filter-preset-clear"
                    onClick={() => applyValue({ start: '', end: '' })}
                    type="button"
                  >
                    <PresetIcon glyph={InfinityLoop} />
                    <span class="lens-filter-preset-label">{allTime}</span>
                  </button>
                </Show>
              </div>
            )}
            <div class="lens-filter-popover-main">
              <Calendar
                describeUnavailable={describeUnavailable}
                draft={draft()}
                locale={locale}
                max={max()}
                min={min()}
                onPick={onPick}
                onUnavailableHover={setUnavailable}
                reveal={reveal()}
                today={props.today}
                translate={translate}
              />
              <div class="lens-filter-range">
                <label class="lens-filter-range-field">
                  <span class="lens-filter-range-caption">{translate('filter.period.from', 'From')}</span>
                  <span class="lens-filter-range-input" data-invalid={fields().start.invalid || undefined}>
                    <CalendarBlank className="lens-filter-range-icon" size={14} />
                    <input
                      aria-invalid={fields().start.invalid || undefined}
                      autocomplete="off"
                      class="lens-filter-input"
                      inputmode="numeric"
                      maxLength={10}
                      onBlur={() => commitField('start')}
                      onFocus={selectOnFocus}
                      onInput={(event) => onFieldInput('start', event.currentTarget)}
                      onKeyDown={onFieldKeyDown('start')}
                      onPaste={onFieldPaste('start')}
                      placeholder={translate('filter.period.dateFormat', 'dd.mm.yyyy')}
                      type="text"
                      value={fields().start.text}
                    />
                  </span>
                </label>
                <span aria-hidden="true" class="lens-filter-range-sep">—</span>
                <label class="lens-filter-range-field">
                  <span class="lens-filter-range-caption">{translate('filter.period.to', 'To')}</span>
                  <span class="lens-filter-range-input" data-invalid={fields().end.invalid || undefined}>
                    <CalendarBlank className="lens-filter-range-icon" size={14} />
                    <input
                      aria-invalid={fields().end.invalid || undefined}
                      autocomplete="off"
                      class="lens-filter-input"
                      inputmode="numeric"
                      maxLength={10}
                      onBlur={() => commitField('end')}
                      onFocus={selectOnFocus}
                      onInput={(event) => onFieldInput('end', event.currentTarget)}
                      onKeyDown={onFieldKeyDown('end')}
                      onPaste={onFieldPaste('end')}
                      placeholder={translate('filter.period.dateFormat', 'dd.mm.yyyy')}
                      ref={(el) => { endInputRef = el }}
                      type="text"
                      value={fields().end.text}
                    />
                  </span>
                </label>
              </div>
              {/* The footer states what the draft currently is — the day count
                  once it is a range, the next step while it is not — so the
                  summary has a home instead of dangling under the grid. */}
              <div class="lens-filter-popover-footer">
                <span aria-hidden="true" class="lens-filter-summary-badge">
                  <Clock size={14} />
                </span>
                <span
                  class="lens-filter-summary"
                  data-complete={(draftComplete() && !unavailable()) || undefined}
                  data-unavailable={unavailable() ? true : undefined}
                >
                  {unavailable() ?? rangeHint(draft(), translate)}
                </span>
                <button
                  class="lens-filter-chip lens-filter-cancel"
                  onClick={cancel}
                  type="button"
                >
                  {translate('filter.period.cancel', 'Cancel')}
                </button>
                <button
                  aria-keyshortcuts="Control+Enter Meta+Enter"
                  class="lens-filter-chip lens-filter-apply"
                  disabled={!draftComplete()}
                  onClick={applyDraft}
                  title={`${translate('filter.period.apply', 'Apply')} (${applyKeys})`}
                  type="button"
                >
                  {translate('filter.period.apply', 'Apply')}
                </button>
              </div>
            </div>
          </div>
        </Portal>
      </Show>
    </div>
  )
}
