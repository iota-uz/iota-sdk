import { cleanup, fireEvent, render, screen, waitFor, within } from '@solidjs/testing-library'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DashboardDocument, Formula, Panel } from '../contract'
import { DashboardRuntimeProvider, DocumentProvider } from '../runtime'
import { TablePanel } from './TablePanel'

const lossRatio: Formula = {
  latex: String.raw`\mathrm{LR} = \frac{\htmlData{var=C}{C}}{\htmlData{var=EP}{EP}}`,
  alt: 'Claims paid divided by earned premium',
  variables: [
    { key: 'C', label: 'Claims paid', ref: { kind: 'field', name: 'claims_paid' }, source: 'Claims ledger' },
    { key: 'EP', label: 'Earned premium', ref: { kind: 'measure', name: 'earned_premium' }, source: 'Premium register' },
  ],
}

const productsPanel: Panel = {
  id: 'products',
  kind: 'table',
  title: 'Products',
  semantics: 'evidence',
  frame: 'products:root',
  encoding: { id: 'id', label: 'product' },
  format: {
    loss_ratio: { kind: 'percent', minorUnits: false, precision: 1 },
    claims_paid: { kind: 'number', minorUnits: false, precision: 0 },
    earned_premium: { kind: 'number', minorUnits: false, precision: 0 },
  },
  presentation: { pinnedBottomIds: ['total'], rowGroupField: '__group' },
  columns: [
    {
      field: 'product',
      label: 'Product',
      cell: { kind: 'plain' },
      action: { kind: 'navigate_to_leaf', urlSource: { kind: 'field', name: 'analytics_url' }, params: [], payload: {} },
      secondaryAction: {
        label: 'Open policies',
        icon: 'files',
        action: { kind: 'navigate_to_leaf', urlSource: { kind: 'field', name: 'policies_url' }, params: [], payload: {} },
      },
    },
    {
      field: 'loss_ratio',
      label: 'Loss ratio',
      align: 'right',
      cell: { kind: 'plain' },
      formula: lossRatio,
      action: { kind: 'open_drawer', urlSource: { kind: 'field', name: 'drawer_url' }, params: [], payload: {} },
    },
  ],
  actions: [],
}

function productsDocument(panel: Panel = productsPanel): DashboardDocument {
  return {
    version: '1.0.0',
    snapshotId: 'products-snapshot',
    meta: { dashboardId: 'products', title: 'Products', generatedAt: '2026-07-19T00:00:00Z', locale: 'en' },
    layout: { rows: [{ panels: [{ panelId: panel.id, span: 12 }] }] },
    panels: [panel],
    frames: {
      'products:root': {
        columns: [
          { name: 'product', type: 'string' },
          { name: 'loss_ratio', type: 'number' },
          { name: 'id', type: 'string' },
          { name: 'claims_paid', type: 'number' },
          { name: 'earned_premium', type: 'number' },
          { name: 'analytics_url', type: 'string' },
          { name: 'policies_url', type: 'string' },
          { name: 'drawer_url', type: 'string' },
          { name: '__group', type: 'string' },
        ],
        rows: [
          ['Total', 55, 'total', 825, 1500, '', '', '/drill/loss?product=total', ''],
          ['OSAGO', 62.5, 'osago', 625, 1000, '/analytics/osago', '/policies?product=osago', '/drill/loss?product=osago', ''],
          ['Retired (1)', 10, 'retired', 10, 100, '', '', '', 'retired:toggle'],
          ['Legacy', 10, 'legacy', 10, 100, '/analytics/legacy', '/policies?product=legacy', '/drill/loss?product=legacy', 'retired'],
          ['KASKO', 40, 'kasko', 200, 500, '/analytics/kasko', '/policies?product=kasko', '/drill/loss?product=kasko', ''],
        ],
      },
    },
    drill: { inlineDepth: 0, edges: {} },
    perspectives: [],
    endpoints: {},
    i18n: {},
    theme: { palette: {}, series: {} },
  }
}

function renderProducts(options: { fetcher?: typeof fetch; panel?: Panel; onAncestorClick?: (event: MouseEvent) => void } = {}) {
  const panel = options.panel ?? productsPanel
  const background = globalThis.document.createElement('main')
  globalThis.document.body.append(background)
  return render(() => (
    // eslint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- a row-level handler stand-in.
    <div class="lens-root" onClick={(event) => options.onAncestorClick?.(event)}>
      <DocumentProvider initialDocument={productsDocument(panel)}>
        <DashboardRuntimeProvider fetcher={options.fetcher} locale="en">{() => <TablePanel panel={panel} />}</DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  ), { container: background })
}

function bodyRowLabels(container: HTMLElement): string[] {
  return Array.from(container.querySelectorAll('tbody tr')).map((row) => row.querySelector('td')?.textContent?.trim() ?? '')
}

function cellFormulaButton(rowName: string): HTMLButtonElement {
  return screen.getByRole('button', { name: `Show how ${rowName} · Loss ratio is calculated` })
}

function variableValue(label: string): string {
  const term = screen.getAllByText(label).find((element) => element.tagName === 'DT')
  return term?.nextElementSibling?.textContent ?? ''
}

afterEach(() => {
  cleanup()
  globalThis.document.body.replaceChildren()
  window.history.replaceState(null, '', '/')
})

describe('table column formula', () => {
  it('explains the column in its header without binding a row or reporting missing data', async () => {
    const { container } = renderProducts()
    const header = container.querySelector('thead th:nth-child(2)')!
    const trigger = within(header as HTMLElement).getByRole('button', { name: 'Show how Loss ratio is calculated' })
    // The ƒ is a sibling of the sort control, never nested inside it.
    expect(trigger.closest('button[aria-label^="Show how"]')).toBe(trigger)
    expect(header.querySelectorAll('button')).toHaveLength(2)

    fireEvent.click(trigger)
    expect(await screen.findByTestId('lens-formula-per-row')).toBeInTheDocument()
    expect(screen.queryByTestId('lens-formula-value')).toBeNull()
    expect(screen.getByText('Claims paid')).toBeInTheDocument()
    expect(screen.getByText('Source: Claims ledger')).toBeInTheDocument()
    expect(screen.queryByText('no data')).toBeNull()
    expect(container.querySelector('.lens-formula-variable-value')).toBeNull()
    expect(globalThis.document.querySelector('.lens-formula-variable-value')).toBeNull()
  })

  it('never sorts the table when the header ƒ is clicked', () => {
    const { container } = renderProducts()
    const header = container.querySelector<HTMLElement>('thead th:nth-child(2)')!
    expect(header).toHaveAttribute('aria-sort', 'none')
    fireEvent.click(within(header).getByRole('button', { name: 'Show how Loss ratio is calculated' }))
    expect(header).toHaveAttribute('aria-sort', 'none')
    fireEvent.click(within(header).getByRole('button', { name: /^Loss ratio/ }))
    expect(header).toHaveAttribute('aria-sort', 'ascending')
  })

  it('binds each cell ƒ to its own row', async () => {
    renderProducts()

    fireEvent.click(cellFormulaButton('OSAGO'))
    expect(await screen.findByTestId('lens-formula-value')).toHaveTextContent('OSAGO · Loss ratio = 62.5%')
    expect(variableValue('Claims paid')).toBe('625')
    expect(variableValue('Earned premium')).toBe('1,000')
    fireEvent.click(cellFormulaButton('OSAGO'))
    await waitFor(() => expect(screen.queryByTestId('lens-formula-value')).toBeNull())

    fireEvent.click(cellFormulaButton('KASKO'))
    expect(await screen.findByTestId('lens-formula-value')).toHaveTextContent('KASKO · Loss ratio = 40.0%')
    expect(variableValue('Claims paid')).toBe('200')
    expect(variableValue('Earned premium')).toBe('500')
  })

  it('states the bound value of a variable when its symbol is hovered', async () => {
    renderProducts()
    fireEvent.click(cellFormulaButton('KASKO'))
    await waitFor(() => expect(globalThis.document.querySelector('[data-var="EP"]')).not.toBeNull())
    const symbol = globalThis.document.querySelector<HTMLElement>('[data-var="EP"]')!
    expect(symbol).toHaveAttribute('aria-label', 'Earned premium: 500')
    symbol.dispatchEvent(new FocusEvent('focus'))
    await waitFor(() => expect(globalThis.document.querySelector('.lens-formula-tip')).toHaveTextContent('500'))
  })

  it('opens the formula, not the drawer, from a cell whose value opens a drawer', async () => {
    const fetcher = vi.fn<typeof fetch>(() => Promise.resolve(new Response(JSON.stringify(productsDocument()), { status: 200 })))
    renderProducts({ fetcher })
    const trigger = cellFormulaButton('OSAGO')
    expect(trigger.closest('a')).toBeNull()

    fireEvent.click(trigger)
    expect(await screen.findByTestId('lens-formula-value')).toBeInTheDocument()
    expect(fetcher).not.toHaveBeenCalled()

    const cell = trigger.closest('td')!
    const valueLink = within(cell).getByRole('link')
    fireEvent.click(valueLink)
    await waitFor(() => expect(fetcher).toHaveBeenCalled())
    const requested = fetcher.mock.calls.map(([input]) => typeof input === 'string' ? input : input instanceof URL ? input.href : input.url)
    expect(requested.some((url) => url.includes('/drill/loss?product=osago'))).toBe(true)
  })

  it('shows no per-row ƒ on a collapsed group toggle row', () => {
    renderProducts()
    expect(screen.queryByRole('button', { name: /Retired \(1\) · Loss ratio/ })).toBeNull()
    const toggleRow = screen.getByRole('button', { name: /Retired \(1\)/ }).closest('tr')!
    expect(toggleRow.querySelector('[data-testid="lens-formula-button"]')).toBeNull()
  })

  it('keeps the trigger ahead of right-aligned digits so they stay flush', () => {
    renderProducts()
    const wrapper = cellFormulaButton('OSAGO').closest('.lens-table-cell-inline')!
    expect(wrapper).toHaveClass('lens-table-cell-inline-end')
    expect(wrapper.firstElementChild).toHaveClass('lens-table-cell-formula')
  })
})

describe('table column secondary action', () => {
  it('renders a labelled icon link beside the primary link for rows that resolve one', () => {
    renderProducts()
    const links = screen.getAllByRole('link', { name: 'Open policies' })
    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      expect.stringContaining('/policies?product=osago'),
      expect.stringContaining('/policies?product=kasko'),
    ])
    const first = links[0]!
    expect(first).toHaveAttribute('title', 'Open policies')
    expect(first).toHaveAttribute('data-icon', 'files')
    expect(first.querySelector('svg')).not.toBeNull()
    const cell = first.closest('td')!
    expect(within(cell).getByRole('link', { name: /OSAGO/ })).toHaveAttribute('href', expect.stringContaining('/analytics/osago'))
  })

  it('renders nothing on rows without a destination', () => {
    const { container } = renderProducts()
    const totalRow = Array.from(container.querySelectorAll('tbody tr')).find((row) => row.textContent?.includes('Total'))!
    expect(totalRow.querySelector('.lens-table-cell-secondary')).toBeNull()
  })

  it('does not bubble a click to handlers above the cell', () => {
    const ancestor = vi.fn((event: MouseEvent) => event.preventDefault())
    renderProducts({ onAncestorClick: ancestor })
    const link = screen.getAllByRole('link', { name: 'Open policies' })[0]!
    link.addEventListener('click', (event) => event.preventDefault())
    fireEvent.click(link)
    expect(ancestor).not.toHaveBeenCalled()

    fireEvent.click(cellFormulaButton('OSAGO'))
    expect(ancestor).not.toHaveBeenCalled()

    const header = screen.getByRole('button', { name: 'Show how Loss ratio is calculated' })
    fireEvent.click(header)
    expect(ancestor).not.toHaveBeenCalled()

    // A click on the cell itself still reaches the ancestor.
    fireEvent.click(link.closest('td')!)
    expect(ancestor).toHaveBeenCalledTimes(1)
  })
})

describe('pinned bottom rows', () => {
  it('keeps the total after the ordinary rows and above collapsed groups, whatever the sort', () => {
    const { container } = renderProducts()
    expect(bodyRowLabels(container)).toEqual(['OSAGO', 'KASKO', 'Total', 'Retired (1)'])
    expect(container.querySelector('tbody tr.lens-table-row-pinned')).toHaveTextContent('Total')

    const header = container.querySelector<HTMLElement>('thead th:nth-child(2)')!
    fireEvent.click(within(header).getByRole('button', { name: /^Loss ratio/ }))
    expect(bodyRowLabels(container)).toEqual(['KASKO', 'OSAGO', 'Total', 'Retired (1)'])
    fireEvent.click(within(header).getByRole('button', { name: /^Loss ratio/ }))
    expect(bodyRowLabels(container)).toEqual(['OSAGO', 'KASKO', 'Total', 'Retired (1)'])

    fireEvent.click(screen.getByRole('button', { name: /Retired \(1\)/ }))
    expect(bodyRowLabels(container)).toEqual(['OSAGO', 'KASKO', 'Total', 'Retired (1)', 'Legacy'])
  })

  it('pins rows on a table without row groups', () => {
    const panel: Panel = { ...productsPanel, presentation: { pinnedBottomIds: ['total'] } }
    const { container } = renderProducts({ panel })
    expect(bodyRowLabels(container).at(-1)).toBe('Total')
  })
})
