import { readFileSync } from 'node:fs'
import { cleanup, fireEvent, render, screen, waitFor } from '@solidjs/testing-library'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { DashboardDocument, Panel } from '../contract'
import { DashboardRuntimeProvider, DocumentProvider } from '../runtime'
import { heatRank, TablePanel } from './TablePanel'

const tablePanel: Panel = {
  id: 'evidence',
  kind: 'table',
  title: 'Evidence',
  semantics: 'evidence',
  frame: 'evidence:root',
  encoding: { id: 'record_id', label: 'name', value: 'amount' },
  format: { amount: { kind: 'money', currency: 'USD', minorUnits: false, precision: 0 } },
  drillRoot: 'evidence',
  actions: [{
    kind: 'navigate_to_leaf',
    urlTemplate: '/records/{id}',
    params: [{ name: 'id', source: { kind: 'field', name: 'record_id' } }],
    payload: {},
    preserveQuery: true,
  }],
}

const tableDocument: DashboardDocument = {
  version: '1.0.0',
  snapshotId: 'table-snapshot',
  meta: { dashboardId: 'table', title: 'Table', generatedAt: '2026-07-19T00:00:00Z', locale: 'en' },
  layout: { rows: [{ panels: [{ panelId: tablePanel.id, span: 12 }] }] },
  panels: [tablePanel],
  frames: {},
  drill: {
    inlineDepth: 0,
    edges: {
      evidence: {
        path: ['evidence'], label: 'Evidence', children: [], frame: 'evidence:root', encoding: tablePanel.encoding, perspectives: [],
      },
    },
  },
  perspectives: [],
  endpoints: { query: '/lens/query' },
  i18n: {},
  theme: { palette: {}, series: {} },
}

function pageResponse(page: number, hasNext = page === 1): Response {
  const rows = page === 1
    ? [['A 1', 'Alpha', 20, true], ['B-2', 'Beta', 10, false]]
    : page === 2 ? [['C-3', 'Gamma', 30, true]] : []
  return new Response(JSON.stringify({
    frames: {
      'evidence:root': {
        columns: [
          { name: 'record_id', type: 'string' },
          { name: 'name', type: 'string' },
          { name: 'amount', type: 'number' },
          { name: 'posted', type: 'bool' },
        ],
        rows,
      },
    },
    page: { number: page, size: 2, hasNext },
  }), { status: 200, headers: { 'Content-Type': 'application/json' } })
}

afterEach(() => {
  cleanup()
  window.history.replaceState(null, '', '/')
})

it('keeps compact horizontal overflow controls clear of table values', () => {
  const styles = readFileSync('src/styles.css', 'utf8')
  const edgeRule = styles.match(/\.lens-table-overflow-edge \{(?<rule>[^}]+)\}/)?.groups?.rule
  const markerRule = styles.match(/\.lens-table-overflow-edge::after \{(?<rule>[^}]+)\}/)?.groups?.rule

  expect(edgeRule).toContain('height: 40px')
  expect(edgeRule).toContain('width: 28px')
  expect(edgeRule).toContain('top: 50%')
  expect(markerRule).not.toContain('repeat-y')
  expect(styles).not.toContain("margin-right: var(--lens-table-sticky-width, 0px)")
  expect(styles).toContain('.lens-table-scroll-spacer')
  expect(styles).toContain('min-width: calc(var(--lens-table-sticky-width, 0px) + 2rem)')
  expect(styles).toContain('.lens-table:has(.lens-table-scroll-spacer)')
  expect(styles).toContain('width: calc(100% + var(--lens-table-sticky-width, 0px) + 2rem)')
  expect(styles).toContain('@media (min-width: 769px)')
  expect(styles).toContain('grid-template-columns: minmax(0, 1fr)')
  expect(styles).toMatch(/\.lens-table-wide :is\(th, td\):first-child \{\s+max-width: 11rem;/)
})

it('wraps custom comparison dates without widening narrow dashboards', () => {
  const styles = readFileSync('src/styles.css', 'utf8')
  // The custom-interval fields moved inside the comparison popover, so the
  // width they must not exceed is the popover's, not the header row's: the
  // shared popover box is clamped to the viewport and the two date fields wrap
  // and shrink inside it at every width, instead of only below 768px.
  const popover = [...styles.matchAll(/\.lens-compare-popover \{(?<rule>[^}]+)\}/g)]
    .map((match) => match.groups?.rule ?? '')
    .join('\n')
  const shared = styles.match(/\.lens-filter-menu-popover,\n {2}\.lens-compare-popover \{(?<rule>[^}]+)\}/)?.groups?.rule
  const custom = styles.match(/\.lens-compare-custom \{(?<rule>[^}]+)\}/)?.groups?.rule
  const field = styles.match(/\.lens-compare-custom input \{(?<rule>[^}]+)\}/)?.groups?.rule
  const responsive = styles.match(/@media \(max-width: 768px\) \{(?<rule>[\s\S]*?)\n {2}\}/)?.groups?.rule

  expect(shared).toContain('lens:max-w-[calc(100vw-24px)]')
  expect(popover).toContain('lens:w-max')
  expect(custom).toContain('lens:flex-wrap')
  expect(field).toContain('lens:min-w-0')
  expect(field).toContain('lens:flex-1')
  expect(responsive).toContain('.lens-compare-filter')
  expect(responsive).toContain('min-width: 0')
  expect(responsive).toContain('width: 100%')
})

const columnsPanel: Panel = {
  id: 'profitability',
  kind: 'table',
  title: 'Profitability',
  semantics: 'evidence',
  frame: 'profitability:root',
  encoding: { id: 'client_id', label: 'name' },
  format: {
    earned: { kind: 'money', currency: 'UZS', minorUnits: false, precision: 0 },
    growth: { kind: 'money', currency: 'UZS', minorUnits: false, precision: 0 },
    growth_pct: { kind: 'percent', minorUnits: false, precision: 1 },
  },
  columns: [
    {
      field: 'name',
      label: 'Client',
      cell: { kind: 'plain' },
      action: {
        kind: 'navigate_to_leaf',
        urlSource: { kind: 'field', name: 'detail_url' },
        params: [],
        payload: {},
      },
    },
    { field: 'earned', label: 'Earned premium', align: 'right', cell: { kind: 'bar' } },
    { field: 'growth', label: 'Growth', align: 'right', cell: { kind: 'delta', secondaryField: 'growth_pct' } },
  ],
  actions: [],
}

const columnsDocument: DashboardDocument = {
  version: '1.0.0',
  snapshotId: 'columns-snapshot',
  meta: { dashboardId: 'columns', title: 'Columns', generatedAt: '2026-07-19T00:00:00Z', locale: 'en' },
  layout: { rows: [{ panels: [{ panelId: columnsPanel.id, span: 12 }] }] },
  panels: [columnsPanel],
  frames: {
    'profitability:root': {
      columns: [
        { name: 'client_id', type: 'string' },
        { name: 'name', type: 'string' },
        { name: 'earned', type: 'number' },
        { name: 'growth', type: 'number' },
        { name: 'growth_pct', type: 'number' },
        { name: 'detail_url', type: 'string' },
        { name: 'secret', type: 'string' },
      ],
      rows: [
        ['1', 'Orion', 1_000_000, 200_000, 12.5, '/clients/1', 'top-secret'],
        ['2', 'Northstar', 500_000, -80_000, -4.2, '/clients/2', 'hidden-note'],
      ],
    },
  },
  drill: { inlineDepth: 0, edges: {} },
  perspectives: [],
  endpoints: {},
  i18n: {},
  theme: { palette: {}, series: {} },
}

describe('TablePanel columns', () => {
  it('labels a non-zero absolute delta with a zero comparison baseline as New', () => {
    const document = {
      ...columnsDocument,
      frames: {
        'profitability:root': {
          ...columnsDocument.frames['profitability:root']!,
          rows: [['1', 'Orion', 1_000_000, 200_000, null, '/clients/1', 'top-secret']],
        },
      },
    }
    render(() =>
      <DocumentProvider initialDocument={document}>
        <DashboardRuntimeProvider locale="en">{() => (<>(<TablePanel panel={columnsPanel} />)</>)}</DashboardRuntimeProvider>
      </DocumentProvider>,
    )

    expect(screen.getByText('New')).toBeInTheDocument()
    expect(screen.queryByText('—', { selector: '.lens-table-delta-pct' })).toBeNull()
  })

  it('grows negative bars away from the zero their column shares', () => {
    const signed = structuredClone(columnsDocument)
    const frame = signed.frames['profitability:root']!
    const bar = columnsPanel.columns!.find((column) => column.cell.kind === 'bar')!
    const index = frame.columns.findIndex(({ name }) => name === bar.field)
    frame.rows = [200, -100, 0].map((value) => frame.rows[0]!.map((cell, position) => (position === index ? value : cell)))
    const { container } = render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={signed}>
          <DashboardRuntimeProvider locale="en">{() => <TablePanel panel={columnsPanel} />}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )
    const [up, down, ...rest] = container.querySelectorAll<HTMLElement>('.lens-table-bar-fill')
    expect(rest).toHaveLength(0)
    expect(Number.parseFloat(up!.style.left)).toBeCloseTo(100 / 3, 1)
    expect(Number.parseFloat(up!.style.width)).toBeCloseTo(200 / 3, 1)
    expect(Number.parseFloat(down!.style.right)).toBeCloseTo(200 / 3, 1)
    expect(Number.parseFloat(down!.style.width)).toBeCloseTo(100 / 3, 1)
    expect(down).toHaveClass('lens-table-bar-fill-negative')
  })

  it('renders declared columns in order with labels, bar/delta cells, and per-column leaf links', () => {
    const { container } = render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={columnsDocument}>
          <DashboardRuntimeProvider locale="en">{() => (<>(
            <TablePanel panel={columnsPanel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    const headers = screen.getAllByRole('columnheader').map((header) => header.textContent ?? '')
    expect(headers).toHaveLength(3)
    expect(headers[0]).toContain('Client')
    expect(headers[1]).toContain('Earned premium')
    expect(headers[2]).toContain('Growth')

    // Hidden frame fields never render.
    expect(screen.queryByText('top-secret')).toBeNull()
    expect(screen.queryByText('hidden-note')).toBeNull()

    // Nothing in the column is negative, so zero is the track's left edge and
    // the largest value fills the whole of it.
    const fills = container.querySelectorAll<HTMLElement>('.lens-table-bar-fill')
    expect(fills).toHaveLength(2)
    expect(fills[0]?.style.width).toBe('100%')
    expect(fills[0]?.style.left).toBe('0%')
    expect(fills[1]?.style.width).toBe('50%')
    expect(fills[1]?.style.left).toBe('0%')
    expect(container.querySelector('.lens-table-bar-zero')).toBeNull()

    // Delta cell colors the secondary percentage by sign.
    expect(container.querySelector('.lens-table-delta-pct-negative')).not.toBeNull()

    // Per-column action renders the cell as a same-origin leaf link.
    const links = screen.getAllByRole('link')
    expect(links[0]).toHaveAttribute('href', expect.stringContaining('/clients/1'))
    expect(links[1]).toHaveAttribute('href', expect.stringContaining('/clients/2'))

    // No panel-level "Open record" action column in columns mode.
    expect(screen.queryByText('Open record')).toBeNull()

    // Sorting is on, but every row is already on screen: there is no "this
    // page" for the caveat to be about, and printing it reads as a warning
    // that some of the data is hidden.
    expect(screen.queryByText('Sort applies to this page only')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Next' })).toBeNull()
    // Neither the row count nor pagination is showing: the footer band
    // itself must be gone, not just empty. A short, unpaginated table has
    // nothing to put there, and rendering it anyway reads as a row the
    // producer forgot to fill.
    expect(container.querySelector('.lens-table-footer')).toBeNull()
  })

  it('shows the footer and a row count once the table is long enough to disclose it', () => {
    const manyRowsDocument: DashboardDocument = {
      ...columnsDocument,
      snapshotId: 'columns-many-rows-snapshot',
      frames: {
        'profitability:root': {
          ...columnsDocument.frames['profitability:root']!,
          rows: Array.from({ length: 21 }, (_, index) => [
            String(index), `Client ${index}`, 1_000_000, 0, 0, `/clients/${index}`, '',
          ]),
        },
      },
    }

    const { container } = render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={manyRowsDocument}>
          <DashboardRuntimeProvider locale="en">{() => (<>(
            <TablePanel panel={columnsPanel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    expect(container.querySelector('.lens-table-footer')).not.toBeNull()
    expect(screen.getByText('21 rows')).toBeDefined()
  })
})

describe('TablePanel static (non-sortable)', () => {
  it('renders plain column headings, no sort scope note, when presentation.sortable is false', () => {
    const staticPanel: Panel = {
      ...columnsPanel,
      id: 'decomposition',
      presentation: { sortable: false, expandable: false, exportable: false },
    }
    const staticDocument: DashboardDocument = {
      ...columnsDocument,
      meta: { ...columnsDocument.meta, dashboardId: 'static', title: 'Static' },
      snapshotId: 'static-snapshot',
      layout: { rows: [{ panels: [{ panelId: staticPanel.id, span: 12 }] }] },
      panels: [staticPanel],
      frames: { 'decomposition:root': columnsDocument.frames['profitability:root']! },
    }
    staticPanel.frame = 'decomposition:root'

    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={staticDocument}>
          <DashboardRuntimeProvider locale="en">{() => (<>(
            <TablePanel panel={staticPanel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    // Headings are plain labels, not sort buttons.
    expect(screen.getAllByRole('columnheader').length).toBeGreaterThan(0)
    expect(screen.queryByRole('button', { name: /Earned premium/ })).toBeNull()
    expect(screen.queryByText('Sort applies to this page only')).toBeNull()
    // A drawer-hosted derived table drops the expand and export chrome.
    expect(screen.queryByRole('button', { name: 'Expand panel' })).toBeNull()
    expect(screen.queryByRole('button', { name: /Export/ })).toBeNull()
  })
})

const quietPanel: Panel = {
  id: 'matrix',
  kind: 'table',
  title: 'Matrix',
  semantics: 'evidence',
  frame: 'matrix:root',
  encoding: { id: 'group', label: 'group' },
  format: { ratio: { kind: 'percent', minorUnits: false, precision: 1 } },
  columns: [
    { field: 'group', label: 'Group', badgeField: '__badge', cell: { kind: 'plain' } },
    {
      field: 'ratio',
      label: 'Loss ratio',
      align: 'right',
      affordance: 'quiet',
      cell: { kind: 'plain', toneField: '__tone' },
      action: { kind: 'open_drawer', urlSource: { kind: 'field', name: '__url' }, params: [], payload: {} },
    },
  ],
  actions: [],
}

const quietDocument: DashboardDocument = {
  ...columnsDocument,
  snapshotId: 'quiet-snapshot',
  meta: { ...columnsDocument.meta, dashboardId: 'quiet', title: 'Quiet' },
  layout: { rows: [{ panels: [{ panelId: quietPanel.id, span: 12 }] }] },
  panels: [quietPanel],
  frames: {
    'matrix:root': {
      columns: [
        { name: 'group', type: 'string' },
        { name: 'ratio', type: 'number' },
        { name: '__tone', type: 'string' },
        { name: '__badge', type: 'string' },
        { name: '__url', type: 'string' },
      ],
      rows: [
        ['Group A', 30, '', '', '/groups/A'],
        ['Unknown', 250, 'neg', 'Source rows with no matched product', '/groups/unknown'],
      ],
    },
  },
}

describe('TablePanel quiet drill cells', () => {
  it('renders a whole-cell quiet drill target with tone and a badge', () => {
    const { container } = render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={quietDocument}>
          <DashboardRuntimeProvider locale="en">{() => (<>(
            <TablePanel panel={quietPanel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    // The quiet cell is a link (whole-cell target) carrying the fade-in arrow.
    const quiet = container.querySelectorAll<HTMLElement>('.lens-table-cell-quiet')
    expect(quiet).toHaveLength(2)
    expect(quiet[0]).toHaveAttribute('href', expect.stringContaining('/groups/A'))
    expect(container.querySelector('.lens-table-cell-quiet-arrow')).not.toBeNull()

    // The over-100% loss ratio tints negative; the default row carries no tone.
    expect(container.querySelectorAll('.lens-table-tone-neg')).toHaveLength(1)
    expect(container.querySelector('.lens-table-tone-warn')).toBeNull()

    // The unmatched row's name cell carries a "?" badge with the hint tooltip.
    const badge = container.querySelector<HTMLElement>('.lens-table-cell-badge')
    expect(badge).not.toBeNull()
    expect(badge).toHaveAttribute('title', 'Source rows with no matched product')
  })
})

const groupPanel: Panel = {
  id: 'grouped',
  kind: 'table',
  title: 'Grouped',
  semantics: 'series',
  frame: 'grouped:root',
  encoding: { id: 'product', label: 'product' },
  format: {},
  presentation: { rowGroupField: '__group' },
  columns: [
    { field: 'product', label: 'Product', cell: { kind: 'plain' } },
    { field: 'delta', label: 'vs previous', align: 'right', cell: { kind: 'plain' } },
  ],
  actions: [],
}

function groupedDocument(): DashboardDocument {
  const normal = Array.from({ length: 20 }, (_, index) => [`Live ${index + 1}`, index + 1, ''])
  return {
    ...columnsDocument,
    snapshotId: 'grouped-snapshot',
    meta: { ...columnsDocument.meta, dashboardId: 'grouped', title: 'Grouped' },
    layout: { rows: [{ panels: [{ panelId: groupPanel.id, span: 12 }] }] },
    panels: [groupPanel],
    frames: {
      'grouped:root': {
        columns: [
          { name: 'product', type: 'string' },
          { name: 'delta', type: 'number' },
          { name: '__group', type: 'string' },
        ],
        rows: [
          ...normal,
          ['Discontinued products (1)', -100, 'discontinued:toggle'],
          ['Legacy KASKO', 0, 'discontinued'],
        ],
      },
    },
  }
}

describe('TablePanel discontinued grouping', () => {
  it('hides collapsed members until the toggle is expanded and counts real rows', () => {
    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={groupedDocument()}>
          <DashboardRuntimeProvider locale="en">{() => (<>(
            <TablePanel panel={groupPanel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    // The collapsed member is hidden; the toggle stands in for it, collapsed.
    expect(screen.queryByText('Legacy KASKO')).toBeNull()
    const toggle = screen.getByRole('button', { name: /Discontinued products \(1\)/ })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')

    // The footer counts the 21 real rows (20 live + 1 member), not the toggle.
    expect(screen.getByText('21 rows')).toBeInTheDocument()

    // Expanding reveals the member and flips aria-expanded. The row list is
    // rebuilt on toggle, so the expanded state is read from the fresh node.
    fireEvent.click(toggle)
    expect(screen.getByText('Legacy KASKO')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Discontinued products \(1\)/ })).toHaveAttribute('aria-expanded', 'true')
  })
})

describe('TablePanel pagination', () => {
  it.each([
    { hasNext: false, disabled: true },
    { hasNext: true, disabled: false },
  ])('uses hasNext=$hasNext for an exact-multiple page', async ({ hasNext, disabled }) => {
    window.history.replaceState(null, '', '/?path=evidence&panel=evidence')
    const fetcher = vi.fn<typeof fetch>().mockResolvedValue(pageResponse(1, hasNext))
    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={tableDocument}>
          <DashboardRuntimeProvider locale="en" fetcher={fetcher}>{() => (<>(
            <TablePanel panel={tablePanel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    expect(await screen.findByText('Alpha')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Next' })).toHaveProperty('disabled', disabled)
  })

  it('queries and caches each server page without exposing page-local sorting as global', async () => {
    window.history.replaceState(null, '', '/?path=evidence&panel=evidence&region=north')
    const requestedPages: number[] = []
    const fetcher = vi.fn<typeof fetch>().mockImplementation((_input, init) => {
      const body = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { page: number }
      requestedPages.push(body.page)
      return Promise.resolve(pageResponse(body.page))
    })
    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={tableDocument}>
          <DashboardRuntimeProvider locale="en" fetcher={fetcher}>{() => (<>(
            <TablePanel panel={tablePanel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    expect(await screen.findByText('Alpha')).toBeInTheDocument()
    expect(requestedPages).toEqual([1])
    expect(screen.queryByText('Sort applies to this page only')).not.toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: 'Open record' })[0]).toHaveAttribute(
      'href', expect.stringContaining('/records/A%201?'),
    )

    expect(screen.queryByRole('button', { name: /amount/i })).not.toBeInTheDocument()
    expect(document.querySelectorAll('th')[2]).not.toHaveAttribute('aria-sort')
    expect(screen.getAllByRole('row')[1]).toHaveTextContent('Alpha')

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByText('Gamma')).toBeInTheDocument()
    expect(requestedPages).toEqual([1, 2])
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: 'Previous' }))
    await waitFor(() => expect(screen.getByText('Alpha')).toBeInTheDocument())
    expect(requestedPages).toEqual([1, 2])
  })
})

describe('TablePanel server readability features', () => {
  it('searches the full server frame and renders server totals, shares, heat, clamp, and low-sample context', async () => {
    const panel: Panel = {
      id: 'claims-products', kind: 'table', title: 'Claims by product', semantics: 'series', frame: 'panel:claims-products',
      encoding: { id: 'id', label: 'product', value: 'paid' }, deferred: true, table: { searchable: true },
      format: {
        claims: { kind: 'number', minorUnits: false, precision: 0 },
        paid: { kind: 'money', currency: 'USD', minorUnits: false, precision: 0 },
        share: { kind: 'percent', minorUnits: false, precision: 1 },
        average: { kind: 'money', currency: 'USD', minorUnits: false, precision: 0 },
      },
      columns: [
        { field: 'product', label: 'Product', cell: { kind: 'plain' }, clamp: 2 },
        { field: 'claims', label: 'Claims', cell: { kind: 'plain' }, total: true },
        { field: 'paid', label: 'Paid', cell: { kind: 'plain' }, heat: true, total: true },
        { field: 'share', label: 'Share', cell: { kind: 'plain' }, shareOf: 'paid', total: true },
        { field: 'average', label: 'Average', cell: { kind: 'plain' }, sampleSizeField: 'claims', minSampleSize: 5 },
      ],
      actions: [],
    }
    const document_: DashboardDocument = {
      version: '1.0.0', snapshotId: 'claims-snapshot',
      meta: { dashboardId: 'claims', title: 'Claims', generatedAt: '2026-07-31T00:00:00Z', locale: 'en' },
      layout: { rows: [{ panels: [{ panelId: panel.id, span: 12 }] }] }, panels: [panel],
      frames: { 'panel:claims-products': { columns: [], rows: [] } },
      drill: { inlineDepth: 0, edges: {} }, perspectives: [], endpoints: { panel: '/lens/panel' }, i18n: {}, theme: { palette: {}, series: {} },
    }
    const requests: Array<{ panels: Array<{ search?: string; sort?: { field: string; direction: string } }> }> = []
    const fetcher = vi.fn<typeof fetch>().mockImplementation((_input, init) => {
      const request = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { panels: Array<{ search?: string; sort?: { field: string; direction: string } }> }
      requests.push(request)

      const filtered = request.panels[0]?.search === 'motor'
      const result = { frames: {
        'panel:claims-products': {
          columns: [
            { name: 'id', type: 'string' }, { name: 'product', type: 'string' }, { name: 'claims', type: 'number' },
            { name: 'paid', type: 'number' }, { name: 'share', type: 'number' }, { name: 'average', type: 'number' },
          ],
          rows: filtered
            ? [['1', 'Compulsory motor liability insurance with a deliberately long product label', 2, 75, 100, 37.5]]
            : [
              ['1', 'Compulsory motor liability insurance with a deliberately long product label', 2, 75, 75, 37.5],
              ['2', 'Travel', 10, 25, 25, 2.5],
            ],
        },
      },
      calculation: { durationMs: 12, cacheHit: false, calculatedAt: '2026-07-31T00:00:00Z' },
      summary: {
        values: filtered ? { claims: 2, paid: 75, share: 100 } : { claims: 12, paid: 100, share: 100 },
        ...(filtered ? { fullValues: { claims: 12, paid: 100, share: 100 } } : {}),
        filteredRows: filtered ? 1 : 2, totalRows: 2,
      } }
      return Promise.resolve(new Response(
        `${JSON.stringify({ panelId: 'claims-products', result })}\n${JSON.stringify({ complete: true })}\n`,
        { status: 200, headers: { 'Content-Type': 'application/x-ndjson' } },
      ))
    })

    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={document_}>
          <DashboardRuntimeProvider locale="en" fetcher={fetcher}>{() => (<>(
            <TablePanel panel={panel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    const longProduct = await screen.findByTitle('Compulsory motor liability insurance with a deliberately long product label')
    expect(longProduct).toHaveClass('lens-table-clamp')
    expect(screen.getByLabelText('Small sample: n=2, minimum 5')).toBeInTheDocument()
    expect(screen.getByText('Total')).toBeInTheDocument()
    expect(screen.getAllByRole('cell').some((cell) => cell.getAttribute('style')?.includes('color-mix'))).toBe(true)

    fireEvent.click(screen.getByRole('button', { name: /Paid/ }))
    await waitFor(() => expect(requests.at(-1)?.panels[0]?.sort).toEqual({ field: 'paid', direction: 'asc' }))

    const scroller = screen.getByLabelText('Scrollable table')
    Object.defineProperties(scroller, {
      clientWidth: { configurable: true, value: 505 },
      scrollWidth: { configurable: true, value: 733 },
      scrollLeft: { configurable: true, value: 0, writable: true },
    })
    Object.defineProperty(scroller.querySelector('thead th:first-child'), 'offsetWidth', { configurable: true, value: 160 })
    Object.defineProperty(scroller.querySelector('table'), 'scrollWidth', { configurable: true, value: 733 })
    const initialRealHeaders = Array.from(scroller.querySelectorAll('thead th:not(.lens-table-scroll-spacer):not(.lens-table-action-heading)'))
    Object.defineProperty(initialRealHeaders.at(-1)!, 'offsetLeft', { configurable: true, value: 548 })
    Object.defineProperty(initialRealHeaders.at(-1)!, 'offsetWidth', { configurable: true, value: 80 })
    fireEvent.scroll(scroller)
    const scrollFrame = scroller.closest('.lens-table-scroll-frame')
    expect(scroller).toHaveAttribute('tabindex', '0')
    expect(scrollFrame).toHaveAttribute('data-overflow-left', 'false')
    expect(scrollFrame).toHaveAttribute('data-overflow-right', 'true')
    const scrollLeft = screen.getByRole('button', { name: 'Scroll table left' })
    const scrollRight = screen.getByRole('button', { name: 'Scroll table right' })
    expect(scrollLeft).toBeDisabled()
    expect(scrollRight).toBeEnabled()
    expect(scrollFrame?.querySelectorAll('.lens-table-scroll')).toHaveLength(1)
    const spacerHeader = scrollFrame?.querySelector('thead .lens-table-scroll-spacer')
    expect(spacerHeader).toHaveAttribute('aria-hidden', 'true')
    expect(scrollFrame?.querySelectorAll('tbody .lens-table-scroll-spacer')).toHaveLength(2)

    // The explicit spacer stays in the table containing box, while the
    // programmatic maximum stops at the data edge rather than scrolling the
    // spacer itself into view.
    Object.defineProperty(scroller.querySelector('table'), 'scrollWidth', { configurable: true, value: 893 })
    Object.defineProperty(scroller, 'scrollWidth', { configurable: true, value: 1053 })
    Object.defineProperty(spacerHeader, 'offsetWidth', { configurable: true, value: 160 })
    const lastRealHeader = Array.from(scrollFrame!.querySelectorAll('thead th:not(.lens-table-scroll-spacer):not(.lens-table-action-heading)')).at(-1)!
    Object.defineProperty(lastRealHeader, 'offsetLeft', { configurable: true, value: 548 })
    fireEvent.scroll(scroller)

    fireEvent.click(scrollRight)
    expect(scroller.scrollLeft).toBe(388)
    expect(scroller).toHaveFocus()
    expect(scrollLeft).toBeEnabled()
    expect(scrollRight).toBeDisabled()
    expect(scrollFrame).toHaveAttribute('data-overflow-left', 'true')
    expect(scrollFrame).toHaveAttribute('data-overflow-right', 'false')

    fireEvent.click(scrollLeft)
    expect(scroller.scrollLeft).toBe(0)
    expect(scroller).toHaveFocus()
    expect(scrollLeft).toBeDisabled()
    expect(scrollRight).toBeEnabled()

    scroller.scrollLeft = 388
    fireEvent.scroll(scroller)
    expect(scrollFrame).toHaveAttribute('data-overflow-left', 'true')
    expect(scrollFrame).toHaveAttribute('data-overflow-right', 'false')

    // Chromium counts the translated sticky column as scrollable overflow.
    // Scrolling to that inflated native maximum must clamp at the table edge.
    scroller.scrollLeft = 388
    fireEvent.scroll(scroller)
    expect(scroller.scrollLeft).toBe(388)
    expect(scrollFrame).toHaveAttribute('data-overflow-right', 'false')

    fireEvent.input(screen.getByRole('searchbox', { name: 'Search table' }), { target: { value: 'motor' } })
    await waitFor(() => expect(requests.at(-1)?.panels[0]?.search).toBe('motor'))
    expect(requests.at(-1)?.panels[0]?.sort).toEqual({ field: 'paid', direction: 'asc' })
    await waitFor(() => expect(screen.queryByText('Travel')).not.toBeInTheDocument())
    expect(screen.getAllByText('$75')).toHaveLength(2)
  })
})

describe('TablePanel column reading', () => {
  // A table whose spec declares no alignment at all, so what the header does is
  // decided by the frame's own column types — plus a compact column holding a
  // zero beside a value three magnitudes above it, and a column the producer
  // does not total.
  const panel: Panel = {
    id: 'claims-products', kind: 'table', title: 'Claims by product', semantics: 'series', frame: 'panel:claims-products',
    encoding: { id: 'product', label: 'product', value: 'paid' }, deferred: true,
    format: {
      paid: { kind: 'number', minorUnits: false, compact: true, precision: 2 },
      average: { kind: 'number', minorUnits: false, precision: 0 },
    },
    columns: [
      { field: 'product', label: 'Product', cell: { kind: 'plain' } },
      { field: 'paid', label: 'Paid', cell: { kind: 'plain' }, total: true },
      { field: 'average', label: 'Average severity', cell: { kind: 'plain' } },
    ],
    actions: [],
  }
  const document_: DashboardDocument = {
    version: '1.0.0', snapshotId: 'reading-snapshot',
    meta: { dashboardId: 'claims', title: 'Claims', generatedAt: '2026-07-31T00:00:00Z', locale: 'en' },
    layout: { rows: [{ panels: [{ panelId: panel.id, span: 12 }] }] }, panels: [panel],
    frames: { 'panel:claims-products': { columns: [], rows: [] } },
    drill: { inlineDepth: 0, edges: {} }, perspectives: [], endpoints: { panel: '/lens/panel' }, i18n: {},
    theme: { palette: {}, series: {} },
  }
  const fetcher: typeof fetch = () => Promise.resolve(new Response(`${JSON.stringify({
    panelId: 'claims-products',
    result: {
      frames: {
        'panel:claims-products': {
          columns: [{ name: 'product', type: 'string' }, { name: 'paid', type: 'number' }, { name: 'average', type: 'number' }],
          rows: [['Motor', 111_130_000, 9_280_000], ['Travel', 0, 0], ['Cargo', 1_000, 1_000]],
        },
      },
      calculation: { durationMs: 4, cacheHit: false, calculatedAt: '2026-07-31T00:00:00Z' },
      summary: { values: { paid: 111_175_000 }, filteredRows: 3, totalRows: 3 },
    },
  })}\n${JSON.stringify({ complete: true })}\n`, { status: 200, headers: { 'Content-Type': 'application/x-ndjson' } }))

  async function renderPanel() {
    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={document_}>
          <DashboardRuntimeProvider locale="en" fetcher={fetcher}>{() => (<>(
            <TablePanel panel={panel} />
            )</>)}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )
    await screen.findByText('Motor')
  }

  it('aligns a numeric column\'s header over its own digits without being told to', async () => {
    await renderPanel()
    const headers = Array.from(document.querySelectorAll('thead th'))

    expect(headers[0]).not.toHaveClass('lens-table-col-right')
    expect(headers[1]).toHaveClass('lens-table-col-right')
    expect(headers[2]).toHaveClass('lens-table-col-right')
    const body = Array.from(document.querySelectorAll('tbody tr')[0]?.querySelectorAll('td') ?? [])
    expect(body[1]).toHaveClass('lens-table-col-right')
    expect(document.querySelectorAll('tfoot td')[2]).toHaveClass('lens-table-col-right')
  })

  it('draws sort state instead of typing it, and says it to a screen reader', async () => {
    await renderPanel()
    const header = document.querySelectorAll('thead th')[1]!

    expect(document.body.textContent).not.toMatch(/[↑↓↕]/)
    expect(header).toHaveAttribute('aria-sort', 'none')
    expect(header.querySelector('.lens-table-sort')).toBeInTheDocument()
    expect(header.querySelectorAll('.lens-table-sort svg')).toHaveLength(1)

    fireEvent.click(screen.getByRole('button', { name: /Paid/ }))
    expect(header).toHaveAttribute('aria-sort', 'ascending')
    expect(header.querySelector('.lens-table-sort-ascending .lens-table-sort-up')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /Paid/ }))
    expect(header).toHaveAttribute('aria-sort', 'descending')
    expect(header.querySelector('.lens-table-sort-descending')).toBeInTheDocument()
    expect(header.querySelector('.lens-table-sort-up')).not.toBeInTheDocument()
  })

  // 111 130 000 / 0 / 1 000 in one column: read downwards, per-value compact
  // notation printed «111.13M», «0» and «1,000» — three notations in a stack of
  // digits. The magnitude that carries the column is the largest value's, and
  // 1 000 survives it as 0.00M only by rounding to nothing, so the column steps
  // down to the magnitude its smallest real value can be written in.
  it('reads the whole numeric column at one magnitude', async () => {
    await renderPanel()
    const cells = Array.from(document.querySelectorAll('tbody tr')).map((row) => row.querySelectorAll('td')[1]?.textContent)

    expect(cells).toEqual(['111,130.00K', '0.00K', '1.00K'])
  })

  it('says that a column does not total instead of leaving the cell blank', async () => {
    await renderPanel()
    const footer = document.querySelectorAll('tfoot td')

    expect(footer[1]).toHaveTextContent('111.18M')
    expect(footer[2]?.querySelector('.lens-table-summary-void')).toBeInTheDocument()
    expect(footer[2]).toHaveTextContent('—')
    expect(screen.getByText('Not summable')).toHaveClass('lens:sr-only')
  })
})

describe('column heat', () => {
  it('shades by rank, so one outlier cannot flatten the rest of the column', () => {
    // «Выплачено»: 4,04 млрд against 312 млн against seven rows under 100 млн.
    // Linear in the value, six of the nine landed on exactly one lightness.
    const values = [4_040_000_000, 312_200_000, 111_130_000, 81_780_000, 40_000_000, 12_000_000, 5_000_000, 2_000_000, 1_490_000]
    const sorted = [...values].sort((left, right) => left - right)
    const ranks = values.map((value) => heatRank(value, sorted))

    expect(new Set(ranks).size).toBe(values.length)
    expect(ranks[0]).toBe(1)
    expect(ranks.at(-1)).toBe(0)
  })

  it('gives two equal amounts the same shade', () => {
    expect(heatRank(5, [1, 5, 5, 9])).toBe(heatRank(5, [1, 5, 5, 9]))
    expect(heatRank(5, [1, 5, 5, 9])).toBe(0.5)
  })
})

describe('TablePanel explorer level footer', () => {
  const levelPanel: Panel = {
    ...tablePanel,
    columns: [
      { field: 'name', label: 'Name', cell: { kind: 'plain' } },
      { field: 'amount', label: 'Amount', cell: { kind: 'plain' }, total: true },
    ],
  }
  const levelDocument: DashboardDocument = { ...tableDocument, panels: [levelPanel] }

  function levelResponse(page: number, summary: unknown): Response {
    return new Response(JSON.stringify({
      frames: {
        'evidence:root': {
          columns: [{ name: 'record_id', type: 'string' }, { name: 'name', type: 'string' }, { name: 'amount', type: 'number' }],
          rows: page === 1 ? [['A', 'Alpha', 20], ['B', 'Beta', 10]] : [['C', 'Gamma', 30]],
        },
      },
      page: { number: page, size: 2, hasNext: page === 1 },
      summary,
    }), { status: 200, headers: { 'Content-Type': 'application/json' } })
  }

  function renderLevel(locale: string, fetcher: typeof fetch) {
    window.history.replaceState(null, '', '/?path=evidence&panel=evidence')
    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={levelDocument}>
          <DashboardRuntimeProvider locale={locale} fetcher={fetcher}>{() => <TablePanel panel={levelPanel} />}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )
  }

  it('draws the total the level query delivered under the table and keeps it across pages', async () => {
    const fetcher = vi.fn<typeof fetch>().mockImplementation((_input, init) => {
      const { page } = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { page: number }
      return Promise.resolve(levelResponse(page, { values: { amount: 600 }, filteredRows: 3, totalRows: 3 }))
    })
    renderLevel('en', fetcher)

    expect(await screen.findByText('Alpha')).toBeInTheDocument()
    const footer = document.querySelector('tfoot')
    expect(footer).toHaveTextContent('Total')
    expect(footer).toHaveTextContent('$600')

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByText('Gamma')).toBeInTheDocument()
    expect(document.querySelector('tfoot')).toHaveTextContent('$600')
  })

  it('draws no footer when the level query delivered no total', async () => {
    renderLevel('en', () => Promise.resolve(levelResponse(1, undefined)))

    expect(await screen.findByText('Alpha')).toBeInTheDocument()
    expect(document.querySelector('tfoot')).toBeNull()
  })

  it('words the footer and the row action in the reader language', async () => {
    renderLevel('ru', () => Promise.resolve(levelResponse(1, { values: { amount: 30 }, filteredRows: 2, totalRows: 2 })))

    expect(await screen.findByText('Alpha')).toBeInTheDocument()
    expect(document.querySelector('tfoot')).toHaveTextContent('Итого')
    expect(screen.getAllByRole('link', { name: 'Открыть запись' })).not.toHaveLength(0)
    expect(screen.queryByText('Open record')).toBeNull()
  })

  it('keeps the figure of a totalled first column beside the footer label', async () => {
    const firstTotalled: Panel = {
      ...levelPanel,
      columns: [{ field: 'amount', label: 'Amount', cell: { kind: 'plain' }, total: true }, { field: 'name', label: 'Name', cell: { kind: 'plain' } }],
    }
    window.history.replaceState(null, '', '/?path=evidence&panel=evidence')
    render(() =>
      <div class="lens-root">
        <DocumentProvider initialDocument={{ ...levelDocument, panels: [firstTotalled] }}>
          <DashboardRuntimeProvider locale="en" fetcher={() => Promise.resolve(levelResponse(1, { values: { amount: 600 }, filteredRows: 2, totalRows: 2 }))}>
            {() => <TablePanel panel={firstTotalled} />}
          </DashboardRuntimeProvider>
        </DocumentProvider>
      </div>,
    )

    expect(await screen.findByText('Alpha')).toBeInTheDocument()
    expect(document.querySelector('tfoot')).toHaveTextContent('Total: $600')
  })

  it('keeps the page and the total on screen when the next page fails to load', async () => {
    const fetcher = vi.fn<typeof fetch>().mockImplementation((_input, init) => {
      const { page } = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as { page: number }
      if (page === 2) return Promise.reject(new Error('page failed'))
      return Promise.resolve(levelResponse(1, { values: { amount: 600 }, filteredRows: 3, totalRows: 3 }))
    })
    renderLevel('en', fetcher)
    expect(await screen.findByText('Alpha')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2))

    await waitFor(() => expect(screen.getByRole('button', { name: 'Next' })).not.toBeDisabled())
    expect(screen.getByText('Alpha')).toBeInTheDocument()
    expect(document.querySelector('tfoot')).toHaveTextContent('$600')
  })
})

describe('TablePanel row drawer action', () => {
  it('opens the row drawer in place instead of navigating to the document URL', async () => {
    window.history.replaceState(null, '', '/?period-start=2026-06-01&period-end=2026-06-30')
    const panel: Panel = {
      ...columnsPanel,
      id: 'summary',
      columns: [{ field: 'name', label: 'Client', cell: { kind: 'plain' } }],
      actions: [{
        kind: 'open_drawer',
        method: 'GET',
        urlTemplate: '/drill/document?client={client}',
        params: [{ name: 'client', source: { kind: 'field', name: 'client_id' } }],
        payload: {},
        preserveQuery: true,
      }],
    }
    const document: DashboardDocument = { ...columnsDocument, panels: [panel], layout: { rows: [{ panels: [{ panelId: panel.id, span: 12 }] }] } }
    const child: DashboardDocument = { ...columnsDocument, snapshotId: 'drill-child', meta: { ...columnsDocument.meta, title: 'Client operations' } }
    const fetcher = vi.fn<typeof fetch>(() => Promise.resolve(new Response(JSON.stringify(child), { status: 200 })))
    const background = globalThis.document.createElement('main')
    globalThis.document.body.append(background)
    render(() => (
      <div class="lens-root">
        <DocumentProvider initialDocument={document}>
          <DashboardRuntimeProvider fetcher={fetcher} locale="en">{() => <TablePanel panel={panel} />}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>
    ), { container: background })

    const link = screen.getAllByRole('link', { name: 'Open record' })[0]!
    expect(link).toHaveAttribute('href', expect.stringContaining('/drill/document?client=1&period-start=2026-06-01&period-end=2026-06-30'))
    const notPrevented = fireEvent.click(link)

    expect(notPrevented).toBe(false)
    await waitFor(() => expect(fetcher).toHaveBeenCalled())
    const requested = fetcher.mock.calls.map(([input]) => typeof input === 'string' ? input : input instanceof URL ? input.href : input.url)
    expect(requested.some((url) => url.includes('/drill/document?client=1&period-start=2026-06-01'))).toBe(true)
    expect(window.location.pathname).toBe('/')
  })
})

describe('TablePanel inline totals', () => {
  it('renders the footer total of a complete inline frame over every row', () => {
    const panel: Panel = {
      ...columnsPanel,
      id: 'operations',
      frame: 'operations:root',
      encoding: { id: 'id' },
      format: { amount: { kind: 'number', minorUnits: false, precision: 2 } },
      columns: [
        { field: 'id', label: 'Operation', cell: { kind: 'plain' } },
        { field: 'amount', label: 'Amount', align: 'right', cell: { kind: 'plain' }, total: true },
      ],
      actions: [],
    }
    const rows: Array<Array<unknown>> = [['big', -200]]
    for (let index = 0; index < 1001; index += 1) rows.push([`row-${index}`, -1])
    const document: DashboardDocument = {
      ...columnsDocument,
      panels: [panel],
      layout: { rows: [{ panels: [{ panelId: panel.id, span: 12 }] }] },
      frames: { 'operations:root': { columns: [{ name: 'id', type: 'string' }, { name: 'amount', type: 'number' }], rows } },
    }
    const { container } = render(() => (
      <div class="lens-root">
        <DocumentProvider initialDocument={document}>
          <DashboardRuntimeProvider locale="en">{() => <TablePanel panel={panel} />}</DashboardRuntimeProvider>
        </DocumentProvider>
      </div>
    ))

    const footer = container.querySelector('tfoot')
    expect(footer).not.toBeNull()
    expect(footer!.textContent).toMatch(/1,201\.00/)
  })
})
