import { expectChartsReady, expectFontsReady } from '@iota-uz/sdk/testing'
import { expect, test, type Page } from '@playwright/test'

// Every state a component has to stay tidy in: long and short names, huge and
// tiny figures, one row and many. Captured in both widths and both themes.
const componentStateStories = [
  ['component-states--tables', 0],
  ['component-states--stats', 0],
  ['component-states--charts', 6],
  ['component-states--tabs', 3],
  ['component-states--titled-tabs', 1],
] as const

const storyIds = [
  ...componentStateStories.map(([storyId]) => storyId as string),
  'dashboard-polish--count-and-kpis',
  'layout-fit--tab-actions',
  'layout-fit--metric-min-height',
  'scoped-filters--light',
  'scoped-filters--dark',
  'scoped-filters--conflict-light',
  'scoped-filters--conflict-dark',
  'scoped-filters--report-periods-light',
  'scoped-filters--report-periods-dark',
  'scoped-filters--local-filters-open-light',
  'scoped-filters--local-filters-open-dark',

  'reusable-reports--light',
  'reusable-reports--dark',
  'reusable-reports--update-available-light',
  'reusable-reports--update-available-dark',
  'reusable-reports--incompatible-light',
  'reusable-reports--incompatible-dark',
  'reusable-reports--reopened-incompatible-light',
  'reusable-reports--reopened-incompatible-dark',
  'report-card--embedded-light',
  'report-card--embedded-dark',
  'report-card--flat-light',
  'report-card--flat-dark',
  'report-card--standalone-light',
  'report-card--standalone-dark',
  'report-card--compatibility-light',
  'report-card--compatibility-dark',
  'report-card--menu-open-light',
  'report-card--menu-open-dark',
  'report-card--card-retry-light',
  'report-card--card-retry-dark',
  'report-card--progressive-light',
  'report-card--progressive-dark',
  'report-picker--light',
  'report-picker--dark',
  'report-picker--selected-light',
  'report-picker--selected-dark',
  'report-picker--preview-light',
  'report-picker--preview-dark',
  'report-picker--loading-light',
  'report-picker--loading-dark',
  'report-picker--ai-closed-light',
  'report-picker--ai-open-light',
  'report-picker--ai-open-dark',
  'report-picker--ai-working-light',
  'report-picker--ai-working-dark',
  'report-picker--ai-created-light',
  'report-picker--ai-created-dark',
  'report-picker--ai-failed-light',
  'report-picker--ai-failed-dark',
  'report-picker--empty-light',
  'report-picker--empty-dark',
  'report-picker--no-matches-light',
  'report-picker--no-matches-dark',
  'report-picker--load-failed-light',
  'report-picker--load-failed-dark',
  'report-picker--add-failed-light',
  'report-picker--add-failed-dark',
  'report-picker--destination-light',
  'report-picker--destination-dark',
  'report-picker--in-draft-light',
  'report-picker--in-draft-dark',
  'dashboard-edit--view-light',
  'dashboard-edit--view-dark',
  'dashboard-edit--edit-light',
  'dashboard-edit--edit-dark',
  'dashboard-edit--edit-draft-light',
  'dashboard-edit--edit-draft-dark',
  'dashboard-edit--dirty-light',
  'dashboard-edit--dirty-dark',
  'dashboard-edit--conflict-light',
  'dashboard-edit--conflict-dark',
  'dashboard-edit--empty-light',
  'dashboard-edit--empty-dark',
  'dashboard-edit--empty-editing-light',
  'dashboard-edit--empty-editing-dark',
  'dashboard-edit--host-chrome-light',
  'dashboard-edit--host-chrome-dark',
  'dashboard-edit--host-chrome-more-open-light',
  'dashboard-edit--host-chrome-more-open-dark',
  'report-editor--existing-light',
  'report-editor--existing-dark',
  'report-editor--new-empty-light',
  'report-editor--new-empty-dark',
  'report-editor--dirty-light',
  'report-editor--dirty-dark',
  'report-editor--save-failed-light',
  'report-editor--save-failed-dark',
  'report-editor--conflict-light',
  'report-editor--conflict-dark',
  'report-editor--leave-guard-light',
  'report-editor--leave-guard-dark',
  'report-editor--configure-card-light',
  'report-editor--configure-card-dark',
  'report-editor--shared-edit-impact-light',
  'report-editor--shared-edit-impact-dark',
  'report-editor--proposal-light',
  'report-editor--proposal-dark',
  'report-editor--proposal-stale-light',
  'report-editor--proposal-stale-dark',
  'report-editor--walkthrough-light',
  'report-editor--walkthrough-dark',
  'report-editor--proposal-preparing-light',
  'report-editor--proposal-preparing-dark',
  'report-editor--proposal-preparing-stale-light',
  'report-editor--proposal-preparing-stale-dark',
  'report-definition-editor--context-light',
  'report-definition-editor--context-dark',
  'report-definition-editor--standalone-light',
  'report-definition-editor--standalone-dark',
  'report-definition-editor--preview-unsaved-light',
  'report-definition-editor--preview-unsaved-dark',
  'report-definition-editor--conflict-light',
  'report-definition-editor--conflict-dark',
  'report-definition-editor--walkthrough-light',
  'choropleth-map--dense-region-labels',
  'choropleth-map--state-matrix',
  'comparison-interactions--previous-period',
  'distributions--histogram',
  'distributions--box-plot',
  'distributions--heatmap',
  'chart-adapter--bar-and-horizontal-bar-dark',
  'chart-adapter--bar-and-horizontal-bar-light',
  'chart-adapter--controlled-selection',
  'chart-adapter--line-and-area-dark',
  'chart-adapter--line-and-area-light',
  'chart-adapter--pie-and-donut-dark',
  'chart-adapter--pie-and-donut-light',
  'chart-adapter--radial-dark',
  'chart-adapter--radial-light',
  'chart-adapter--radial-micro-slice',
  'chart-adapter--radial-narrow',
  'chart-adapter--radial-three-rings',
  'dashboard-header--header-dark',
  'dashboard-header--header-light',
  'dashboard-header--header-narrow',
  'dashboard-header--header-read-only',
  'dashboard-header--header-with-subtitle',
  'drawer-host--closed-dark',
  'drawer-host--closed-light',
  'drawer-host--error',
  'drawer-host--loading',
  'drawer-host--long-document-scrolls',
  'drawer-host--open-dark',
  'drawer-host--open-light',
  'drawer-host--open-over-expanded-panel',
  'drawer-host--open-wide',
  'drawer-host--open-wide-focus-canvas',
  'explore-focus--canvas-at-root',
  'explore-focus--drilled--dark',
  'explore-focus--drilled--light',
  'explore-focus--half-width-host-at-rest',
  'explore-focus--half-width-host-expands-while-exploring',
  'explore-focus--lens-switched-to-trend',
  'explore-focus--narrow-container-collapses-context',
  'explore--drill-overlay--dark',
  'theme-auto--auto-follows-a-dark-application',
  'theme-auto--auto-follows-a-light-application',
  'explore--table-as-the-last-level--light',
  'explore--table-as-the-last-level--dark',
  'explore--level-fork-awaits-a-view--dark',
  'explore--level-fork-awaits-a-view--light',
  'explore--drill-overlay--light',
  'explore--drill-overlay-inside-an-expanded-panel',
  'explore--full-drill-flow--three-levels',
  'explore--header-too-narrow-for-a-level-name',
  'explore--keyboard-walkthrough',
  'investigation--deep-path--level-card--light',
  'investigation--deep-path--level-card--dark',
  'investigation--save-form--light',
  'investigation--save-form--dark',
  'investigation--save-failed--light',
  'investigation--save-failed--dark',
  'investigation--published-adding-failed--light',
  'investigation--published-adding-failed--dark',
  'investigation--save-unsupported--light',
  'investigation--save-unsupported--dark',
  'investigation--expired-snapshot--light',
  'investigation--expired-snapshot--dark',
  'investigation--dashboard-to-records-and-back',
  'investigation--save-form--narrow',
  'explore--narrow-card-deepest-path--dark',
  'explore--narrow-card-deepest-path--light',
  'explore--perspective-switching-on-a-segment',
  'explore--record-overlay--light',
  'explore--record-overlay-with-an-expansion--dark',
  'explore--segment-overlay-statistics--dark',
  'explore--segment-overlay-statistics--light',
  'filter-controls--calendar-dark',
  'filter-controls--calendar-light',
  'filter-controls--calendar-locales',
  'filter-controls--calendar-month-panel',
  'filter-controls--calendar-range-pending',
  'filter-controls--comparison-custom-interval',
  'filter-controls--comparison-menu-open',
  'filter-controls--dashboard-filter-chips',
  'filter-controls--dashboard-filter-chips-open',
  'filter-controls--dashboard-filter-preset-applied',
  'filter-controls--dashboard-filter-dark',
  'filter-controls--dashboard-filter-light',
  'filter-controls--dashboard-facet-active',
  'filter-controls--facet-options-open',
  'filter-controls--filters-menu-open',
  'filter-controls--granularity-segmented',
  'filter-controls--granularity-segmented-dark',
  'filter-controls--popover-open-dark',
  'filter-controls--popover-open-light',
  'filter-controls--refetch-error',
  'formula--formula-states--dark',
  'formula--formula-states--light',
  'formula--formula-reader-aids--dark',
  'formula--formula-reader-aids--light',
  'metric-composition--full',
  'metric-composition--full-dark',
  'metric-composition--narrow',
  'metric-composition--quality-chips',
  'metric-composition--relationship-variants',
  'mobile-tiles--phone-board',
  'panel-failure--failure-reasons--dark',
  'panel-failure--failure-reasons--light',
  'panel-matrix--all-kinds-and-states--dark',
  'panel-matrix--all-kinds-and-states--light',
  'panel-matrix--resolved-chart-caption--dark',
  'panel-matrix--resolved-chart-caption--light',
  'panel-matrix--sparkline-and-coverage-target--dark',
  'panel-matrix--sparkline-and-coverage-target--light',
  'panel-matrix--unknown-cascade-stage--dark',
  'panel-matrix--unknown-cascade-stage--light',
  'panels-v2--cascade-final-stage',
  'panels-v2--cascade-semantic-tone',
  'panels-v2--cascade-stages-navigate',
  'panels-v2--cascade-unknown-stage',
  'panels-v2--cascade-unknown-stage-navigates',
  'panels-v2--export-idle',
  'panels-v2--panel-info-tip-dark',
  'panels-v2--panel-info-tip-light',
  'panels-v2--export-pending',
  'panels-v2--export-snapshot-retry',
  'panels-v2--table-columns',
  'panels-v2--table-empty-page',
  'panels-v2--table-pagination-and-leaf-actions',
  'panels-v2--waterfall-checkpoint-total',
  'panels-v2--waterfall-closing-total',
  'panels-v2--waterfall-columns-navigate',
  'panels-v2--waterfall-mixed-label-heights',
  'panels-v2--waterfall-semantic-tone',
  'panels-v2--waterfall-split-callout',
  'panels-v2--waterfall-unknown-stage',
  'panels-v2--waterfall-unknown-stage-navigates',
  'print-report--composed-report',
  'progressive-panels--sibling-ready-loading-and-error',
  'temporal-overlays--category-axis-overlays',
  'temporal-overlays--comparison-ghost',
  'temporal-overlays--crowded-panel-header',
  'temporal-overlays--forecast-confidence',
  'temporal-overlays--incomplete-period',
  'temporal-overlays--moving-average',
  'temporal-overlays--overlay-switched-off',
  'temporal-overlays--overlay-vocabulary',
  'temporal-overlays--reference-lines',
  'temporal-overlays--regression',
  'temporal-overlays--time-annotations',
  'sharing--panel-image-formats',
  'sharing--slice-link',
  'table-fit--drawer1280',
  'table-fit--full-width',
  'table-fit--half-width-panel',
  'table-fit--phone390',
  'table-readability--narrow',
  'table-readability--wide',
  'table-column-actions--rest-light',
  'table-column-actions--rest-dark',
  'table-column-actions--cell-formula-light',
  'table-column-actions--cell-formula-dark',
  'table-column-actions--header-formula',
  'parity--clickable-panels',
  'parity--chart-readability-states',
  'parity--compact-table-cells',
  'parity--coverage-composite',
  'parity--coverage-split',
  'parity--dashboard-loading-skeleton-dark',
  'parity--dashboard-loading-skeleton-light',
  'parity--drill-pill-affordances',
  'parity--donut-collapsed-tail',
  'parity--expanded-panel-dark',
  'parity--expanded-panel-light',
  'parity--icon-set-dark',
  'parity--icon-set-light',
  'parity--gauge',
  'parity--hidden-stack-collapsed',
  'parity--legend-all-series-hidden',
  'parity--legend-controls-and-search',
  'parity--legend-hidden-series',
  'parity--legend-solo-state',
  'parity--line-with-series-legend',
  'parity--logarithmic-horizontal-bar',
  'parity--stacked-composition-with-a-line',
  'parity--stat-beside-a-tall-table',
  'parity--metric-group',
  'parity--metric-group-info',
  'parity--metric-group-loading',
  'parity--metric-group-responsive',
  'parity--metric-group-sparkline',
  'parity--panel-header-pressure',
  'parity--panel-header-four-up-pressure',
  'parity--panel-skeletons-dark',
  'parity--panel-skeletons-light',
  'parity--opt-in-data-labels',
  'parity--pie-with-legend-right--light',
  'parity--pie-with-legend-right--dark',
  'parity--pie-with-tall-legend',
  'parity--tab-group',
  'parity--tabbed-legend-state',
] as const

const staticStories = [
  // One horizontal-bar canvas per board; the level card and the save drawer open
  // through the story's own clicks and are awaited below before the capture.
  ['investigation--deep-path--level-card--light', 1, 40],
  ['investigation--deep-path--level-card--dark', 1, 40],
  ['investigation--save-form--light', 1, 40],
  ['investigation--save-form--dark', 1, 40],
  ['investigation--save-failed--light', 1, 40],
  ['investigation--save-failed--dark', 1, 40],
  ['investigation--published-adding-failed--light', 1, 40],
  ['investigation--published-adding-failed--dark', 1, 40],
  ['investigation--save-unsupported--light', 1, 40],
  ['investigation--save-unsupported--dark', 1, 40],
  ['investigation--expired-snapshot--light', 0, 40],
  ['investigation--expired-snapshot--dark', 0, 40],
  ['investigation--dashboard-to-records-and-back', 1, 40],
  ['scoped-filters--light', 0, 0],
  ['scoped-filters--dark', 0, 0],
  ['scoped-filters--conflict-light', 0, 0],
  ['scoped-filters--conflict-dark', 0, 0],
  ['scoped-filters--report-periods-light', 0, 0],
  ['scoped-filters--report-periods-dark', 0, 0],
  ['scoped-filters--local-filters-open-light', 0, 0],
  ['scoped-filters--local-filters-open-dark', 0, 0],

  ['reusable-reports--light', 0, 0],
  ['reusable-reports--dark', 0, 0],
  ['reusable-reports--update-available-light', 0, 0],
  ['reusable-reports--update-available-dark', 0, 0],
  ['reusable-reports--incompatible-light', 0, 0],
  ['reusable-reports--incompatible-dark', 0, 0],
  ['reusable-reports--reopened-incompatible-light', 0, 0],
  ['reusable-reports--reopened-incompatible-dark', 0, 0],
  // One bar chart per card, plus the table's right-aligned figures, whose glyph
  // antialiasing is bistable run to run (≤28px) with identical geometry.
  ['report-card--embedded-light', 1, 40],
  ['report-card--embedded-dark', 1, 40],
  ['report-card--flat-light', 1, 40],
  ['report-card--flat-dark', 1, 40],
  ['report-card--standalone-light', 1, 40],
  ['report-card--standalone-dark', 1, 40],
  ['report-card--compatibility-light', 1, 40],
  ['report-card--compatibility-dark', 1, 40],
  ['report-card--menu-open-light', 1, 40],
  ['report-card--menu-open-dark', 1, 40],
  ['report-card--card-retry-light', 1, 40],
  ['report-card--card-retry-dark', 1, 40],
  ['report-card--progressive-light', 0, 0],
  ['report-card--progressive-dark', 0, 0],
  // Rounded button corners in the picker and editor alternate between two stable
  // rasters a few pixels apart; geometry is asserted by the interaction tests.
  ['report-picker--light', 0, 16],
  ['report-picker--dark', 0, 16],
  ['report-picker--selected-light', 0, 16],
  ['report-picker--selected-dark', 0, 16],
  ['report-picker--preview-light', 0, 16],
  ['report-picker--preview-dark', 0, 16],
  ['report-picker--loading-light', 0, 16],
  ['report-picker--loading-dark', 0, 16],
  ['report-picker--ai-closed-light', 0, 16],
  ['report-picker--ai-open-light', 0, 16],
  ['report-picker--ai-open-dark', 0, 16],
  ['report-picker--ai-working-light', 0, 16],
  ['report-picker--ai-working-dark', 0, 16],
  ['report-picker--ai-created-light', 0, 16],
  ['report-picker--ai-created-dark', 0, 16],
  ['report-picker--ai-failed-light', 0, 16],
  ['report-picker--ai-failed-dark', 0, 16],
  ['report-picker--empty-light', 0, 16],
  ['report-picker--empty-dark', 0, 16],
  ['report-picker--no-matches-light', 0, 16],
  ['report-picker--no-matches-dark', 0, 16],
  ['report-picker--load-failed-light', 0, 16],
  ['report-picker--load-failed-dark', 0, 16],
  ['report-picker--add-failed-light', 0, 16],
  ['report-picker--add-failed-dark', 0, 16],
  ['report-picker--destination-light', 0, 16],
  ['report-picker--destination-dark', 0, 16],
  ['report-picker--in-draft-light', 0, 16],
  ['report-picker--in-draft-dark', 0, 16],
  // The report-card board edited in place: its one bar chart and right-aligned
  // table figures antialias like report-card's, and the edit bar's rounded
  // buttons like the editor's.
  ['dashboard-edit--view-light', 1, 40],
  ['dashboard-edit--view-dark', 1, 40],
  ['dashboard-edit--edit-light', 1, 40],
  ['dashboard-edit--edit-dark', 1, 40],
  ['dashboard-edit--edit-draft-light', 1, 40],
  ['dashboard-edit--edit-draft-dark', 1, 40],
  ['dashboard-edit--dirty-light', 1, 40],
  ['dashboard-edit--dirty-dark', 1, 40],
  ['dashboard-edit--conflict-light', 1, 40],
  ['dashboard-edit--conflict-dark', 1, 40],
  ['dashboard-edit--empty-light', 0, 40],
  ['dashboard-edit--empty-dark', 0, 40],
  ['dashboard-edit--empty-editing-light', 0, 40],
  ['dashboard-edit--empty-editing-dark', 0, 40],
  ['dashboard-edit--host-chrome-light', 0, 40],
  ['dashboard-edit--host-chrome-dark', 0, 40],
  ['dashboard-edit--host-chrome-more-open-light', 0, 40],
  ['dashboard-edit--host-chrome-more-open-dark', 0, 40],
  ['report-editor--existing-light', 0, 16],
  ['report-editor--existing-dark', 0, 16],
  ['report-editor--new-empty-light', 0, 16],
  ['report-editor--new-empty-dark', 0, 16],
  ['report-editor--dirty-light', 0, 16],
  ['report-editor--dirty-dark', 0, 16],
  ['report-editor--save-failed-light', 0, 16],
  ['report-editor--save-failed-dark', 0, 16],
  ['report-editor--conflict-light', 0, 16],
  ['report-editor--conflict-dark', 0, 16],
  ['report-editor--leave-guard-light', 0, 16],
  ['report-editor--leave-guard-dark', 0, 16],
  ['report-editor--configure-card-light', 0, 16],
  ['report-editor--configure-card-dark', 0, 16],
  ['report-editor--shared-edit-impact-light', 0, 16],
  ['report-editor--shared-edit-impact-dark', 0, 16],
  ['report-editor--proposal-light', 0, 16],
  ['report-editor--proposal-dark', 0, 16],
  ['report-editor--proposal-stale-light', 0, 16],
  ['report-editor--proposal-stale-dark', 0, 16],
  ['report-editor--walkthrough-light', 0, 16],
  ['report-editor--walkthrough-dark', 0, 16],
  ['report-editor--proposal-preparing-light', 0, 16],
  ['report-editor--proposal-preparing-dark', 0, 16],
  ['report-editor--proposal-preparing-stale-light', 0, 16],
  ['report-editor--proposal-preparing-stale-dark', 0, 16],
  ['report-definition-editor--context-light', 0, 16],
  ['report-definition-editor--context-dark', 0, 16],
  ['report-definition-editor--standalone-light', 0, 16],
  ['report-definition-editor--standalone-dark', 0, 16],
  ['report-definition-editor--preview-unsaved-light', 0, 16],
  ['report-definition-editor--preview-unsaved-dark', 0, 16],
  ['report-definition-editor--conflict-light', 0, 16],
  ['report-definition-editor--conflict-dark', 0, 16],
  ['report-definition-editor--walkthrough-light', 0, 16],
  ['choropleth-map--dense-region-labels', 1, 10],
  // ECharts map labels can vary by a couple of antialiased edge pixels even
  // when the rendered regions, values, and geometry are identical.
  ['choropleth-map--state-matrix', 2, 10],
  // One chart-edge antialiasing pixel is bistable after the comparison shell
  // adds its prior-period series; the comparison geometry and values remain exact.
  ['comparison-interactions--previous-period', 1, 1],
  // ECharts renders these distribution canvases with stable geometry but
  // slightly different antialiasing along dense outlines and labels.
  ['distributions--histogram', 1, 900],
  ['distributions--box-plot', 1, 4_000],
  ['distributions--heatmap', 3, 2_000],
  ['chart-adapter--bar-and-horizontal-bar-dark', 2],
  ['chart-adapter--bar-and-horizontal-bar-light', 2],
  // Donut center labels have the same stable Chromium text-raster variance as
  // the exploration canvases; interaction state and geometry remain exact.
  ['chart-adapter--controlled-selection', 1, 300],
  ['chart-adapter--line-and-area-dark', 2],
  ['chart-adapter--line-and-area-light', 2],
  ['chart-adapter--pie-and-donut-dark', 2],
  ['chart-adapter--pie-and-donut-light', 2],
  ['chart-adapter--radial-dark', 2],
  ['chart-adapter--radial-light', 2],
  ['chart-adapter--radial-micro-slice', 2],
  ['chart-adapter--radial-narrow', 1],
  ['chart-adapter--radial-three-rings', 2],
  ['drawer-host--closed-dark', 0],
  ['drawer-host--closed-light', 0],
  ['drawer-host--error', 0],
  ['drawer-host--loading', 0],
  ['drawer-host--long-document-scrolls', 0, 10],
  ['drawer-host--open-dark', 0],
  ['drawer-host--open-light', 0, 10],
  ['drawer-host--open-over-expanded-panel', 0],
  ['drawer-host--open-wide', 0, 10],
  // A donut host renders one ECharts canvas; the card-corner raster is bistable
  // across a few antialiased pixels like the other focus stories (#932).
  ['drawer-host--open-wide-focus-canvas', 1, 50],
  // The focus card's rounded corner alternates between two stable rasters
  // differing by a few antialiased pixels (iota-uz/iota-sdk#932).
  ['explore-focus--canvas-at-root', 1, 50],
  ['explore-focus--drilled--dark', 1, 50],
  ['explore-focus--drilled--light', 1, 50],
  // Two side-by-side donut center labels can each use the alternate Chromium
  // glyph raster; the surrounding chart geometry remains pixel-identical.
  ['explore-focus--half-width-host-at-rest', 2, 750],
  ['explore-focus--half-width-host-expands-while-exploring', 2, 50],
  ['explore-focus--lens-switched-to-trend', 1, 50],
  ['explore-focus--narrow-container-collapses-context', 1, 50],
  // The root has one category, so the compact value replaces its canvas while
  // the overlay's dense text retains a local raster tolerance.
  ['explore--drill-overlay--dark', 0, 1_500],
  ['explore--level-fork-awaits-a-view--dark', 0],
  ['explore--level-fork-awaits-a-view--light', 0],
  // Chromium's light-theme subpixel text raster in the floating overlay is
  // bistable; the geometry and content stay identical.
  ['explore--drill-overlay--light', 0, 800],
  ['explore--drill-overlay-inside-an-expanded-panel', 0],
  ['explore--header-too-narrow-for-a-level-name', 1],
  // The focused donut's center label is subject to Chromium text raster
  // variation while its keyboard state and geometry remain identical.
  ['explore--keyboard-walkthrough', 0, 300],
  ['explore--narrow-card-deepest-path--dark', 1],
  ['explore--narrow-card-deepest-path--light', 1],
  ['explore--table-as-the-last-level--dark', 0],
  ['explore--table-as-the-last-level--light', 0],
  ['theme-auto--auto-follows-a-dark-application', 6],
  ['theme-auto--auto-follows-a-light-application', 6],
  ['explore--record-overlay--light', 0],
  ['explore--record-overlay-with-an-expansion--dark', 0],
  ['explore--segment-overlay-statistics--dark', 0],
  ['explore--segment-overlay-statistics--light', 0],
  ['dashboard-header--header-dark', 0],
  ['dashboard-header--header-light', 0],
  ['dashboard-header--header-narrow', 0],
  ['dashboard-header--header-read-only', 0],
  ['dashboard-header--header-with-subtitle', 0],
  ['filter-controls--calendar-dark', 0],
  ['filter-controls--calendar-light', 0],
  ['filter-controls--calendar-locales', 0],
  ['filter-controls--calendar-month-panel', 0],
  // Reviewed Linux diff: one anti-aliased date-field corner pixel; the session allows two.
  ['filter-controls--comparison-custom-interval', 0, 2],
  ['filter-controls--comparison-menu-open', 0],
  ['filter-controls--dashboard-filter-chips', 0],
  ['filter-controls--dashboard-filter-chips-open', 0],
  ['filter-controls--dashboard-filter-preset-applied', 0],
  ['filter-controls--dashboard-filter-dark', 0],
  ['filter-controls--dashboard-filter-light', 0],
  ['filter-controls--dashboard-facet-active', 0],
  ['filter-controls--facet-options-open', 0, 1],
  ['filter-controls--filters-menu-open', 0],
  ['filter-controls--granularity-segmented', 0],
  ['filter-controls--granularity-segmented-dark', 0],
  // The period trigger's focus ring alternates between two stable rasters
  // differing by ~25 antialiased pixels at its corners (iota-uz/iota-sdk#932).
  ['filter-controls--popover-open-dark', 0, 50],
  // The calendar's dense light-theme glyph raster differs across otherwise
  // identical Chromium captures; keep this tolerance local to that surface.
  ['filter-controls--popover-open-light', 0, 50],
  // Hover focus + KaTeX font raster: keep a small local tolerance.
  ['formula--formula-states--dark', 0, 50],
  ['formula--formula-states--light', 0, 50],
  ['formula--formula-reader-aids--dark', 0, 50],
  ['formula--formula-reader-aids--light', 0, 50],
  ['metric-composition--full-dark', 0],
  ['metric-composition--narrow', 0],
  ['metric-composition--quality-chips', 0],
  ['metric-composition--relationship-variants', 0],
  // A phone-width board: two-up tiles with folded toolbars, a legend folded to a few rows, names above the bars.
  ['mobile-tiles--phone-board', 2],
  // What a panel says once the server names the kind of failure. Card-edge
  // antialiasing alternates between two stable rasters here the same way it
  // does across the matrices below (#932).
  ['panel-failure--failure-reasons--dark', 0, 50],
  ['panel-failure--failure-reasons--light', 0, 50],
  ['panel-matrix--all-kinds-and-states--dark', 0],
  ['panel-matrix--all-kinds-and-states--light', 0],
  ['panel-matrix--resolved-chart-caption--dark', 0],
  ['panel-matrix--resolved-chart-caption--light', 0],
  // Card-edge antialiasing alternates between two stable rasters (#932).
  ['panel-matrix--sparkline-and-coverage-target--dark', 0, 50],
  ['panel-matrix--sparkline-and-coverage-target--light', 0, 50],
  // A bridge with amounts nobody has, in both projections and every panel
  // state. Card-edge antialiasing alternates the same way the variant matrix
  // beside it does (#932).
  ['panel-matrix--unknown-cascade-stage--dark', 0, 50],
  ['panel-matrix--unknown-cascade-stage--light', 0, 50],
  ['panels-v2--cascade-final-stage', 0],
  ['panels-v2--cascade-semantic-tone', 0],
  ['panels-v2--cascade-stages-navigate', 0],
  ['panels-v2--cascade-unknown-stage', 0],
  // The same list once its stages open something: the badge on an actionable
  // stage carries the arrow, the one on an inert stage stays a status.
  ['panels-v2--cascade-unknown-stage-navigates', 0],
  ['panels-v2--export-idle', 0],
  ['panels-v2--panel-info-tip-dark', 0],
  ['panels-v2--panel-info-tip-light', 0],
  ['panels-v2--export-pending', 0],
  // The retry button's rounded focus-ring corners alternate across five edge
  // pixels on Darwin Chromium; keep that tolerance local to this state.
  ['panels-v2--export-snapshot-retry', 0, 10],
  ['panels-v2--table-columns', 0],
  ['panels-v2--table-empty-page', 0],
  ['panels-v2--table-pagination-and-leaf-actions', 0],
  ['panels-v2--waterfall-checkpoint-total', 0],
  ['panels-v2--waterfall-closing-total', 0],
  ['panels-v2--waterfall-columns-navigate', 0],
  ['panels-v2--waterfall-mixed-label-heights', 0],
  ['panels-v2--waterfall-semantic-tone', 0],
  ['panels-v2--waterfall-split-callout', 0],
  // The gap column: a dashed rule on the last known running total, not a
  // deduction to the axis, and one closing column rather than a twin.
  ['panels-v2--waterfall-unknown-stage', 0],
  // The gap column that opens something, beside the gap column that does not:
  // the arrow in the badge is the whole distinction at rest, and a bar that is
  // a dashed hairline leaves the badge as the only thing to aim at.
  ['panels-v2--waterfall-unknown-stage-navigates', 0],
  ['progressive-panels--sibling-ready-loading-and-error', 0],
  // A category axis: the shape /analytics/trends draws, and the one where a
  // single-category band needs a bar's sense of the band's edges.
  ['temporal-overlays--category-axis-overlays', 1],
  ['temporal-overlays--comparison-ghost', 1],
  ['temporal-overlays--crowded-panel-header', 1],
  ['temporal-overlays--forecast-confidence', 1],
  ['temporal-overlays--incomplete-period', 1],
  ['temporal-overlays--moving-average', 1],
  // Every overlay treatment on one plot, with the legend that names them.
  ['temporal-overlays--overlay-vocabulary', 1],
  // The same panel with one mark switched off from that legend.
  ['temporal-overlays--overlay-switched-off', 1],
  ['temporal-overlays--reference-lines', 1],
  ['temporal-overlays--regression', 1],
  ['temporal-overlays--time-annotations', 1],
  // Two Linux CI runs produced the same six anti-aliasing pixels at the
  // rounded menu corners, with unchanged menu geometry/content. Keep the
  // allowance local so layout and missing-item changes still fail.
  ['sharing--panel-image-formats', 0, 6],
  ['sharing--slice-link', 0],
  ['table-fit--drawer1280', 0],
  ['table-fit--full-width', 0],
  ['table-fit--half-width-panel', 0],
  ['table-fit--phone390', 0],
  ['table-readability--narrow', 0],
  ['table-readability--wide', 0],
  // A per-row ƒ, a secondary icon link and a pinned total above a collapsed
  // group; the formula stories open the real popover bound to one row.
  ['table-column-actions--rest-light', 0],
  ['table-column-actions--rest-dark', 0],
  ['table-column-actions--cell-formula-light', 0],
  ['table-column-actions--cell-formula-dark', 0],
  ['table-column-actions--header-formula', 0],
  ['print-report--composed-report', 2],
  ['parity--clickable-panels', 0],
  ['parity--chart-readability-states', 2],
  ['parity--compact-table-cells', 0],
  ['parity--coverage-composite', 0],
  ['parity--dashboard-loading-skeleton-dark', 0],
  ['parity--dashboard-loading-skeleton-light', 0],
  ['parity--drill-pill-affordances', 0],
  ['parity--donut-collapsed-tail', 1],
  ['parity--expanded-panel-dark', 1],
  ['parity--expanded-panel-light', 1],
  ['parity--icon-set-dark', 0],
  ['parity--icon-set-light', 0],
  ['parity--gauge', 0],
  ['parity--hidden-stack-collapsed', 1],
  ['parity--legend-all-series-hidden', 1],
  ['parity--legend-controls-and-search', 1],
  ['parity--legend-hidden-series', 1],
  ['parity--legend-solo-state', 1, 10],
  ['parity--line-with-series-legend', 1, 10],
  // ECharts' logarithmic axis labels and bar edges can land on adjacent
  // subpixels in the Linux browser image even when the chart geometry and
  // values are unchanged. Keep the tolerance local to this canvas story.
  ['parity--logarithmic-horizontal-bar', 1, 4_000],
  ['parity--stacked-composition-with-a-line', 1],
  ['parity--stat-beside-a-tall-table', 0],
  ['parity--metric-group', 0],
  ['parity--metric-group-info', 0],
  ['parity--metric-group-sparkline', 0],
  ['parity--panel-header-pressure', 1],
  ['parity--panel-header-four-up-pressure', 0],
  ['parity--panel-skeletons-dark', 0],
  ['parity--panel-skeletons-light', 0],
  ['parity--opt-in-data-labels', 2, 10],
  ['parity--pie-with-legend-right--light', 1],
  ['parity--pie-with-legend-right--dark', 1],
  // A legend long enough to reach the top of its column — the arrangement the
  // total badge kept colliding with and the two-entry stories never produced.
  ['parity--pie-with-tall-legend', 1],
  ['parity--tab-group', 0],
  ['parity--tabbed-legend-state', 1, 25],
] as const

async function waitForCharts(page: Page): Promise<void> {
  await expectChartsReady(page.locator('[_echarts_instance_]'), { allowEmpty: true })
}

async function openStory(page: Page, storyId: string, canvasCount: number): Promise<void> {
  await page.emulateMedia({ reducedMotion: 'reduce' })
  const query = new URLSearchParams({ story: storyId, mode: 'preview', 'lens-vr': '1' })
  await page.goto(`/?${query.toString()}`, { waitUntil: 'domcontentloaded' })
  // An expanded panel portals a second .lens-root (its dialog host) to body.
  await expect(page.locator('.lens-root').first()).toBeVisible()
  await expect(page.locator('canvas')).toHaveCount(canvasCount)
  await waitForCharts(page)
  await expectFontsReady(page)
  await page.evaluate(async () => {
    await new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
  })
  await expect(page.locator('html')).toHaveAttribute('data-lens-vr', 'true')
}

/**
 * `pointer: 'keep'` leaves the mouse where the test put it — for the stories
 * whose subject *is* a hover state (an affordance revealed on hover, a chart
 * tooltip). Everywhere else the pointer is incidental and must be parked.
 */
async function screenshot(page: Page, name: string, { pointer = 'park', maxDiffPixels }: { pointer?: 'park' | 'keep', maxDiffPixels?: number } = {}): Promise<void> {
  // Baseline files ship inside the Go module zip, which rejects paths with
  // characters like the middle dot Ladle inherits from story names.
  expect(name).toMatch(/^[A-Za-z0-9._-]+$/)
  // Playwright leaves the pointer wherever it last clicked, so whatever sits
  // under that spot is captured in its hover state and becomes part of the
  // reference. Then any layout change that moves a control by a few pixels
  // lands the pointer on a different element and fails a story that did not
  // actually change. Park the pointer off the content before every capture.
  if (pointer === 'park') await page.mouse.move(0, 0)
  await expectFontsReady(page)
  await page.evaluate(async () => {
    await new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
  })
  // Fonts and container layout can cause a final ResizeObserver pass after the
  // initial story wait. Re-check the finished-backed marker after those frames
  // so the capture cannot race that resize.
  await waitForCharts(page)
  await expect(page).toHaveScreenshot(`${name}.png`, { fullPage: true, maxDiffPixels })
}

test('VR manifest covers every Ladle story', async ({ request }) => {
  const response = await request.get('/meta.json')
  expect(response.ok()).toBe(true)
  const metadata: unknown = await response.json()
  if (
    typeof metadata !== 'object'
    || metadata === null
    || !('stories' in metadata)
    || typeof metadata.stories !== 'object'
    || metadata.stories === null
    || Array.isArray(metadata.stories)
  ) {
    throw new Error('Ladle meta.json does not contain a stories object')
  }
  const discovered = Object.keys(metadata.stories).sort()

  expect(discovered).toEqual([...storyIds].sort())
  const covered = new Set<string>([
    ...staticStories.map(([storyId]) => storyId),
    ...keyframeCovered,
    ...measuredStories,
    ...componentStateStories.map(([storyId]) => storyId as string),
    'parity--metric-group-responsive',
    'dashboard-polish--count-and-kpis',
    // Measured rather than captured: what these hold is geometry and hit targets.
    'layout-fit--tab-actions',
    'layout-fit--metric-min-height',
    // Captured at 390px by the save-form reach test.
    'investigation--save-form--narrow',
  ])

  expect(storyIds.filter((storyId) => !covered.has(storyId))).toEqual([])
})

for (const width of [1366, 390]) {
  for (const theme of ['light', 'dark']) {
    test(`dashboard polish at ${width}px in ${theme}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 })
      await page.addInitScript((dark) => {
        if (dark) document.addEventListener('readystatechange', () => document.documentElement.classList.add('dark'), { once: true })
      }, theme === 'dark')
      await openStory(page, 'dashboard-polish--count-and-kpis', 1)
      await expect(page.locator('.lens-root').first()).toHaveAttribute('data-theme', theme)
      const subtitle = page.locator('.lens-dashboard-subtitle')
      await expect(subtitle).toBeVisible()
      expect(await subtitle.evaluate((node) => getComputedStyle(node, '::before').content)).toBe('none')
      const strips = page.locator('.lens-metric-row-columns')
      await expect(strips).toHaveCount(2)
      for (let index = 0; index < 2; index += 1) {
        const grid = strips.nth(index)
        const columns = await grid.evaluate((node) => getComputedStyle(node).gridTemplateColumns.split(' ').map(Number.parseFloat))
        expect(columns).toHaveLength(width === 390 ? 1 : 5 + index)
        expect(Math.max(...columns) - Math.min(...columns)).toBeLessThan(1)
        expect(await grid.locator('.lens-stat-metric-value').evaluateAll((nodes) => nodes.every((node) => {
          const range = document.createRange()
          range.selectNodeContents(node)
          return node.scrollWidth <= node.clientWidth + 1 && range.getBoundingClientRect().right <= node.getBoundingClientRect().right + 1
        }))).toBe(true)
      }
      await screenshot(page, `dashboard-polish-${width}-${theme}`)

      await openStory(page, 'choropleth-map--dense-region-labels', 1)
      await expect(page.locator('.lens-root').first()).toHaveAttribute('data-theme', theme)
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width)
      // The small city polygon sits inside its surrounding region in this fixture.
      await page.locator('canvas').hover({ position: { x: width === 390 ? 258 : 315, y: 152 } })
      await expect(page.locator('.lens-echarts-tooltip')).toContainText('город Ташкент')
      await screenshot(page, `dense-map-${width}-${theme}`, { pointer: 'keep', maxDiffPixels: 10 })
    })
  }
}

for (const [storyId, canvasCount] of componentStateStories) {
  for (const width of [1366, 390]) {
    for (const theme of ['light', 'dark']) {
      test(`${storyId} at ${width}px in ${theme}`, async ({ page }) => {
        await page.setViewportSize({ width, height: 844 })
        await page.addInitScript((dark) => {
          if (dark) document.addEventListener('readystatechange', () => document.documentElement.classList.add('dark'), { once: true })
        }, theme === 'dark')
        await openStory(page, storyId, canvasCount)
        await expect(page.locator('.lens-root').first()).toHaveAttribute('data-theme', theme)
        // Whatever the data, only a table's own frame may scroll sideways.
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
        await screenshot(page, `${storyId}-${width}-${theme}`, { maxDiffPixels: 40 })
      })
    }
  }
}

for (const width of [1440, 1024, 960, 800, 700, 390]) {
  test(`tabs stay clickable beside the panel controls at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 1000 })
    await openStory(page, 'layout-fit--tab-actions', 2)
    const cards = page.locator('.lens-tab-group-card')
    await expect(cards).toHaveCount(2)
    for (const card of await cards.all()) {
      const tabs = card.getByRole('tab')
      // Forwards then back, so every tab is clicked beside every panel's controls.
      for (const index of [...Array(await tabs.count()).keys(), 0]) {
        // A real click: Playwright refuses one that another element would take.
        await tabs.nth(index).click({ timeout: 5_000 })
        await expect(tabs.nth(index)).toHaveAttribute('aria-selected', 'true')
        const header = card.locator('.lens-panel-header')
        await expect(header.locator('.lens-panel-export-button')).toBeVisible()
        await expect.poll(() => card.evaluate((node) => {
          const controls = [...node.querySelectorAll('.lens-panel-header button, .lens-panel-total')].map((item) => item.getBoundingClientRect())
          // A switch wider than its room scrolls, so only the part it shows counts.
          const taken = [...node.querySelectorAll('[role="tablist"], .lens-panel-group-header h3, .lens-panel-group-header h2')].map((item) => item.getBoundingClientRect())
          return controls.filter((a) => taken.some((b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom)).length
        })).toBe(0)
        // The controls' room must not come out of the card's own name.
        await expect.poll(() => card.evaluate((node) => {
          const title = node.querySelector('.lens-panel-group-header h3, .lens-panel-group-header h2')!.getBoundingClientRect()
          const strip = node.querySelector('[role="tablist"]')!.getBoundingClientRect()
          return {
            readable: title.width >= 80 && title.height < 50,
            apart: title.right <= strip.left || title.bottom <= strip.top,
            contained: node.scrollWidth <= node.clientWidth,
          }
        })).toEqual({ readable: true, apart: true, contained: true })
      }
      await card.locator('.lens-panel-export-button').click({ timeout: 5_000 })
      await expect(page.getByRole('menu')).toBeVisible()
      await page.keyboard.press('Escape')
    }
  })
}

for (const [width, columns] of [[1440, 6], [1024, 2], [390, 1]] as const) {
  test(`a KPI cell keeps the host's minimum height in ${columns} columns`, async ({ page }) => {
    await page.setViewportSize({ width, height: 1000 })
    await openStory(page, 'layout-fit--metric-min-height', 0)
    const cells = page.locator('.lens-metric-cell')
    await expect(cells).toHaveCount(6)
    const boxes = await cells.evaluateAll((nodes) => nodes.map((node) => node.getBoundingClientRect().toJSON() as DOMRect))
    expect(new Set(boxes.map((box) => Math.round(box.x))).size).toBe(columns)
    for (const box of boxes) expect(box.height).toBeGreaterThanOrEqual(168)
    // The content still fills its card.
    expect(await cells.evaluateAll((nodes) => nodes.every((node) => (
      Math.abs(node.querySelector('.lens-stat-metric')!.getBoundingClientRect().width - node.getBoundingClientRect().width) < 1
    )))).toBe(true)
    // The four parts still stand together at the top of the card.
    const gap = await cells.first().evaluate((node) => (
      node.querySelector('.lens-stat-metric-main')!.getBoundingClientRect().top - node.querySelector('.lens-stat-metric-label')!.getBoundingClientRect().bottom
    ))
    expect(gap).toBeLessThan(8)
  })
}

// What is left of a panel's header shares the group's title line with the
// switch, and must never lie over a tab or the title.
for (const width of [1366, 1100, 760, 390]) {
  test(`tab groups keep the title, the panel header and the switch apart at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 844 })
    for (const [storyId, canvasCount] of [['component-states--titled-tabs', 1], ['component-states--tabs', 3]] as const) {
      await openStory(page, storyId, canvasCount)
      const groups = page.locator('.lens-tab-group-card')
      for (let group = 0; group < await groups.count(); group++) {
        const tabs = groups.nth(group).getByRole('tab')
        for (let tab = await tabs.count() - 1; tab >= 0; tab--) {
          await tabs.nth(tab).click({ timeout: 2000 })
          await expect(tabs.nth(tab)).toHaveAttribute('aria-selected', 'true')
          expect(await groups.nth(group).evaluate((card) => {
            const box = (node: Element) => node.getBoundingClientRect()
            const all = [...card.querySelectorAll('.lens-panel-group-header > .lens-panel-title, .lens-tabstrip, .lens-panel-header-bare > .lens-panel-heading > *, .lens-panel-header-bare > .lens-panel-actions > *')]
            const hasSize = (node: Element) => box(node).width > 0 && box(node).height > 0
            const squeezed = all.filter((node) => !hasSize(node)).map((node) => `${node.className} has no size`)
            const shown = all.filter(hasSize)
            return squeezed.concat(shown.flatMap((a, i) => shown.slice(i + 1).filter((b) => {
              const [p, q] = [box(a), box(b)]
              return p.left < q.right - 1 && q.left < p.right - 1 && p.top < q.bottom - 1 && q.top < p.bottom - 1
            }).map((b) => `${a.className} × ${b.className}`)))
          })).toEqual([])
        }
      }
    }
  })
}

// The formula is typeset after the panel opens and makes it taller. Until the
// next frame moves the panel, a click on the ƒ must still land on the ƒ.
test('a formula panel above its trigger grows away from it', async ({ page }) => {
  await openStory(page, 'table-column-actions--cell-formula-light', 0)
  await expect(page.locator('.lens-formula[data-state="ready"]')).toHaveCount(1)
  const trigger = page.locator('.lens-formula-button[aria-expanded="true"]')
  const bottom = await trigger.evaluate((node) => node.getBoundingClientRect().bottom)
  // Put the ƒ on the viewport's last line, so the panel can only open above.
  await page.evaluate((offset) => { document.body.style.paddingTop = `${offset}px` }, 600)
  await page.setViewportSize({ width: 1280, height: Math.ceil(bottom + 600 + 8) })
  const bubble = page.locator('.lens-formula-bubble')
  await expect(bubble).toHaveAttribute('data-side', 'above')
  expect(await bubble.evaluate((node) => {
    const button = document.querySelector('.lens-formula-button[aria-expanded="true"]')!
    const extra = document.createElement('div')
    extra.style.cssText = 'height: 60px; flex: none'
    node.append(extra)
    // Read in the same task: no observer has had a chance to reposition it.
    const covered = node.getBoundingClientRect().bottom > button.getBoundingClientRect().top
    extra.remove()
    return covered
  })).toBe(false)
})

test('dashboard subtitle punctuation follows its visible neighbors across a wrap', async ({ page }) => {
  await page.setViewportSize({ width: 1366, height: 844 })
  await openStory(page, 'dashboard-header--header-with-subtitle', 0)
  const subtitle = page.locator('.lens-dashboard-subtitle')
  await expect(subtitle).toHaveAttribute('data-separated', '')
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(subtitle).not.toHaveAttribute('data-separated', '')
})

for (const [storyId, canvasCount, maxDiffPixels] of staticStories) {
  test(storyId, async ({ page }) => {
    await openStory(page, storyId, canvasCount)
    if (storyId === 'filter-controls--facet-options-open' || storyId === 'filter-controls--filters-menu-open') {
      await expect(page.locator('.lens-filter-menu-popover .lens-facet-search')).toBeFocused()
    }
    if (storyId === 'filter-controls--comparison-menu-open') {
      await expect.poll(async () => {
        const [trigger, popover] = await Promise.all([
          page.locator('.lens-compare-trigger').boundingBox(),
          page.locator('.lens-compare-popover').boundingBox(),
        ])
        return trigger && popover ? Math.round(popover.x - trigger.x) : undefined
      }).toBe(0)
    }
    // The AI stories reach their state through timers; capture only once it is on screen.
    if (storyId.startsWith('report-picker--ai-')) {
      const section = page.getByTestId('report-picker-generate')
      if (storyId.includes('working')) await expect(section).toContainText('Building the report…')
      if (storyId.includes('created')) await expect(section).toContainText('Press Add to put it on the dashboard')
      if (storyId.includes('failed')) await expect(section.getByRole('alert')).toBeVisible()
      if (storyId.includes('open')) await expect(section.getByRole('textbox')).toHaveValue(/Policies sold per region/)
    }
    if (storyId.startsWith('formula--formula-reader-aids')) {
      // The ƒ opens on a timer once its trigger mounts; wait for the real
      // popover with the note and its variables, and for both formulas to typeset.
      await expect(page.getByTestId('lens-formula-note')).toBeVisible()
      await expect(page.locator('.lens-formula-bubble .lens-formula-variable-list')).toBeVisible()
      await expect(page.locator('.lens-formula[data-state="ready"]')).toHaveCount(2)
    }
    if (storyId.startsWith('formula--formula-states')) {
      // KaTeX loads lazily and the hover card focuses its variable on a timer;
      // the loading and invalid-LaTeX cards are meant to stay unready.
      await expect(page.locator('.lens-formula[data-state="ready"]').first()).toBeVisible()
      await expect(page.locator('[data-var="N"]:focus')).toHaveCount(1)
      // The variable's tip is fixed to the viewport; capture only once it sits
      // under the symbol as laid out now (in KaTeX's own faces), not where the
      // symbol was when focus arrived.
      await expect.poll(async () => page.evaluate(() => {
        const symbol = document.querySelector('[data-var="N"]:focus')?.getBoundingClientRect()
        const tip = document.querySelector('.lens-formula-tip')?.getBoundingClientRect()
        if (!symbol || !tip) return undefined
        return Math.round(Math.abs((tip.left + tip.width / 2) - (symbol.left + symbol.width / 2)) * 10) / 10
      })).toBeLessThanOrEqual(0.5)
    }
    if (storyId.startsWith('table-column-actions--cell-formula') || storyId === 'table-column-actions--header-formula') {
      // The story pins the ƒ once it mounts; KaTeX typesets lazily.
      await expect(page.locator('.lens-formula[data-state="ready"]')).toHaveCount(1)
      await expect(page.locator('.lens-formula-variable-list')).toBeVisible()
      if (storyId === 'table-column-actions--header-formula') await expect(page.getByTestId('lens-formula-per-row')).toBeVisible()
      else await expect(page.getByTestId('lens-formula-value')).toBeVisible()
    }
    if (storyId.startsWith('filter-controls--dashboard-filter-chips')) {
      // The chip kit loads lazily; the open story clicks its chip once it mounts.
      await expect(page.locator('.lens-period-chips [data-fb-chip-wrapper]')).toBeVisible()
      if (storyId.endsWith('-open')) await expect(page.getByRole('dialog', { name: 'Edit Period' })).toBeVisible()
    }
    if (storyId.startsWith('investigation--')) await investigationSettled(page, storyId)
    await screenshot(page, storyId, { maxDiffPixels })
  })
}

for (const [width, expectedColumns] of [
  [1101, 4],
  [1100, 2],
  [641, 2],
  [640, 1],
] as const) {
  test(`parity--metric-group-responsive-${width}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 1000 })
    await openStory(page, 'parity--metric-group-responsive', 0)
    const metrics = page.locator('.lens-metric-row-columns > *')
    await expect(metrics).toHaveCount(4)
    const templateColumns = await page.locator('.lens-metric-row-columns').evaluate((element) => (
      getComputedStyle(element).gridTemplateColumns.split(/\s+/).filter(Boolean)
    ))
    expect(templateColumns).toHaveLength(expectedColumns)
    const boxes = await metrics.evaluateAll((elements) => elements.map((element) => {
      const { left, top, width: elementWidth } = element.getBoundingClientRect()
      return { left, top, width: elementWidth }
    }))
    expect(new Set(boxes.map(({ left }) => Math.round(left))).size).toBe(expectedColumns)
    expect(new Set(boxes.map(({ top }) => Math.round(top))).size).toBe(4 / expectedColumns)
    expect(Math.max(...boxes.map(({ width: elementWidth }) => elementWidth))
      - Math.min(...boxes.map(({ width: elementWidth }) => elementWidth))).toBeLessThanOrEqual(1)
    await screenshot(page, `parity--metric-group-responsive-${width}`)
  })
}

const keyframeCovered = [
  'explore--full-drill-flow--three-levels',
  'filter-controls--calendar-range-pending',
  'filter-controls--refetch-error',
  'explore--header-too-narrow-for-a-level-name',
  'explore--perspective-switching-on-a-segment',
  'metric-composition--full',
  'parity--clickable-panels',
  'parity--coverage-split',
  'parity--pie-with-legend-right--light',
] as const

/**
 * Stories whose contract is a measurement rather than a raster.
 *
 * A placeholder is a gradient sweeping under an animation; a screenshot of one
 * is a picture of whichever frame the capture froze, and the defect it has to
 * catch is not a colour but a box that was zero pixels wide. Measuring the box
 * says that directly, and says it the same way on every platform.
 */
const measuredStories = ['parity--metric-group-loading'] as const

/** The cells of the KPI strip, and the placeholder each one is showing. */
async function loadingMetricBoxes(page: Page) {
  return page.locator('.lens-stat-metric[aria-busy="true"]').evaluateAll((elements) => elements.map((element) => {
    const box = element.querySelector('.lens-stat-metric-value-shimmer')?.getBoundingClientRect()
    const neighbour = element
      .querySelector('.lens-stat-metric-main > .lens-stat-sparkline, .lens-stat-metric-main > .lens-stat-drill-mark')
      ?.getBoundingClientRect()
    const cell = element.getBoundingClientRect()
    return {
      cellWidth: cell.width,
      cellHeight: cell.height,
      shimmer: box ? { width: box.width, height: box.height, right: box.right } : null,
      neighbourLeft: neighbour?.left ?? null,
      text: (element.querySelector('.lens-stat-metric-value')?.textContent ?? '').trim(),
    }
  }))
}

/** The table's scroll box: how much room it has, how much its columns want, and whether the trailing spacer is drawn. */
async function tableFit(page: Page) {
  return page.getByTestId('table-fit').locator('.lens-table-scroll-frame > div').first().evaluate((scroller) => ({
    client: scroller.clientWidth,
    scroll: scroller.scrollWidth,
    spacer: scroller.querySelector('.lens-table-scroll-spacer') !== null,
    row: Math.min(...[...scroller.querySelectorAll('tbody tr')].map((row) => row.getBoundingClientRect().height)),
  }))
}

// A table narrows and wraps its text to the room it is given. It scrolls
// sideways only when its columns cannot narrow any further, and the trailing
// spacer that clears the sticky column never causes that overflow itself.
for (const [storyId, width, scrolls] of [
  ['table-fit--drawer1280', 1280, false],
  ['table-fit--full-width', 1280, false],
  ['table-fit--half-width-panel', 1280, true],
  ['table-fit--phone390', 390, true],
] as const) {
  test(`${storyId} ${scrolls ? 'scrolls only because its columns cannot narrow further' : 'fits without scrolling'}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    await openStory(page, storyId, 0)
    await expect(page.getByTestId('table-fit').locator('tfoot')).toBeVisible()
    const fit = await tableFit(page)
    if (scrolls) {
      expect(fit.scroll).toBeGreaterThan(fit.client + 1)
      expect(fit.spacer).toBe(true)
    } else {
      expect(fit.scroll).toBeLessThanOrEqual(fit.client + 1)
      expect(fit.spacer).toBe(false)
    }
  })
}

test('the wide drawer shows every column, the action included, at 1280px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 })
  await openStory(page, 'table-fit--drawer1280', 0)
  const table = page.getByTestId('table-fit')
  const frame = await table.locator('.lens-table-scroll-frame').boundingBox()
  const action = await table.locator('tbody .lens-leaf-action').first().boundingBox()
  expect(frame && action && action.x + action.width <= frame.x + frame.width).toBe(true)
  // The eye is a pointer target, and it does not make the row any taller.
  expect(action!.width).toBeGreaterThanOrEqual(32)
  expect((await tableFit(page)).row).toBeLessThanOrEqual(41)
})

test('a loading KPI cell shows a placeholder the size of the figure it stands in for', async ({ page }) => {
  await openStory(page, 'parity--metric-group-loading', 0)
  const cells = await loadingMetricBoxes(page)
  expect(cells).toHaveLength(4)

  for (const { cellWidth, shimmer, neighbourLeft, text } of cells) {
    // The figure slot carries no text while the panel is in flight, so it is a
    // flex item zero pixels wide — a placeholder sized as a percentage of it
    // measured 0 × 28 and painted nothing at all, leaving a KPI strip that read
    // as a row of names over an empty gap for as long as the query ran.
    expect(text).toBe('')
    expect(shimmer?.width ?? 0).toBeGreaterThan(40)
    expect(shimmer?.height ?? 0).toBeGreaterThan(12)
    // It stands in for a figure, not for the card: a slab the width of the cell
    // would read as a loading table rather than as a number on its way.
    expect(shimmer?.width ?? 0).toBeLessThan(cellWidth)
    // …and it keeps out of the drill mark and the sparkline that share its row.
    if (neighbourLeft !== null) expect(shimmer?.right ?? 0).toBeLessThanOrEqual(neighbourLeft)
  }
  // Two of the four cells carry one of those neighbours; without them the
  // collision clause above would pass by never running.
  expect(cells.filter(({ neighbourLeft }) => neighbourLeft !== null).length).toBe(2)
})

test('the loading KPI strip is the height the settled one is', async ({ page }) => {
  // A placeholder that reserves the wrong box moves the whole board when the
  // figures land. Same four metrics, same captions, same spans — only the
  // frames differ — so the cells must measure the same in both stories.
  await openStory(page, 'parity--metric-group-loading', 0)
  const loading = (await loadingMetricBoxes(page)).map(({ cellHeight }) => Math.round(cellHeight))

  await openStory(page, 'parity--metric-group', 0)
  const settled = await page.locator('.lens-stat-metric').evaluateAll((elements) => (
    elements.map((element) => Math.round(element.getBoundingClientRect().height))
  ))

  expect(loading).toHaveLength(4)
  expect(loading).toEqual(settled)
})

test('filter refetch failure keeps stale panels and surfaces the error', async ({ page }) => {
  await openStory(page, 'filter-controls--refetch-error', 0)
  await page.getByRole('button', { name: '2025' }).click()
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Profitability' })).toBeVisible()
  // The calendar icon can flip one antialiased edge pixel on Darwin Chromium;
  // all stale values, the alert, and the retry state remain exact.
  await screenshot(page, 'filter-refetch-error', { maxDiffPixels: 1 })
})

test('a hovered coverage segment grows out of its quieted siblings', async ({ page }) => {
  // A pie sector grows under the pointer because ECharts scales it; a segment
  // bar had only a colour shift, so the two chart families disagreed about what
  // hover means. This measures the growth rather than photographing it: the
  // heights are the contract, and a baseline of them would need re-blessing
  // every time the story's palette moved.
  // CoverageComposite next door has one positive segment and a zero remainder,
  // so Lens draws no track for it — a partition bar needs two parts before
  // there is anything to hover. CoverageSplit is the two-part variant.
  await openStory(page, 'parity--coverage-split', 0)
  const track = page.locator('.lens-coverage-track').first()
  const segment = track.locator('.lens-coverage-track-segment').first()
  const sibling = track.locator('.lens-coverage-track-segment').nth(1)

  // At rest the track is the thin rule the reader scans past.
  await expect(page.locator('.lens-coverage[data-segment-active="true"]')).toHaveCount(0)
  const restingTrack = (await track.boundingBox())?.height ?? 0
  const restingSibling = (await sibling.boundingBox())?.height ?? 0
  expect(restingTrack).toBeGreaterThan(0)

  await segment.hover()
  // The whole card carries the state, which is what lets the legend row light
  // up with the segment and the siblings give up their height.
  await expect(page.locator('.lens-coverage[data-segment-active="true"]').first()).toBeVisible()
  await expect(segment).toHaveAttribute('data-highlighted', 'true')

  await expect.poll(async () => (await track.boundingBox())?.height ?? 0)
    .toBeGreaterThan(restingTrack)
  await expect.poll(async () => (await segment.boundingBox())?.height ?? 0)
    .toBeGreaterThan(restingTrack)
  // The siblings give the growth back, so what the reader sees is one segment
  // rising out of the bar rather than the whole bar getting fatter. They are
  // quieted by exactly the ratio that holds them at their resting thickness —
  // asserting they end up *thinner* than at rest would be asserting a design
  // this deliberately does not have, so the contract is: no thicker than at
  // rest, and thinner than the segment under the pointer.
  await expect.poll(async () => (await sibling.boundingBox())?.height ?? 0)
    .toBeLessThanOrEqual(restingSibling)
  const hovered = (await segment.boundingBox())?.height ?? 0
  expect((await sibling.boundingBox())?.height ?? 0).toBeLessThan(hovered)
})

test('calendar range preview follows the hovered day', async ({ page }) => {
  await openStory(page, 'filter-controls--calendar-range-pending', 0)
  // The anchor is Jul 3; hovering Jul 15 washes the days between them.
  await page.getByRole('gridcell', { name: 'Jul 15, 2026' }).hover()
  await expect(page.locator('[data-state="previewEdge"]')).toBeVisible()
  await screenshot(page, 'filter-calendar-hover-preview', { pointer: 'keep' })
})

test('calendar keyboard focus ring walks the grid', async ({ page }) => {
  await openStory(page, 'filter-controls--calendar-range-pending', 0)
  await page.getByRole('gridcell', { name: 'Jul 3, 2026' }).focus()
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('ArrowDown')
  await expect(page.getByRole('gridcell', { name: 'Jul 11, 2026' })).toBeFocused()
  await screenshot(page, 'filter-calendar-keyboard-focus')
})

test('panel-level actions expose their affordance on hover', async ({ page }) => {
  await openStory(page, 'parity--clickable-panels', 0)
  await page.getByRole('link', { name: /Открыть|Open/ }).first().hover()
  await expect(page.locator('.lens-stat-drill-mark').first()).toBeVisible()
  // A card's two rounded edge corners can each alternate by one antialiased
  // pixel; the hover affordance itself remains pixel-identical.
  await screenshot(page, 'parity-clickable-panels-hover', { pointer: 'keep', maxDiffPixels: 2 })
})

test('a split band names itself when its column is hovered', async ({ page }) => {
  await openStory(page, 'panels-v2--waterfall-split-callout', 0)
  const tip = page.locator('.lens-waterfall-tip')
  // Nothing floats over the plot until asked — the static baseline of this same
  // story is the proof that the split takes none of the reader's attention.
  await expect(tip).toHaveCount(0)
  // The whole column is the target, not the few pixels of the band itself.
  await page.locator('.lens-waterfall-column').filter({ has: page.locator('.lens-waterfall-bar-split') }).hover()
  // A body-level portal, so the card the plot sits in cannot clip it.
  await expect(page.locator('body > .lens-waterfall-tip-overlay-root .lens-waterfall-tip')).toBeVisible()
  await screenshot(page, 'panels-v2-waterfall-split-callout-hover', { pointer: 'keep' })
})

test('chart tooltips escape the card', async ({ page }) => {
  await openStory(page, 'parity--pie-with-legend-right--light', 1)
  // Left edge of the pie: anchored inside the card this tooltip was clipped.
  await page.locator('canvas').hover({ position: { x: 300, y: 240 } })
  // The tooltip is a direct child of body now, so no ancestor can clip it.
  const tooltip = page.locator('body > div').filter({ hasText: 'Заработанная премия' }).last()
  await expect(tooltip).toBeVisible()
  await screenshot(page, 'parity-pie-tooltip', { pointer: 'keep' })
})

test('the full path stays reachable from a narrow header', async ({ page }) => {
  await openStory(page, 'explore--narrow-card-deepest-path--light', 1)
  // The header shows the current level only; clicking it opens the overlay,
  // where the whole path is listed and jumpable.
  await page.getByRole('button', { name: /Transactions/ }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Operating margin' })).toBeVisible()
  await screenshot(page, 'explore-narrow-path-overlay')
})

test('focus canvas source data expands to the audit table', async ({ page }) => {
  await openStory(page, 'explore-focus--drilled--light', 1)
  await page.getByRole('button', { name: /Source policies/ }).click()
  await expect(page.getByRole('cell', { name: 'MTR-20441' })).toBeVisible()
  // Same bistable card-corner raster as the static focus stories (#932).
  await screenshot(page, 'explore-focus-source-expanded', { maxDiffPixels: 50 })
})

test('explore full drill flow keyframes', async ({ page }) => {
  // The one-category root is intentionally compact; chart canvases appear
  // only after the walkthrough enters a multi-category level.
  await openStory(page, 'explore--full-drill-flow--three-levels', 0)
  // Same center-label raster variance as the keyboard walkthrough.
  await screenshot(page, 'explore-full-drill-01-root', { maxDiffPixels: 300 })

  // Every level is entered through the same contextual overlay: the header
  // affordance opens it for the level, a mark opens it for that segment.
  await page.getByRole('button', { name: 'Show breakdown' }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await screenshot(page, 'explore-full-drill-02-overlay', { maxDiffPixels: 300 })

  await page.getByRole('dialog').getByRole('button', { name: /Operating margin/ }).click()
  await page.getByRole('button', { name: 'Show breakdown' }).click()
  await expect(page.getByRole('option', { name: /Composition/ })).toBeVisible()
  await screenshot(page, 'explore-full-drill-03-perspectives', { maxDiffPixels: 300 })

  await page.getByRole('option', { name: /Composition/ }).click()
  await page.getByRole('button', { name: 'Show breakdown' }).click()
  await expect(page.getByRole('dialog').getByRole('button', { name: /Services/ })).toBeVisible()
  // Same bistable card-corner raster as the next drill keyframe (#932).
  await screenshot(page, 'explore-full-drill-04-composition', { maxDiffPixels: 300 })

  await page.getByRole('dialog').getByRole('button', { name: /Services/ }).click()
  await page.getByRole('button', { name: 'Show breakdown' }).click()
  await expect(page.getByRole('dialog').getByRole('button', { name: /Sales/ })).toBeVisible()
  // This keyframe alternates between two stable rasters differing by a few
  // antialiased pixels at the drill panel's corners (iota-uz/iota-sdk#932).
  await screenshot(page, 'explore-full-drill-05-cost-centers', { maxDiffPixels: 300 })

  await page.getByRole('dialog').getByRole('button', { name: /Sales/ }).click()
  await expect(page.getByRole('navigation', { name: /exploration path/ })).toBeVisible()
  await screenshot(page, 'explore-full-drill-06-transactions', { maxDiffPixels: 300 })
})

test('explore perspective switching keyframes', async ({ page }) => {
  // The story opens on the fork, which draws no chart until a view is chosen.
  await openStory(page, 'explore--perspective-switching-on-a-segment', 0)
  await page.getByRole('button', { name: 'Show breakdown' }).click()
  await screenshot(page, 'explore-perspectives-01-choice')

  await page.getByRole('option', { name: /Trend/ }).click()
  await expect(page.locator('[data-explore-view="line"]')).toBeVisible()
  await screenshot(page, 'explore-perspectives-02-trend')

  // Switching enters the perspective's own level; the header's back button is
  // the one-click way to the choice point (the full path lives in the overlay).
  await page.getByRole('button', { name: 'Back' }).click()
  await page.getByRole('button', { name: 'Show breakdown' }).click()
  await page.getByRole('option', { name: /Bridge/ }).click()
  await expect(page.locator('[data-explore-view="cascade"]')).toBeVisible()
  await screenshot(page, 'explore-perspectives-03-bridge')

  await page.getByRole('button', { name: 'Back' }).click()
  await page.getByRole('button', { name: 'Show breakdown' }).click()
  await page.getByRole('option', { name: /Evidence/ }).click()
  await expect(page.locator('[data-explore-view="table"]')).toBeVisible()
  await screenshot(page, 'explore-perspectives-04-evidence')
})

test('nested tabs: keyboard navigation and inner-tab persistence', async ({ page }) => {
  // The relationship connector's ⇄ glyph comes from a fallback font and its
  // raster is bistable run to run (87px observed in CI run 50494692712) with
  // identical geometry; tolerate that glyph only, not layout or focus-ring drift.
  const glyphJitter = 150
  await openStory(page, 'metric-composition--full', 0)

  // The outer tablist starts on "Association"; ArrowRight moves focus to
  // "Composition" without activating it. Enter then mounts its nested
  // Stock/Movement tablist.
  await page.getByRole('tab', { name: 'Association' }).focus()
  await page.keyboard.press('ArrowRight')
  await expect(page.getByRole('tab', { name: 'Composition', selected: false })).toBeFocused()
  await screenshot(page, 'metric-composition-outer-tab-focus-visible', { maxDiffPixels: glyphJitter })
  await page.keyboard.press('Enter')
  await expect(page.getByRole('tab', { name: 'Composition', selected: true })).toBeFocused()

  // Move into the inner tablist and switch it to "Movement". Its own
  // ArrowRight must not activate the inner tab or move the outer tablist's
  // selection; Space activates the newly focused inner tab.
  const innerTabs = page.getByRole('tablist').nth(1)
  await innerTabs.getByRole('tab', { name: 'Stock' }).focus()
  await page.keyboard.press('ArrowRight')
  await expect(innerTabs.getByRole('tab', { name: 'Movement', selected: false })).toBeFocused()
  await expect(page.getByRole('tab', { name: 'Composition', selected: true })).toBeVisible()
  await screenshot(page, 'metric-composition-inner-tab-focus-visible', { maxDiffPixels: glyphJitter })
  await page.keyboard.press('Space')
  await expect(innerTabs.getByRole('tab', { name: 'Movement', selected: true })).toBeFocused()

  // Switching the outer tab away and back preserves the inner selection, and
  // the parent flow's values (rendered above the tabs) never change.
  await page.getByRole('tab', { name: 'Breakdown' }).click()
  await page.getByRole('tab', { name: 'Composition' }).click()
  await expect(page.getByRole('tablist').nth(1).getByRole('tab', { name: 'Movement', selected: true })).toBeVisible()
  await expect(page.getByText(/800,000/).first()).toBeVisible()
  await screenshot(page, 'metric-composition-inner-tab-persisted', { maxDiffPixels: glyphJitter })
})

// Falsely green if clicks are dispatched through JS or scrolling is assigned directly: both bypass hit testing.
test('facet menu receives wheel and pointer input across dimensions', async ({ page }) => {
  await openStory(page, 'filter-controls--filters-menu-open', 0)
  const menu = page.getByRole('dialog', { name: 'Filters', exact: true })
  const options = menu.locator('.lens-facet-options')
  await expect(options.getByRole('checkbox')).toHaveCount(6)
  const before = await options.evaluate((element) => element.scrollTop)
  await options.hover()
  await page.mouse.wheel(0, 250)
  await expect.poll(() => options.evaluate((element) => element.scrollTop)).toBeGreaterThan(before)
  await menu.getByRole('tab', { name: /^Region/ }).click()
  await expect(menu.getByRole('tab', { name: /^Region/ })).toHaveAttribute('aria-selected', 'true')
  await expect(options.getByRole('checkbox')).toHaveCount(6)
  const choice = options.getByRole('checkbox').nth(1)
  await choice.check()
  await expect(choice).toBeChecked()
  await expect(menu.getByRole('button', { name: 'Apply', exact: true })).toBeEnabled()
  await menu.getByRole('button', { name: 'Apply', exact: true }).click()
  await expect(page).toHaveURL(/\/reports\/sales\?.*_f=region%3Aosago/)
})

// Falsely green if only an inline frame is used: this story loads its first page after TablePanel mounts, without hasNext in the response.
test('an asynchronously loaded table can move to the next page', async ({ page }) => {
  await openStory(page, 'panels-v2--table-pagination-and-leaf-actions', 0)
  await expect(page.getByText('Orion Services', { exact: true })).toBeVisible()
  const next = page.getByRole('button', { name: 'Next', exact: true })
  await expect(next).toBeEnabled()
  await next.click()
  await expect(page.getByText('Meridian Works', { exact: true })).toBeVisible()
  await expect(page.getByText('Orion Services', { exact: true })).toHaveCount(0)
  await expect(next).toBeDisabled()
  const previous = page.getByRole('button', { name: 'Previous', exact: true })
  await expect(previous).toBeEnabled()
  await previous.click()
  await expect(page.getByText('Orion Services', { exact: true })).toBeVisible()
})

// False green: inspecting two hand-authored documents instead of the Go-composed fixture, or accepting a save that discards the draft.
test('reusable report drafts preserve placement scope on save failure and cancel', async ({ page }) => {
  await openStory(page, 'reusable-reports--light', 0)
  await expect(page.getByRole('region', { name: 'First six months', exact: true })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Revenue', exact: true })).toBeVisible()
  await expect(page.getByRole('table')).toHaveCount(2)
  const caption = page.getByRole('textbox', { name: 'First placement caption' })
  await caption.fill('June only')
  await expect(page.getByRole('status')).toContainText('Unsaved changes')
  await expect(page.getByRole('region', { name: 'June only', exact: true })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Revenue', exact: true })).toBeVisible()
  await page.getByRole('checkbox', { name: 'Reject next save' }).check()
  await page.getByRole('button', { name: 'Save draft', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Your changes are retained')
  await expect(caption).toHaveValue('June only')
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(caption).toHaveValue('First six months')
  await caption.fill('Saved June')
  await page.getByRole('checkbox', { name: 'Reject next save' }).uncheck()
  await page.getByRole('button', { name: 'Save draft', exact: true }).click()
  await expect(page.getByRole('status')).toContainText('revision 2')
  await expect(page.getByRole('status')).not.toContainText('Unsaved changes')
})

type Box = { x: number; y: number; width: number; height: number }

/** Every card, member panel and KPI cell of the progressive board, keyed by identity. */
async function cardGeometry(page: Page): Promise<Record<string, Box>> {
  return page.evaluate(() => {
    const boxes: Record<string, { x: number; y: number; width: number; height: number }> = {}
    const add = (key: string, element: Element) => {
      const rect = element.getBoundingClientRect()
      boxes[key] = { x: rect.x, y: rect.y + window.scrollY, width: rect.width, height: rect.height }
    }
    document.querySelectorAll('[data-report-placement]').forEach((element) => add(`card:${element.getAttribute('data-report-placement')}`, element))
    document.querySelectorAll('[data-report-placement] [data-panel-id]').forEach((element) => add(`panel:${element.getAttribute('data-panel-id')}`, element))
    document.querySelectorAll('[data-report-placement] .lens-metric-cell').forEach((element, index) => add(`metric:${index}`, element))
    return boxes
  })
}

/** Nothing on the page is wider than the viewport, and no card clips its own text. */
async function expectNoCardOverflow(page: Page): Promise<void> {
  const problems = await page.evaluate(() => {
    const found: string[] = []
    if (document.documentElement.scrollWidth > window.innerWidth + 1) found.push(`page ${document.documentElement.scrollWidth} > ${window.innerWidth}`)
    const text = '[data-report-placement] :is(h3, p, .lens-stat-metric-value, .lens-panel-state, button), .lens-report-menu-list [role="menuitem"]'
    document.querySelectorAll<HTMLElement>(text).forEach((element) => {
      if (element.closest('.lens-table-scroll, .lens-chart-host, .lens-panel-header')) return
      if (element.scrollWidth > element.clientWidth + 1) found.push(`${element.className || element.tagName}: ${element.textContent?.slice(0, 40)}`)
    })
    document.querySelectorAll('.lens-report-menu-list').forEach((menu) => {
      const rect = menu.getBoundingClientRect()
      if (rect.left < 0 || rect.right > window.innerWidth) found.push(`menu ${rect.left}-${rect.right}`)
    })
    return found
  })
  expect(problems).toEqual([])
}

/** Skeleton → ready may only grow a body to its content; position, width and the KPI grid stay put. */
const geometryTolerance = { position: 1, width: 1, height: 1 } as const

for (const [width, height] of [[1440, 900], [1024, 900], [390, 844]] as const) {
  // False green: a skeleton with zero height, or a story already showing figures, would also "not move".
  test(`report-card geometry holds from skeleton to figures at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height })
    await openStory(page, 'report-card--progressive-light', 0)
    const revenue = page.locator('[data-report-placement="revenue"]')
    await expect(revenue.locator('[aria-busy="true"]').first()).toBeVisible()
    await expect(page.locator('.lens-stat-metric-value-shimmer')).toHaveCount(3)
    const before = await cardGeometry(page)
    expect(Object.keys(before).length).toBeGreaterThan(8)
    for (const [key, box] of Object.entries(before)) {
      expect(box.width, key).toBeGreaterThan(0)
      expect(box.height, key).toBeGreaterThan(0)
    }
    await page.evaluate(() => (globalThis as unknown as { __lensCard: { release: () => void } }).__lensCard.release())
    await expect(revenue).toHaveAttribute('data-state', 'ready')
    await expect(page.locator('canvas')).toHaveCount(1)
    await waitForCharts(page)
    const after = await cardGeometry(page)
    expect(Object.keys(after).sort()).toEqual(Object.keys(before).sort())
    const moved = Object.entries(before).flatMap(([key, box]) => {
      const next = after[key]!
      const drift = [
        ['x', next.x - box.x, geometryTolerance.position], ['y', next.y - box.y, geometryTolerance.position],
        ['width', next.width - box.width, geometryTolerance.width], ['height', next.height - box.height, geometryTolerance.height],
      ] as const
      return drift.filter(([, delta, limit]) => Math.abs(delta) > limit).map(([axis, delta]) => `${key} ${axis} ${delta.toFixed(1)}`)
    })
    expect(moved).toEqual([])
    const premium = page.locator('[data-report-placement="revenue"] .lens-metric-cell').nth(2).locator('.lens-stat-metric-value')
    // The whole amount and its currency are on screen, not clipped by the cell.
    await expect(premium).toHaveText('1,234,567,890,123.45 so’m')
    expect(await premium.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true)
    await expectNoCardOverflow(page)

    // Stale on refresh, then a card-local failure and retry.
    await page.evaluate(() => { (globalThis as unknown as { __lensCard: { failTable: boolean } }).__lensCard.failTable = true })
    await page.getByRole('button', { name: /Recompute|Updated/ }).click()
    await expect(page.locator('[data-panel-id="revenue::panel:table"]')).toHaveAttribute('data-stale', 'true')
    await expect(revenue).toHaveAttribute('data-state', 'updating')
    await page.evaluate(() => (globalThis as unknown as { __lensCard: { release: () => void } }).__lensCard.release())
    await expect(revenue).toHaveAttribute('data-state', 'error')
    await expect(page.getByTestId('report-status-revenue')).toContainText('Not updated')
    await page.evaluate(() => { const card = (globalThis as unknown as { __lensCard: { failTable: boolean } }).__lensCard; card.failTable = false })
    await page.getByTestId('report-retry-revenue').click()
    await page.evaluate(() => (globalThis as unknown as { __lensCard: { release: () => void } }).__lensCard.release())
    await expect(revenue).toHaveAttribute('data-state', 'ready')
    const requests = await page.evaluate(() => (globalThis as unknown as { __lensCard: { requests: string[][] } }).__lensCard.requests)
    expect(requests.at(-1)).toEqual(['revenue::panel:table'])
  })

  // False green: a 1600px-only baseline hides a menu or footer pushed off a narrow card.
  test(`report-card responsive states at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height })
    for (const story of ['report-card--embedded-light', 'report-card--menu-open-light'] as const) {
      await openStory(page, story, 1)
      if (story === 'report-card--menu-open-light') await expect(page.getByRole('menu')).toBeVisible()
      await expect(page.locator('[data-report-placement="forbidden"]')).toHaveAttribute('data-state', 'forbidden')
      await expect(page.getByTestId('report-status-revenue')).toBeVisible()
      await expectNoCardOverflow(page)
      await screenshot(page, `${story}-${width}`, { maxDiffPixels: 40 })
    }
  })
}

// False green: a card retry that refetched the board, or a menu that lost focus, would still look settled.
test('report card retries only itself and its menu is keyboard operable', async ({ page }) => {
  await openStory(page, 'report-card--card-retry-light', 1)
  const card = page.locator('[data-report-placement="revenue"]')
  await expect(card).toHaveAttribute('data-state', 'error')
  await expect(card.getByRole('table')).toHaveCount(0)
  await page.getByTestId('report-retry-revenue').click()
  await expect(card.getByRole('table')).toHaveCount(1)
  await expect(card).toHaveAttribute('data-state', 'ready')
  await expect(page.getByTestId('report-status-revenue')).toContainText('Calculated')

  await openStory(page, 'report-card--embedded-light', 1)
  const trigger = page.getByTestId('report-menu-revenue')
  await trigger.focus()
  await page.keyboard.press('Enter')
  const menu = page.getByRole('menu', { name: 'Card actions: Revenue' })
  await expect(menu.getByRole('menuitem').first()).toBeFocused()
  await page.keyboard.press('ArrowDown')
  await expect(menu.getByRole('menuitem', { name: 'Edit report' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(menu).toHaveCount(0)
  await expect(trigger).toBeFocused()
  await trigger.click()
  await page.getByRole('menuitem', { name: 'Configure card' }).click()
  await expect(page.getByTestId('report-card-host-log')).toHaveText('configure revenue')
  await expect(page.locator('[data-report-placement="forbidden"]')).toHaveAttribute('data-state', 'forbidden')
  await expect(page.locator('[data-report-placement="forbidden"]')).not.toContainText('Archived')
})

// False green: a notice that replaced or hid the opened figures would still read as "update offered".
test('reusable report placements offer an update beside the opened figures and explain an incompatible version', async ({ page }) => {
  await openStory(page, 'reusable-reports--update-available-light', 0)
  const first = page.getByRole('region', { name: 'First six months', exact: true })
  const notice = first.getByTestId('report-version-first')
  await expect(notice).toContainText('A newer version of this report is available.')
  await expect(first.getByRole('table')).toHaveCount(1)
  await expect(page.getByRole('region', { name: 'Revenue', exact: true }).getByTestId('report-version-second')).toHaveCount(0)
  await notice.getByRole('button', { name: 'Keep this version' }).focus()
  await page.keyboard.press('Enter')
  await expect(notice).toHaveCount(0)
  await expect(page.getByTestId('version-host-notice')).toHaveText('Kept the opened version of first')
  await expect(first).toBeFocused()
  await expect(first.getByRole('table')).toHaveCount(1)

  await openStory(page, 'reusable-reports--update-available-light', 0)
  await first.getByRole('button', { name: 'Update report' }).click()
  await expect(page.getByTestId('version-host-notice')).toHaveText('Updated first')
  await expect(first.getByTestId('report-version-first')).toHaveCount(0)
  await expect(first).toBeFocused()
  await expect(first.getByRole('table')).toHaveCount(1)

  await openStory(page, 'reusable-reports--incompatible-light', 0)
  await expect(first.getByRole('alert')).toContainText('This report is unavailable')
  await expect(first.getByRole('table')).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'Revenue', exact: true }).getByRole('table')).toHaveCount(1)
  for (const width of [1440, 1024, 390]) {
    await page.setViewportSize({ width, height: 1000 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
})

// False green: a reopen that failed the whole composition, or hid every placement, would not show the current neighbour's figures.
test('a reopened composition renders its current placement and explains the incompatible one', async ({ page }) => {
  await openStory(page, 'reusable-reports--reopened-incompatible-light', 0)
  const first = page.getByRole('region', { name: 'First six months', exact: true })
  const second = page.getByRole('region', { name: 'Revenue', exact: true })
  await expect(first.getByRole('alert')).toContainText('This report is unavailable')
  await expect(first.getByRole('table')).toHaveCount(0)
  await expect(first.getByRole('button')).toHaveCount(0)
  await expect(second.locator('tr').filter({ hasText: 'Online' }).locator('td').last()).toHaveText('14,400')
  for (const width of [1440, 1024, 390]) {
    await page.setViewportSize({ width, height: 1000 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  }
})

// False green: captions alone would miss the previous fixture's figures surviving a context change.
test('scoped filters apply a restored selection at once, keep focus, and retain a rejected default save', async ({ page }) => {
  await openStory(page, 'scoped-filters--light', 0)
  const trigger = page.getByTestId('context-local-revenue')
  const report = trigger.locator('xpath=ancestor::section[1]')
  const online = report.locator('tr').filter({ hasText: 'Online' }).locator('td').last()
  await expect(online).toHaveText('1,200')
  await expect(report.getByTestId('effective-context')).toContainText('2026-06-01 – 2026-06-30')
  await expect(page.getByTestId('context-controls-card-revenue')).toHaveCount(0)
  await trigger.click()
  const controls = report.getByTestId('context-controls-card-revenue')
  const panel = report.getByTestId('context-panel-revenue')
  await expect(panel.locator(':focus')).toHaveCount(1)
  await expect(page.getByTestId('context-apply')).toHaveCount(0)
  await controls.getByTestId('context-reset').focus()
  await page.keyboard.press('Enter')
  await expect(online).toHaveText('14,400')
  await expect(controls.getByTestId('context-reset')).toHaveCount(0)
  await expect(panel.locator(':focus')).toHaveCount(1)
  await expect(panel.getByRole('status')).toHaveCount(0)
  await expect(report.getByTestId('effective-context')).toContainText('2026-01-01 – 2026-12-31')
  await expect(trigger).toHaveAttribute('aria-expanded', 'true')
  await page.getByRole('checkbox', { name: 'Reject default save' }).check()
  await controls.getByRole('button', { name: 'Save filter defaults' }).click()
  await expect(controls.getByRole('alert')).toBeVisible()
  await expect(online).toHaveText('14,400')
  await expect(controls.getByRole('button', { name: 'Save filter defaults' })).toBeFocused()
  for (const width of [1440, 1024, 390]) {
    await page.setViewportSize({ width, height: 1000 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
    // The just-pressed Save button's rounded corners alternate between two
    // stable Chromium rasters (a few antialiased pixels); its geometry is exact.
    await screenshot(page, `scoped-filters-responsive-${width}`, { maxDiffPixels: 16 })
  }
})

// False green: a picker that wrote to the draft on each click, or a retry that minted a new confirmation, would still end with cards in the draft.
test('report picker adds to the draft only on confirmation and returns the reader where they were', async ({ page }) => {
  await openStory(page, 'report-picker--in-draft-light', 0)
  const status = page.getByTestId('draft-status')
  await expect(status).toHaveText('Saved · 1 cards')
  await page.getByRole('checkbox', { name: 'Reject next add' }).check()
  const trigger = page.getByRole('button', { name: 'Add reports', exact: true })
  await trigger.scrollIntoViewIfNeeded()
  const scrollY = await page.evaluate(() => window.scrollY)
  expect(scrollY).toBeGreaterThan(0)
  await trigger.click()
  const dialog = page.getByRole('dialog', { name: 'Add reports to Sales board' })
  await expect(dialog).toBeVisible()
  const search = dialog.getByRole('searchbox', { name: 'Search reports' })
  await expect(search).toBeFocused()

  // Preview from deep in the 50-report list: Back must land on the same rows, not the top.
  const body = dialog.locator('.lens-report-dialog-body')
  const deep = dialog.locator('[data-report-id="report-18"]')
  await deep.scrollIntoViewIfNeeded()
  const listScroll = await body.evaluate((element) => element.scrollTop)
  expect(listScroll).toBeGreaterThan(0)
  await deep.getByRole('button', { name: /^Preview / }).click()
  await expect(dialog.getByRole('button', { name: 'Back to reports' })).toBeFocused()
  await dialog.getByRole('button', { name: 'Back to reports' }).click()
  await expect(deep.getByRole('button', { name: /^Preview / })).toBeFocused()
  expect(Math.abs(await body.evaluate((element) => element.scrollTop) - listScroll)).toBeLessThanOrEqual(1)

  await search.fill('Large')
  const large = dialog.locator('[data-report-id="report-03"]')
  await expect(dialog.locator('[data-report-id]')).toHaveCount(1)
  await large.getByRole('checkbox').check()
  await expect(dialog).toContainText('Large losses: Shows the last 12 months only')
  await large.getByRole('button', { name: 'Preview Large losses' }).click()
  const preview = dialog.getByRole('region', { name: 'Preview Large losses' })
  await expect(preview.getByRole('table')).toBeVisible()
  // Escape in the preview steps back to the list; only an Escape on the list closes the dialog.
  await page.keyboard.press('Escape')
  await expect(preview).toHaveCount(0)
  await expect(dialog).toBeVisible()
  await expect(search).toHaveValue('Large')
  await expect(large.getByRole('checkbox')).toBeChecked()
  await expect(large.getByRole('button', { name: 'Preview Large losses' })).toBeFocused()

  await search.fill('Revenue')
  const revenue = dialog.locator('[data-report-id="report-01"]')
  await expect(revenue).toContainText('Already on this dashboard')
  await expect(revenue.getByRole('checkbox')).toBeDisabled()
  await revenue.getByRole('button', { name: 'Add another card' }).click()
  await expect(status).toHaveText('Saved · 1 cards')

  const add = dialog.getByRole('button', { name: 'Add 2' })
  await add.click()
  await expect(dialog.getByRole('alert')).toContainText('Your selection is kept')
  await expect(search).toHaveValue('Revenue')
  await expect(status).toHaveText('Saved · 1 cards')
  await add.click()
  await expect(dialog).toHaveCount(0)
  await expect(status).toHaveText('Unsaved changes · 3 cards')
  await expect(page.getByTestId('draft-cards').locator('li')).toHaveText(['Revenue', 'Large losses', 'Revenue'])
  await expect(trigger).toBeFocused()
  expect(Math.abs(await page.evaluate(() => window.scrollY) - scrollY)).toBeLessThanOrEqual(1)

  await trigger.click()
  await dialog.getByRole('searchbox', { name: 'Search reports' }).fill('Large')
  await expect(dialog.locator('[data-report-id="report-03"]')).toContainText('Already on this dashboard')
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(trigger).toBeFocused()
  await expect(status).toHaveText('Unsaved changes · 3 cards')

  const addTo = page.getByRole('button', { name: 'Add Revenue to a dashboard' })
  await addTo.click()
  const destination = page.getByRole('dialog', { name: 'Add “Revenue” to a dashboard' })
  await expect(destination.getByRole('alert')).toContainText('The dashboards could not be loaded.')
  await destination.getByRole('button', { name: 'Try again' }).click()
  await destination.getByRole('radio', { name: 'Claims board' }).check()
  await destination.getByRole('button', { name: 'Add to dashboard' }).click()
  await expect(destination).toHaveCount(0)
  await expect(page.getByTestId('draft-log')).toHaveText('Host adds to Claims board')
  await expect(addTo).toBeFocused()
})

for (const width of [1440, 1024, 390]) {
  // False green: a 1600px baseline would hide a footer action pushed off a narrow dialog.
  test(`report picker responsive states at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    for (const story of ['report-picker--selected-light', 'report-picker--preview-light', 'report-picker--destination-light'] as const) {
      await openStory(page, story, 0)
      const dialog = page.getByRole('dialog')
      await expect(dialog).toBeVisible()
      if (story === 'report-picker--selected-light') await expect(dialog.getByRole('button', { name: 'Add 3' })).toBeVisible()
      if (story === 'report-picker--preview-light') await expect(dialog.getByRole('table')).toBeVisible()
      const overflow = await page.evaluate(() => {
        const problems: string[] = []
        if (document.documentElement.scrollWidth > window.innerWidth + 1) problems.push('page')
        for (const button of document.querySelectorAll<HTMLElement>('.lens-report-dialog-footer button, .lens-report-dialog-header button')) {
          const rect = button.getBoundingClientRect()
          if (rect.left < 0 || rect.right > window.innerWidth + 1 || rect.bottom > window.innerHeight + 1) problems.push(button.textContent ?? 'button')
        }
        return problems
      })
      expect(overflow).toEqual([])
      // Button corner antialiasing alternates between two stable rasters (a few pixels); geometry is asserted above.
      await screenshot(page, `${story}-${width}`, { maxDiffPixels: 16 })
    }
  })
}

const editorOrder = (page: Page) => page.locator('[data-placement-editor]').evaluateAll((cards) => cards.map((card) => card.getAttribute('data-placement-editor')))

// False green: an always-successful host save, or a Cancel checked only after a reorder, would pass while edits were lost.
test('report editor walkthrough: add, arrange, save failure, conflict, proposal and leave guard', async ({ page }) => {
  await openStory(page, 'report-editor--walkthrough-light', 0)
  const status = page.getByTestId('report-editor-status')
  await expect(status).toHaveText('No changes')

  await page.getByRole('button', { name: 'Add report' }).click()
  const picker = page.getByRole('dialog', { name: 'Add reports to Sales board' })
  await picker.locator('[data-report-id="report-05"]').getByRole('checkbox').check()
  await picker.getByRole('button', { name: 'Add 1' }).click()
  await expect(picker).toHaveCount(0)
  await expect(page.getByTestId('report-editor-notice')).toHaveText('Added 1 reports to the draft')
  const added = page.locator('[data-placement-editor][data-added]')
  await expect(added).toHaveCount(1)
  await expect(added.getByRole('button', { name: /^Move / })).toBeFocused()
  await expect(added).toBeInViewport()
  await expect(status).toHaveText('Unsaved changes')

  const finance = page.getByTestId('report-editor-handle-finance')
  await finance.focus()
  await page.keyboard.press('ArrowLeft')
  await expect.poll(() => editorOrder(page)).toEqual(['revenue', 'portfolio', 'finance', 'losses', expect.stringMatching(/^pick-/)])
  await expect(finance).toBeFocused()

  const resize = page.getByTestId('report-editor-resize-revenue')
  const box = (await resize.boundingBox())!
  const grid = (await page.locator('.lens-report-editor-grid').boundingBox())!
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(box.x - grid.width / 6, box.y + box.height / 2, { steps: 4 })
  await page.mouse.up()
  await expect(resize).toHaveAttribute('aria-valuenow', '6')

  await page.getByTestId('report-editor-handle-losses').dragTo(page.locator('[data-placement-editor="revenue"]'))
  await expect.poll(async () => (await editorOrder(page))[0]).toBe('losses')

  await page.getByRole('checkbox', { name: 'Reject next save' }).check()
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(page.getByRole('alert')).toContainText('They are kept here')
  await expect(status).toHaveText('Unsaved changes')
  await expect.poll(async () => (await editorOrder(page))[0]).toBe('losses')
  await page.getByRole('checkbox', { name: 'Reject next save' }).uncheck()

  await page.getByRole('checkbox', { name: 'Conflict on next save' }).check()
  await page.getByRole('button', { name: 'Save changes' }).click()
  const conflict = page.getByTestId('report-editor-conflict')
  await expect(conflict).toContainText('Your changes are kept')
  await conflict.getByRole('button', { name: 'Keep my changes' }).click()
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(status).toHaveText('All changes saved')
  await expect.poll(async () => (await editorOrder(page))[0]).toBe('losses')

  await page.getByRole('button', { name: 'Receive proposal' }).click()
  const proposal = page.getByTestId('report-proposal')
  for (const line of ['ChangeRevenue this year', 'AddClaims report 07', 'RemoveFinance report 04']) {
    await expect(proposal.locator('li').filter({ hasText: line })).toHaveCount(1)
  }
  await page.getByTestId('report-editor-handle-portfolio').focus()
  await page.keyboard.press('ArrowRight')
  await expect(proposal.getByRole('alert')).toContainText('can no longer be applied')
  await expect(proposal.getByRole('button', { name: 'Apply to draft' })).toHaveCount(0)
  await proposal.getByRole('button', { name: 'Prepare again' }).click()
  await proposal.getByRole('button', { name: 'Apply to draft' }).click()
  await expect(proposal).toHaveCount(0)
  await expect(page.getByTestId('editor-host-log')).toHaveText(/applied$/)
  await expect(page.locator('[data-placement-editor="finance"]')).toHaveCount(0)
  await expect(page.locator('[data-placement-editor="proposal-claims"]')).toHaveCount(1)

  await page.getByRole('button', { name: 'Navigate away' }).click()
  const leave = page.getByRole('alertdialog', { name: 'Save changes before leaving?' })
  await expect(leave.getByRole('button', { name: 'Stay' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('editor-host-log')).toHaveText('Navigation cancelled')
  await page.getByRole('button', { name: 'Navigate away' }).click()
  await leave.getByRole('button', { name: 'Leave without saving' }).click()
  await expect(page.getByTestId('editor-host-log')).toHaveText('Navigation allowed')
  await expect(page.locator('[data-placement-editor="finance"]')).toHaveCount(1)
  await expect(status).toHaveText('No changes')
})

// False green: checking the caption alone would miss a local period or removed card surviving Cancel.
test('report editor Cancel restores captions, card periods and removed cards', async ({ page }) => {
  await openStory(page, 'report-editor--existing-light', 0)
  const losses = page.locator('[data-placement-editor="losses"]')
  await losses.getByRole('button', { name: 'Configure card' }).click()
  const dialog = page.getByRole('dialog', { name: /^Configure card/ })
  await expect(dialog.getByLabel('Card caption')).toBeFocused()
  await dialog.getByLabel('Card caption').fill('Losses, all year')
  await dialog.getByLabel('Use the dashboard period').check()
  await dialog.getByRole('button', { name: 'Apply to draft' }).click()
  await expect(page.getByTestId('report-editor-handle-losses')).toBeFocused()
  await expect(page.getByTestId('report-editor-period-losses')).toHaveCount(0)
  await page.getByRole('button', { name: 'Remove Finance report 04' }).click()
  await expect(page.locator('[data-placement-editor="finance"]')).toHaveCount(0)
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Large losses, June' })).toBeVisible()
  await expect(page.getByTestId('report-editor-period-losses')).toContainText('Card period')
  await expect(page.locator('[data-placement-editor="finance"]')).toHaveCount(1)
  await expect(page.getByTestId('report-editor-status')).toHaveText('No changes')
})

for (const width of [1440, 1024, 390]) {
  // False green: a wide baseline hides save actions pushed off a narrow screen or cards read out of order.
  test(`report editor responsive states at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    for (const story of ['report-editor--existing-light', 'report-editor--conflict-light', 'report-editor--proposal-light'] as const) {
      await openStory(page, story, 0)
      await expect(page.getByTestId('report-editor')).toBeVisible()
      if (story === 'report-editor--conflict-light') await expect(page.getByTestId('report-editor-conflict')).toBeVisible()
      expect(await editorOrder(page)).toEqual(['revenue', 'portfolio', 'losses', 'finance'])
      const problems = await page.evaluate(() => {
        const found: string[] = []
        if (document.documentElement.scrollWidth > window.innerWidth + 1) found.push('page')
        for (const button of document.querySelectorAll<HTMLElement>('.lens-report-editor-actions button, .lens-report-editor-card-actions button')) {
          const rect = button.getBoundingClientRect()
          if (rect.left < 0 || rect.right > window.innerWidth + 1) found.push(button.textContent ?? 'button')
        }
        return found
      })
      expect(problems).toEqual([])
      // Button corner antialiasing alternates between two stable rasters (a few pixels); geometry is asserted above.
      await screenshot(page, `${story}-${width}`, { maxDiffPixels: 16 })
    }
  })
}

for (const width of [1440, 1024, 390]) {
  // False green: a 1600px baseline would hide an edit bar action or a resize handle pushed off a narrow board.
  test(`dashboard edit mode at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    await openStory(page, 'dashboard-edit--dirty-light', 1)
    const bar = page.getByTestId('dashboard-edit-bar')
    await expect(bar).toBeVisible()
    await expect(page.getByTestId('report-editor-handle-revenue')).toBeVisible()
    await expect(page.getByTestId('report-editor-resize-revenue')).toHaveCount(1)
    await expect(page.getByTestId('report-editor-resize-revenue')).toBeVisible({ visible: width > 768 })
    const problems = await page.evaluate(() => {
      const found: string[] = []
      if (document.documentElement.scrollWidth > window.innerWidth + 1) found.push(`page ${document.documentElement.scrollWidth} > ${window.innerWidth}`)
      for (const button of document.querySelectorAll<HTMLElement>('[data-testid="dashboard-edit-bar"] button')) {
        const rect = button.getBoundingClientRect()
        if (rect.left < 0 || rect.right > window.innerWidth + 1) found.push(button.textContent ?? 'button')
      }
      return found
    })
    expect(problems).toEqual([])
    await screenshot(page, `dashboard-edit--dirty-light-${width}`, { maxDiffPixels: 40 })
  })
}

// False green: a stale check only after the proposal arrived, or a preview shown once, would miss an edit made
// while the host was still preparing it.
test('report editor proposal: stale when edited while prepared, preview before Apply, reject keeps the draft', async ({ page }) => {
  await openStory(page, 'report-editor--walkthrough-light', 0)
  const status = page.getByTestId('report-editor-status')
  await page.getByRole('button', { name: 'Request proposal' }).click()
  const pending = page.getByTestId('report-proposal-request')
  await expect(pending).toContainText('being prepared')
  await page.getByTestId('report-editor-handle-portfolio').focus()
  await page.keyboard.press('ArrowRight')
  await expect(pending.getByRole('alert')).toContainText('cannot be applied when it arrives')
  await page.getByRole('button', { name: 'Deliver proposal' }).click()
  const proposal = page.getByTestId('report-proposal')
  await expect(proposal.getByRole('button', { name: 'Apply to draft' })).toHaveCount(0)
  await expect(proposal.getByRole('alert')).toContainText('can no longer be applied')
  await expect(proposal.getByRole('button', { name: 'Open as a separate draft' })).toBeVisible()

  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(status).toHaveText('No changes')
  await page.getByRole('button', { name: 'Request proposal' }).click()
  await page.getByRole('button', { name: 'Deliver proposal' }).click()
  const preview = proposal.getByTestId('report-proposal-preview')
  await expect(preview).toBeVisible()
  await expect(preview.locator('[data-kind="add"]')).toHaveText(/Claims report 07/)
  await expect(page.locator('[data-placement-editor="finance"]')).toHaveCount(1)
  await expect(status).toHaveText('No changes')
  await proposal.getByRole('button', { name: 'Reject' }).click()
  await expect(proposal).toHaveCount(0)
  await expect(page.locator('[data-placement-editor="finance"]')).toHaveCount(1)
  await expect(status).toHaveText('No changes')
})

// False green: an always-successful save, or a Cancel checked on the title alone, would pass while a
// parameter edit or the dashboard filters leaked into the shared report.
test('shared report editor walkthrough: provenance, preview, failure, conflict, Cancel and leave guard', async ({ page }) => {
  await openStory(page, 'report-definition-editor--walkthrough-light', 0)
  const status = page.getByTestId('report-definition-status')
  await expect(page.getByRole('heading', { level: 2 })).toHaveText('Edit report: Revenue by channel')
  await expect(page.getByTestId('report-usage-list').locator('li')).toHaveCount(3)
  await expect(page.getByTestId('report-definition-origin')).toContainText('Opened from Sales board')
  await page.getByLabel('Report defaults').check()
  await expect(page.getByTestId('definition-preview-table')).toContainText('Last 12 months')
  await page.getByLabel('Filters from Sales board').check()
  await expect(status).toHaveText('No changes')

  await page.getByLabel('Rows shown').selectOption('8')
  await expect(page.getByTestId('definition-preview-table').locator('tbody tr')).toHaveCount(8)
  await expect(page.getByTestId('report-definition-preview')).toContainText('Not saved')
  await expect(status).toHaveText('Unsaved changes')

  await page.getByRole('checkbox', { name: 'Reject next save' }).check()
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(page.getByRole('alert')).toContainText('They are kept here')
  await expect(page.getByLabel('Rows shown')).toHaveValue('8')
  await page.getByRole('checkbox', { name: 'Reject next save' }).uncheck()

  await page.getByRole('checkbox', { name: 'Conflict on next save' }).check()
  await page.getByRole('button', { name: 'Save changes' }).click()
  const conflict = page.getByTestId('report-definition-conflict')
  await expect(conflict).toContainText('Your changes are kept')
  await conflict.getByRole('button', { name: 'Save as a separate copy' }).click()
  await expect(page.getByTestId('definition-host-log')).toHaveText('Host saves an independent copy')
  await conflict.getByRole('button', { name: 'Keep my changes' }).click()
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(status).toHaveText('All changes saved')

  await page.getByLabel('Measure').selectOption('policies')
  await page.getByLabel('Report name').fill('Policies by channel')
  await page.getByLabel('Report name').press('Tab')
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(page.getByLabel('Measure')).toHaveValue('revenue')
  await expect(page.getByLabel('Report name')).toHaveValue('Revenue by channel')
  await expect(page.getByLabel('Rows shown')).toHaveValue('8')
  await expect(status).toHaveText('No changes')

  await page.getByTestId('report-definition-slice').click()
  await expect(page.getByTestId('definition-host-log')).toHaveText('Host saves a new report filtered by North+East')

  await page.getByLabel('Rows shown').selectOption('3')
  await page.getByRole('button', { name: 'Navigate away' }).click()
  const leave = page.getByRole('alertdialog', { name: 'Save changes before leaving?' })
  await expect(leave.getByRole('button', { name: 'Stay' })).toBeFocused()
  await leave.getByRole('button', { name: 'Leave without saving' }).click()
  await expect(page.getByTestId('definition-host-log')).toHaveText('Navigation allowed')
  await expect(page.getByLabel('Rows shown')).toHaveValue('8')
})

for (const width of [1440, 1024, 390]) {
  // False green: a 1600px baseline hides save actions or the provenance block clipped on a phone.
  test(`shared report editor at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    await openStory(page, 'report-definition-editor--preview-unsaved-light', 0)
    await expect(page.getByTestId('report-definition-editor')).toBeVisible()
    const problems = await page.evaluate(() => {
      const found: string[] = []
      if (document.documentElement.scrollWidth > window.innerWidth + 1) found.push('page')
      for (const element of document.querySelectorAll<HTMLElement>('.lens-report-editor-actions button, [data-testid="report-definition-origin"], [data-testid="report-definition-impact"] button')) {
        const rect = element.getBoundingClientRect()
        if (rect.left < 0 || rect.right > window.innerWidth + 1) found.push(element.textContent ?? 'element')
      }
      return found
    })
    expect(problems).toEqual([])
    await screenshot(page, `report-definition-editor--preview-unsaved-light-${width}`, { maxDiffPixels: 16 })
  })
}

/** The state an investigation story opens on is reached through the story's own clicks. */
async function investigationSettled(page: Page, storyId: string): Promise<void> {
  if (storyId.includes('level-card') || storyId.includes('unsupported')) {
    await expect(page.getByTestId('drill-context')).toBeVisible()
    if (storyId.includes('unsupported')) await expect(page.getByTestId('drill-save-unsupported')).toBeVisible()
    else await expect(page.getByTestId('drill-save')).toBeVisible()
  }
  if (storyId.includes('save-form')) await expect(page.getByTestId('investigation-name')).toBeFocused()
  if (storyId.includes('save-failed')) {
    await expect(page.getByTestId('save-investigation').getByRole('alert')).toBeVisible()
    // The story focuses the name field first and then submits; the field is
    // disabled while saving, so the failed state has no focus ring on it. A
    // ring here means the dialog's initial focus landed after the failure.
    await expect(page.getByTestId('investigation-name')).not.toBeFocused()
  }
  if (storyId.includes('adding-failed')) await expect(page.getByTestId('investigation-add-failed')).toBeVisible()
  if (storyId.includes('expired')) await expect(page.getByTestId('snapshot-expired')).toBeVisible()
  if (storyId.includes('records-and-back')) await expect(page.locator('.lens-trail-current')).toHaveText('Regions')
}

function hostLog(page: Page) {
  return page.getByTestId('host-log').locator('li')
}

// False green: a breadcrumb that only looks right, or a copied URL, proves nothing.
// This walks dashboard → region → branch records → Back and checks that the
// levels, the filters and the origin come back, and that the host's own record
// state (sort and page) is handed back to the same records page.
test('investigation: dashboard → group → records → Back restores the exploration and the host state', async ({ page }) => {
  await openStory(page, 'investigation--dashboard-to-records-and-back', 1)
  await page.locator('.lens-trail-current').click()
  await page.locator('.lens-drill-overlay').getByRole('button', { name: /North/ }).click()
  await expect(page.locator('.lens-trail-current')).toHaveText('North')
  const lensURL = page.url()
  await page.locator('.lens-trail-current').click()
  const record = page.locator('.lens-drill-overlay a.lens-drill-row', { hasText: 'Chilanzar' })
  await expect(record).toHaveAttribute('href', /lens-return=/)
  await record.click()

  const records = page.getByTestId('host-records')
  await expect(records).toBeVisible()
  await expect(page.getByTestId('host-back')).toContainText('Back to Finance overview › Margin by region › By region › Regions › North')
  await expect(page.getByTestId('host-back')).toBeFocused()
  await page.getByTestId('host-sort').click()
  await page.getByTestId('host-next').click()
  await expect(page.getByTestId('host-page')).toHaveText('Page 2 of 3')
  await page.getByTestId('host-back').click()

  // A fresh mount reads everything from the URL: the same level, perspective and filters.
  await expect(page.locator('.lens-trail-current')).toHaveText('North')
  const back = new URL(page.url())
  const before = new URL(lensURL)
  expect(back.searchParams.getAll('path')).toEqual(before.searchParams.getAll('path'))
  expect(back.searchParams.get('perspective')).toBe(before.searchParams.get('perspective'))
  expect(back.searchParams.get('lens-host')).toBeTruthy()

  await page.locator('.lens-trail-current').click()
  await page.locator('.lens-drill-overlay a.lens-drill-row', { hasText: 'Chilanzar' }).click()
  await expect(page.getByTestId('host-page')).toHaveText('Page 2 of 3')
  await expect(page.getByTestId('host-sort')).toHaveText('Amount ↑')
})

test('investigation: a deep link opens the level in a new tab without the previous tab', async ({ page, context }) => {
  await openStory(page, 'investigation--dashboard-to-records-and-back', 1)
  await page.locator('.lens-trail-current').click()
  await page.locator('.lens-drill-overlay').getByRole('button', { name: /South/ }).click()
  await expect(page.locator('.lens-trail-current')).toHaveText('South')
  const tab = await context.newPage()
  await tab.goto(page.url())
  await expect(tab.locator('.lens-trail-current')).toHaveText('South')
  await expect(tab.locator('canvas')).toHaveCount(1)
  await tab.locator('.lens-trail-current').click()
  await expect(tab.getByTestId('drill-context')).toContainText('Region: South')
  await tab.close()
})

test('investigation: an expired snapshot offers recalculation and states the update', async ({ page }) => {
  await openStory(page, 'investigation--expired-snapshot--light', 0)
  const banner = page.getByTestId('snapshot-expired')
  await expect(banner).toBeVisible()
  // The parent level's bars are not shown under the North heading.
  await expect(page.locator('.lens-explore-level')).toContainText('These figures expired')
  await banner.getByRole('button', { name: 'Recalculate' }).click()
  await expect(banner).toHaveCount(0)
  await expect(page.locator('.lens-runtime-notice[role="status"]')).toContainText(/Figures recalculated at/)
  await expect(page.locator('.lens-trail-current')).toHaveText('North')
  await expect(page.locator('canvas')).toHaveCount(1)
})

test('investigation: the level card is keyboard operable and Escape returns focus to its opener', async ({ page }) => {
  await openStory(page, 'investigation--deep-path--level-card--light', 1)
  await expect(page.getByTestId('drill-save')).toBeVisible()
  await expect(page.getByTestId('drill-context')).toContainText('Region: North')
  await expect(page.getByTestId('drill-context')).toContainText('Exploration: Regions')
  await expect(page.getByTestId('drill-context')).toContainText('Segment: Retail')
  await expect(page.getByTestId('drill-ratio')).toContainText('Profit')
  // A ratio is never summed into shares of a total.
  await expect(page.locator('.lens-drill-row-share')).toHaveCount(0)
  await page.keyboard.press('End')
  await expect(page.getByTestId('drill-save')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.getByTestId('investigation-name')).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('save-investigation')).toHaveCount(0)
  await expect(page.locator('.lens-trail-current')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.locator('.lens-drill-overlay')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('.lens-drill-overlay')).toHaveCount(0)
  await expect(page.locator('.lens-trail-current')).toBeFocused()
})

test('investigation: a failed save keeps the form, the retry creates one report, and only adding is repeated', async ({ page }) => {
  await openStory(page, 'investigation--save-failed--light', 1)
  const dialog = page.getByTestId('save-investigation')
  await expect(dialog.getByRole('alert')).toContainText('not saved')
  await expect(page.getByTestId('investigation-name')).toHaveValue('Branch margin — North')
  await expect(dialog.getByTestId('investigation-result')).toHaveCount(0)
  await page.getByTestId('investigation-publish-add').click()

  const picker = page.getByTestId('report-destination-picker')
  await expect(picker).toBeVisible()
  await picker.getByLabel('Branch network').check()
  await picker.getByTestId('report-destination-confirm').click()
  await expect(hostLog(page).filter({ hasText: 'opened draft of Branch network' })).toHaveCount(1)
  await expect(page.getByTestId('investigation-result')).toContainText('Added to the dashboard draft')

  const saves = await hostLog(page).filter({ hasText: /^save #/ }).allTextContents()
  expect(saves).toHaveLength(2)
  // The retry carried the same idempotency id, and one report exists.
  expect(saves[0]!.split('id=')[1]).toBe(saves[1]!.split('id=')[1])
  await expect(hostLog(page).filter({ hasText: /^created / })).toHaveCount(1)
})

test('investigation: after a failed add the published report is kept and only adding is retried', async ({ page }) => {
  await openStory(page, 'investigation--published-adding-failed--light', 1)
  await expect(page.getByTestId('investigation-report-link')).toHaveAttribute('href', '/demo/reports/report-1')
  await expect(page.getByTestId('investigation-result')).not.toContainText('Added to the dashboard draft')
  await page.getByTestId('investigation-add-retry').click()
  const picker = page.getByTestId('report-destination-picker')
  await picker.getByLabel('Finance overview').check()
  await picker.getByTestId('report-destination-confirm').click()
  await expect(page.getByTestId('investigation-result')).toContainText('Added to the dashboard draft')
  await expect(hostLog(page).filter({ hasText: /^save #/ })).toHaveCount(1)
  await expect(hostLog(page).filter({ hasText: /^place #/ })).toHaveCount(2)
})

test('investigation: unsupported saving is explained, never offered', async ({ page }) => {
  await openStory(page, 'investigation--save-unsupported--light', 1)
  await expect(page.getByTestId('drill-save-unsupported')).toContainText('does not support saving')
  await expect(page.getByTestId('drill-save')).toHaveCount(0)
})

for (const width of [1440, 1024, 390] as const) {
  test(`investigation save form keeps its actions in reach at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 900 })
    await openStory(page, width === 390 ? 'investigation--save-form--narrow' : 'investigation--save-form--light', 1)
    await expect(page.getByTestId('investigation-name')).toBeFocused()
    for (const action of ['investigation-save-draft', 'investigation-publish', 'investigation-publish-add']) {
      await expect(page.getByTestId(action)).toBeInViewport()
    }
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
    expect(overflow).toBeLessThanOrEqual(0)
    if (width === 390) await screenshot(page, 'investigation--save-form--narrow', { maxDiffPixels: 40 })
  })
}

test('an expanded chart panel returns to its grid size on close, on every cycle', async ({ page }) => {
  await openStory(page, 'parity--expanded-panel-light', 1)
  const card = page.getByTestId('lens-panel-premium')
  const canvas = card.locator('.lens-chart-canvas')
  const box = async () => ({
    card: Math.round((await card.boundingBox())!.height),
    canvas: Math.round((await canvas.boundingBox())!.height),
  })
  const initial = await box()
  for (let cycle = 0; cycle < 2; cycle += 1) {
    await card.getByRole('button', { name: /Развернуть|Expand/ }).click({ force: true })
    await expect(page.getByRole('dialog')).toBeVisible()
    await waitForCharts(page)
    expect((await box()).canvas).toBeGreaterThan(initial.canvas + 100)
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await waitForCharts(page)
    await expect.poll(box).toEqual(initial)
  }
})
