import { cleanup, fireEvent, render, screen, waitFor, within } from '@solidjs/testing-library'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { DashboardDocument, Panel, TableColumn } from '../contract'
import { DashboardRuntimeProvider, DocumentProvider } from '../runtime'
import { TablePanel } from './TablePanel'
import {
  cellClamp, columnMinWidth, columnSections, headingText, offersColumnChoice, readColumnOverrides, shownColumns, withColumns, writeColumnOverrides,
} from './tableColumns'

const column = (field: string, extra: Partial<TableColumn> = {}): TableColumn => ({ field, label: field, cell: { kind: 'plain' }, ...extra })
const fields = (columns: ReadonlyArray<TableColumn>) => columns.map(({ field }) => field)

const columns = [
  column('product'),
  column('claims', { group: 'Volume' }),
  column('share', { group: 'Volume', hidden: true }),
  column('paid', { group: 'Money' }),
  column('note'),
]

describe('table columns a reader can choose', () => {
  it('offers the choice only where there is one to make', () => {
    expect(offersColumnChoice([column('a'), column('b'), column('c')])).toBe(false)
    expect(offersColumnChoice([column('a'), column('b', { hidden: true })])).toBe(true)
    // Eight besides the name of the row, or five once they are sectioned.
    const many = (count: number, group?: string) => [column('id'), ...Array.from({ length: count }, (_, index) => column(`f${index}`, { group }))]
    expect(offersColumnChoice(many(7))).toBe(false)
    expect(offersColumnChoice(many(8))).toBe(true)
    expect(offersColumnChoice(many(5, 'Volume'))).toBe(true)
  })

  it('starts from the producer view and keeps only what differs from it', () => {
    expect(fields(shownColumns(columns, {}))).toEqual(['product', 'claims', 'paid', 'note'])
    const added = withColumns(columns, {}, new Set(['share']), true)
    expect(added).toEqual({ share: true })
    expect(fields(shownColumns(columns, added))).toEqual(['product', 'claims', 'share', 'paid', 'note'])
    expect(withColumns(columns, added, new Set(['share']), false)).toEqual({})
  })

  it('never hides the column that names the rows', () => {
    const none = withColumns(columns, {}, new Set(fields(columns)), false)
    expect(fields(shownColumns(columns, none))).toEqual(['product'])
  })

  it('lists sections in reading order and closes with the unsectioned columns', () => {
    expect(columnSections(columns, 'Other').map(({ label, columns: members }) => [label, fields(members)])).toEqual([
      ['Volume', ['claims', 'share']], ['Money', ['paid']], ['Other', ['note']],
    ])
    expect(columnSections([column('id'), column('a')], 'Other')[0]?.label).toBeUndefined()
  })

  it('survives a corrupted store', () => {
    localStorage.setItem('lens.table.columns.board.table', '{"a":')
    expect(readColumnOverrides('board', 'table')).toEqual({})
    localStorage.setItem('lens.table.columns.board.table', '{"a":true,"b":"yes"}')
    expect(readColumnOverrides('board', 'table')).toEqual({ a: true })
    writeColumnOverrides('board', 'table', {})
    expect(localStorage.getItem('lens.table.columns.board.table')).toBeNull()
  })
})

describe('table column measures', () => {
  const frame = { columns: [{ name: 'code', type: 'string' as const }, { name: 'reason', type: 'string' as const }], rows: [['1.00', 'x'.repeat(90)]] }

  it('asks for the room the text needs, up to a cap', () => {
    expect(columnMinWidth(column('code'), 0, frame, false)).toContain('4ch')
    expect(columnMinWidth(column('reason'), 1, frame, false)).toContain('24ch')
    expect(columnMinWidth(column('reason', { widthPx: 90 }), 1, frame, false)).toBe('90px')
  })

  it('asks a name of a few words for two lines of it, never for less than its longest word', () => {
    const names = { ...frame, rows: [['1.00', 'Office rent and utilities'], ['2.00', 'Responsibilities']] }
    expect(columnMinWidth(column('reason'), 1, names, false)).toContain('16ch')
  })

  it('keeps a short closing word on the line before it', () => {
    expect(headingText('Loss ratio, %')).toBe('Loss ratio,\u00A0%')
    expect(headingText('Loss ratio')).toBe('Loss ratio')
  })

  it('clamps prose and leaves names alone', () => {
    expect(cellClamp(column('reason'), 'x'.repeat(90))).toBe(3)
    expect(cellClamp(column('reason'), 'Short')).toBeUndefined()
    expect(cellClamp(column('reason', { clamp: 1 }), 'Short')).toBe(1)
  })
})

describe('TablePanel column menu', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => { cleanup(); vi.restoreAllMocks() })

  const panel: Panel = {
    id: 'products', kind: 'table', title: 'Products', semantics: 'evidence', frame: 'products:root',
    encoding: { id: 'product' }, format: {}, columns, actions: [],
  }
  const documentOf = (rows: unknown[][]): DashboardDocument => ({
    version: '1.0.0', snapshotId: 'snapshot',
    meta: { dashboardId: 'board', title: 'Board', generatedAt: '2026-07-19T00:00:00Z', locale: 'en' },
    layout: { rows: [{ panels: [{ panelId: 'products', span: 12 }] }] },
    panels: [panel],
    frames: { 'products:root': { columns: fields(columns).map((name) => ({ name, type: 'string' as const })), rows } },
    drill: { inlineDepth: 0, edges: {} }, perspectives: [], endpoints: {}, i18n: {}, theme: { palette: {}, series: {} },
  })
  const show = (rows: unknown[][]) => render(() => (
    <div class="lens-root">
      <DocumentProvider initialDocument={documentOf(rows)}>
        <DashboardRuntimeProvider locale="en">{() => <TablePanel panel={panel} />}</DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  ))
  const headers = () => screen.getAllByRole('columnheader').map((header) => header.textContent)
  const row = ['Auto', '10', '100', '500', 'ok']

  it('switches a column and a whole section, and remembers the choice', () => {
    const first = show([row])
    expect(headers()).toEqual(['product', 'claims', 'paid', 'note'])

    fireEvent.click(screen.getByRole('button', { name: 'Columns: 3 / 4' }))
    const menu = screen.getByRole('dialog', { name: 'Columns' })
    const volume = within(menu).getByRole<HTMLInputElement>('checkbox', { name: 'Volume' })
    expect(volume.indeterminate).toBe(true)
    fireEvent.click(volume)
    expect(headers()).toEqual(['product', 'claims', 'share', 'paid', 'note'])
    fireEvent.click(within(menu).getByRole('checkbox', { name: 'paid' }))
    expect(headers()).toEqual(['product', 'claims', 'share', 'note'])
    first.unmount()

    show([row])
    expect(headers()).toEqual(['product', 'claims', 'share', 'note'])
    fireEvent.click(screen.getByRole('button', { name: 'Columns: 3 / 4' }))
    fireEvent.click(screen.getByRole('button', { name: 'Reset' }))
    expect(headers()).toEqual(['product', 'claims', 'paid', 'note'])
  })

  it('reads only the choices the reader made, whatever a field is called', () => {
    const odd = [columns[0]!, column('constructor', { hidden: true }), column('__proto__')]
    expect(fields(shownColumns(odd, {}))).toEqual(['product', '__proto__'])
    expect(fields(shownColumns(odd, withColumns(odd, {}, new Set(['__proto__']), false)))).toEqual(['product'])
  })

  it('moves the keyboard into the menu it opens', async () => {
    show([row])
    fireEvent.click(screen.getByRole('button', { name: 'Columns: 3 / 4' }))
    await waitFor(() => expect(screen.getByRole('dialog', { name: 'Columns' })).toHaveFocus())
  })

  it('offers nothing to choose over an empty table', () => {
    show([])
    expect(screen.queryByRole('button', { name: /^Columns/ })).toBeNull()
  })
})
