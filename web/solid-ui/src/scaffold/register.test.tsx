import { fireEvent, render, screen, waitFor, within } from '@solidjs/testing-library'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { scrollToEnd, stubIntersectionObserver } from '../test/intersection'
import { AddButton, Register } from './Register'
import type { ScaffoldTableLoadRequest, ScaffoldTableResult } from './TableWorkflow'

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
