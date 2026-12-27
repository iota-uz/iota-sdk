
import { createEffect, createSignal, createMemo, For, on, Show } from 'solid-js'
import { CaretLeft, CaretRight } from '../icons'
import type { TranslationVars } from '../runtime'
import {
  addMonths,
  clampDate,
  compareDates,
  dayLabel,
  daysInMonth,
  firstDayOfWeek,
  keyboardTarget,
  monthGrid,
  monthLabel,
  monthShortLabels,
  rangeDayState,
  selectDay,
  sameDate,
  weekdayLabels,
  yearBlock,
  type CalendarDate,
  type CalendarKey,
  type RangeDraft,
  type RangeSelection,
} from './model'

export interface CalendarProps {
  locale: string
  draft: RangeDraft
  min?: CalendarDate
  max?: CalendarDate
  /** Fixed "today" for deterministic stories and visual regression. */
  today?: CalendarDate
  /**
   * A date chosen outside the grid (typed into a field). When it lies outside
   * the visible window the calendar moves to show it; a date already on screen
   * leaves the window where it is.
   */
  reveal?: CalendarDate
  onPick: (selection: RangeSelection) => void
  /** Why a day outside min/max cannot be picked («Data is available from …»). */
  describeUnavailable?: (date: CalendarDate) => string | undefined
  /** Reports that reason while the pointer rests on such a day, undefined after. */
  onUnavailableHover?: (reason: string | undefined) => void
  translate: (key: string, fallback: string, vars?: TranslationVars) => string
}

const navigationKeys: ReadonlyArray<CalendarKey> = [
  'ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End',
]

function startOfMonth(date: CalendarDate): CalendarDate {
  return { year: date.year, month: date.month, day: 1 }
}

function inMonth(date: CalendarDate, month: CalendarDate): boolean {
  return date.year === month.year && date.month === month.month
}

/**
 * The viewer's wall-clock date. Only ever decides which months the calendar
 * opens on and the today marker — a display default, never a wire value.
 */
function localToday(): CalendarDate {
  const now = new Date()
  return { year: now.getFullYear(), month: now.getMonth() + 1, day: now.getDate() }
}

/** The day grid, or the month/year jump panel that temporarily replaces it. */
type CalendarView = 'days' | 'months' | 'years'

/**
 * A range calendar on the Lens design tokens: one month at a time, stepped by
 * the carets beside its heading. Deep jumps go through the month/year panel
 * behind the heading. The day cells form a roving-tabindex ARIA grid: arrows
 * move by day and week, PageUp/PageDown by month, Home/End to the locale's
 * week bounds, Enter/Space picks. Out-of-month padding days are blank
 * placeholders. Month changes and selections are announced through a polite
 * live region.
 */
export function Calendar(props: CalendarProps) {
  const firstDay = firstDayOfWeek(props.locale)
  const resolvedToday = () => props.today ?? localToday()
  // The month a range ends in is the one a reader opens the picker to check.
  const initialFocus = clampDate(props.draft.end ?? props.draft.start ?? resolvedToday(), props.min, props.max)
  const [focused, setFocused] = createSignal<CalendarDate>(initialFocus)
  const [visibleMonth, setVisibleMonth] = createSignal<CalendarDate>(startOfMonth(initialFocus))
  const [hover, setHover] = createSignal<CalendarDate>()
  const [announcement, setAnnouncement] = createSignal('')
  const [view, setView] = createSignal<CalendarView>('days')
  const [panelYear, setPanelYear] = createSignal(initialFocus.year)
  let daysRef: HTMLDivElement | undefined
  let focusPending = false

  const visible = (date: CalendarDate) => inMonth(date, visibleMonth())

  const disabled = (date: CalendarDate) => (
    (props.min !== undefined && compareDates(date, props.min) < 0) ||
    (props.max !== undefined && compareDates(date, props.max) > 0)
  )

  const showMonth = (month: CalendarDate) => {
    setVisibleMonth(startOfMonth(month))
    setAnnouncement(monthLabel(props.locale, month.year, month.month))
  }

  const moveFocus = (date: CalendarDate) => {
    const target = clampDate(date, props.min, props.max)
    setFocused(target)
    focusPending = true
    if (!visible(target)) showMonth(target)
  }

  createEffect(on(() => props.reveal, (date) => {
    if (!date) return
    const target = clampDate(date, props.min, props.max)
    setView('days')
    setFocused(target)
    if (!visible(target)) showMonth(target)
  }, { defer: true }))

  // Focus follows the roving cell after keyboard movement, once the cell for
  // the (possibly new) month exists in the DOM.
  createEffect(() => {
    void focused()
    void visibleMonth()
    if (!focusPending) return
    focusPending = false
    const cell = daysRef?.querySelector<HTMLElement>('[data-focused="true"]')
    cell?.focus()
  })

  const pick = (date: CalendarDate) => {
    if (disabled(date)) return
    const selection = selectDay(props.draft, date)
    setHover(undefined)
    setFocused(date)
    if (selection.complete) {
      setAnnouncement(props.translate('calendar.announceRange', 'Selected {start} to {end}', {
        start: dayLabel(props.locale, selection.complete.start),
        end: dayLabel(props.locale, selection.complete.end),
      }))
    } else if (selection.draft.start) {
      setAnnouncement(props.translate('calendar.announceStart', '{date} chosen as range start', {
        date: dayLabel(props.locale, selection.draft.start),
      }))
    }
    props.onPick(selection)
  }

  const onKeyDown = (event: KeyboardEvent) => {
    // Ctrl/Cmd+Enter belongs to the popover (apply), not to the focused day.
    if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) return
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      pick(focused())
      return
    }
    if (!(navigationKeys as ReadonlyArray<string>).includes(event.key)) return
    event.preventDefault()
    moveFocus(keyboardTarget(focused(), event.key as CalendarKey, firstDay))
  }

  const weekdays = weekdayLabels(props.locale, firstDay)
  const heading = () => monthLabel(props.locale, visibleMonth().year, visibleMonth().month)
  const weeks = createMemo(() => monthGrid(visibleMonth().year, visibleMonth().month, firstDay))
  // The roving tab stop when the focused date is outside the visible month.
  const fallbackTab = () => weeks().flat().find((cell) => cell.inMonth && !disabled(cell.date))?.date

  const monthNav = (offset: number) => {
    showMonth(addMonths(visibleMonth(), offset))
    setFocused((current) => clampDate(addMonths(current, offset), props.min, props.max))
  }

  const openMonthPanel = (year: number) => {
    setPanelYear(year)
    setView('months')
  }

  /** A whole month is unreachable when it falls entirely outside min/max. */
  const monthDisabled = (year: number, month: number) => (
    (props.min !== undefined && compareDates({ year, month, day: daysInMonth(year, month) }, props.min) < 0) ||
    (props.max !== undefined && compareDates({ year, month, day: 1 }, props.max) > 0)
  )

  const yearDisabled = (year: number) => (
    (props.min !== undefined && year < props.min.year) || (props.max !== undefined && year > props.max.year)
  )

  /**
   * A month (or a quarter: three months) picked in the jump panel is chosen
   * whole — the unit insurance periods are actually cut on, which otherwise
   * took a click on the 1st, a page through the grid and a click on the 30th.
   * Shift extends the current draft to cover it instead, and keeps the panel
   * open so «January to May» is two clicks; a plain pick shows the result on
   * the day grid.
   */
  const pickMonths = (first: number, count: number, extend: boolean) => {
    const year = panelYear()
    const monthStart = clampDate({ year, month: first, day: 1 }, props.min, props.max)
    const last = first + count - 1
    const monthEnd = clampDate({ year, month: last, day: daysInMonth(year, last) }, props.min, props.max)
    let start = monthStart
    let end = monthEnd
    const draftEnd = props.draft.end ?? props.draft.start
    if (extend && props.draft.start && draftEnd) {
      if (compareDates(props.draft.start, start) < 0) start = props.draft.start
      if (compareDates(draftEnd, end) > 0) end = draftEnd
    }
    setAnnouncement(props.translate('calendar.announceRange', 'Selected {start} to {end}', {
      start: dayLabel(props.locale, start),
      end: dayLabel(props.locale, end),
    }))
    props.onPick({ draft: { start, end }, complete: { start, end } })
    if (extend) return
    setVisibleMonth({ year, month: first, day: 1 })
    setFocused(start)
    setView('days')
  }

  /** The month cell lies wholly inside the draft range. */
  const monthChosen = (year: number, month: number) => {
    const { start, end } = props.draft
    if (!start || !end) return false
    const first = clampDate({ year, month, day: 1 }, props.min, props.max)
    const last = clampDate({ year, month, day: daysInMonth(year, month) }, props.min, props.max)
    return compareDates(start, first) <= 0 && compareDates(end, last) >= 0
  }

  const jumpHeading = createMemo(() => {
    void view()
    const years = yearBlock(panelYear())
    const monthsView = view() === 'months'
    return monthsView ? String(panelYear()) : `${years[0]} – ${years[years.length - 1]}`
  })
  const jumpStep = createMemo(() => view() === 'months' ? 1 : 12)
  const monthNames = monthShortLabels(props.locale)

  // The jump panel takes the day grid's place: months for one year, or the
  // twelve-year block that year sits in. It is the only way to travel far,
  // which is why the heading that opens it is a button.
  return (
    <Show
      when={view() === 'days'}
      fallback={
        <div class="lens-calendar" data-view={view()}>
          <div class="lens-calendar-jump" data-view={view()}>
            <div class="lens-calendar-header">
              <button
                aria-label={props.translate('calendar.prevPage', 'Previous')}
                class="lens-calendar-nav"
                onClick={() => setPanelYear((current) => current - jumpStep())}
                type="button"
              >
                <CaretLeft size={14} />
              </button>
              <button
                class="lens-calendar-month"
                onClick={() => setView(view() === 'months' ? 'years' : 'months')}
                type="button"
              >
                {jumpHeading()}
              </button>
              <button
                aria-label={props.translate('calendar.nextPage', 'Next')}
                class="lens-calendar-nav"
                onClick={() => setPanelYear((current) => current + jumpStep())}
                type="button"
              >
                <CaretRight size={14} />
              </button>
            </div>
            <div class="lens-calendar-jump-grid">
              <Show
                when={view() === 'months'}
                fallback={
                  <For each={yearBlock(panelYear())}>
                    {(year) => (
                      <button
                        aria-pressed={year === visibleMonth().year}
                        class="lens-calendar-jump-cell"
                        disabled={yearDisabled(year)}
                        onClick={() => { setPanelYear(year); setView('months') }}
                        type="button"
                      >
                        {year}
                      </button>
                    )}
                  </For>
                }
              >
                {/* Each row of three months is a quarter, so the row leads with
                    the quarter itself: one click takes all three. */}
                <For each={[1, 2, 3, 4]}>
                  {(quarter) => {
                    const first = (quarter - 1) * 3 + 1
                    return (
                      <>
                        <button
                          aria-pressed={[0, 1, 2].every((offset) => monthChosen(panelYear(), first + offset))}
                          class="lens-calendar-jump-cell lens-calendar-jump-quarter"
                          disabled={[0, 1, 2].every((offset) => monthDisabled(panelYear(), first + offset))}
                          onClick={(event) => pickMonths(first, 3, event.shiftKey)}
                          type="button"
                        >
                          {props.translate('calendar.quarter', 'Q{quarter}', { quarter })}
                        </button>
                        <For each={monthNames.slice(first - 1, first + 2)}>
                          {(name, index) => (
                            <button
                              aria-pressed={monthChosen(panelYear(), first + index())}
                              class="lens-calendar-jump-cell"
                              disabled={monthDisabled(panelYear(), first + index())}
                              onClick={(event) => pickMonths(first + index(), 1, event.shiftKey)}
                              type="button"
                            >
                              {name}
                            </button>
                          )}
                        </For>
                      </>
                    )
                  }}
                </For>
              </Show>
            </div>
          </div>
          <div aria-live="polite" class="lens-visually-hidden" role="status">{announcement()}</div>
        </div>
      }
    >
      <div class="lens-calendar" data-view="days">
        <div class="lens-calendar-header">
          <button
            aria-label={props.translate('calendar.prevMonth', 'Previous month')}
            class="lens-calendar-nav"
            onClick={() => monthNav(-1)}
            type="button"
          >
            <CaretLeft size={14} />
          </button>
          <button
            aria-label={`${props.translate('calendar.chooseMonth', 'Choose month')}: ${heading()}`}
            class="lens-calendar-month"
            onClick={() => openMonthPanel(visibleMonth().year)}
            type="button"
          >
            {heading()}
          </button>
          <button
            aria-label={props.translate('calendar.nextMonth', 'Next month')}
            class="lens-calendar-nav"
            onClick={() => monthNav(1)}
            type="button"
          >
            <CaretRight size={14} />
          </button>
        </div>
        {/* Keyboard navigation is delegated from the focusable day cells. */}
        <div
          aria-label={`${props.translate('calendar.label', 'Calendar')}, ${heading()}`}
          class="lens-calendar-grid"
          onKeyDown={onKeyDown}
          onMouseLeave={() => {
            setHover(undefined)
            props.onUnavailableHover?.(undefined)
          }}
          ref={(el) => { daysRef = el }}
          role="grid"
          tabIndex={-1}
        >
          <div class="lens-calendar-weekdays" role="row">
            <For each={weekdays}>
              {(label) => <span class="lens-calendar-weekday" role="columnheader">{label}</span>}
            </For>
          </div>
          <For each={weeks()}>
            {(week) => (
              <div class="lens-calendar-week" role="row">
                <For each={week}>
                  {(cell) => {
                    if (!cell.inMonth) return <span aria-hidden="true" class="lens-calendar-day" data-outside="true" />
                    const state = () => rangeDayState(cell.date, props.draft, hover())
                    const isFocusCell = () => sameDate(cell.date, visible(focused()) ? focused() : fallbackTab())
                    const cellDisabled = disabled(cell.date)
                    const reason = cellDisabled ? props.describeUnavailable?.(cell.date) : undefined
                    return (
                      <button
                        aria-disabled={cellDisabled || undefined}
                        aria-label={dayLabel(props.locale, cell.date)}
                        aria-selected={state() === 'start' || state() === 'end' || state() === 'inRange'}
                        class="lens-calendar-day"
                        data-focused={isFocusCell() || undefined}
                        data-state={state() === 'none' ? undefined : state()}
                        data-today={sameDate(cell.date, resolvedToday()) ? true : undefined}
                        onClick={() => pick(cell.date)}
                        onFocus={() => setFocused(cell.date)}
                        onMouseEnter={() => {
                          setHover(cellDisabled ? undefined : cell.date)
                          props.onUnavailableHover?.(reason)
                        }}
                        role="gridcell"
                        tabIndex={isFocusCell() ? 0 : -1}
                        title={reason}
                        type="button"
                      >
                        {cell.date.day}
                      </button>
                    )
                  }}
                </For>
              </div>
            )}
          </For>
        </div>
        <div aria-live="polite" class="lens-visually-hidden" role="status">{announcement()}</div>
      </div>
    </Show>
  )
}
