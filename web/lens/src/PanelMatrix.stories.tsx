import { For, onMount } from 'solid-js'
import type { DashboardDocument, Frame, Panel, PanelKind } from './contract'
import type { ChartAdapter, ChartInput } from './charts/adapter'
import {
  BarPanel, CascadePanel, CoveragePanel, DistributionPanel, LinePanel, MetricFlowPanel, MetricHierarchyPanel,
  MetricRelationshipPanel, PiePanel, StatPanel, TablePanel,
} from './panels'
import { DashboardRuntimeProvider, DocumentProvider, useDrill } from './runtime'
import './styles.css'

type PanelState = 'loading' | 'empty' | 'error' | 'stale' | 'data'
type StoryKind = PanelKind

const kinds: StoryKind[] = [
  'stat', 'pie', 'donut', 'bar', 'hbar', 'line', 'area', 'cascade', 'table',
  'radial', 'histogram', 'boxplot', 'heatmap',
  'metric_flow', 'metric_hierarchy', 'metric_relationship',
]
const states: PanelState[] = ['loading', 'empty', 'error', 'stale', 'data']
const money = { kind: 'money', currency: 'USD', minorUnits: false, precision: 0 } as const

const chartFrame: Frame = {
  columns: [
    { name: 'id', type: 'string' },
    { name: 'label', type: 'string' },
    { name: 'period', type: 'time' },
    { name: 'series', type: 'string' },
    { name: 'value', type: 'number' },
  ],
  rows: [
    ['root/north', 'North', '2026-04-01T00:00:00Z', 'Actual', 64],
    ['root/south', 'South', '2026-05-01T00:00:00Z', 'Actual', 41],
    ['root/east', 'East', '2026-06-01T00:00:00Z', 'Plan', 27],
  ],
}

const histogramFrame: Frame = {
  columns: [{ name: 'bucket', type: 'string' }, { name: 'count', type: 'number' }],
  rows: [['0–7', 18], ['8–14', 42], ['15–30', 31]],
}

const boxPlotFrame: Frame = {
  columns: [
    { name: 'product', type: 'string' }, { name: 'lower', type: 'number' }, { name: 'q1', type: 'number' },
    { name: 'median', type: 'number' }, { name: 'q3', type: 'number' }, { name: 'upper', type: 'number' },
  ],
  rows: [['OSAGO', 1, 8, 19, 42, 146], ['KASKO', 2, 12, 31, 68, 210]],
}

const heatmapFrame: Frame = {
  columns: [{ name: 'hour', type: 'string' }, { name: 'weekday', type: 'string' }, { name: 'count', type: 'number' }],
  rows: [['08:00', 'Mon', 8], ['12:00', 'Mon', 17], ['08:00', 'Tue', 12], ['12:00', 'Tue', 24]],
}

const radialFrame: Frame = {
  columns: [
    { name: 'id', type: 'string' },
    { name: 'label', type: 'string' },
    { name: 'series', type: 'string' },
    { name: 'value', type: 'number' },
  ],
  rows: [
    ['north', 'North', 'actual', 60],
    ['south', 'South', 'actual', 40],
    ['north', 'North', 'plan', 55],
    ['south', 'South', 'plan', 45],
  ],
}

const statFrame: Frame = {
  columns: [
    { name: 'label', type: 'string' },
    { name: 'value', type: 'number' },
    { name: 'delta', type: 'number' },
  ],
  rows: [['Net revenue', 12486000, 7.4]],
}

const cascadeFrame: Frame = {
  columns: [
    { name: 'label', type: 'string' },
    { name: 'value', type: 'number' },
    { name: 'cut', type: 'number' },
    { name: 'cutLabel', type: 'string' },
    { name: 'final', type: 'bool' },
  ],
  rows: [
    ['Gross margin', 3120000, 0, '', false],
    ['After operating costs', 1840000, 1280000, 'Operating costs', false],
    ['Operating margin', 1840000, 0, 'Reconciled', true],
  ],
}

const tableFrame: Frame = {
  columns: [
    { name: 'transactionId', type: 'string' },
    { name: 'counterparty', type: 'string' },
    { name: 'amount', type: 'number' },
    { name: 'posted', type: 'bool' },
  ],
  rows: [['TX-1042', 'Orion Services', 284000, true], ['TX-1098', 'Northstar Supply', 197000, false]],
}

// One row per structural key, except `flow/missing` — its stage is declared
// but has no row, exercising the missing-key path (distinct from a null cell
// or an absent column). `flow/zero` carries a real formatted zero.
const flowFrame: Frame = {
  columns: [{ name: 'id', type: 'string' }, { name: 'value', type: 'number' }],
  rows: [
    ['flow/opening', 480000],
    ['flow/add', 96000],
    ['flow/zero', 0],
    ['flow/result', 551000],
  ],
}

const flowPanel: Panel = {
  id: 'metric_flow-panel',
  kind: 'metric_flow',
  title: 'Metric flow',
  semantics: 'reconciliation',
  frame: 'metric_flow-frame',
  encoding: { id: 'id', value: 'value' },
  format: { value: money },
  metricFlow: {
    stages: [
      { key: 'flow/opening', label: 'Opening amount', role: 'input', confidence: 'verified' },
      { key: 'flow/add', label: 'Add', role: 'add', confidence: 'calculated' },
      { key: 'flow/zero', label: 'Zero movement', role: 'subtract', confidence: 'calculated' },
      { key: 'flow/missing', label: 'Missing input', role: 'add', confidence: 'proxy' },
      { key: 'flow/result', label: 'Result', role: 'result', confidence: 'requires_reconciliation' },
    ],
    reconcile: { tolerance: 0 },
  },
  terminal: true,
  actions: [],
}

// Three levels (root -> A/B -> A1/A2/unallocated); reconciliation is enabled
// so every parent with children shows an "Allocated" / "Difference" summary.
const hierarchyFrame: Frame = {
  columns: [{ name: 'id', type: 'string' }, { name: 'value', type: 'number' }],
  rows: [
    ['h/root', 1000000],
    ['h/a', 600000],
    ['h/b', 400000],
    ['h/a/1', 250000],
    ['h/a/2', 300000],
    ['h/a/unallocated', 50000],
  ],
}

const hierarchyPanel: Panel = {
  id: 'metric_hierarchy-panel',
  kind: 'metric_hierarchy',
  title: 'Metric hierarchy',
  semantics: 'partition',
  frame: 'metric_hierarchy-frame',
  encoding: { id: 'id', value: 'value' },
  format: { value: money },
  metricHierarchy: {
    rows: [
      { key: 'h/root', label: 'Category', confidence: 'verified' },
      { key: 'h/a', label: 'Category A', parent: 'h/root', confidence: 'calculated' },
      { key: 'h/b', label: 'Category B', parent: 'h/root', confidence: 'calculated' },
      { key: 'h/a/1', label: 'Segment A1', parent: 'h/a', confidence: 'verified' },
      { key: 'h/a/2', label: 'Segment A2', parent: 'h/a', confidence: 'proxy' },
      {
        key: 'h/a/unallocated', label: 'Unallocated', parent: 'h/a', unallocated: true,
        confidence: 'requires_reconciliation',
      },
    ],
    reconcile: { tolerance: 0 },
  },
  terminal: true,
  actions: [],
}

const relationshipFrame: Frame = {
  columns: [{ name: 'id', type: 'string' }, { name: 'value', type: 'number' }],
  rows: [['r/source', 342000], ['r/target', 342000]],
}

const relationshipPanel: Panel = {
  id: 'metric_relationship-panel',
  kind: 'metric_relationship',
  title: 'Metric relationship',
  semantics: 'series',
  frame: 'metric_relationship-frame',
  encoding: { id: 'id', value: 'value' },
  format: { value: money },
  metricRelationship: {
    source: { key: 'r/source', label: 'Stock', confidence: 'verified' },
    target: { key: 'r/target', label: 'Movement', confidence: 'calculated' },
    type: 'association',
    direction: 'bidirectional',
  },
  terminal: true,
  actions: [],
}

const metricPanels: Partial<Record<StoryKind, Panel>> = {
  metric_flow: flowPanel,
  metric_hierarchy: hierarchyPanel,
  metric_relationship: relationshipPanel,
}

function storyPanel(kind: StoryKind): Panel {
  const metricPanel = metricPanels[kind]
  if (metricPanel) return metricPanel
  const chart = kind !== 'stat'
  const distribution = kind === 'histogram' || kind === 'boxplot' || kind === 'heatmap'
  return {
    id: `${kind}-panel`,
    kind,
    title: chart ? `${kind} performance` : 'Revenue this quarter',
    semantics: kind === 'pie' || kind === 'donut' || kind === 'radial' ? 'partition' : kind === 'cascade' ? 'reconciliation' : kind === 'table' ? 'evidence' : 'series',
    frame: `${kind}-frame`,
    encoding: kind === 'cascade'
      ? { label: 'label', value: 'value', cut: 'cut', cutLabel: 'cutLabel', final: 'final' }
      : kind === 'table'
        ? { id: 'transactionId', label: 'counterparty', value: 'amount' }
        : kind === 'histogram'
          ? { category: 'bucket', value: 'count' }
          : kind === 'boxplot'
            ? { category: 'product', lower: 'lower', q1: 'q1', median: 'median', q3: 'q3', upper: 'upper' }
            : kind === 'heatmap'
              ? { category: 'hour', series: 'weekday', value: 'count' }
              : kind === 'radial'
                ? { id: 'id', label: 'label', series: 'series', value: 'value' }
                : chart
                  ? { id: 'id', label: 'label', category: 'period', series: 'series', value: 'value' }
                  : { label: 'label', value: 'value', final: 'delta' },
    format: kind === 'cascade' || kind === 'table'
      ? { value: { kind: 'money', currency: 'USD', minorUnits: false, precision: 0 }, amount: { kind: 'money', currency: 'USD', minorUnits: false, precision: 0 } }
      : chart
        ? { value: { kind: 'number', minorUnits: false, precision: 0 } }
        : {
          value: { kind: 'money', currency: 'USD', minorUnits: true, precision: 0 },
          delta: { kind: 'percent', minorUnits: false, precision: 1 },
        },
    drillRoot: distribution ? undefined : 'root',
    terminal: distribution || undefined,
    actions: kind === 'table' ? [{
      kind: 'navigate_to_leaf', urlTemplate: '/transactions/{id}',
      params: [{ name: 'id', source: { kind: 'field', name: 'transactionId' } }], payload: {},
    }] : [],
    radial: kind === 'radial' ? {
      mode: 'partition',
      rings: [
        { key: 'actual', label: 'Actual', total: 100 },
        { key: 'plan', label: 'Plan', order: 1, total: 100 },
      ],
    } : undefined,
  } as Panel
}

function storyDocument(kind: StoryKind, state: PanelState): DashboardDocument {
  const panel = storyPanel(kind)
  const sourceFrame = kind === 'stat'
    ? statFrame
    : kind === 'cascade'
      ? cascadeFrame
      : kind === 'table'
        ? tableFrame
        : kind === 'metric_flow'
          ? flowFrame
          : kind === 'metric_hierarchy'
            ? hierarchyFrame
            : kind === 'metric_relationship'
              ? relationshipFrame
              : kind === 'radial'
                ? radialFrame
                : kind === 'histogram'
                  ? histogramFrame
                  : kind === 'boxplot'
                    ? boxPlotFrame
                    : kind === 'heatmap'
                      ? heatmapFrame
                      : chartFrame
  const includeFrame = state === 'data' || state === 'stale' || state === 'empty'
  return {
    version: '1.0.0',
    snapshotId: `${kind}-${state}`,
    meta: { dashboardId: 'panel-matrix', title: 'Panel matrix', generatedAt: '2026-07-19T00:00:00Z', locale: 'en' },
    layout: { rows: [{ panels: [{ panelId: panel.id, span: 12 }] }] },
    panels: [panel],
    frames: includeFrame ? { [panel.frame]: state === 'empty' ? { ...sourceFrame, rows: [] } : sourceFrame } : {},
    drill: {
      inlineDepth: 0,
      edges: {
        root: {
          path: ['root'],
          label: 'All regions',
          children: [
            { key: 'root/north', path: ['root', 'root/north'], label: 'North', target: 'north' },
            { key: 'root/south', path: ['root', 'root/south'], label: 'South', target: 'south' },
            { key: 'root/east', path: ['root', 'root/east'], label: 'East', target: 'east' },
          ],
          perspectives: [],
        },
        north: { path: ['root', 'root/north'], label: 'North', children: [], perspectives: [] },
        south: { path: ['root', 'root/south'], label: 'South', children: [], perspectives: [] },
        east: { path: ['root', 'root/east'], label: 'East', children: [], perspectives: [] },
      },
    },
    perspectives: [],
    endpoints: state === 'loading' || state === 'stale' || state === 'error' ? { query: '/story/query' } : {},
    i18n: {},
    theme: {
      palette: { accent: '#2563eb', muted: '#94a3b8' },
      series: { Actual: '#2563eb', Plan: '#8b5cf6' },
    },
  }
}

function numberValue(input: ChartInput, row: Array<unknown>): number {
  const field = input.encoding.value
  const index = field ? input.frame.columns.findIndex((column) => column.name === field) : -1
  const value = index >= 0 ? row[index] : undefined
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

const storyChartAdapter: ChartAdapter = {
  mount(el, initialInput, events) {
    const hidden = new Set<string>()
    const render = (input: ChartInput) => {
      const idIndex = input.encoding.id ? input.frame.columns.findIndex((column) => column.name === input.encoding.id) : -1
      const labelIndex = input.encoding.label ? input.frame.columns.findIndex((column) => column.name === input.encoding.label) : -1
      const visible = input.frame.rows.filter((row) => {
        const key = idIndex >= 0 ? row[idIndex] : undefined
        return typeof key !== 'string' || !hidden.has(key)
      })
      const total = visible.reduce((sum, row) => sum + numberValue(input, row), 0)
      const visual = document.createElement('div')
      visual.className = `lens-fake-chart lens-fake-chart-${input.kind}`
      visual.setAttribute('role', 'img')
      visual.setAttribute('aria-label', `${input.kind} chart with ${visible.length} visible values`)

      const plot = document.createElement('div')
      plot.className = 'lens-fake-chart-plot'
      for (const row of visible) {
        const key = idIndex >= 0 ? row[idIndex] : undefined
        const label = labelIndex >= 0 ? row[labelIndex] : key
        const mark = document.createElement('button')
        mark.type = 'button'
        mark.className = 'lens-fake-chart-mark'
        mark.style.setProperty('--lens-mark-size', `${Math.max(18, numberValue(input, row))}%`)
        mark.textContent = typeof label === 'string' ? label : 'Value'
        if (typeof key === 'string') {
          mark.onclick = () => events.onSelect(key)
          mark.onpointerenter = () => events.onHover(key)
          mark.onpointerleave = () => events.onHover(null)
        }
        plot.append(mark)
      }

      const footer = document.createElement('div')
      footer.className = 'lens-fake-chart-footer'
      const totalLabel = document.createElement('span')
      totalLabel.textContent = `Visible total ${input.format(input.encoding.value ?? '', total)}`
      footer.append(totalLabel)
      for (const row of input.frame.rows) {
        const key = idIndex >= 0 ? row[idIndex] : undefined
        const label = labelIndex >= 0 ? row[labelIndex] : key
        if (typeof key !== 'string') continue
        const legend = document.createElement('button')
        legend.type = 'button'
        legend.textContent = typeof label === 'string' ? label : key
        legend.setAttribute('aria-pressed', String(!hidden.has(key)))
        legend.onclick = () => {
          if (hidden.has(key)) hidden.delete(key)
          else hidden.add(key)
          render(input)
        }
        footer.append(legend)
      }
      visual.append(plot, footer)
      el.replaceChildren(visual)
    }
    render(initialInput)
    return { update: render, dispose: () => el.replaceChildren() }
  },
}

function TriggerQuery(props: { enabled: boolean; panelId: string }) {
  const { drillInto } = useDrill()
  onMount(() => {
    // Needs a real child key AND the panel id: invalid drill transitions
    // no-op (A8), and without the panel id the in-flight query is never
    // associated with the panel's frame state — either way loading/error/
    // stale would silently collapse into the empty state.
    if (props.enabled) drillInto('root/north', props.panelId)
  })
  return null
}

function StoryPanel(props: { panel: Panel }) {
  const panel = props.panel
  if (panel.kind === 'stat') return <StatPanel panel={panel} />
  if (panel.kind === 'coverage') return <CoveragePanel panel={panel} />
  if (panel.kind === 'cascade') return <CascadePanel panel={panel} />
  if (panel.kind === 'table') return <TablePanel panel={panel} />
  if (panel.kind === 'metric_flow') return <MetricFlowPanel panel={panel} />
  if (panel.kind === 'metric_hierarchy') return <MetricHierarchyPanel panel={panel} />
  if (panel.kind === 'metric_relationship') return <MetricRelationshipPanel panel={panel} />
  if (panel.kind === 'histogram' || panel.kind === 'boxplot' || panel.kind === 'heatmap') return <DistributionPanel panel={panel} adapter={storyChartAdapter} />
  if (panel.kind === 'pie' || panel.kind === 'donut') return <PiePanel panel={panel} adapter={storyChartAdapter} />
  if (panel.kind === 'bar' || panel.kind === 'hbar') return <BarPanel panel={panel} adapter={storyChartAdapter} />
  return <LinePanel panel={panel} adapter={storyChartAdapter} />
}

function MatrixCell({ kind, state }: { kind: StoryKind; state: PanelState }) {
  const document = storyDocument(kind, state)
  const fetcher: typeof fetch = () => state === 'error'
    ? Promise.resolve(new Response(JSON.stringify({ error: 'internal', message: 'Data source unavailable' }), {
      status: 500,
      headers: { 'Content-Type': 'application/json' },
    }))
    : new Promise<Response>(() => undefined)

  return (
    <div class="lens-story-cell">
      <span class="lens-story-cell-label">{kind} · {state}</span>
      <DocumentProvider initialDocument={document} fetcher={fetcher}>
        <DashboardRuntimeProvider locale="en" fetcher={fetcher}>
          {() => (
            <>
              <TriggerQuery enabled={state === 'loading' || state === 'stale' || state === 'error'} panelId={document.panels[0]!.id} />
              <StoryPanel panel={document.panels[0]!} />
            </>
          )}
        </DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

function PanelMatrix({ theme }: { theme: 'light' | 'dark' }) {
  return (
    <div class="lens-root lens-story-matrix" data-theme={theme}>
      <div class="lens-story-matrix-grid">
        <span />
        {states.map((state) => <strong>{state}</strong>)}
        <For each={kinds}>
          {(kind) => (
            <>
              <strong class="lens-story-row-label">{kind}</strong>
              <For each={states}>{(state) => <MatrixCell kind={kind} state={state} />}</For>
            </>
          )}
        </For>
      </div>
    </div>
  )
}

export const Light = () => <PanelMatrix theme="light" />
Light.storyName = 'All kinds and states - light'

export const Dark = () => <PanelMatrix theme="dark" />
Dark.storyName = 'All kinds and states - dark'

/**
 * Variant matrix for the optional panel embellishments: a stat panel carrying
 * `Panel.sparkline` (the quiet trend line beside the value) and a coverage
 * panel carrying `Panel.target` (the bullet track with a labelled target
 * tick). Kept out of the main matrix so its rows stay byte-stable.
 */
const sparklineStatPanel: Panel = {
  ...storyPanel('stat'),
  id: 'stat-sparkline-panel',
  sparkline: { values: [9.2, 10.1, 9.6, 11.4, 12.2, 11.8, 13.6] },
}

const coverageFrame: Frame = {
  columns: [
    { name: 'id', type: 'string' },
    { name: 'label', type: 'string' },
    { name: 'value', type: 'number' },
  ],
  rows: [
    ['root/north', 'Motor reserves', 640000],
    ['root/south', 'Property reserves', 280000],
    ['root/east', 'Liability reserves', 120000],
  ],
}

const coverageTargetPanel: Panel = {
  id: 'coverage-target-panel',
  kind: 'coverage',
  title: 'Reserves vs liquid assets',
  semantics: 'partition',
  frame: 'coverage-target-frame',
  encoding: { id: 'id', label: 'label', value: 'value' },
  format: { value: money },
  target: { value: 1250000, label: 'Liquid assets' },
  drillRoot: 'root',
  actions: [],
}

interface PanelVariant {
  label: string
  panel: Panel
  frame: Frame
}

const panelVariants: Array<PanelVariant> = [
  { label: 'stat + sparkline', panel: sparklineStatPanel, frame: statFrame },
  { label: 'coverage + target', panel: coverageTargetPanel, frame: coverageFrame },
]

/**
 * A bridge with amounts nobody has: one stage mid-cascade, and the closing
 * total itself. Both arrive as a null cell — the wire's way of saying "not
 * computed", as distinct from a zero — and both carry the producer's badge
 * explaining what to do about it.
 *
 * Coerced to numbers these drew a full-height deduction to the axis and a
 * duplicated, inert closing column. Kept as unknowns they are gaps: a dashed
 * rule on the running total the cascade last knew, an em dash where the figure
 * would be, the name and the badge intact, and the deltas after them still
 * measured from that last known total.
 */
const unknownCascadeFrame: Frame = {
  columns: [
    { name: 'label', type: 'string' },
    { name: 'value', type: 'number' },
    { name: 'cut', type: 'number' },
    { name: 'cutLabel', type: 'string' },
    { name: 'final', type: 'bool' },
    { name: 'annotation', type: 'string' },
  ],
  rows: [
    ['Gross margin', 3120000, 0, '', false, ''],
    ['After claims', 2260000, 860000, 'Claims paid', false, ''],
    ['Reserve movement', null, 0, 'Reserve movement', false, 'No data'],
    ['After operating costs', 1840000, 420000, 'Operating costs', false, ''],
    ['Operating margin', null, 0, '', true, 'Configure'],
  ],
}

const unknownCascadePanel: Panel = {
  ...storyPanel('cascade'),
  id: 'cascade-unknown-panel',
  title: 'Margin bridge',
  frame: 'cascade-unknown-frame',
  encoding: {
    label: 'label', value: 'value', cut: 'cut', cutLabel: 'cutLabel',
    final: 'final', annotation: 'annotation',
  },
}

// The stacked projection only. A waterfall reserves a minimum width per column
// and a matrix cell is a fifth of the viewport, so a bridge plotted here is a
// picture of its first two columns — the gap ones, the subject, are off the
// right edge. The plot has its own story (`panels-v2--waterfall-unknown-stage`);
// what this matrix is for is that an unknown value survives every panel state,
// and that is a property of the panel, not of the projection.
const unknownCascadeVariants: Array<PanelVariant> = [
  { label: 'cascade + unknown stage', panel: unknownCascadePanel, frame: unknownCascadeFrame },
]

function variantDocument(variant: PanelVariant, state: PanelState): DashboardDocument {
  const base = storyDocument('stat', state)
  const includeFrame = state === 'data' || state === 'stale' || state === 'empty'
  return {
    ...base,
    snapshotId: `${variant.panel.id}-${state}`,
    layout: { rows: [{ panels: [{ panelId: variant.panel.id, span: 12 }] }] },
    panels: [variant.panel],
    frames: includeFrame
      ? { [variant.panel.frame]: state === 'empty' ? { ...variant.frame, rows: [] } : variant.frame }
      : {},
  }
}

function VariantCell({ variant, state }: { variant: PanelVariant; state: PanelState }) {
  const document = variantDocument(variant, state)
  const fetcher: typeof fetch = () => state === 'error'
    ? Promise.resolve(new Response(JSON.stringify({ error: 'internal', message: 'Data source unavailable' }), {
      status: 500,
      headers: { 'Content-Type': 'application/json' },
    }))
    : new Promise<Response>(() => undefined)

  return (
    <div class="lens-story-cell">
      <span class="lens-story-cell-label">{variant.label} · {state}</span>
      <DocumentProvider initialDocument={document} fetcher={fetcher}>
        <DashboardRuntimeProvider locale="en" fetcher={fetcher}>
          {() => (
            <>
              <TriggerQuery enabled={state === 'loading' || state === 'stale' || state === 'error'} panelId={document.panels[0]!.id} />
              <StoryPanel panel={document.panels[0]!} />
            </>
          )}
        </DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

function VariantMatrix({ theme, variants }: { theme: 'light' | 'dark'; variants: Array<PanelVariant> }) {
  return (
    <div class="lens-root lens-story-matrix" data-theme={theme}>
      <div class="lens-story-matrix-grid">
        <span />
        {states.map((state) => <strong>{state}</strong>)}
        <For each={variants}>
          {(variant) => (
            <>
              <strong class="lens-story-row-label">{variant.label}</strong>
              <For each={states}>{(state) => <VariantCell variant={variant} state={state} />}</For>
            </>
          )}
        </For>
      </div>
    </div>
  )
}

export const VariantsLight = () => <VariantMatrix theme="light" variants={panelVariants} />
VariantsLight.storyName = 'Sparkline and coverage target - light'

export const VariantsDark = () => <VariantMatrix theme="dark" variants={panelVariants} />
VariantsDark.storyName = 'Sparkline and coverage target - dark'

// A bridge with unknown amounts through every state the panel has. An unknown
// value is a property of the DATA: none of loading, empty, error or stale may
// stand in for it, and it may not stand in for any of them.
export const UnknownCascadeLight = () => <VariantMatrix theme="light" variants={unknownCascadeVariants} />
UnknownCascadeLight.storyName = 'Unknown cascade stage - light'

export const UnknownCascadeDark = () => <VariantMatrix theme="dark" variants={unknownCascadeVariants} />
UnknownCascadeDark.storyName = 'Unknown cascade stage - dark'

const resolvedCaptionVariant: PanelVariant = {
  label: 'Outward reinsurance',
  panel: { ...storyPanel('donut'), title: 'Outward reinsurance by reinsurer', caption: 'Expense breakdown by reinsurer.' },
  frame: {
    ...chartFrame,
    rows: [
      ['root/north', 'Reinsurer A', '2026-04-01T00:00:00Z', 'Actual', 25],
      ['root/south', 'Reinsurer B', '2026-04-01T00:00:00Z', 'Actual', 15],
    ],
    caption: 'The breakdown totals $40. The parent expense total is $100.',
  },
}

function ResolvedCaption({ theme }: { theme: 'light' | 'dark' }) {
  return (
    <div class="lens-root lens-story-matrix" data-theme={theme}>
      <VariantCell variant={resolvedCaptionVariant} state="data" />
    </div>
  )
}

export const ResolvedCaptionLight = () => <ResolvedCaption theme="light" />
ResolvedCaptionLight.storyName = 'Resolved chart caption - light'

export const ResolvedCaptionDark = () => <ResolvedCaption theme="dark" />
ResolvedCaptionDark.storyName = 'Resolved chart caption - dark'
