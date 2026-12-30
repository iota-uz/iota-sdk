import { fireEvent, render, screen } from '@solidjs/testing-library'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { scrollToEnd, stubIntersectionObserver } from '../test/intersection'
import { ContentHTMX, DateTime, DefaultPanelSkeleton, FillerRowsWrapper, SearchClearButton, Table, TableContent, type ScaffoldTableLoadRequest, type ScaffoldTableResult } from './TableWorkflow'

const columns = [{ key: 'name', label: 'Name', sortable: true }, { key: 'owner', label: 'Owner', priority: 3 }]

describe('scaffold table workflow', () => {
  beforeEach(stubIntersectionObserver)

  it('renders responsive rows and drives sort, clear and infinite callbacks', async () => {
    const sort = vi.fn()
    const more = vi.fn()
    const clear = vi.fn()
    render(() => <><SearchClearButton onClear={clear} /><Table columns={columns} query={{ search: '', page: 1, limit: 25 }} result={{ rows: [{ key: 'p1', cells: { name: 'CASCO', owner: 'Alice' } }], hasMore: true }} onSort={sort} onLoadMore={more} /><FillerRowsWrapper stickyHeader noWrap><span>Grid</span></FillerRowsWrapper></>)
    await fireEvent.click(screen.getByRole('button', { name: 'Clear search' }))
    expect(clear).toHaveBeenCalledOnce()
    await fireEvent.click(screen.getByRole('columnheader', { name: 'Name' }))
    expect(sort).toHaveBeenCalledWith('name', 'asc')
    expect(screen.getByRole('cell', { name: 'Alice' })).toHaveClass('max-lg:hidden')
    scrollToEnd()
    expect(more).toHaveBeenCalledOnce()
    expect(screen.getByText('Grid').parentElement).toHaveClass('table-filler-container', 'table-nowrap')
  })

  it('aborts stale adapter requests and appends only the current result', async () => {
    const pending: { request: ScaffoldTableLoadRequest; resolve: (result: ScaffoldTableResult) => void }[] = []
    const adapter = { load: (request: ScaffoldTableLoadRequest) => new Promise<ScaffoldTableResult>((resolve) => pending.push({ request, resolve })) }
    render(() => <ContentHTMX adapter={adapter} autoLoad={false} columns={columns} searchClearable />)
    const search = screen.getByPlaceholderText('Search')
    await fireEvent.input(search, { target: { value: 'first' } })
    await fireEvent.input(search, { target: { value: 'second' } })
    expect(pending[0]?.request.signal.aborted).toBe(true)
    pending[1]?.resolve({ rows: [{ key: 'new', cells: { name: 'Second result', owner: 'Bob' } }] })
    expect(await screen.findByText('Second result')).toBeVisible()
    pending[0]?.resolve({ rows: [{ key: 'old', cells: { name: 'Stale result', owner: 'Eve' } }] })
    await Promise.resolve()
    expect(screen.queryByText('Stale result')).not.toBeInTheDocument()
  })

  it('uses semantic time and canonical deferred skeleton surfaces', () => {
    render(() => <><DateTime value="2026-09-14T10:00:00Z" locale="en" /><DefaultPanelSkeleton /></>)
    expect(document.querySelector('time')).toHaveAttribute('datetime', '2026-09-14T10:00:00.000Z')
    expect(document.querySelector('[aria-busy="true"]')).toHaveClass('flex', 'flex-wrap', 'gap-3')
  })

  it('omits the empty toolbar strip when only column settings are enabled and reserves header space', () => {
    render(() => <TableContent withoutSearch configurable columns={[{ key: 'name', label: 'Name', sortable: true }, { key: 'owner', label: 'Owner' }]} result={{ rows: [{ key: 'p1', cells: { name: 'CASCO', owner: 'Alice' } }] }} />)
    expect(document.querySelector('[data-table-toolbar]')).toBeNull()
    expect(document.querySelector('[data-header-table-settings]')).not.toBeNull()
    const headers = document.querySelectorAll('thead th')
    expect(headers[headers.length - 1]).toHaveClass('pr-11')
  })

  it('reserves settings clearance on the rightmost rendered header at each responsive breakpoint for trailing priority columns', async () => {
    const responsiveColumns = [
      { key: 'name', label: 'Name', sortable: true },
      { key: 'status', label: 'Status', sortable: true, priority: 2 },
      { key: 'owner', label: 'Owner', sortable: true, priority: 3 },
    ]
    const first = render(() => <TableContent withoutSearch configurable columns={responsiveColumns} result={{ rows: [{ key: 'p1', cells: { name: 'CASCO', status: 'Active', owner: 'Alice' } }] }} />)
    const nameHeader = first.container.querySelector('thead th[data-col="name"]')!
    const statusHeader = first.container.querySelector('thead th[data-col="status"]')!
    const ownerHeader = first.container.querySelector('thead th[data-col="owner"]')!

    expect(nameHeader).toHaveClass('max-md:pr-11')
    expect(nameHeader).not.toHaveClass('pr-11')
    expect(statusHeader).toHaveClass('md:max-lg:pr-11')
    expect(statusHeader).not.toHaveClass('pr-11')
    expect(ownerHeader).toHaveClass('lg:pr-11')
    expect(ownerHeader).not.toHaveClass('pr-11')
    first.unmount()

    const second = render(() => <TableContent withoutSearch configurable columns={columns} result={{ rows: [{ key: 'p1', cells: { name: 'CASCO', owner: 'Alice' } }] }} />)
    expect(second.container.querySelector('thead th[data-col="name"]')).toHaveClass('max-lg:pr-11')
    expect(second.container.querySelector('thead th[data-col="owner"]')).toHaveClass('lg:pr-11')

    await fireEvent.click(second.getByRole('button', { name: 'Table settings' }))
    await fireEvent.click(second.getByLabelText('Owner'))
    expect(second.container.querySelector('thead th[data-col="owner"]')).toBeNull()
    expect(second.container.querySelector('thead th[data-col="name"]')).toHaveClass('pr-11')
    second.unmount()

    const third = render(() => <TableContent withoutSearch configurable columns={[{ key: 'name', label: 'Name', sortable: true }, { key: 'status', label: 'Status', priority: 2 }]} result={{ rows: [] }} />)
    expect(third.container.querySelector('thead th[data-col="name"]')).toHaveClass('max-md:pr-11')
    expect(third.container.querySelector('thead th[data-col="status"]')).toHaveClass('md:pr-11')
    third.unmount()
  })

  it('keeps the settings trigger visible for stackedToolbar + withoutSearch with actions or filters', () => {
    const first = render(() => <TableContent stackedToolbar withoutSearch configurable actions={<button type="button">Export</button>} columns={columns} result={{ rows: [] }} />)
    const actionsBtn = first.getByRole('button', { name: 'Table settings' })
    expect(actionsBtn.closest('.hidden')).toBeNull()
    first.unmount()

    const second = render(() => <TableContent stackedToolbar withoutSearch configurable filters={<span>Status</span>} columns={columns} result={{ rows: [] }} />)
    const filtersBtn = second.getByRole('button', { name: 'Table settings' })
    expect(filtersBtn.closest('.hidden')).toBeNull()
    second.unmount()
  })
})
