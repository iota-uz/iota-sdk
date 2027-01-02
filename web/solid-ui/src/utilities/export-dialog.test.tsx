import { fireEvent, render, screen, waitFor } from '@solidjs/testing-library'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ExportDialog, exportFileName, type ExportDialogProps, type ExportDialogRequest } from './ExportDialog'

const columns = [{ key: 'number', label: 'Number' }, { key: 'client', label: 'Client' }, { key: 'note', label: 'Note', unselected: true }]
const json = (value: unknown) => new Response(JSON.stringify(value), { headers: { 'content-type': 'application/json' } })

const mount = (props: Partial<ExportDialogProps> = {}) => render(() => <ExportDialog id="policies" userKey="7" formats={['excel', 'csv']} columns={columns} url="/export" params={() => new URLSearchParams('Search=ada&page=3&limit=25')} {...props} />)
const openDialog = () => fireEvent.click(screen.getByRole('button', { name: 'Export' }))
const submit = async () => {
  const buttons = screen.getAllByRole('button', { name: 'Export' })
  await fireEvent.click(buttons[buttons.length - 1]!)
}

describe('ExportDialog', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => vi.useRealTimers())

  it('sends the filters, the format and the columns in the offered order and remembers the choice', async () => {
    const onExport = vi.fn(async (_request: ExportDialogRequest) => {})
    const first = mount({ onExport })
    await openDialog()
    await fireEvent.click(screen.getByLabelText('CSV'))
    await fireEvent.click(screen.getByLabelText('Number'))
    await fireEvent.click(screen.getByLabelText('Number'))
    await fireEvent.click(screen.getByLabelText('Note'))
    await submit()
    await waitFor(() => expect(onExport).toHaveBeenCalledOnce())
    const request = onExport.mock.lastCall![0]
    expect(request).toMatchObject({ format: 'csv', columns: ['number', 'client', 'note'] })
    expect(request.url).toBe('/export?Search=ada&format=csv&ExportColumnsMode=selected&ExportColumns=number&ExportColumns=client&ExportColumns=note')
    first.unmount()

    mount()
    await openDialog()
    expect(screen.getByLabelText('CSV')).toBeChecked()
    expect(screen.getByLabelText('Note')).toBeChecked()
  })

  it('keeps the choices of two users apart and gives a new column its default', async () => {
    localStorage.setItem('iota-export-7-policies', JSON.stringify({ format: 'csv', columns: ['client'], known: ['number', 'client'] }))
    const first = mount({ columns: [...columns, { key: 'premium', label: 'Premium' }] })
    await openDialog()
    expect(screen.getByLabelText('Number')).not.toBeChecked()
    expect(screen.getByLabelText('Premium')).toBeChecked()
    first.unmount()
    mount({ userKey: '8' })
    await openDialog()
    expect(screen.getByLabelText('Excel')).toBeChecked()
    expect(screen.getByLabelText('Number')).toBeChecked()
  })

  it('replaces the parameters the address of the export already has', async () => {
    const onExport = vi.fn(async (_request: ExportDialogRequest) => {})
    mount({ url: '/export?format=json&kind=osago', columns: [], onExport })
    await openDialog()
    await submit()
    await waitFor(() => expect(onExport).toHaveBeenCalledOnce())
    expect(onExport.mock.lastCall![0].url).toBe('/export?kind=osago&Search=ada&format=excel')
  })

  it('selects and clears all columns and refuses an export without columns', async () => {
    mount()
    await openDialog()
    await fireEvent.click(screen.getByRole('button', { name: 'Clear all' }))
    const buttons = screen.getAllByRole('button', { name: 'Export' })
    expect(buttons[buttons.length - 1]).toBeDisabled()
    await fireEvent.click(screen.getByRole('button', { name: 'Select all' }))
    expect(screen.getByLabelText('Note')).toBeChecked()
  })

  it('hides the column block without columns and sends no column parameters', async () => {
    const onExport = vi.fn(async (_request: ExportDialogRequest) => {})
    mount({ columns: [], onExport })
    await openDialog()
    expect(screen.queryByRole('button', { name: 'Select all' })).toBeNull()
    await submit()
    await waitFor(() => expect(onExport).toHaveBeenCalledOnce())
    expect(onExport.mock.lastCall![0]).toMatchObject({ columns: undefined, url: '/export?Search=ada&format=excel' })
  })

  it('counts the rows of the current filters and refuses an empty export', async () => {
    const request = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => json({ count: 0 }))
    mount({ countURL: '/count' })
    await openDialog()
    await waitFor(() => expect(request).toHaveBeenCalledWith('/count?Search=ada', expect.anything()))
    await waitFor(() => {
      const buttons = screen.getAllByRole('button', { name: 'Export' })
      expect(buttons[buttons.length - 1]).toBeDisabled()
    })
  })

  it('shows the reason the server gave and never the text of an unexpected page', async () => {
    const request = vi.spyOn(globalThis, 'fetch')
    request.mockResolvedValueOnce(new Response('Too many rows', { status: 422, headers: { 'content-type': 'text/plain; charset=utf-8' } }))
    mount()
    await openDialog()
    await submit()
    expect(await screen.findByRole('alert')).toHaveTextContent('Too many rows')
    request.mockResolvedValueOnce(new Response('<html>stack</html>', { status: 500, headers: { 'content-type': 'text/html' } }))
    await submit()
    await waitFor(() => expect(screen.getByRole('alert')).not.toHaveTextContent('Too many rows'))
    expect(screen.getByRole('alert')).not.toHaveTextContent('stack')
  })

  it('queues a background export, follows its status and downloads the file once', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const job = { id: '1', fileName: 'policies.xlsx', statusUrl: '/exports/1' }
    const request = vi.spyOn(globalThis, 'fetch').mockImplementation(async (url, init) => {
      if (init?.method === 'POST') return json({ ...job, status: 'pending' })
      if (url === '/exports/1') return json({ ...job, status: 'ready', rows: 1200, downloadUrl: '/exports/1/file' })
      return json([])
    })
    mount({ background: true, url: '/exports', jobsURL: '/exports' })
    await openDialog()
    await submit()
    const card = await waitFor(() => { const found = document.querySelector('[data-export-job="1"]'); expect(found).not.toBeNull(); return found! })
    expect(card).toHaveAttribute('data-status', 'pending')
    await vi.advanceTimersByTimeAsync(3100)
    await waitFor(() => expect(card).toHaveAttribute('data-status', 'ready'))
    expect(card.querySelector('a')).toHaveAttribute('href', '/exports/1/file')
    await vi.advanceTimersByTimeAsync(9000)
    expect(click).toHaveBeenCalledOnce()
    expect(request.mock.calls.filter(([url]) => url === '/exports/1')).toHaveLength(1)
  })

  it('reads encoded and plain file names', () => {
    expect(exportFileName("attachment; filename*=UTF-8''%D0%9F%D0%BE%D0%BB%D0%B8%D1%81%D1%8B.csv; filename=\"x.csv\"")).toBe('Полисы.csv')
    expect(exportFileName('attachment; filename="policies.xlsx"')).toBe('policies.xlsx')
    expect(exportFileName('attachment; filename="100%20paid.csv"')).toBe('100%20paid.csv')
    expect(exportFileName(null)).toBeUndefined()
  })
})
