import { fireEvent, render, screen, waitFor, within } from '@solidjs/testing-library'
import { createSignal } from 'solid-js'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { scrollToEnd, stubIntersectionObserver } from '../test/intersection'
import { AddButton, Register } from './Register'
import type { ScaffoldTableLoadRequest, ScaffoldTableQuery, ScaffoldTableResult } from './TableWorkflow'

const columns = [{ key: 'number', label: 'Number', sortable: true }, { key: 'client', label: 'Client' }]
const page = (from: number, to: number, hasMore: boolean): ScaffoldTableResult => ({
  rows: Array.from({ length: to - from + 1 }, (_, index) => ({ key: `p${from + index}`, cells: { number: `N-${from + index}`, client: 'Client' } })),
  hasMore,
})

describe('Register', () => {
  beforeEach(() => { stubIntersectionObserver(); localStorage.clear() })

  it('loads the next page on scroll with the search, filters and sort, and drops repeated rows', async () => {
    const load = vi.fn(async ({ query }: ScaffoldTableLoadRequest) => query.page === 1 ? page(1, 3, true) : page(3, 5, false))
    render(() => <Register id="policies" columns={columns} adapter={{ load }} searchDelay={0} defaultQuery={{ limit: 3, status: ['active'] }} />)
    await screen.findByText('N-3')
    await fireEvent.input(screen.getByRole('textbox', { name: 'Search' }), { target: { value: 'ada' } })
    await waitFor(() => expect(load).toHaveBeenCalledTimes(2))
    await fireEvent.click(screen.getByRole('columnheader', { name: 'Number' }))
    await waitFor(() => expect(load).toHaveBeenCalledTimes(3))
    expect(screen.getByRole('columnheader', { name: 'Number' })).toHaveAttribute('aria-sort', 'ascending')
    expect(screen.getByRole('columnheader', { name: 'Client' })).not.toHaveAttribute('aria-sort')
    await waitFor(() => expect(document.querySelector('[data-infinite-scroll]')).not.toBeNull())
    scrollToEnd()
    await screen.findByText('N-5')
    expect(load.mock.lastCall![0]).toMatchObject({ append: true, offset: 3, query: { search: 'ada', status: ['active'], sort: 'number', order: 'asc', page: 2 } })
    expect(screen.getAllByText('N-3')).toHaveLength(1)
    scrollToEnd()
    expect(load).toHaveBeenCalledTimes(4)
  })

  it('pages by the rows received, not by the rows shown', async () => {
    const load = vi.fn(async ({ query }: ScaffoldTableLoadRequest) => query.page < 3 ? page(1, 2, true) : page(3, 4, false))
    render(() => <Register id="policies" columns={columns} adapter={{ load }} />)
    await screen.findByText('N-2')
    scrollToEnd()
    await waitFor(() => expect(load).toHaveBeenCalledTimes(2))
    await Promise.resolve()
    scrollToEnd()
    await screen.findByText('N-4')
    expect(load.mock.calls.map(([request]) => request.offset)).toEqual([0, 2, 4])
  })

  it('loads the query the host set on mount, and keeps rows of two queries apart', async () => {
    const [query, setQuery] = createSignal<ScaffoldTableQuery>({ search: 'a', page: 1, limit: 25 })
    const load = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(page(8, 9, false))
    render(() => <Register id="policies" columns={columns} adapter={{ load }} initialResult={page(1, 2, true)} query={query()} onReady={() => setQuery((current) => ({ ...current, search: 'b' }))} />)
    await screen.findByRole('alert')
    expect(load.mock.calls[0]![0].query.search).toBe('b')
    expect(screen.getByRole('textbox', { name: 'Search' })).toHaveValue('b')
    scrollToEnd()
    expect(load).toHaveBeenCalledOnce()
  })

  it('keeps the first page the host already has', async () => {
    const load = vi.fn()
    render(() => <Register id="policies" columns={columns} adapter={{ load }} initialResult={page(1, 2, false)} />)
    await Promise.resolve()
    expect(load).not.toHaveBeenCalled()
  })

  it('keeps the column settings of two registers apart', async () => {
    localStorage.setItem('iota-table-config-a', JSON.stringify({ columns: [{ key: 'client', visible: false, userSet: true }] }))
    const [id, setId] = createSignal('a')
    render(() => <Register id={id()} columns={[...columns, { key: 'constructor', label: 'Hidden', visible: false }]} adapter={{ load: async () => page(1, 1, false) }} />)
    await screen.findByText('N-1')
    expect(screen.queryByRole('columnheader', { name: 'Client' })).toBeNull()
    expect(screen.queryByRole('columnheader', { name: 'Hidden' })).toBeNull()
    setId('b')
    expect(screen.getByRole('columnheader', { name: 'Client' })).toBeInTheDocument()
  })

  it('disables every kind of the add button', () => {
    render(() => <><AddButton disabled href="/new" /><AddButton disabled items={[{ label: 'OSAGO' }]} /></>)
    const buttons = screen.getAllByRole('button', { name: 'Add' })
    expect(buttons).toHaveLength(2)
    buttons.forEach((button) => expect(button).toBeDisabled())
    expect(screen.queryByText('OSAGO')).toBeNull()
  })

  it('keeps the rows when the next page fails and retries it', async () => {
    let failed = false
    const load = vi.fn(async ({ query }: ScaffoldTableLoadRequest) => {
      if (query.page === 1) return page(1, 2, true)
      if (!failed) { failed = true; throw new Error('offline') }
      return page(3, 4, false)
    })
    render(() => <Register id="policies" lang="ru" columns={columns} adapter={{ load }} />)
    await screen.findByText('N-2')
    scrollToEnd()
    const retry = await screen.findByRole('button', { name: 'Повторить' })
    expect(screen.getByText('N-1')).toBeInTheDocument()
    scrollToEnd()
    expect(load).toHaveBeenCalledTimes(2)
    await fireEvent.click(retry)
    await screen.findByText('N-4')
    expect(screen.queryByRole('button', { name: 'Повторить' })).toBeNull()
  })

  it('reports a failed first page without calling the register empty', async () => {
    const load = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ rows: [] })
    render(() => <Register id="policies" columns={columns} adapter={{ load }} />)
    const alert = await screen.findByRole('alert')
    expect(screen.queryByText('No data')).toBeNull()
    await fireEvent.click(within(alert).getByRole('button'))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    expect(load).toHaveBeenCalledTimes(2)
  })

  it('searches after a pause, at once on Enter and on clear', async () => {
    const change = vi.fn()
    render(() => <Register id="policies" columns={columns} adapter={{ load: async () => page(1, 1, false) }} searchDelay={60_000} onQueryChange={change} />)
    const search = screen.getByRole('textbox', { name: 'Search' })
    await fireEvent.input(search, { target: { value: 'ada' } })
    expect(change).not.toHaveBeenCalled()
    await fireEvent.keyDown(search, { key: 'Enter' })
    expect(change).toHaveBeenLastCalledWith(expect.objectContaining({ search: 'ada', page: 1 }))
    await fireEvent.click(screen.getByRole('button', { name: 'Clear search' }))
    expect(change).toHaveBeenLastCalledWith(expect.objectContaining({ search: '' }))
    expect(search).toHaveFocus()
  })

  it('puts the settings, export, add and remaining actions in one row and closes a menu on select', async () => {
    const add = vi.fn()
    render(() => <Register id="policies" columns={columns} adapter={{ load: async () => page(1, 1, false) }} export={<button type="button">Export</button>} add={<AddButton items={[{ label: 'OSAGO', onSelect: add }]} />} more={[{ label: 'Import', href: '/import' }]} />)
    const row = document.querySelector<HTMLElement>('[data-register-actions]')!
    expect(within(row).getByRole('button', { name: 'Table settings' })).toBeInTheDocument()
    expect(within(row).getByRole('button', { name: 'Export' })).toBeInTheDocument()
    expect(within(row).getByText('Import').closest('a')).toHaveAttribute('href', '/import')
    const menu = within(row).getByText('OSAGO').closest('details')!
    menu.open = true
    await fireEvent(menu, new Event('toggle'))
    await fireEvent.click(within(row).getByText('OSAGO'))
    expect(add).toHaveBeenCalledOnce()
    expect(menu.open).toBe(false)
  })
})
