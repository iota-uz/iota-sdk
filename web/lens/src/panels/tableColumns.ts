import type { Frame, TableColumn } from '../contract'

/** From this many columns on, a reader gets to choose which of them to read. */
export const columnPickerThreshold = 8
/** Sections are the producer saying the columns are read in parts. */
const sectionedPickerThreshold = 5

const storagePrefix = 'lens.table.columns'

/** The columns a reader switched away from the producer's first view, by field. */
export type ColumnOverrides = Readonly<Record<string, boolean>>

export interface ColumnSection {
  /** The producer's section name; undefined for a table that declares none. */
  label?: string
  columns: TableColumn[]
}

/** The identity column names every row, so it is never offered for hiding. */
export function isChoosable(column: TableColumn, index: number): boolean {
  return index > 0 && column.field.trim() !== '' && column.label.trim() !== ''
}

/**
 * Whether a table offers the choice at all: when the producer sorted its
 * columns into sections or held some back, or when there are simply too many
 * to read at once. A four-column table with a column menu is chrome without a
 * question behind it.
 */
export function offersColumnChoice(columns: ReadonlyArray<TableColumn>): boolean {
  const choosable = columns.filter(isChoosable)
  return choosable.some(({ hidden }) => hidden)
    || choosable.length >= (choosable.some(({ group }) => group) ? sectionedPickerThreshold : columnPickerThreshold)
}

export function isShown(column: TableColumn, overrides: ColumnOverrides): boolean {
  // A field may be called «constructor»: only the reader's own choices count.
  return Object.hasOwn(overrides, column.field) ? overrides[column.field]! : !column.hidden
}

export function shownColumns(columns: ReadonlyArray<TableColumn>, overrides: ColumnOverrides): TableColumn[] {
  return columns.filter((column, index) => !isChoosable(column, index) || isShown(column, overrides))
}

/** Overrides equal to the producer's own choice are dropped, so "changed" means changed. */
export function withColumns(
  columns: ReadonlyArray<TableColumn>,
  overrides: ColumnOverrides,
  fields: ReadonlySet<string>,
  shown: boolean,
): ColumnOverrides {
  const next: Array<[string, boolean]> = []
  columns.forEach((column, index) => {
    if (!isChoosable(column, index)) return
    const value = fields.has(column.field) ? shown : isShown(column, overrides)
    if (value !== !column.hidden) next.push([column.field, value])
  })
  return Object.fromEntries(next)
}

/** Sections in the order their first column appears; unsectioned columns close the list. */
export function columnSections(columns: ReadonlyArray<TableColumn>, otherLabel: string): ColumnSection[] {
  const sections = new Map<string, TableColumn[]>()
  const loose: TableColumn[] = []
  columns.forEach((column, index) => {
    if (!isChoosable(column, index)) return
    const group = column.group?.trim()
    if (!group) {
      loose.push(column)
      return
    }
    const members = sections.get(group)
    if (members) members.push(column)
    else sections.set(group, [column])
  })
  const named: ColumnSection[] = [...sections].map(([label, members]) => ({ label, columns: members }))
  if (loose.length > 0) named.push({ label: named.length > 0 ? otherLabel : undefined, columns: loose })
  return named
}

function storageKey(dashboardId: string, panelId: string): string {
  return `${storagePrefix}.${dashboardId}.${panelId}`
}

/** A blocked or corrupted store must cost the reader a preference, not the table. */
export function readColumnOverrides(dashboardId: string, panelId: string): ColumnOverrides {
  try {
    const parsed: unknown = JSON.parse(globalThis.localStorage?.getItem(storageKey(dashboardId, panelId)) ?? '{}')
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return {}
    return Object.fromEntries(Object.entries(parsed).filter((entry): entry is [string, boolean] => typeof entry[1] === 'boolean'))
  } catch {
    return {}
  }
}

export function writeColumnOverrides(dashboardId: string, panelId: string, overrides: ColumnOverrides): void {
  try {
    if (Object.keys(overrides).length === 0) globalThis.localStorage?.removeItem(storageKey(dashboardId, panelId))
    else globalThis.localStorage?.setItem(storageKey(dashboardId, panelId), JSON.stringify(overrides))
  } catch {
    // The choice still holds for this visit.
  }
}

/** A heading or a name on two lines still scans as one row; on three it does not. */
const linesTarget = 2
const headingMaxChars = 18
const textMaxChars = 24
const identityMaxChars = 30
const sampledRows = 200
/** Prose beyond this many characters is cut to a few lines, with the rest a hover or a focus away. */
const proseClampChars = textMaxChars * 3
const proseClampLines = 3

/**
 * A closing word of a character or two («%», «ед.») on a line of its own names
 * nothing, so it stays with the word before it.
 */
export function headingText(label: string): string {
  return label.trim().replace(/\s+(\S{1,3})$/u, '\u00A0$1')
}

/** The lines a text cell may take: the producer's, or three for a paragraph. */
export function cellClamp(column: TableColumn, value: unknown): number | undefined {
  if (column.clamp) return column.clamp
  return column.cell.kind === 'plain' && textOf(value).length > proseClampChars ? proseClampLines : undefined
}

function textOf(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

/** The fewest characters a line needs for the text to settle in two of them, no word broken. */
function lineChars(text: string): number {
  return text.trim().split(/[ \t\n]+/u).reduce((longest, word) => Math.max(longest, word.length), Math.ceil(text.trim().length / linesTarget))
}

/**
 * The width below which a column stops being readable.
 *
 * Automatic table layout gives a numeric column its full unwrapped width and
 * then squeezes whatever holds prose, because prose *can* wrap: a class name
 * ended up as six one-word lines beside amounts with room to spare. The floor
 * is measured from the content instead: enough characters for the text (up to
 * a cap) and for its heading to settle in about two lines. Anything more would
 * send a table sideways that only had to wrap. It is bounded by the
 * container as well, so a phone never spends the screen on one column.
 */
export function columnMinWidth(column: TableColumn, index: number, frame: Frame, rightAligned: boolean): string {
  if (column.widthPx) return `${column.widthPx}px`
  const heading = Math.min(headingMaxChars, lineChars(headingText(column.label)))
  if (rightAligned) return `calc(${heading}ch + 1.5rem)`
  const position = frame.columns.findIndex((candidate) => candidate.name === column.field)
  const longest = position < 0
    ? lineChars(textOf(column.text))
    : frame.rows.slice(0, sampledRows).reduce((length, row) => Math.max(length, lineChars(textOf(row[position]))), 0)
  const text = Math.min(index === 0 ? identityMaxChars : textMaxChars, longest)
  const width = `${Math.max(heading, text)}ch + 1.5rem`
  // The first column stays put while the rest scroll under it, so it may not
  // spend the screen; the others only have to be readable once scrolled to.
  return index === 0 ? `min(${width}, max(10rem, 22cqi))` : `min(${width}, max(9rem, 30cqi))`
}
