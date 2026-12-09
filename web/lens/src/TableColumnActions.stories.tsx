import { onMount } from 'solid-js'
import type { DashboardDocument, Formula, Frame, Panel } from './contract'
import { TablePanel } from './panels'
import { DashboardRuntimeProvider, DocumentProvider } from './runtime'
import './styles.css'

/**
 * A product table with the three column capabilities together: a per-row ƒ on
 * ratio columns (bound to that row's operands, defined in the header), a quiet
 * secondary icon link beside the product's own link, and a pinned total that
 * stays under the ordinary rows and above the collapsed tail of retired
 * products.
 */

const lossRatio: Formula = {
  latex: String.raw`\mathrm{LR} = \frac{\htmlData{var=C}{C}}{\htmlData{var=EP}{EP}} \cdot 100\%`,
  alt: 'Loss ratio equals claims paid divided by earned premium, times one hundred percent',
  markup: '<math display="block"><mrow><mtext>LR</mtext><mo>=</mo><mfrac><mi>C</mi><mi>EP</mi></mfrac></mrow></math>',
  version: '2',
  date: '2026-09-01',
  variables: [
    { key: 'C', label: 'Claims paid', ref: { kind: 'field', name: 'claims_paid' }, source: 'Claims ledger' },
    { key: 'EP', label: 'Earned premium', ref: { kind: 'field', name: 'earned_premium' }, source: 'Premium register, pro rata temporis' },
  ],
}

const panel: Panel = {
  id: 'product-results', kind: 'table', title: 'Results by product', semantics: 'evidence', frame: 'product-results:root',
  encoding: { id: 'id', label: 'product' },
  format: {
    earned_premium: { kind: 'money', currency: 'UZS', minorUnits: false, precision: 0, compact: true },
    claims_paid: { kind: 'money', currency: 'UZS', minorUnits: false, precision: 0, compact: true },
    loss_ratio: { kind: 'percent', minorUnits: false, precision: 1 },
  },
  presentation: { pinnedBottomIds: ['total'], rowGroupField: 'row_group' },
  columns: [
    {
      field: 'product', label: 'Product', cell: { kind: 'plain' }, widthPx: 220,
      action: { kind: 'navigate_to_leaf', urlSource: { kind: 'field', name: 'analytics_url' }, params: [], payload: {} },
      secondaryAction: {
        label: 'Open policies', icon: 'files',
        action: { kind: 'navigate_to_leaf', urlSource: { kind: 'field', name: 'policies_url' }, params: [], payload: {} },
      },
    },
    { field: 'earned_premium', label: 'Earned premium', align: 'right', cell: { kind: 'plain' } },
    { field: 'claims_paid', label: 'Claims paid', align: 'right', cell: { kind: 'plain' } },
    {
      field: 'loss_ratio', label: 'Loss ratio', align: 'right', cell: { kind: 'plain' }, formula: lossRatio,
      action: { kind: 'open_drawer', urlSource: { kind: 'field', name: 'drawer_url' }, params: [], payload: {} },
      affordance: 'quiet',
    },
  ],
  terminal: true,
  actions: [],
}

const data: Frame = {
  columns: [
    { name: 'product', type: 'string' }, { name: 'earned_premium', type: 'number' }, { name: 'claims_paid', type: 'number' },
    { name: 'loss_ratio', type: 'number' }, { name: 'id', type: 'string' }, { name: 'analytics_url', type: 'string' },
    { name: 'policies_url', type: 'string' }, { name: 'drawer_url', type: 'string' }, { name: 'row_group', type: 'string' },
  ],
  rows: [
    ['OSAGO', 4_213_507_880, 2_633_442_425, 62.5, 'osago', '/analytics/osago', '/policies?product=osago', '/drill/osago', ''],
    ['KASKO', 1_180_000_000, 472_000_000, 40, 'kasko', '/analytics/kasko', '/policies?product=kasko', '/drill/kasko', ''],
    ['Property', 640_000_000, 0, 0, 'property', '/analytics/property', '/policies?product=property', '/drill/property', ''],
    ['Total', 6_053_507_880, 3_116_442_425, 51.5, 'total', '', '', '/drill/total', ''],
    ['Retired products (2)', 20_000_000, 3_000_000, 15, 'retired', '', '', '/drill/retired', 'retired:toggle'],
    ['Legacy travel', 12_000_000, 2_000_000, 16.7, 'legacy-travel', '/analytics/legacy-travel', '/policies?product=legacy-travel', '/drill/legacy-travel', 'retired'],
    ['Legacy cargo', 8_000_000, 1_000_000, 12.5, 'legacy-cargo', '/analytics/legacy-cargo', '/policies?product=legacy-cargo', '/drill/legacy-cargo', 'retired'],
  ],
}

const document_: DashboardDocument = {
  version: '1.0.0', snapshotId: 'table-column-actions',
  meta: { dashboardId: 'table-column-actions', title: 'Product results', generatedAt: '2026-09-30T00:00:00Z', locale: 'en' },
  layout: { rows: [{ panels: [{ panelId: panel.id, span: 12 }] }] },
  panels: [panel], frames: { 'product-results:root': data },
  drill: { inlineDepth: 0, edges: {} }, perspectives: [], endpoints: {}, i18n: {}, theme: { palette: {}, series: {} },
}

type Opened = 'none' | 'cell' | 'header'

function Scene(props: { theme: 'light' | 'dark'; open?: Opened }) {
  let root: HTMLDivElement | undefined
  onMount(() => {
    if (!props.open || props.open === 'none') return
    const label = props.open === 'cell' ? 'Show how OSAGO · Loss ratio is calculated' : 'Show how Loss ratio is calculated'
    const id = globalThis.setInterval(() => {
      const trigger = root?.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)
      if (!trigger) return
      globalThis.clearInterval(id)
      trigger.click()
    }, 100)
  })
  return (
    <div
      class="lens-root lens-story-shell"
      data-theme={props.theme}
      ref={(el) => { root = el }}
      style={{ width: '900px', 'min-height': props.open && props.open !== 'none' ? '760px' : undefined }}
    >
      <DocumentProvider initialDocument={document_}>
        <DashboardRuntimeProvider locale="en">{() => <TablePanel panel={panel} />}</DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

export const RestLight = () => <Scene theme="light" />
export const RestDark = () => <Scene theme="dark" />
export const CellFormulaLight = () => <Scene open="cell" theme="light" />
export const CellFormulaDark = () => <Scene open="cell" theme="dark" />
export const HeaderFormula = () => <Scene open="header" theme="light" />
