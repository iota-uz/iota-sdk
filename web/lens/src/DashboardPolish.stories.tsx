import type { DashboardDocument, LayoutGroup, Panel } from './contract'
import { LensDashboard } from './LensDashboard'
import './styles.css'

const titles = ['Written premium', 'Earned premium', 'Paid claims', 'Outstanding claims', 'Operating costs', 'Recoveries']
const amounts = [-12_540_000_000, 819_650_000, 1_700_000_000, 993_100_000, 121_210_000, 4_230_000]
const columns = [{ name: 'label', type: 'string' }, { name: 'value', type: 'number' }] as const

const metrics = (prefix: string, count: number): Panel[] => titles.slice(0, count).map((title, i) => ({
  id: `${prefix}-${i}`, title, kind: 'stat', semantics: 'series', frame: `${prefix}-${i}`,
  encoding: { value: 'value' },
  format: { value: { kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true } },
  terminal: true, actions: [],
}))
const strip = (id: string, panels: Panel[]) => {
  const group: LayoutGroup = { id, kind: 'metrics', layout: 'columns', span: 12 }
  return { panels: panels.map((panel) => ({ panelId: panel.id, span: 1, groups: [group] })) }
}
const first = metrics('actual', 5)
const second = metrics('target', 6)
const chart: Panel = {
  id: 'daily-cases', title: 'Daily cases', kind: 'line', semantics: 'series', frame: 'daily-cases',
  encoding: { label: 'label', value: 'value' },
  format: { value: { kind: 'number', minorUnits: false, precision: 0 } },
  terminal: true, actions: [],
}

const dashboard: DashboardDocument = {
  version: '1.0.0', snapshotId: 'dashboard-polish',
  meta: { dashboardId: 'dashboard-polish', title: 'Portfolio overview', generatedAt: '2026-07-22T00:00:00Z', locale: 'ru' },
  header: { title: 'Portfolio overview', subtitle: 'Аналитика продуктового портфеля' },
  layout: { rows: [strip('actual', first), strip('target', second), { panels: [{ panelId: chart.id, span: 12 }] }] },
  panels: [...first, ...second, chart],
  frames: {
    ...Object.fromEntries([first, second].flatMap((panels) => panels.map((panel, i) => [
      panel.frame, { columns: [...columns], rows: [[panel.title, amounts[i]!]] },
    ]))),
    [chart.frame]: { columns: [...columns], rows: [['Mon', 0], ['Tue', 1], ['Wed', 0]] },
  },
  drill: { inlineDepth: 0, edges: {} }, perspectives: [], endpoints: {}, i18n: {},
  theme: { palette: {}, series: {} },
}

export const CountAndKpis = () => <LensDashboard initialDocument={dashboard} locale="ru" chrome={{ toolbar: 'compact' }} theme="auto" />
