package document

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Runtime chrome translation keys. BuildOptions.I18n is an opaque map, so a
// producer typo silently falls back to the runtime's English default. These
// constants are the canonical, testable spelling of every key the React
// runtime looks up; RuntimeI18nKeys keeps them in sync with the TSX call
// sites.
// Drill provenance, expired snapshots and saving an investigation.
const (
	I18nDrillExpired                     = "drill.expired"
	I18nPanelErrorExpired                = "panel.error.expired"
	I18nDrillRecalculate                 = "drill.recalculate"
	I18nDrillRecalculateFailed           = "drill.recalculateFailed"
	I18nDrillRecalculated                = "drill.recalculated"
	I18nExploreAbout                     = "explore.about"
	I18nExploreConstraint                = "explore.constraint"
	I18nExploreMeasure                   = "explore.measure"
	I18nExploreOriginDrill               = "explore.origin.drill"
	I18nExplorePeriod                    = "explore.period"
	I18nExploreRatio                     = "explore.ratio"
	I18nExploreRatioOver                 = "explore.ratioOver"
	I18nExploreSaveContextBlocked        = "explore.save.contextBlocked"
	I18nExploreSaveDimensionUnsupported  = "explore.save.dimensionUnsupported"
	I18nExploreSaveDrillConflict         = "explore.save.drillConflict"
	I18nExploreSaveLevelUndeclared       = "explore.save.levelUndeclared"
	I18nExploreSaveNotReport             = "explore.save.notReport"
	I18nExploreSaveSourceCannot          = "explore.save.sourceCannot"
	I18nExploreSaveInvestigation         = "explore.saveInvestigation"
	I18nReportInvestigationAddPending    = "report.investigation.addPending"
	I18nReportInvestigationAddRetry      = "report.investigation.addRetry"
	I18nReportInvestigationAdded         = "report.investigation.added"
	I18nReportInvestigationConstraints   = "report.investigation.constraints"
	I18nReportInvestigationDescription   = "report.investigation.description"
	I18nReportInvestigationDone          = "report.investigation.done"
	I18nReportInvestigationDraftSaved    = "report.investigation.draftSaved"
	I18nReportInvestigationName          = "report.investigation.name"
	I18nReportInvestigationNoConstraints = "report.investigation.noConstraints"
	I18nReportInvestigationPeriod        = "report.investigation.period"
	I18nReportInvestigationPublish       = "report.investigation.publish"
	I18nReportInvestigationPublishAdd    = "report.investigation.publishAdd"
	I18nReportInvestigationPublished     = "report.investigation.published"
	I18nReportInvestigationRefreshNote   = "report.investigation.refreshNote"
	I18nReportInvestigationSaveDraft     = "report.investigation.saveDraft"
	I18nReportInvestigationSaveFailed    = "report.investigation.saveFailed"
	I18nReportInvestigationSource        = "report.investigation.source"
	I18nReportInvestigationTitle         = "report.investigation.title"
)

const (
	I18nContextBack              = "filter.context.back"
	I18nContextDrillUnavailable  = "filter.context.drillUnavailable"
	I18nContextExportUnavailable = "filter.context.exportUnavailable"

	I18nContextScopeReport    = "filter.context.scope.report"
	I18nContextScopeDashboard = "filter.context.scope.dashboard"
	I18nContextScopeSection   = "filter.context.scope.section"
	I18nContextScopeCard      = "filter.context.scope.card"
	I18nContextScopeGroup     = "filter.context.scope.group"
	I18nContextScopeHost      = "filter.context.scope.host"

	I18nContextCard          = "filter.context.card"
	I18nContextConflict      = "filter.context.conflict"
	I18nContextLocal         = "filter.context.local"
	I18nContextReportPeriods = "filter.context.reportPeriods"
	I18nContextReset         = "filter.context.reset"
	I18nContextSave          = "filter.context.save"
	I18nContextSaveFailed    = "filter.context.saveFailed"
	I18nContextSection       = "filter.context.section"
	I18nContextUnsupported   = "filter.context.unsupported"
	I18nContextUseDashboard  = "filter.context.useDashboard"

	// Reusable report placement version notices (pkg/lens/report.VersionStatus).
	I18nReportVersionUpdateAvailable = "report.version.updateAvailable"
	I18nReportVersionUpdate          = "report.version.update"
	I18nReportVersionKeep            = "report.version.keep"
	I18nReportVersionUpdateFailed    = "report.version.updateFailed"
	I18nReportVersionIncompatible    = "report.version.incompatible"

	// Embeddable report card: unavailable states, the card menu and freshness.
	I18nReportUnavailableDeleted   = "report.unavailable.deleted"
	I18nReportUnavailableForbidden = "report.unavailable.forbidden"
	I18nReportUnavailableTitle     = "report.unavailable.title"
	I18nReportActionMenu           = "report.action.menu"
	I18nReportActionOpen           = "report.action.open"
	I18nReportActionEdit           = "report.action.edit"
	I18nReportActionConfigure      = "report.action.configure"
	I18nReportActionCopy           = "report.action.copy"
	I18nReportActionRemove         = "report.action.remove"
	I18nReportActionFailed         = "report.action.failed"
	I18nReportCardCalculated       = "report.card.calculated"
	I18nReportCardFailed           = "report.card.failed"
	I18nReportCardRetry            = "report.card.retry"
	I18nPanelRendererUnavailable   = "panel.renderer.unavailable"

	// Composition editor: invalid proposals and a failed discard on leave.
	I18nReportLeaveDiscardFailed = "report.leave.discardFailed"
	I18nReportProposalInvalid    = "report.proposal.invalid"

	// Composition editor: lifecycle, layout, card settings, shared-edit impact, proposals and the leave guard.
	I18nReportEditorAdd             = "report.editor.add"
	I18nReportEditorAdded           = "report.editor.added"
	I18nReportEditorCancel          = "report.editor.cancel"
	I18nReportEditorCancelled       = "report.editor.cancelled"
	I18nReportEditorCaption         = "report.editor.caption"
	I18nReportEditorCardPeriod      = "report.editor.cardPeriod"
	I18nReportEditorConfigureApply  = "report.editor.configureApply"
	I18nReportEditorConfigureHint   = "report.editor.configureHint"
	I18nReportEditorConfigureTitle  = "report.editor.configureTitle"
	I18nReportEditorConflict        = "report.editor.conflict"
	I18nReportEditorConflictCopy    = "report.editor.conflictCopy"
	I18nReportEditorConflictKeep    = "report.editor.conflictKeep"
	I18nReportEditorConflictReload  = "report.editor.conflictReload"
	I18nReportEditorDraft           = "report.editor.draft"
	I18nReportEditorEditReportTitle = "report.editor.editReportTitle"
	I18nReportEditorEditShared      = "report.editor.editShared"
	I18nReportEditorImpact          = "report.editor.impact"
	I18nReportEditorImpactCopy      = "report.editor.impactCopy"
	I18nReportEditorImpactCount     = "report.editor.impactCount"
	I18nReportEditorMove            = "report.editor.move"
	I18nReportEditorMoveHint        = "report.editor.moveHint"
	I18nReportEditorMoved           = "report.editor.moved"
	I18nReportEditorName            = "report.editor.name"
	I18nReportEditorPeriodCustom    = "report.editor.period.custom"
	I18nReportEditorPeriodDays      = "report.editor.period.days"
	I18nReportEditorPeriodMonths    = "report.editor.period.months"
	I18nReportEditorPeriodEnd       = "report.editor.periodEnd"
	I18nReportEditorPeriodInherit   = "report.editor.periodInherit"
	I18nReportEditorPeriodInvalid   = "report.editor.periodInvalid"
	I18nReportEditorPeriodLabel     = "report.editor.periodLabel"
	I18nReportEditorPeriodLocal     = "report.editor.periodLocal"
	I18nReportEditorPeriodStart     = "report.editor.periodStart"
	I18nReportEditorProposalApplied = "report.editor.proposalApplied"
	I18nReportEditorPublish         = "report.editor.publish"
	I18nReportEditorRemove          = "report.editor.remove"
	I18nReportEditorRemoveShort     = "report.editor.removeShort"
	I18nReportEditorRemoved         = "report.editor.removed"
	I18nReportEditorResized         = "report.editor.resized"
	I18nReportEditorSaveChanges     = "report.editor.saveChanges"
	I18nReportEditorSaveDraft       = "report.editor.saveDraft"
	I18nReportEditorSaveFailed      = "report.editor.saveFailed"
	I18nReportEditorSaved           = "report.editor.saved"
	I18nReportEditorSaving          = "report.editor.saving"
	I18nReportEditorUnsaved         = "report.editor.unsaved"
	I18nReportEditorUpToDate        = "report.editor.upToDate"
	I18nReportEditorWidth           = "report.editor.width"
	I18nReportEditorWidthLabel      = "report.editor.widthLabel"
	I18nReportEditorWidthValue      = "report.editor.widthValue"
	I18nReportLeaveDescription      = "report.leave.description"
	I18nReportLeaveDiscard          = "report.leave.discard"
	I18nReportLeaveSaveFailed       = "report.leave.saveFailed"
	I18nReportLeaveStay             = "report.leave.stay"
	I18nReportLeaveTitle            = "report.leave.title"
	I18nReportProposalAdd           = "report.proposal.add"
	I18nReportProposalApply         = "report.proposal.apply"
	I18nReportProposalChange        = "report.proposal.change"
	I18nReportProposalNone          = "report.proposal.none"
	I18nReportProposalOpenAsDraft   = "report.proposal.openAsDraft"
	I18nReportProposalRegenerate    = "report.proposal.regenerate"
	I18nReportProposalReject        = "report.proposal.reject"
	I18nReportProposalRemove        = "report.proposal.remove"
	I18nReportProposalStale         = "report.proposal.stale"
	I18nReportProposalTitle         = "report.proposal.title"

	// Shared-report editor and proposal preview.
	I18nReportDefinitionConflict          = "report.definition.conflict"
	I18nReportDefinitionContextHint       = "report.definition.contextHint"
	I18nReportDefinitionDefaults          = "report.definition.defaults"
	I18nReportDefinitionFilters           = "report.definition.filters"
	I18nReportDefinitionName              = "report.definition.name"
	I18nReportDefinitionNoDefaults        = "report.definition.noDefaults"
	I18nReportDefinitionNoFilters         = "report.definition.noFilters"
	I18nReportDefinitionOrigin            = "report.definition.origin"
	I18nReportDefinitionParameters        = "report.definition.parameters"
	I18nReportDefinitionParametersHint    = "report.definition.parametersHint"
	I18nReportDefinitionPreview           = "report.definition.preview"
	I18nReportDefinitionPreviewContext    = "report.definition.previewContext"
	I18nReportDefinitionPreviewDefaults   = "report.definition.previewDefaults"
	I18nReportDefinitionPreviewUnsaved    = "report.definition.previewUnsaved"
	I18nReportDefinitionPreviewWith       = "report.definition.previewWith"
	I18nReportDefinitionSaveSlice         = "report.definition.saveSlice"
	I18nReportDefinitionSliceSaved        = "report.definition.sliceSaved"
	I18nReportEditorImpactCurrent         = "report.editor.impactCurrent"
	I18nReportEditorImpactList            = "report.editor.impactList"
	I18nReportProposalHidePreview         = "report.proposal.hidePreview"
	I18nReportProposalPreparing           = "report.proposal.preparing"
	I18nReportProposalPreview             = "report.proposal.preview"
	I18nReportProposalSharedKept          = "report.proposal.sharedKept"
	I18nReportProposalShowPreview         = "report.proposal.showPreview"
	I18nReportProposalStaleWhilePreparing = "report.proposal.staleWhilePreparing"

	// Report picker and add-to-dashboard dialogs.
	I18nReportPickerAddNone = "report.picker.addNone"

	// Report picker: AI card creation.
	I18nReportPickerGenerateTitle           = "report.picker.generate.title"
	I18nReportPickerGenerateHint            = "report.picker.generate.hint"
	I18nReportPickerGenerateLabel           = "report.picker.generate.label"
	I18nReportPickerGeneratePlaceholder     = "report.picker.generate.placeholder"
	I18nReportPickerGenerateSubmit          = "report.picker.generate.submit"
	I18nReportPickerGenerateStop            = "report.picker.generate.stop"
	I18nReportPickerGenerateFailed          = "report.picker.generate.failed"
	I18nReportPickerGenerateRetry           = "report.picker.generate.retry"
	I18nReportPickerGenerateCreated         = "report.picker.generate.created"
	I18nReportPickerGenerateNew             = "report.picker.generate.new"
	I18nReportPickerGenerateStageStarting   = "report.picker.generate.stage.starting"
	I18nReportPickerGenerateStageSchema     = "report.picker.generate.stage.schema"
	I18nReportPickerGenerateStageGenerating = "report.picker.generate.stage.generating"
	I18nReportPickerGenerateStageValidating = "report.picker.generate.stage.validating"

	// Report picker and add-to-dashboard dialogs.
	I18nReportDestinationConfirm      = "report.destination.confirm"
	I18nReportDestinationDescription  = "report.destination.description"
	I18nReportDestinationEmpty        = "report.destination.empty"
	I18nReportDestinationFailed       = "report.destination.failed"
	I18nReportDestinationList         = "report.destination.list"
	I18nReportDestinationLoadFailed   = "report.destination.loadFailed"
	I18nReportDestinationLoading      = "report.destination.loading"
	I18nReportDestinationNew          = "report.destination.new"
	I18nReportDestinationPlaced       = "report.destination.placed"
	I18nReportDestinationSearch       = "report.destination.search"
	I18nReportDestinationTitle        = "report.destination.title"
	I18nReportPickerAdd               = "report.picker.add"
	I18nReportPickerAddAnother        = "report.picker.addAnother"
	I18nReportPickerAddFailed         = "report.picker.addFailed"
	I18nReportPickerAdding            = "report.picker.adding"
	I18nReportPickerBack              = "report.picker.back"
	I18nReportPickerCancel            = "report.picker.cancel"
	I18nReportPickerCompound          = "report.picker.compound"
	I18nReportPickerCount             = "report.picker.count"
	I18nReportPickerDescription       = "report.picker.description"
	I18nReportPickerEmpty             = "report.picker.empty"
	I18nReportPickerList              = "report.picker.list"
	I18nReportPickerLoadFailed        = "report.picker.loadFailed"
	I18nReportPickerLoadMore          = "report.picker.loadMore"
	I18nReportPickerLoading           = "report.picker.loading"
	I18nReportPickerNoMatches         = "report.picker.noMatches"
	I18nReportPickerNone              = "report.picker.none"
	I18nReportPickerOwnershipPersonal = "report.picker.ownership.personal"
	I18nReportPickerOwnershipShared   = "report.picker.ownership.shared"
	I18nReportPickerOwnershipSharedBy = "report.picker.ownership.sharedBy"
	I18nReportPickerOwnershipSystem   = "report.picker.ownership.system"
	I18nReportPickerPlaced            = "report.picker.placed"
	I18nReportPickerPreview           = "report.picker.preview"
	I18nReportPickerPreviewFailed     = "report.picker.previewFailed"
	I18nReportPickerPreviewLoading    = "report.picker.previewLoading"
	I18nReportPickerPreviewOf         = "report.picker.previewOf"
	I18nReportPickerRestriction       = "report.picker.restriction"
	I18nReportPickerRetry             = "report.picker.retry"
	I18nReportPickerScopeAll          = "report.picker.scope.all"
	I18nReportPickerScopePersonal     = "report.picker.scope.personal"
	I18nReportPickerScopeShared       = "report.picker.scope.shared"
	I18nReportPickerScopeLabel        = "report.picker.scopeLabel"
	I18nReportPickerSearch            = "report.picker.search"
	I18nReportPickerSelectReport      = "report.picker.selectReport"
	I18nReportPickerTitle             = "report.picker.title"

	I18nCascadeCheckpoint             = "cascade.checkpoint"
	I18nCascadeOpenStage              = "cascade.openStage"
	I18nCascadeResult                 = "cascade.result"
	I18nCascadeStages                 = "cascade.stages"
	I18nChartBoxplotMin               = "chart.boxplot.min"
	I18nChartBoxplotQ1                = "chart.boxplot.q1"
	I18nChartBoxplotMedian            = "chart.boxplot.median"
	I18nChartBoxplotQ3                = "chart.boxplot.q3"
	I18nChartBoxplotMax               = "chart.boxplot.max"
	I18nChartCollapseOther            = "chart.collapseOther"
	I18nChartDrillHint                = "chart.drillHint"
	I18nChartFilterHint               = "chart.filterHint"
	I18nChartCrossFilterSource        = "chart.crossFilterSource"
	I18nChartError                    = "chart.error"
	I18nChartGaugeRange               = "chart.gaugeRange"
	I18nChartGaugeValue               = "chart.gaugeValue"
	I18nChartData                     = "chart.data"
	I18nChartLabel                    = "chart.label"
	I18nChartAllSeriesHidden          = "chart.allSeriesHidden"
	I18nChartShowAllSeries            = "chart.showAllSeries"
	I18nChartLegendControl            = "chart.legendControls"
	I18nChartLegendHideAll            = "chart.legendHideAll"
	I18nChartLegendMore               = "chart.legendMore"
	I18nChartLegendCollapse           = "chart.legendCollapse"
	I18nChartLegendInvert             = "chart.legendInvert"
	I18nChartLegendToggleHint         = "chart.legendToggleHint"
	I18nChartLegendOverlays           = "chart.legendOverlays"
	I18nChartLegendToggleOverlay      = "chart.legendToggleOverlay"
	I18nChartLegendSearch             = "chart.legendSearch"
	I18nChartLegendShowAll            = "chart.legendShowAll"
	I18nChartLogScale                 = "chart.logScale"
	I18nChartLogScaleHint             = "chart.logScaleHint"
	I18nChartMovingAverage            = "chart.movingAverage"
	I18nChartOther                    = "chart.other"
	I18nChartOpenMark                 = "chart.openMark"
	I18nChartRegression               = "chart.regression"
	I18nChartResetZoom                = "chart.resetZoom"
	I18nChartSeriesCurrent            = "chart.series.current"
	I18nChartSeriesPrevious           = "chart.series.previous"
	I18nChartSeriesTrend              = "chart.series.trend"
	I18nChartSeriesMovingAverage      = "chart.series.movingAverage"
	I18nChartSeriesEstimate           = "chart.series.estimate"
	I18nChartSeriesYTD                = "chart.series.ytd"
	I18nChartSeriesForecast           = "chart.series.forecast"
	I18nChartSeriesForecastLower      = "chart.series.forecastLower"
	I18nChartSeriesForecastConfidence = "chart.series.forecastConfidence"
	I18nCalendarAnnRange              = "calendar.announceRange"
	I18nCalendarAnnStart              = "calendar.announceStart"
	I18nCalendarHintEnd               = "calendar.hintEnd"
	I18nCalendarHintStart             = "calendar.hintStart"
	I18nCalendarLabel                 = "calendar.label"
	I18nCalendarNextMonth             = "calendar.nextMonth"
	I18nCalendarPrevMonth             = "calendar.prevMonth"
	// The month/year jump panel behind the calendar heading: the trigger, and
	// the panel's own paging (one year, or one twelve-year block, at a time).
	I18nCalendarChooseMonth = "calendar.chooseMonth"
	I18nCalendarNextPage    = "calendar.nextPage"
	I18nCalendarPrevPage    = "calendar.prevPage"
	// Whole-quarter picks in the months panel, and why a day outside the
	// document's bounds is greyed out.
	I18nCalendarQuarter        = "calendar.quarter"
	I18nCalendarAvailableFrom  = "calendar.availableFrom"
	I18nCalendarAvailableUntil = "calendar.availableUntil"
	I18nDashboardEmpty         = "dashboard.empty"
	I18nDashboardTabs          = "dashboard.tabs"
	I18nDashboardUpdated       = "dashboard.updated"
	I18nDashboardRecompute     = "dashboard.recompute"
	I18nDashboardRecomputeHint = "dashboard.recomputeHint"
	I18nDashboardRecomputing   = "dashboard.recomputing"
	// In-place dashboard editing: the Edit action, the edit bar, the cards
	// added in the session and the empty board.
	I18nDashboardEdit               = "dashboard.edit"
	I18nDashboardEditStarted        = "dashboard.edit.started"
	I18nDashboardEditEnded          = "dashboard.edit.ended"
	I18nDashboardEditToolbar        = "dashboard.edit.toolbar"
	I18nDashboardEditPreviewPending = "dashboard.edit.previewPending"
	I18nDashboardEditPreviewLoading = "dashboard.edit.previewLoading"
	I18nDashboardEditPreviewFailed  = "dashboard.edit.previewFailed"
	I18nDashboardEditLoadFailed     = "dashboard.edit.loadFailed"
	I18nDashboardEmptyTitle         = "dashboard.empty.title"
	I18nDashboardEmptyHint          = "dashboard.empty.hint"
	I18nDashboardEmptyHintEditable  = "dashboard.empty.hintEditable"
	// The compact toolbar's menu of secondary filter controls.
	I18nFilterMore                 = "filter.more"
	I18nDocumentRefetch            = "document.refetchFailed"
	I18nDocumentRetry              = "document.retry"
	I18nDrillClose                 = "drill.close"
	I18nDrillReset                 = "drill.reset"
	I18nDrawerClose                = "drawer.close"
	I18nDrawerEyebrow              = "drawer.eyebrow"
	I18nDrawerLabel                = "drawer.label"
	I18nExploreBack                = "explore.back"
	I18nExploreBreakdown           = "explore.breakdown"
	I18nExploreChooseView          = "explore.chooseView"
	I18nExploreClose               = "explore.close"
	I18nExploreCopied              = "explore.copied"
	I18nExploreCopyValue           = "explore.copyValue"
	I18nExploreExpand              = "explore.expandSegment"
	I18nExploreNoDetail            = "explore.noDetail"
	I18nExploreOpenBreak           = "explore.openBreakdown"
	I18nExplorePanel               = "explore.panel"
	I18nExplorePath                = "explore.path"
	I18nExplorePathLabel           = "explore.pathLabel"
	I18nExploreSegment             = "explore.segmentEyebrow"
	I18nExploreShareTotal          = "explore.shareOfTotal"
	I18nExploreUnavail             = "explore.unavailable"
	I18nExploreViewAs              = "explore.viewSegmentAs"
	I18nExploreViews               = "explore.views"
	I18nMapAttribution             = "map.attribution"
	I18nPanelComparisonUnsupported = "panel.comparisonUnsupported"
	I18nFocusBackToParent          = "focus.backToParent"
	I18nFocusMoreViews             = "focus.moreViews"
	I18nFocusPath                  = "focus.path"
	I18nFocusSourceData            = "focus.sourceData"
	I18nFocusSourceLoad            = "focus.sourceLoading"
	I18nFocusSourceRows            = "focus.sourceRows"
	I18nFocusSourceUnav            = "focus.sourceUnavailable"
	I18nFocusToParent              = "focus.toParent"
	I18nFocusViewAs                = "focus.viewAs"
	I18nExportData                 = "export.data"
	I18nExportDashboard            = "export.dashboard"
	I18nExportMenu                 = "export.menu"
	I18nExportPNG                  = "export.png"
	I18nExportPanel                = "export.panel"
	I18nExportReport               = "export.report"
	I18nExportPending              = "export.pending"
	I18nExportRetry                = "export.retry"
	I18nExportRetryHint            = "export.retryHint"
	I18nExportSVG                  = "export.svg"
	I18nExportImageError           = "export.imageError"
	I18nExportFailed               = "export.failed"
	I18nExportRefreshFailed        = "export.refreshFailed"
	I18nFilterBarLabel             = "filter.bar.label"
	I18nFilterFacetApply           = "filter.facet.apply"
	I18nFilterFacetClear           = "filter.facet.clear"
	I18nFilterFacetClearAll        = "filter.facet.clearAll"
	I18nFilterFacetEmpty           = "filter.facet.empty"
	I18nFilterFacetError           = "filter.facet.error"
	I18nFilterFacetLoading         = "filter.facet.loading"
	I18nFilterFacetFilters         = "filter.facet.filters"
	I18nFilterFacetRemove          = "filter.facet.remove"
	I18nFilterFacetSearch          = "filter.facet.search"
	I18nFilterFacetSearchIn        = "filter.facet.searchIn"
	I18nFilterFacetStaged          = "filter.facet.staged"
	// Period chips (filter_chips component): the shared builder's add flow.
	I18nFilterChipsAdd          = "filter.chips.add"
	I18nFilterChipsAddDialog    = "filter.chips.addDialog"
	I18nFilterChipsSearchFields = "filter.chips.searchFields"
	I18nFilterCompareOff        = "filter.compare.off"
	I18nFilterComparePrevious   = "filter.compare.previous"
	I18nFilterCompareYearAgo    = "filter.compare.yearAgo"
	I18nFilterCompareCustom     = "filter.compare.custom"
	I18nFilterCompareStart      = "filter.compare.start"
	I18nFilterCompareEnd        = "filter.compare.end"
	I18nFilterAllTime           = "filter.period.allTime"
	I18nFilterApply             = "filter.period.apply"
	I18nFilterCancel            = "filter.period.cancel"
	I18nFilterCompleted         = "filter.period.completed"
	I18nFilterCustom            = "filter.period.custom"
	I18nFilterDateFormat        = "filter.period.dateFormat"
	I18nFilterDuration          = "filter.period.duration"
	I18nFilterFrom              = "filter.period.from"
	I18nFilterOpen              = "filter.period.open"
	I18nFilterPrevious          = "filter.period.previous"
	I18nFilterNext              = "filter.period.next"
	I18nFilterQuickSelect       = "filter.period.quickSelect"
	I18nFilterTo                = "filter.period.to"

	// Relative period presets rendered by the runtime's built-in catalog
	// (web/lens/src/controls/model.ts defaultPeriodPresets), which mirrors the
	// legacy HTMX picker's DefaultQuickRanges: current month, 30 days,
	// 12 months, current quarter, current fiscal year (yearToDate), then last
	// month, last quarter and last fiscal year (lastYear).
	I18nFilterPresetThisMonth    = "filter.period.preset.thisMonth"
	I18nFilterPresetLast30Days   = "filter.period.preset.last30days"
	I18nFilterPresetLast12Months = "filter.period.preset.last12months"
	I18nFilterPresetYearToDate   = "filter.period.preset.yearToDate"
	I18nFilterPresetLastMonth    = "filter.period.preset.lastMonth"
	I18nFilterPresetLastYear     = "filter.period.preset.lastYear"
	I18nFilterPresetThisQuarter  = "filter.period.preset.thisQuarter"
	I18nFilterPresetLastQuarter  = "filter.period.preset.lastQuarter"
	I18nPanelActions             = "panel.actions"
	I18nPanelCollapse            = "panel.collapse"
	I18nPanelCalculation         = "panel.calculation"
	I18nPanelCacheHit            = "panel.cacheHit"
	I18nPanelCacheMiss           = "panel.cacheMiss"
	I18nPanelError               = "panel.error"
	// Reason-specific replacements for the generic failure sentence, named
	// after the FailureReason the server classified. A catalogue that has not
	// been extended yet keeps its own translated I18nPanelError, so a host is
	// never dropped into an untranslated string by a newer server.
	I18nPanelErrorTimeout     = "panel.error.timeout"
	I18nPanelErrorCanceled    = "panel.error.canceled"
	I18nPanelEmpty            = "panel.empty"
	I18nPanelExpand           = "panel.expand"
	I18nPanelInfo             = "panel.info"
	I18nPanelInfoAbout        = "panel.infoAbout"
	I18nPanelFormula          = "panel.formula"
	I18nPanelFormulaShow      = "panel.formula.show"
	I18nPanelFormulaError     = "panel.formula.error"
	I18nPanelFormulaVariables = "panel.formula.variables"
	I18nPanelFormulaSource    = "panel.formula.source"
	I18nPanelFormulaNoValue   = "panel.formula.noValue"
	// Deprecated: the formula panel now opens with variables immediately on first hover, focus or click.
	I18nPanelFormulaMore   = "panel.formula.more"
	I18nPanelFormulaPerRow = "panel.formula.perRow"
	// The ƒ panel's switch between the formula's symbols and the values this
	// calculation substituted for them.
	I18nPanelFormulaView        = "panel.formula.view"
	I18nPanelFormulaViewSymbols = "panel.formula.viewSymbols"
	I18nPanelFormulaViewValues  = "panel.formula.viewValues"
	// A click on a substituted operand copies its full value.
	I18nPanelFormulaCopyHint       = "panel.formula.copyHint"
	I18nPanelFormulaCopied         = "panel.formula.copied"
	I18nPrintMethodology           = "print.methodology"
	I18nPanelMissing               = "panel.missing"
	I18nPanelOpenMetric            = "panel.openMetric"
	I18nPanelRetry                 = "panel.retry"
	I18nPanelTotal                 = "panel.total"
	I18nPanelUnsupported           = "panel.unsupported"
	I18nPanelUpdating              = "panel.updating"
	I18nPanelTrendNew              = "panel.trend.new"
	I18nPanelTrendNotAvailable     = "panel.trend.notAvailable"
	I18nPanelTrendBaseline         = "panel.trend.baseline"
	I18nPanelTrendPercentagePoints = "panel.trend.percentagePoints"
	I18nPrintAppendix              = "print.appendix"
	I18nPrintAppendixNote          = "print.appendixNote"
	I18nPrintBreakdown             = "print.breakdown"
	I18nPrintCategory              = "print.category"
	I18nPrintContents              = "print.contents"
	I18nPrintDefCalculated         = "print.defCalculated"
	I18nPrintDefConfigRequired     = "print.defConfigRequired"
	I18nPrintDefEmptySource        = "print.defEmptySource"
	I18nPrintDefProxy              = "print.defProxy"
	I18nPrintDefReconciliation     = "print.defReconciliation"
	I18nPrintDefUnavailable        = "print.defUnavailable"
	I18nPrintDefVerified           = "print.defVerified"
	I18nPrintFailed                = "print.failed"
	I18nPrintFigure                = "print.figure"
	I18nPrintGenerated             = "print.generated"
	I18nPrintKicker                = "print.kicker"
	I18nPrintLimitations           = "print.limitations"
	I18nPrintLimitationsFlag       = "print.limitationsFlag"
	I18nPrintLimitationsNote       = "print.limitationsNote"
	I18nPrintMethod                = "print.method"
	I18nPrintMissing               = "print.missing"
	I18nPrintNoData                = "print.noData"
	I18nPrintNote                  = "print.note"
	I18nPrintNoteProxy             = "print.noteProxy"
	I18nPrintNoteReconciliation    = "print.noteReconciliation"
	I18nPrintNoteUnavailable       = "print.noteUnavailable"
	I18nPrintOther                 = "print.other"
	I18nPrintPending               = "print.pending"
	I18nPrintPeriod                = "print.period"
	I18nPrintQuality               = "print.quality"
	I18nPrintQualityCount          = "print.qualityCount"
	I18nPrintQualityTerms          = "print.qualityTerms"
	I18nPrintSections              = "print.sections"
	I18nPrintSeriesTail            = "print.seriesTail"
	I18nPrintShare                 = "print.share"
	I18nPrintSnapshot              = "print.snapshot"
	I18nPrintSplitPart             = "print.splitPart"
	I18nPrintStage                 = "print.stage"
	I18nPrintSummary               = "print.summary"
	I18nPrintTarget                = "print.target"
	I18nPrintTimeLimit             = "print.timeLimit"
	I18nPrintToneAdverse           = "print.toneAdverse"
	I18nPrintToneFavourable        = "print.toneFavourable"
	I18nPrintToneNeutral           = "print.toneNeutral"
	I18nPrintTotal                 = "print.total"
	I18nPrintTruncated             = "print.truncated"
	I18nPrintTruncatedOf           = "print.truncatedOf"
	I18nPrintValue                 = "print.value"
	I18nPrintView                  = "print.view"
	// Sentences the printed report composes from a frame it has just printed:
	// the leading share, the largest deduction, the change across a series.
	// They carry placeholders so a catalogue keeps its own word order.
	I18nPrintFactPartition    = "print.factPartition"
	I18nPrintFactPartitionAll = "print.factPartitionAll"
	I18nPrintFactPair         = "print.factPair"
	I18nPrintFactProgress     = "print.factProgress"
	I18nPrintFactBridge       = "print.factBridge"
	I18nPrintFactBridgeBare   = "print.factBridgeBare"
	I18nPrintFactBridgeEnds   = "print.factBridgeEnds"
	I18nPrintFactSeries       = "print.factSeries"
	I18nPrintFactSeriesBare   = "print.factSeriesBare"
	I18nPrintFactTable        = "print.factTable"
	I18nPrintFactRows         = "print.factRows"
	I18nRuntimeDismiss        = "runtime.dismissNotice"
	I18nRuntimeLoadError      = "runtime.loadError"
	// Shown before a document exists, so the runtime falls back to its own
	// bundled wording; a host that translates them wins once the document lands.
	I18nRuntimeRetry           = "runtime.retry"
	I18nRuntimeSlowLoad        = "runtime.slowLoad"
	I18nTableActions           = "table.actions"
	I18nTableEmptyPage         = "table.emptyPage"
	I18nTableLoadingPage       = "table.loadingPage"
	I18nTableNext              = "table.next"
	I18nTableOpenRecord        = "table.openRecord"
	I18nTablePage              = "table.page"
	I18nTablePages             = "table.pages"
	I18nTablePrevious          = "table.previous"
	I18nTableRowCount          = "table.rowCount"
	I18nTableSearch            = "table.search"
	I18nTableSearchPlaceholder = "table.searchPlaceholder"
	I18nTableScrollLeft        = "table.scrollLeft"
	I18nTableScrollRight       = "table.scrollRight"
	I18nTableScrollRegion      = "table.scrollRegion"
	I18nTableFilteredTotal     = "table.filteredTotal"
	I18nTableAllRowsTotal      = "table.allRowsTotal"
	I18nTableFilteredRowCount  = "table.filteredRowCount"
	I18nTableSmallSample       = "table.smallSample"
	I18nTableSmallSampleShort  = "table.smallSampleShort"
	I18nTableTotal             = "table.total"
	I18nTableNotSummable       = "table.notSummable"
	I18nTableColumns           = "table.columns"
	I18nTableColumnsOther      = "table.columnsOther"
	I18nTableColumnsReset      = "table.columnsReset"
	I18nTableColumnsShowAll    = "table.columnsShowAll"
	I18nTableBooleanYes        = "table.boolean.yes"
	I18nTableBooleanNo         = "table.boolean.no"
	I18nShareCopied            = "share.copied"
	I18nShareCopy              = "share.copy"
	I18nShareError             = "share.error"
	I18nAvailConfig            = "availability.config_required"
	I18nAvailEmptySource       = "availability.empty_source"
	I18nAvailUnavailable       = "availability.unavailable"
	I18nConfCalculated         = "confidence.calculated"
	I18nConfProxy              = "confidence.proxy"
	I18nConfRequiresRecon      = "confidence.requires_reconciliation"
	I18nConfVerified           = "confidence.verified"
	I18nFlowDifference         = "flow.difference"
	I18nFlowEquals             = "flow.equals"
	I18nFlowMinus              = "flow.minus"
	I18nFlowPlus               = "flow.plus"
	I18nFlowStages             = "flow.stages"
	I18nHierAllocated          = "hierarchy.allocated"
	I18nHierDifference         = "hierarchy.difference"
	I18nHierUnallocated        = "hierarchy.unallocated"
	I18nPanelDuplicateKey      = "panel.duplicateKey"
	I18nPanelTrendComparison   = "panel.trend.comparison"
	I18nPanelMissingCol        = "panel.missingColumn"
	I18nRelAssociation         = "relationship.association"
	I18nRelDerivation          = "relationship.derivation"
	I18nRelReconciliation      = "relationship.reconciliation"
	I18nRelTypePrefix          = "relationship.type."
	I18nRelTypeAssociation     = I18nRelTypePrefix + string(MetricRelationshipAssociation)
	I18nRelTypeDerivation      = I18nRelTypePrefix + string(MetricRelationshipDerivation)
	I18nRelTypeReconciliation  = I18nRelTypePrefix + string(MetricRelationshipReconciliation)
	I18nSemanticsPrefix        = "explore.semantics."
	I18nSemanticsEvidence      = I18nSemanticsPrefix + string(SemanticsEvidence)
	I18nSemanticsPartn         = I18nSemanticsPrefix + string(SemanticsPartition)
	I18nSemanticsRecon         = I18nSemanticsPrefix + string(SemanticsReconciliation)
	I18nSemanticsSeries        = I18nSemanticsPrefix + string(SemanticsSeries)
)

// RuntimeLocaleKey maps a runtime wire key to the canonical host catalogue
// key. Hosts only provide translations; the SDK owns both the runtime key list
// and this deterministic naming convention.
func RuntimeLocaleKey(runtimeKey string) string {
	var key strings.Builder
	key.WriteString("Lens.Runtime.")
	for _, part := range strings.Split(runtimeKey, ".") {
		if part == "" {
			continue
		}
		first, size := utf8.DecodeRuneInString(part)
		key.WriteRune(unicode.ToUpper(first))
		key.WriteString(part[size:])
	}
	return key.String()
}

// RuntimeI18nKeys lists every translation key the runtime resolves, sorted.
// Producers can range over it to assert their catalogue is complete.
func RuntimeI18nKeys() []string {
	keys := []string{
		I18nDrillExpired,
		I18nPanelErrorExpired,
		I18nDrillRecalculate,
		I18nDrillRecalculateFailed,
		I18nDrillRecalculated,
		I18nExploreAbout,
		I18nExploreConstraint,
		I18nExploreMeasure,
		I18nExploreOriginDrill,
		I18nExplorePeriod,
		I18nExploreRatio,
		I18nExploreRatioOver,
		I18nExploreSaveContextBlocked,
		I18nExploreSaveDimensionUnsupported,
		I18nExploreSaveDrillConflict,
		I18nExploreSaveLevelUndeclared,
		I18nExploreSaveNotReport,
		I18nExploreSaveSourceCannot,
		I18nExploreSaveInvestigation,
		I18nReportInvestigationAddPending,
		I18nReportInvestigationAddRetry,
		I18nReportInvestigationAdded,
		I18nReportInvestigationConstraints,
		I18nReportInvestigationDescription,
		I18nReportInvestigationDone,
		I18nReportInvestigationDraftSaved,
		I18nReportInvestigationName,
		I18nReportInvestigationNoConstraints,
		I18nReportInvestigationPeriod,
		I18nReportInvestigationPublish,
		I18nReportInvestigationPublishAdd,
		I18nReportInvestigationPublished,
		I18nReportInvestigationRefreshNote,
		I18nReportInvestigationSaveDraft,
		I18nReportInvestigationSaveFailed,
		I18nReportInvestigationSource,
		I18nReportInvestigationTitle,
		I18nContextBack,
		I18nContextDrillUnavailable,
		I18nContextExportUnavailable,

		I18nContextScopeReport,
		I18nContextScopeDashboard,
		I18nContextScopeSection,
		I18nContextScopeCard,
		I18nContextScopeGroup,
		I18nContextScopeHost,

		I18nContextCard,
		I18nContextConflict,
		I18nContextLocal,
		I18nContextReportPeriods,
		I18nContextReset,
		I18nContextSave,
		I18nContextSaveFailed,
		I18nContextSection,
		I18nContextUnsupported,
		I18nContextUseDashboard,

		I18nReportVersionUpdateAvailable,
		I18nReportVersionUpdate,
		I18nReportVersionKeep,
		I18nReportVersionUpdateFailed,
		I18nReportVersionIncompatible,

		I18nReportUnavailableDeleted, I18nReportUnavailableForbidden, I18nReportUnavailableTitle,
		I18nReportActionMenu, I18nReportActionOpen, I18nReportActionEdit, I18nReportActionConfigure,
		I18nReportActionCopy, I18nReportActionRemove, I18nReportActionFailed,
		I18nReportCardCalculated, I18nReportCardFailed, I18nReportCardRetry,
		I18nPanelRendererUnavailable,

		I18nReportLeaveDiscardFailed,
		I18nReportProposalInvalid,

		I18nReportEditorAdd,
		I18nReportEditorAdded,
		I18nReportEditorCancel,
		I18nReportEditorCancelled,
		I18nReportEditorCaption,
		I18nReportEditorCardPeriod,
		I18nReportEditorConfigureApply,
		I18nReportEditorConfigureHint,
		I18nReportEditorConfigureTitle,
		I18nReportEditorConflict,
		I18nReportEditorConflictCopy,
		I18nReportEditorConflictKeep,
		I18nReportEditorConflictReload,
		I18nReportEditorDraft,
		I18nReportEditorEditReportTitle,
		I18nReportEditorEditShared,
		I18nReportEditorImpact,
		I18nReportEditorImpactCopy,
		I18nReportEditorImpactCount,
		I18nReportEditorMove,
		I18nReportEditorMoveHint,
		I18nReportEditorMoved,
		I18nReportEditorName,
		I18nReportEditorPeriodCustom,
		I18nReportEditorPeriodDays,
		I18nReportEditorPeriodMonths,
		I18nReportEditorPeriodEnd,
		I18nReportEditorPeriodInherit,
		I18nReportEditorPeriodInvalid,
		I18nReportEditorPeriodLabel,
		I18nReportEditorPeriodLocal,
		I18nReportEditorPeriodStart,
		I18nReportEditorProposalApplied,
		I18nReportEditorPublish,
		I18nReportEditorRemove,
		I18nReportEditorRemoveShort,
		I18nReportEditorRemoved,
		I18nReportEditorResized,
		I18nReportEditorSaveChanges,
		I18nReportEditorSaveDraft,
		I18nReportEditorSaveFailed,
		I18nReportEditorSaved,
		I18nReportEditorSaving,
		I18nReportEditorUnsaved,
		I18nReportEditorUpToDate,
		I18nReportEditorWidth,
		I18nReportEditorWidthLabel,
		I18nReportEditorWidthValue,
		I18nReportLeaveDescription,
		I18nReportLeaveDiscard,
		I18nReportLeaveSaveFailed,
		I18nReportLeaveStay,
		I18nReportLeaveTitle,
		I18nReportProposalAdd,
		I18nReportProposalApply,
		I18nReportProposalChange,
		I18nReportProposalNone,
		I18nReportProposalOpenAsDraft,
		I18nReportProposalRegenerate,
		I18nReportProposalReject,
		I18nReportProposalRemove,
		I18nReportProposalStale,
		I18nReportProposalTitle,
		I18nReportDefinitionConflict,
		I18nReportDefinitionContextHint,
		I18nReportDefinitionDefaults,
		I18nReportDefinitionFilters,
		I18nReportDefinitionName,
		I18nReportDefinitionNoDefaults,
		I18nReportDefinitionNoFilters,
		I18nReportDefinitionOrigin,
		I18nReportDefinitionParameters,
		I18nReportDefinitionParametersHint,
		I18nReportDefinitionPreview,
		I18nReportDefinitionPreviewContext,
		I18nReportDefinitionPreviewDefaults,
		I18nReportDefinitionPreviewUnsaved,
		I18nReportDefinitionPreviewWith,
		I18nReportDefinitionSaveSlice,
		I18nReportDefinitionSliceSaved,
		I18nReportEditorImpactCurrent,
		I18nReportEditorImpactList,
		I18nReportProposalHidePreview,
		I18nReportProposalPreparing,
		I18nReportProposalPreview,
		I18nReportProposalSharedKept,
		I18nReportProposalShowPreview,
		I18nReportProposalStaleWhilePreparing,

		I18nReportPickerAddNone,
		I18nReportPickerGenerateTitle,
		I18nReportPickerGenerateHint,
		I18nReportPickerGenerateLabel,
		I18nReportPickerGeneratePlaceholder,
		I18nReportPickerGenerateSubmit,
		I18nReportPickerGenerateStop,
		I18nReportPickerGenerateFailed,
		I18nReportPickerGenerateRetry,
		I18nReportPickerGenerateCreated,
		I18nReportPickerGenerateNew,
		I18nReportPickerGenerateStageStarting,
		I18nReportPickerGenerateStageSchema,
		I18nReportPickerGenerateStageGenerating,
		I18nReportPickerGenerateStageValidating,

		I18nReportDestinationConfirm,
		I18nReportDestinationDescription,
		I18nReportDestinationEmpty,
		I18nReportDestinationFailed,
		I18nReportDestinationList,
		I18nReportDestinationLoadFailed,
		I18nReportDestinationLoading,
		I18nReportDestinationNew,
		I18nReportDestinationPlaced,
		I18nReportDestinationSearch,
		I18nReportDestinationTitle,
		I18nReportPickerAdd,
		I18nReportPickerAddAnother,
		I18nReportPickerAddFailed,
		I18nReportPickerAdding,
		I18nReportPickerBack,
		I18nReportPickerCancel,
		I18nReportPickerCompound,
		I18nReportPickerCount,
		I18nReportPickerDescription,
		I18nReportPickerEmpty,
		I18nReportPickerList,
		I18nReportPickerLoadFailed,
		I18nReportPickerLoadMore,
		I18nReportPickerLoading,
		I18nReportPickerNoMatches,
		I18nReportPickerNone,
		I18nReportPickerOwnershipPersonal,
		I18nReportPickerOwnershipShared,
		I18nReportPickerOwnershipSharedBy,
		I18nReportPickerOwnershipSystem,
		I18nReportPickerPlaced,
		I18nReportPickerPreview,
		I18nReportPickerPreviewFailed,
		I18nReportPickerPreviewLoading,
		I18nReportPickerPreviewOf,
		I18nReportPickerRestriction,
		I18nReportPickerRetry,
		I18nReportPickerScopeAll,
		I18nReportPickerScopePersonal,
		I18nReportPickerScopeShared,
		I18nReportPickerScopeLabel,
		I18nReportPickerSearch,
		I18nReportPickerSelectReport,
		I18nReportPickerTitle,

		I18nCalendarAnnRange, I18nCalendarAnnStart, I18nCalendarHintEnd, I18nCalendarHintStart,
		I18nCalendarLabel, I18nCalendarNextMonth, I18nCalendarPrevMonth,
		I18nCalendarChooseMonth, I18nCalendarNextPage, I18nCalendarPrevPage,
		I18nCalendarQuarter, I18nCalendarAvailableFrom, I18nCalendarAvailableUntil,
		I18nCascadeCheckpoint, I18nCascadeOpenStage, I18nCascadeResult, I18nCascadeStages,
		I18nFilterBarLabel, I18nFilterAllTime, I18nFilterApply, I18nFilterCancel,
		I18nFilterFacetApply, I18nFilterFacetClear, I18nFilterFacetClearAll, I18nFilterFacetEmpty, I18nFilterFacetError,
		I18nFilterFacetFilters, I18nFilterFacetLoading, I18nFilterFacetRemove, I18nFilterFacetSearch,
		I18nFilterFacetSearchIn, I18nFilterFacetStaged,
		I18nFilterChipsAdd, I18nFilterChipsAddDialog, I18nFilterChipsSearchFields,
		I18nFilterCompareOff, I18nFilterComparePrevious, I18nFilterCompareYearAgo,
		I18nFilterCompareCustom, I18nFilterCompareStart, I18nFilterCompareEnd,
		I18nFilterCompleted, I18nFilterCustom,
		I18nFilterDateFormat, I18nFilterDuration,
		I18nFilterFrom, I18nFilterOpen, I18nFilterPrevious, I18nFilterNext, I18nFilterQuickSelect, I18nFilterTo,
		I18nFilterPresetThisMonth, I18nFilterPresetLast30Days, I18nFilterPresetLast12Months,
		I18nFilterPresetYearToDate, I18nFilterPresetLastMonth, I18nFilterPresetLastYear,
		I18nFilterPresetThisQuarter, I18nFilterPresetLastQuarter,
		I18nChartBoxplotMin, I18nChartBoxplotQ1, I18nChartBoxplotMedian, I18nChartBoxplotQ3, I18nChartBoxplotMax,
		I18nChartCollapseOther, I18nChartDrillHint, I18nChartFilterHint, I18nChartCrossFilterSource, I18nChartError, I18nChartGaugeRange, I18nChartGaugeValue, I18nChartData, I18nChartLabel,
		I18nChartAllSeriesHidden, I18nChartShowAllSeries,
		I18nChartLegendControl, I18nChartLegendHideAll, I18nChartLegendInvert,
		I18nChartLegendMore, I18nChartLegendCollapse,
		I18nChartLegendOverlays, I18nChartLegendToggleOverlay, I18nChartLegendSearch,
		I18nChartLegendToggleHint,
		I18nChartLegendShowAll, I18nChartLogScale, I18nChartLogScaleHint, I18nChartMovingAverage,
		I18nChartOpenMark, I18nChartOther, I18nChartRegression, I18nChartResetZoom,
		I18nChartSeriesCurrent, I18nChartSeriesPrevious, I18nChartSeriesTrend, I18nChartSeriesMovingAverage, I18nChartSeriesEstimate,
		I18nChartSeriesYTD, I18nChartSeriesForecast, I18nChartSeriesForecastLower, I18nChartSeriesForecastConfidence,
		I18nDashboardEmpty, I18nDashboardTabs, I18nDashboardUpdated, I18nDashboardRecompute, I18nDashboardRecomputeHint, I18nDashboardRecomputing, I18nDrillClose, I18nDrillReset,
		I18nDashboardEdit, I18nDashboardEditStarted, I18nDashboardEditEnded, I18nDashboardEditToolbar,
		I18nDashboardEditPreviewPending, I18nDashboardEditPreviewLoading, I18nDashboardEditPreviewFailed, I18nDashboardEditLoadFailed,
		I18nDashboardEmptyTitle, I18nDashboardEmptyHint, I18nDashboardEmptyHintEditable,
		I18nFilterMore,
		I18nDocumentRefetch, I18nDocumentRetry,
		I18nDrawerClose, I18nDrawerEyebrow, I18nDrawerLabel,
		I18nExploreBack, I18nExploreBreakdown, I18nExploreChooseView, I18nExploreClose,
		I18nExploreCopied, I18nExploreCopyValue, I18nExploreExpand,
		I18nExploreNoDetail, I18nExploreOpenBreak,
		I18nExplorePanel, I18nExplorePath, I18nExplorePathLabel,
		I18nExploreSegment, I18nExploreShareTotal,
		I18nExploreUnavail, I18nExploreViewAs, I18nExploreViews,
		I18nMapAttribution, I18nPanelComparisonUnsupported,
		I18nFocusBackToParent, I18nFocusMoreViews, I18nFocusPath,
		I18nFocusSourceData, I18nFocusSourceLoad, I18nFocusSourceRows, I18nFocusSourceUnav,
		I18nFocusToParent, I18nFocusViewAs,
		I18nExportDashboard, I18nExportData, I18nExportMenu, I18nExportPanel, I18nExportReport,
		I18nExportPending, I18nExportRetry, I18nExportRetryHint, I18nExportPNG, I18nExportSVG, I18nExportImageError, I18nExportFailed, I18nExportRefreshFailed,
		I18nPanelCalculation, I18nPanelCacheHit, I18nPanelCacheMiss,
		I18nPanelActions, I18nPanelCollapse, I18nPanelEmpty, I18nPanelError, I18nPanelErrorTimeout, I18nPanelErrorCanceled,
		I18nPanelExpand, I18nPanelInfo, I18nPanelInfoAbout, I18nPanelFormula, I18nPanelFormulaShow, I18nPanelFormulaError,
		I18nPanelFormulaVariables, I18nPanelFormulaSource,
		I18nPanelFormulaNoValue, I18nPanelFormulaPerRow,
		I18nPanelFormulaView, I18nPanelFormulaViewSymbols, I18nPanelFormulaViewValues,
		I18nPanelFormulaCopyHint, I18nPanelFormulaCopied, I18nPrintMethodology, I18nPanelMissing, I18nPanelOpenMetric,
		I18nPanelRetry, I18nPanelTotal, I18nPanelUnsupported, I18nPanelUpdating,
		I18nPanelTrendNew, I18nPanelTrendNotAvailable, I18nPanelTrendPercentagePoints,
		I18nPanelTrendBaseline,
		I18nPrintAppendix, I18nPrintAppendixNote, I18nPrintBreakdown, I18nPrintCategory,
		I18nPrintContents, I18nPrintFailed, I18nPrintFigure,
		I18nPrintDefCalculated, I18nPrintDefConfigRequired, I18nPrintDefEmptySource,
		I18nPrintDefProxy, I18nPrintDefReconciliation, I18nPrintDefUnavailable, I18nPrintDefVerified,
		I18nPrintGenerated, I18nPrintKicker, I18nPrintLimitations, I18nPrintLimitationsFlag,
		I18nPrintLimitationsNote, I18nPrintMethod, I18nPrintMissing,
		I18nPrintNoData, I18nPrintNote, I18nPrintNoteProxy, I18nPrintNoteReconciliation,
		I18nPrintNoteUnavailable, I18nPrintOther, I18nPrintPending, I18nPrintPeriod,
		I18nPrintQuality, I18nPrintQualityCount, I18nPrintQualityTerms,
		I18nPrintSections, I18nPrintSeriesTail, I18nPrintShare, I18nPrintSnapshot, I18nPrintSummary,
		I18nPrintTarget, I18nPrintTimeLimit, I18nPrintTotal, I18nPrintTruncated, I18nPrintTruncatedOf,
		I18nPrintSplitPart, I18nPrintStage,
		I18nPrintToneAdverse, I18nPrintToneFavourable, I18nPrintToneNeutral,
		I18nPrintValue, I18nPrintView,
		I18nPrintFactPartition, I18nPrintFactPartitionAll, I18nPrintFactPair, I18nPrintFactProgress,
		I18nPrintFactBridge, I18nPrintFactBridgeBare, I18nPrintFactBridgeEnds,
		I18nPrintFactSeries, I18nPrintFactSeriesBare, I18nPrintFactTable, I18nPrintFactRows,
		I18nRuntimeDismiss, I18nRuntimeLoadError, I18nRuntimeRetry, I18nRuntimeSlowLoad,
		I18nTableActions, I18nTableEmptyPage, I18nTableLoadingPage, I18nTableNext, I18nTableOpenRecord,
		I18nTablePage, I18nTablePages, I18nTablePrevious, I18nTableRowCount, I18nTableSearch, I18nTableSearchPlaceholder, I18nTableScrollLeft, I18nTableScrollRight,
		I18nTableSmallSample, I18nTableSmallSampleShort, I18nTableTotal, I18nTableNotSummable, I18nTableColumns, I18nTableColumnsOther, I18nTableColumnsReset, I18nTableColumnsShowAll, I18nTableBooleanYes, I18nTableBooleanNo, I18nTableScrollRegion, I18nTableFilteredTotal, I18nTableAllRowsTotal, I18nTableFilteredRowCount,
		I18nShareCopied, I18nShareCopy, I18nShareError,
		I18nSemanticsEvidence, I18nSemanticsPartn, I18nSemanticsRecon, I18nSemanticsSeries,
		I18nAvailConfig, I18nAvailEmptySource, I18nAvailUnavailable,
		I18nConfCalculated, I18nConfProxy, I18nConfRequiresRecon, I18nConfVerified,
		I18nFlowDifference, I18nFlowEquals, I18nFlowMinus, I18nFlowPlus, I18nFlowStages,
		I18nHierAllocated, I18nHierDifference, I18nHierUnallocated,
		I18nPanelDuplicateKey, I18nPanelMissingCol, I18nPanelTrendComparison,
		I18nRelAssociation, I18nRelDerivation, I18nRelReconciliation,
		I18nRelTypeAssociation, I18nRelTypeDerivation, I18nRelTypeReconciliation,
	}
	sort.Strings(keys)
	return keys
}
