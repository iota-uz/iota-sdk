import type { DashboardDocument, Frame, LayoutGroup, Panel } from './contract'
import { LensDashboard } from './LensDashboard'
import './styles.css'

// Geometry a host depends on: the tab switch stays clickable beside the panel's
// own controls, and a KPI cell keeps the minimum height the host gave it.

const money = { kind: 'money', currency: 'UZS', minorUnits: false, precision: 0 } as const

const frame: Frame = {
  columns: [{ name: 'id', type: 'string' }, { name: 'name', type: 'string' }, { name: 'value', type: 'number' }],
  rows: [['1', 'Авто', 48_210_554_120], ['2', 'Имущество', 1_970_200_000], ['3', 'Грузы', 312_400_500]],
}
const figure: Frame = { columns: [{ name: 'value', type: 'number' }], rows: [[33_260_000_000]] }

function board(id: string, panels: Panel[], frames: Record<string, Frame>, placements: Array<{ panel: Panel, span: number, groups: LayoutGroup[] }>): DashboardDocument {
  return {
    version: '1.0.0', snapshotId: id,
    meta: { dashboardId: id, title: 'Раскладка', generatedAt: '2026-07-22T00:00:00Z', locale: 'ru' },
    header: { title: 'Раскладка' },
    layout: { rows: placements.reduce<DashboardDocument['layout']['rows']>((rows, { panel, span, groups }) => {
      const previous = rows.at(-1)
      const last = previous?.panels.at(-1)
      const entry = { panelId: panel.id, span, groups }
      if (previous && last?.groups?.[0]?.id === groups[0]?.id) previous.panels.push(entry)
      else rows.push({ panels: [entry] })
      return rows
    }, []) },
    panels, frames,
    drill: { inlineDepth: 0, edges: {} }, perspectives: [], endpoints: { panel: '/story/panel', export: '/story/export' }, i18n: {}, theme: { palette: {}, series: {} },
  }
}

const chart = (id: string, title: string, extra: Partial<Panel> = {}): Panel => ({
  id, title, kind: 'hbar', semantics: 'partition', frame: id, encoding: { id: 'id', category: 'name', value: 'value' },
  format: { value: money }, terminal: true, actions: [], ...extra,
} as Panel)

// The names of a claims report: long enough that the switch spans its whole line.
const tabbed = [
  // Export and expand.
  chart('claimed', 'Заявленный ущерб'),
  chart('paid', 'Оплаченные претензии · количество'),
  // Export, expand, a note and a total in the header.
  chart('recognized', 'Признанная сумма', { info: 'Сумма по принятым решениям', total: 50_493_154_620 }),
]
const exportOnly = [
  chart('premium', 'Премия', { presentation: { expandable: false } }),
  chart('policies', 'Количество договоров', { presentation: { expandable: false } }),
]
const tabs = (id: string, label: string | undefined, panels: Panel[]) => panels.map((panel) => ({
  panel, span: 12, groups: [{ id, kind: 'tabs' as const, span: 12, label, tab: panel.title }],
}))

/** Tab cards whose only panel is named by its tab, so the panel's controls share the switch's line. */
export const TabActions = () => (
  <LensDashboard
    initialDocument={board('layout-tab-actions', [...tabbed, ...exportOnly], Object.fromEntries([...tabbed, ...exportOnly].map((panel) => [panel.id, frame])), [
      ...tabs('claims', 'Претензии по стадиям', tabbed),
      ...tabs('sales', 'Канал привлечения × Канал продажи', exportOnly),
    ])}
    locale="ru"
    theme="auto"
  />
)

const cells = ['Заявленный ущерб', 'Признанная сумма', 'Всего выплачено', 'Отказано', 'Ожидают решения дольше установленного срока', 'Резерв'].map((title, index) => ({
  id: `kpi-${index}`, title, kind: 'stat', semantics: 'series', frame: `kpi-${index}`,
  encoding: { value: 'value' }, format: { value: money }, terminal: true, actions: [],
} as Panel))
const strip: LayoutGroup = { id: 'summary', kind: 'metrics', layout: 'columns', span: 12, label: 'Сводка' }

/** A KPI strip whose host asks for 168px cells through the documented variable. */
export const MetricMinHeight = () => (
  <>
    <style>{'.layout-fit-kpis .lens-metric-cell { --lens-metric-cell-min-height: 168px; }'}</style>
    <div class="layout-fit-kpis">
      <LensDashboard
        initialDocument={board('layout-metric-min-height', cells, Object.fromEntries(cells.map((panel) => [panel.id, figure])), cells.map((panel) => ({ panel, span: 2, groups: [strip] })))}
        locale="ru"
        theme="auto"
      />
    </div>
  </>
)
