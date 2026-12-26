import { onCleanup, onMount, type JSX } from 'solid-js'
import fixture from '../fixtures/explore.json'
import { parseDocument, type FieldFormat, type Level, type Node, type Perspective } from './contract'
import { DashboardPanels } from './DashboardPanels'
import { DrillOverlay } from './explore/DrillOverlay'
import type { DrillTarget } from './explore/model'
import { DashboardRuntimeProvider, DocumentProvider, navigationToURL, useDrill } from './runtime'
import './styles.css'

const dashboardDocument = parseDocument(fixture)
const branchKey = 'profitability/operating-margin'

function OpenBranch() {
  const { drillInto } = useDrill()
  onMount(() => drillInto(branchKey, 'margin'))
  return null
}

function Walkthrough(props: { startAtBranch?: boolean; children: JSX.Element }) {
  return (
    <div class="lens-root lens-explore-story">
      <aside class="lens-story-guide">{props.children}</aside>
      <DocumentProvider initialDocument={dashboardDocument}>
        <DashboardRuntimeProvider locale="en">
          {() => (
            <>
              {props.startAtBranch && <OpenBranch />}
              <DashboardPanels />
            </>
          )}
        </DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

export const FullDrillFlow = () => (
  <Walkthrough>
    Select <strong>Operating margin</strong>, choose <strong>Composition</strong>, then move through
    <strong> Services</strong> and <strong>Sales</strong>. Use the path rail to jump back to any level.
  </Walkthrough>
)
FullDrillFlow.storyName = 'Full drill flow - three levels'

export const PerspectiveSwitching = () => (
  <Walkthrough startAtBranch>
    The perspective set belongs to the active <strong>Operating margin</strong> segment. Compare Composition,
    Trend, Bridge, and Evidence without leaving the panel.
  </Walkthrough>
)
PerspectiveSwitching.storyName = 'Perspective switching on a segment'

/**
 * Clicks a button by accessible name once the panel has mounted, so a story can
 * present a transient surface (the drill overlay, an expanded panel) as a
 * stable screenshot.
 */
function ClickOnMount(props: { labels: Array<string> }) {
  onMount(() => {
    let cancelled = false
    let attempts = 0
    const press = (index: number) => {
      if (cancelled || index >= props.labels.length) return
      const button = window.document.querySelector<HTMLButtonElement>(`button[aria-label="${props.labels[index]}"]`)
      if (!button) {
        if (attempts++ < 60) window.requestAnimationFrame(() => press(index))
        return
      }
      attempts = 0
      button.click()
      window.requestAnimationFrame(() => press(index + 1))
    }
    window.requestAnimationFrame(() => press(0))
    onCleanup(() => { cancelled = true })
  })
  return null
}

function OverlayStory(props: { theme: 'light' | 'dark'; labels: Array<string> }): JSX.Element {
  return (
    <div class="lens-root" data-theme={props.theme}>
      <DocumentProvider initialDocument={dashboardDocument}>
        <DashboardRuntimeProvider locale="en">
          {() => (
            <>
              <DashboardPanels />
              <ClickOnMount labels={props.labels} />
            </>
          )}
        </DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

export const DrillOverlayLight = () => <OverlayStory theme="light" labels={['Show breakdown']} />
DrillOverlayLight.storyName = 'Drill overlay - light'

export const DrillOverlayDark = () => <OverlayStory theme="dark" labels={['Show breakdown']} />
DrillOverlayDark.storyName = 'Drill overlay - dark'

export const DrillOverlayInExpandedPanel = () => (
  <OverlayStory theme="light" labels={['Expand panel', 'Show breakdown']} />
)
DrillOverlayInExpandedPanel.storyName = 'Drill overlay inside an expanded panel'

/**
 * The worst case for the header trail: the deepest path inside a third-width
 * card whose header also carries a total badge. The header keeps the back
 * button and the current level (or, when even that cannot stay readable,
 * only the back button); the full path lives in the overlay.
 */
const deepPath = [
  'profitability',
  'profitability/operating-margin',
  'profitability/operating-margin/composition',
  'profitability/operating-margin/composition/transactions',
]

const narrowDocument = {
  ...dashboardDocument,
  panels: dashboardDocument.panels.map((panel) => ({ ...panel, total: 1_840_000 })),
  layout: { rows: [{ panels: dashboardDocument.layout.rows[0]!.panels.map((item) => ({ ...item, span: 3 })) }] },
}

function narrowDocumentWithSpan(span: number) {
  return {
    ...narrowDocument,
    layout: { rows: [{ panels: narrowDocument.layout.rows[0]!.panels.map((item) => ({ ...item, span })) }] },
  }
}

function AtDeepestLevel(props: { theme: 'light' | 'dark'; labels?: Array<string>; span?: number }): JSX.Element {
  window.history.replaceState(null, '', navigationToURL(
    { panelId: narrowDocument.panels[0]!.id, path: deepPath, perspectiveId: 'profitability/operating-margin/composition' },
    new URL(window.location.href),
  ))
  return (
    <div class="lens-root" data-theme={props.theme}>
      <DocumentProvider initialDocument={narrowDocumentWithSpan(props.span ?? 3)}>
        <DashboardRuntimeProvider locale="en">
          {() => (
            <>
              <DashboardPanels />
              {(props.labels ?? []).length > 0 && <ClickOnMount labels={props.labels ?? []} />}
            </>
          )}
        </DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

export const NarrowDeepTrailLight = () => <AtDeepestLevel theme="light" />
NarrowDeepTrailLight.storyName = 'Narrow card, deepest path - light'

export const NarrowDeepTrailDark = () => <AtDeepestLevel theme="dark" />
NarrowDeepTrailDark.storyName = 'Narrow card, deepest path - dark'

/**
 * Narrower still: the header can no longer hold a readable level name, so it
 * steps aside and leaves the back button and the breakdown affordance rather
 * than a one-letter stump.
 */
export const NarrowestTrail = () => <AtDeepestLevel theme="light" span={2} />
NarrowestTrail.storyName = 'Header too narrow for a level name'

/**
 * A fork in the drill path: the level owns no data of its own, so the panel
 * asks for a view instead of keeping the parent level's numbers on screen
 * under the child's title.
 */
function AtFork(props: { theme: 'light' | 'dark' }): JSX.Element {
  window.history.replaceState(null, '', navigationToURL(
    {
      panelId: dashboardDocument.panels[0]!.id,
      path: ['profitability', 'profitability/operating-margin'],
    },
    new URL(window.location.href),
  ))
  return (
    <div class="lens-root" data-theme={props.theme}>
      <DocumentProvider initialDocument={dashboardDocument}>
        <DashboardRuntimeProvider locale="en">{() => <DashboardPanels />}</DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

export const AwaitingPerspectiveLight = () => <AtFork theme="light" />
AwaitingPerspectiveLight.storyName = 'Level fork awaits a view - light'

export const AwaitingPerspectiveDark = () => <AtFork theme="dark" />
AwaitingPerspectiveDark.storyName = 'Level fork awaits a view - dark'

/**
 * A table as the last level of a chart perspective: the source records behind
 * the selected slice, with their own columns and the row action, reached
 * through the same path as the chart levels above it.
 */
const tableLevelKey = 'profitability/operating-margin/composition/transactions'
const tableLevelPath = [
  'profitability',
  'profitability/operating-margin',
  'profitability/operating-margin/composition',
  tableLevelKey,
]

const tableLevelDocument = parseDocument({
  ...fixture,
  drill: {
    ...fixture.drill,
    edges: {
      ...fixture.drill.edges,
      [tableLevelKey]: {
        ...fixture.drill.edges[tableLevelKey as keyof typeof fixture.drill.edges],
        label: 'Source transactions',
        view: 'table',
        table: {
          columns: [
            { field: 'label', label: 'Transaction', cell: { kind: 'plain' } },
            { field: 'value', label: 'Amount', align: 'right', total: true, cell: { kind: 'plain' } },
          ],
          format: { value: { kind: 'money', currency: 'USD', minorUnits: false, precision: 0 } },
          actions: fixture.panels[0]!.actions,
        },
      },
    },
  },
})

function AtTableLevel(props: { theme: 'light' | 'dark' }): JSX.Element {
  window.history.replaceState(null, '', navigationToURL(
    { panelId: tableLevelDocument.panels[0]!.id, path: tableLevelPath, perspectiveId: 'profitability/operating-margin/composition' },
    new URL(window.location.href),
  ))
  return (
    <div class="lens-root" data-theme={props.theme}>
      <DocumentProvider initialDocument={tableLevelDocument}>
        <DashboardRuntimeProvider locale="en">{() => <DashboardPanels />}</DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

export const TableLevelLight = () => <AtTableLevel theme="light" />
TableLevelLight.storyName = 'Table as the last level - light'

export const TableLevelDark = () => <AtTableLevel theme="dark" />
TableLevelDark.storyName = 'Table as the last level - dark'

/**
 * The contextual card as it stands when a chart segment is clicked: the
 * statistics header (color swatch, value, share of the total), the promoted
 * expansion, the quiet copy control, the perspective pills, and the caret that
 * ties it back to the mark. Rendered directly with a fixed anchor so the whole
 * segment surface is a stable screenshot without steering a canvas click.
 */
const segmentPerspective = (id: string, label: string): Perspective => ({
  id,
  explorerId: 'profitability',
  branchKey: 'profitability/operating-margin',
  key: id,
  label,
  semantics: 'partition',
  root: 'profitability/operating-margin',
})

const segmentTarget: DrillTarget = {
  node: { key: 'profitability/services', path: ['profitability', 'profitability/services'], label: 'Services' } as Node,
  label: 'Services',
  value: 1_284_000,
  share: 0.698,
  total: 1_840_000,
  target: {} as Level,
  expandsToFork: false,
  breakdown: [],
  perspectives: [
    segmentPerspective('composition', 'Composition'),
    segmentPerspective('trend', 'Trend'),
  ],
}

const segmentValueFormat: FieldFormat = { kind: 'money', currency: 'USD', minorUnits: false, precision: 0, symbol: '$' }

function SegmentOverlay(props: { theme: 'light' | 'dark'; target?: DrillTarget }): JSX.Element {
  return (
    <div class="lens-root" data-theme={props.theme} style={{ 'min-height': '100vh' }}>
      <DocumentProvider initialDocument={dashboardDocument}>
        <DashboardRuntimeProvider locale="en">
          {() => (
            <DrillOverlay
              accentColor="#7c3aed"
              anchor={{ x: 420, y: 360 }}
              dark={props.theme === 'dark'}
              onClose={() => {}}
              onDrillChild={() => {}}
              onDrillInto={() => {}}
              onPerspective={() => {}}
              target={props.target ?? segmentTarget}
              theme={props.theme}
              valueFormat={segmentValueFormat}
            />
          )}
        </DashboardRuntimeProvider>
      </DocumentProvider>
    </div>
  )
}

export const SegmentOverlayLight = () => <SegmentOverlay theme="light" />
SegmentOverlayLight.storyName = 'Segment overlay statistics - light'

export const SegmentOverlayDark = () => <SegmentOverlay theme="dark" />
SegmentOverlayDark.storyName = 'Segment overlay statistics - dark'

export const KeyboardWalkthrough = () => (
  <Walkthrough>
    Press <strong>Tab</strong> to reach a segment, use <strong>arrow keys</strong> between siblings, and press
    <strong> Enter</strong> or <strong>Space</strong> to explore. Press <strong>Escape</strong> to go back.
  </Walkthrough>
)
KeyboardWalkthrough.storyName = 'Keyboard walkthrough'

/** A segment that is one record: the eye is the only way on. */
const recordTarget: DrillTarget = { ...segmentTarget, target: undefined, perspectives: [], leafHref: '/records/1' }

export const RecordOverlayLight = () => <SegmentOverlay target={recordTarget} theme="light" />
RecordOverlayLight.storyName = 'Record overlay - light'

/** The eye beside the expansion, which keeps the lead. */
export const RecordOverlayExpandableDark = () => <SegmentOverlay target={{ ...segmentTarget, leafHref: '/records/1' }} theme="dark" />
RecordOverlayExpandableDark.storyName = 'Record overlay with an expansion - dark'
