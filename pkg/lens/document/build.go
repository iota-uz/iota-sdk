package document

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/lens"
	"github.com/iota-uz/iota-sdk/pkg/lens/action"
	lenscolor "github.com/iota-uz/iota-sdk/pkg/lens/color"
	"github.com/iota-uz/iota-sdk/pkg/lens/explore"
	"github.com/iota-uz/iota-sdk/pkg/lens/format"
	"github.com/iota-uz/iota-sdk/pkg/lens/formula"
	"github.com/iota-uz/iota-sdk/pkg/lens/frame"
	"github.com/iota-uz/iota-sdk/pkg/lens/panel"
	"github.com/iota-uz/iota-sdk/pkg/lens/runtime"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type BuildOptions struct {
	SnapshotID  string
	GeneratedAt time.Time
	Locale      string
	InlineDepth int
	Endpoints   Endpoints
	I18n        map[string]string
	Theme       Theme
	// CurrencySymbolResolver receives the uppercase currency code and effective
	// document locale. A blank return uses the SDK's locale-specific default.
	CurrencySymbolResolver func(code, locale string) string
	// Header supplies the optional document identity block rendered above the
	// dashboard body. Drawer-hosted documents suppress it because drawer chrome
	// owns that identity.
	Header *DocumentHeader
	// Filters declares the dashboard's controls; the producer supplies the
	// normalized current value and localized labels. See Filter.
	Filters []Filter
	// Drawer, when set, marks this document as drawer-hosted: the drawer chrome
	// renders this identity block once in its top bar, and the document's own
	// dashboard heading is suppressed (Meta.Title cleared) so the heading is not
	// stated twice.
	Drawer   *DrawerHeader
	URLState *URLStateContract
	// DeferPanels builds panel/layout metadata without requiring primary frames.
	// The resulting panels are loaded independently from Endpoints.Panel.
	DeferPanels bool
}

func Build(spec lens.DashboardSpec, result *runtime.Result, opts BuildOptions) (*DashboardDocument, error) {
	const op serrors.Op = "lens/document.Build"
	if result == nil {
		return nil, serrors.Wrap(op, fmt.Errorf("runtime result is required"))
	}
	if err := runtime.Validate(spec); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if opts.InlineDepth < 0 {
		return nil, serrors.Wrap(op, fmt.Errorf("inline depth cannot be negative"))
	}

	snapshotID := strings.TrimSpace(opts.SnapshotID)
	if snapshotID == "" {
		var err error
		snapshotID, err = newSnapshotID()
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
	}
	generatedAt := opts.GeneratedAt
	if generatedAt.IsZero() {
		generatedAt = result.StartedAt
	}
	if generatedAt.IsZero() {
		generatedAt = time.Now().UTC()
	}
	locale := strings.TrimSpace(opts.Locale)
	if locale == "" {
		locale = strings.TrimSpace(result.Locale)
	}

	resolveSymbol := func(code string) string {
		if opts.CurrencySymbolResolver != nil {
			if symbol := strings.TrimSpace(opts.CurrencySymbolResolver(code, locale)); symbol != "" {
				return symbol
			}
		}
		return defaultCurrencySymbol(code, locale)
	}

	doc := &DashboardDocument{
		Version:      ContractVersion,
		SnapshotID:   snapshotID,
		Meta:         Meta{DashboardID: spec.ID, Title: spec.Title, GeneratedAt: generatedAt, Locale: locale},
		Header:       opts.Header,
		Layout:       Layout{Rows: make([]LayoutRow, 0, len(spec.Rows))},
		Panels:       make([]Panel, 0),
		Frames:       make(map[FrameRef]Frame),
		Drill:        Drill{Edges: make(map[NodeKey]Level), InlineDepth: opts.InlineDepth},
		Perspectives: make([]Perspective, 0),
		Filters:      cloneFilters(opts.Filters),
		Endpoints:    opts.Endpoints,
		I18n:         cloneStrings(opts.I18n),
		Theme:        cloneTheme(opts.Theme),
		URLState:     opts.URLState,
	}
	doc.ActiveFilters, doc.ResetFiltersURL = buildActiveFilters(spec.Drill)
	if doc.I18n == nil {
		doc.I18n = make(map[string]string)
	}
	if opts.Drawer != nil {
		doc.Drawer = opts.Drawer
		doc.Header = nil
		// The drawer chrome owns the heading; clearing the document title stops
		// the dashboard body from repeating it. "An empty title lets a host page
		// own the heading" is the renderer's documented contract for this.
		doc.Meta.Title = ""
	}

	hosts := explorerHosts(spec.Explorers)
	for _, rowSpec := range spec.Rows {
		layoutRow := LayoutRow{Heading: rowSpec.Heading, Class: rowSpec.Class, Anchor: rowSpec.Anchor, Panels: make([]LayoutItem, 0)}
		for _, panelSpec := range rowSpec.Panels {
			if err := appendPanelTree(doc, panelSpec, result, hosts, &layoutRow, nil, opts.DeferPanels, resolveSymbol); err != nil {
				return nil, serrors.Wrap(op, err)
			}
		}
		doc.Layout.Rows = append(doc.Layout.Rows, layoutRow)
	}
	for _, explorerSpec := range spec.Explorers {
		if err := buildExplorer(doc, explorerSpec, result, resolveSymbol); err != nil {
			return nil, serrors.Wrap(op, err)
		}
	}
	if err := doc.Validate(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return doc, nil
}

// appendPanelTree walks a panel spec tree, flattening it into wire panels and
// layout items. groups is the nested-container chain accumulated so far,
// ordered outermost -> innermost: StatGroup and Tabs each append their own
// descriptor (Tabs additionally sets the per-child Tab on its own copy); every
// other container passes the chain through unchanged. Each recursive step
// clones the chain before appending so sibling subtrees never alias one
// another's slice.
func appendPanelTree(
	doc *DashboardDocument,
	spec panel.Spec,
	result *runtime.Result,
	hosts map[string]explore.Spec,
	row *LayoutRow,
	groups []LayoutGroup,
	deferPanels bool,
	resolveSymbol func(string) string,
) error {
	if spec.Kind.IsContainer() {
		//nolint:exhaustive // Only stat groups and tabs become wire containers; the rest flatten.
		switch spec.Kind {
		case panel.KindGrid:
			chain := appendGroup(groups, LayoutGroup{ID: spec.ID, Kind: LayoutGroupGrid, Label: spec.Title, Caption: spec.Description, FilterContext: spec.FilterContext, Unavailable: GroupUnavailable(spec.Unavailable), Span: containerSpan(spec)})
			for _, child := range spec.Children {
				if err := appendPanelTree(doc, child, result, hosts, row, chain, deferPanels, resolveSymbol); err != nil {
					return err
				}
			}
			return nil
		case panel.KindStatGroup:
			descriptor := LayoutGroup{
				ID: spec.ID, Kind: LayoutGroupMetrics, Label: spec.Title,
				Caption: strings.TrimSpace(spec.Description),
				Layout:  groupLayout(spec.GroupLayout), Span: containerSpan(spec),
				// A uniform-status group hoists its single chip to the heading
				// row; per-metric chips then drop for the members below.
				Status: buildStatus(spec),
			}
			chain := appendGroup(groups, descriptor)
			for _, child := range spec.Children {
				if err := appendPanelTree(doc, child, result, hosts, row, chain, deferPanels, resolveSymbol); err != nil {
					return err
				}
			}
			return nil
		case panel.KindTabs:
			base := LayoutGroup{
				ID: spec.ID, Kind: LayoutGroupTabs, Label: spec.Title,
				Caption: strings.TrimSpace(spec.Description), Span: containerSpan(spec),
			}
			for index, child := range spec.Children {
				tab := base
				tab.Tab = strings.TrimSpace(child.Title)
				if tab.Tab == "" {
					tab.Tab = fmt.Sprintf("%s %d", spec.ID, index+1)
				}
				chain := appendGroup(groups, tab)
				if err := appendPanelTree(doc, child, result, hosts, row, chain, deferPanels, resolveSymbol); err != nil {
					return err
				}
			}
			return nil
		default:
			for _, child := range spec.Children {
				if err := appendPanelTree(doc, child, result, hosts, row, groups, deferPanels, resolveSymbol); err != nil {
					return err
				}
			}
			return nil
		}
	}
	kind, err := PanelKindOf(spec.Kind)
	if err != nil {
		return fmt.Errorf("panel %s: %w", spec.ID, err)
	}
	panelResult := result.Panel(spec.ID)
	deferred := deferPanels
	if panelResult == nil && !deferred {
		return fmt.Errorf("panel %s is missing from runtime result", spec.ID)
	}
	if !deferred && panelResult.Error != nil {
		return fmt.Errorf("panel %s runtime result: %w", spec.ID, panelResult.Error)
	}
	if !deferred && (panelResult.Frames == nil || panelResult.Frames.Primary() == nil) {
		return fmt.Errorf("panel %s has no primary frame", spec.ID)
	}
	frameRef := FrameRef("panel:" + spec.ID)
	wireFrame := Frame{}
	if !deferred {
		var err error
		wireFrame, err = buildPanelFrame(spec, panelResult.Frames.Primary())
		if err != nil {
			return fmt.Errorf("panel %s: %w", spec.ID, err)
		}
		doc.Frames[frameRef] = wireFrame
	}
	actions := panelActions(spec)
	columns := buildTableColumns(spec, resolveSymbol)
	semantics := inferSemantics(kind)
	// Evidence is a claim about the panel's rows: each one is a source record
	// with a leaf link. An aggregate table whose interactions live outside the
	// wire contract (e.g. renderer-local HTMX actions) is series-shaped data
	// in a tabular encoding, and must not be forced into the evidence
	// invariant that Validate enforces.
	if semantics == SemanticsEvidence && !hasLeafAction(actions) && !hasLeafTableColumnAction(columns) {
		semantics = SemanticsSeries
	}
	var metricFlow *MetricFlowConfig
	var metricHierarchy *MetricHierarchyConfig
	var metricRelationship *MetricRelationshipConfig
	var radial *RadialConfig
	var mapConfig *MapConfig
	//nolint:exhaustive // Only the three metric kinds carry a metric config.
	switch kind {
	case PanelKindMetricFlow:
		metricFlow = buildMetricFlow(spec)
	case PanelKindMetricHierarchy:
		metricHierarchy = buildMetricHierarchy(spec)
	case PanelKindMetricRelationship:
		metricRelationship = buildMetricRelationship(spec)
		semantics = metricRelationshipSemantics(metricRelationship)
	case PanelKindRadial:
		radial = buildRadial(spec)
		if radial != nil && radial.Mode == RadialModePartition {
			semantics = SemanticsPartition
			if deferred {
				// A ring's Total is the whole its rows reconcile against, and a
				// deferred panel has no rows yet — the figure here came from the
				// layout skeleton, so every slice would print its amount as a
				// percentage of a placeholder. Zero means "reconcile against the
				// rows", which is what the runtime does until the real whole
				// arrives with the panel.
				for index := range radial.Rings {
					radial.Rings[index].Total = 0
				}
			}
		}
	case PanelKindMap:
		mapConfig = buildMap(spec)
	}
	var drillRoot *NodeKey
	if explorerSpec, ok := hosts[spec.ID]; ok {
		if deferred {
			doc.Frames[frameRef] = Frame{Columns: []Column{}, Rows: [][]any{}}
		}
		semantics = defaultExplorerSemantics(explorerSpec, semantics)
		key := explorerRootKey(explorerSpec.ID)
		drillRoot = &key
	}
	doc.Panels = append(doc.Panels, Panel{
		ID: spec.ID, Kind: kind, Title: spec.Title, Semantics: semantics, Frame: frameRef,
		Encoding: func() Encoding {
			if deferred {
				return declaredEncoding(spec.Fields)
			}
			return buildEncoding(spec.Fields, wireFrame)
		}(), Format: buildFormats(spec, resolveSymbol), Total: func() *float64 {
			// Same reasoning as the ring totals below: a badge total is computed
			// from rows, a deferred panel has none yet, and the figure standing
			// here came from the layout skeleton — «Итого: 10 UZS» over a donut
			// whose slices add up to 92 млрд. The frame carries the real total
			// when the panel arrives and the runtime prefers it, so the honest
			// shell states no total rather than a placeholder one.
			if deferred {
				return nil
			}
			return spec.TotalBadgeValue
		}(), Columns: columns, Table: buildTableOptions(spec),
		DrillRoot: drillRoot, Actions: actions,
		Accent: panelAccent(spec), Status: buildStatus(spec), Caption: strings.TrimSpace(spec.Description),
		Info:     strings.TrimSpace(spec.Info),
		Formula:  buildFormula(spec.ID, spec.Formula, resolveSymbol),
		Headline: spec.HeadlineValue, Trend: buildTrend(spec), Presentation: buildPresentation(spec),
		ValueAxis: buildValueAxis(spec.ValueAxis),
		Sparkline: buildSparkline(spec), Target: buildTarget(spec), Temporal: buildTemporal(spec),
		MetricFlow: metricFlow, MetricHierarchy: metricHierarchy, MetricRelationship: metricRelationship,
		Radial: radial, Map: mapConfig,
		Confidence: Confidence(spec.Confidence), Availability: Availability(spec.Availability), Deferred: deferred,
		Terminal: spec.Terminal, ComparisonUnsupported: spec.ComparisonUnsupported,
		Renderer: buildRenderer(spec.Renderer),
		Ratio:    buildRatio(spec.Ratio),
	})
	span := spec.Span
	if span == 0 {
		span = 6
	}
	row.Panels = append(row.Panels, LayoutItem{
		PanelID: spec.ID, Span: span, Groups: append([]LayoutGroup(nil), groups...),
	})
	labels := seriesLabels(spec, wireFrame, semantics)
	for index, color := range spec.Colors {
		if strings.TrimSpace(color) == "" {
			continue
		}
		doc.Theme.Series[fmt.Sprintf("%s:%d", spec.ID, index)] = color
		// Chart renderers that resolve a slice/series color from its own name
		// (a partition's category) cannot see the panel-scoped index key, so
		// publish the label alias too. The first panel to claim a label wins:
		// a later panel reusing the same category keeps the color already
		// established for it instead of silently recoloring both.
		if index < len(labels) {
			if label := strings.TrimSpace(labels[index]); label != "" {
				if _, taken := doc.Theme.Series[label]; !taken {
					doc.Theme.Series[label] = color
				}
			}
		}
	}
	return nil
}

func buildTableOptions(spec panel.Spec) *TableOptions {
	if spec.Kind != panel.KindTable || spec.Table == nil {
		return nil
	}
	return &TableOptions{Searchable: spec.Table.Searchable}
}

// drill graph consumed by the React Lens runtime.
func seriesLabels(spec panel.Spec, wireFrame Frame, semantics Semantics) []string {
	bySeries := semantics == SemanticsSeries &&
		!spec.Fields.Series.Empty() &&
		!spec.Presentation.ColorByCategory
	field := spec.Fields.Label
	if bySeries {
		field = spec.Fields.Series
	} else if field.Empty() {
		field = spec.Fields.Category
	}
	if field.Empty() {
		return nil
	}
	column := -1
	for index, item := range wireFrame.Columns {
		if item.Name == field.Name() {
			column = index
			break
		}
	}
	if column < 0 {
		return nil
	}
	seen := map[string]bool{}
	labels := make([]string, 0, len(wireFrame.Rows))
	for _, row := range wireFrame.Rows {
		label := ""
		if column < len(row) {
			if value, ok := row[column].(string); ok {
				label = value
			}
		}
		if !bySeries {
			labels = append(labels, label)
			continue
		}
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		labels = append(labels, label)
	}
	return labels
}

// appendGroup returns a fresh chain with descriptor appended after chain,
// always allocating a new backing array so sibling subtrees that received the
// same parent chain never alias each other's slice.
func appendGroup(chain []LayoutGroup, descriptor LayoutGroup) []LayoutGroup {
	next := make([]LayoutGroup, 0, len(chain)+1)
	next = append(next, chain...)
	return append(next, descriptor)
}

func containerSpan(spec panel.Spec) int {
	if spec.Span >= 1 && spec.Span <= 12 {
		return spec.Span
	}
	return 12
}

func groupLayout(layout panel.GroupLayout) LayoutGroupLayout {
	if layout == panel.GroupRows {
		return LayoutGroupRows
	}
	return LayoutGroupColumns
}

func panelAccent(spec panel.Spec) string {
	if accent := strings.TrimSpace(spec.Chrome.AccentColor); accent != "" {
		return accent
	}
	if len(spec.Colors) > 0 {
		return strings.TrimSpace(spec.Colors[0])
	}
	return ""
}

func buildStatus(spec panel.Spec) *PanelStatus { return convertStatus(spec.Status) }

// convertStatus maps a Go-side status chip onto the wire, dropping a labelless
// declaration. Levels and panels share it.
func convertStatus(source *panel.StatusSpec) *PanelStatus {
	if source == nil || strings.TrimSpace(source.Label) == "" {
		return nil
	}
	status := PanelStatus{Label: source.Label}
	switch source.Tone {
	case panel.StatusPositive:
		status.Tone = StatusTonePositive
	case panel.StatusWarning:
		status.Tone = StatusToneWarning
	case panel.StatusNeutral:
		status.Tone = StatusToneNeutral
	}
	return &status
}

func buildTrend(spec panel.Spec) *PanelTrend {
	if spec.Trend == nil {
		return nil
	}
	return &PanelTrend{
		Percent: spec.Trend.Percent, Label: spec.Trend.Label,
		Polarity: TrendPolarity(spec.Trend.Polarity), Invert: spec.Trend.Invert,
		AbsoluteField: spec.Trend.AbsoluteField.Name(), PercentField: spec.Trend.PercentField.Name(),
		AbsoluteDeltaUnit: TrendDeltaUnit(spec.Trend.AbsoluteDeltaUnit),
	}
}

func buildSparkline(spec panel.Spec) *Sparkline {
	if spec.Sparkline == nil || len(spec.Sparkline.Values) == 0 {
		return nil
	}
	return &Sparkline{Values: append([]float64(nil), spec.Sparkline.Values...), Color: spec.Sparkline.Color}
}

func buildTarget(spec panel.Spec) *PanelTarget {
	if spec.Target == nil {
		return nil
	}
	return &PanelTarget{Value: spec.Target.Value, Label: spec.Target.Label}
}

func buildPresentation(spec panel.Spec) *Presentation {
	hints := spec.Presentation
	if spec.Distributed || literalRowColors(spec) {
		hints.ColorByCategory = true
	}
	if spec.ShowLegend {
		hints.LegendBelow = true
	}
	return presentationForKind(hints, spec.Kind)
}

// literalRowColors reports whether a bar panel takes a colour per row from its
// own data: SemanticColors("literal", field) names the column, so the
// producer has already said that every bar carries its own colour. Without this
// the colours reach the frame and the bars are all painted in one. A sequence
// or rank ramp is a different explicit choice and keeps priority; a stacked bar
// is coloured by series and is left alone.
func literalRowColors(spec panel.Spec) bool {
	if spec.ColorField.Name() == "" || !strings.EqualFold(spec.ColorScale, "literal") {
		return false
	}
	if spec.Kind != panel.KindBar && spec.Kind != panel.KindHorizontalBar {
		return false
	}
	hints := spec.Presentation
	return !hints.ColorBySequence && !hints.ColorByRank
}

func buildValueAxis(axis panel.ValueAxis) *ValueAxis {
	if axis.Scale == "" {
		return nil
	}
	return &ValueAxis{
		Scale:   AxisScale(axis.Scale),
		LogBase: axis.LogBase,
	}
}

// presentationForKind adds what only the panel's kind can say. A stacked bar
// and a grouped bar share one wire kind, so the stacking has to travel as a
// hint: without it a producer that asked for parts of a whole gets columns
// standing side by side, which states something else entirely.
func presentationForKind(hints panel.PresentationHints, kind panel.Kind) *Presentation {
	presentation := convertPresentation(hints)
	if kind != panel.KindStackedBar {
		return presentation
	}
	if presentation == nil {
		presentation = &Presentation{}
	}
	presentation.Stack = true
	return presentation
}

// convertPresentation maps Go-side presentation hints onto the wire, returning
// nil when every hint is unset. Levels and panels share it.
func convertPresentation(hints panel.PresentationHints) *Presentation {
	presentation := Presentation{
		DataLabels: hints.DataLabels, Fill: hints.FillPlot, BarWidthPx: hints.BarWidthPx,
		KeepTotalBadge:       hints.KeepTotalBadge,
		ValueSpreadThreshold: hints.ValueSpreadThreshold,
	}
	if hints.LegendBelow {
		presentation.Legend = LegendBelow
	}
	// Category labels win over percent labels: a producer asking for both is
	// asking for the pairing this hint exists for, and only one string fits in
	// a slice.
	switch {
	case hints.SliceLabelsCategory:
		presentation.SliceLabels = SliceLabelsLabel
	case hints.SliceLabelsPercent:
		presentation.SliceLabels = SliceLabelsPercent
	}
	if hints.LegendPercent {
		presentation.LegendValue = LegendValuePercent
	}
	switch {
	case hints.HideTotalBadge:
		presentation.TotalBadge = TotalBadgeNone
	case hints.TotalBadgeInPlot:
		presentation.TotalBadge = TotalBadgePlot
	}
	if hints.ColorByCategory {
		presentation.ColorBy = ColorByCategory
	}
	if hints.ColorBySequence {
		presentation.ColorBy = ColorBySequence
	}
	if hints.ColorByRank {
		presentation.ColorBy = ColorByRank
	}
	if hints.Waterfall {
		presentation.BridgeLayout = BridgeLayoutWaterfall
	}
	if hints.NonSortable {
		presentation.Sortable = mapping.Ptr(false)
	}
	if hints.NonExpandable {
		presentation.Expandable = mapping.Ptr(false)
	}
	if hints.NonExportable {
		presentation.Exportable = mapping.Ptr(false)
	}
	presentation.RowGroupField = hints.RowGroupField
	presentation.PinnedBottomIDs = append([]string(nil), hints.PinnedBottomIDs...)
	presentation.LineSeries = append([]string(nil), hints.LineSeries...)
	if hints.FocusCanvas {
		presentation.Focus = FocusModeCanvas
	}
	if presentation.isZero() {
		return nil
	}
	return &presentation
}

// buildMetricFlow maps a metric_flow panel's builder stages onto the wire
// config. Per-element actions go through the same convertAction(a, true) path
// as table columns: v1 only supports literal/variable params, and a htmx/other
// unsupported action kind is silently dropped, matching the leaf column
// contract.
func buildMetricFlow(spec panel.Spec) *MetricFlowConfig {
	stages := make([]MetricFlowStage, 0, len(spec.FlowStages))
	for _, stage := range spec.FlowStages {
		wireStage := MetricFlowStage{
			Key: stage.Key, Label: stage.Label, Role: MetricFlowStageRole(stage.Role),
			Caption: stage.Caption, Confidence: Confidence(stage.Confidence), Availability: Availability(stage.Availability),
		}
		if stage.Action != nil {
			if converted, ok := convertAction(*stage.Action, true); ok {
				wireStage.Action = &converted
			}
		}
		stages = append(stages, wireStage)
	}
	config := &MetricFlowConfig{Stages: stages}
	if spec.FlowReconcile != nil {
		config.Reconcile = &FlowReconciliation{Tolerance: spec.FlowReconcile.Tolerance}
	}
	return config
}

// buildMetricHierarchy maps a metric_hierarchy panel's builder rows onto the
// wire config, deriving each row's Depth from its Parent chain (root = 0).
// Parent stays the single authoritative source of the hierarchy shape; Depth
// is only a renderer convenience computed here.
func buildMetricHierarchy(spec panel.Spec) *MetricHierarchyConfig {
	byKey := make(map[string]panel.HierarchyRow, len(spec.HierarchyRows))
	for _, row := range spec.HierarchyRows {
		byKey[row.Key] = row
	}
	rows := make([]MetricHierarchyRow, 0, len(spec.HierarchyRows))
	for _, row := range spec.HierarchyRows {
		wireRow := MetricHierarchyRow{
			Key: row.Key, Label: row.Label, Description: row.Description, Parent: row.Parent,
			Depth:        hierarchyRowDepth(byKey, row.Key),
			Unallocated:  row.Unallocated,
			Selected:     row.Selected,
			Confidence:   Confidence(row.Confidence),
			Availability: Availability(row.Availability),
		}
		if row.Action != nil {
			if converted, ok := convertAction(*row.Action, true); ok {
				wireRow.Action = &converted
			}
		}
		rows = append(rows, wireRow)
	}
	config := &MetricHierarchyConfig{Rows: rows}
	if spec.HierarchyReconcile != nil {
		config.Reconcile = &HierarchyReconciliation{Tolerance: spec.HierarchyReconcile.Tolerance}
	}
	return config
}

// hierarchyRowDepth walks a row's Parent chain to derive its depth (0 for a
// root). A cycle stops the walk instead of looping forever; Validate rejects a
// cyclic hierarchy independently, so the derived depth here only needs to
// terminate, not to be meaningful for an already-invalid document.
func hierarchyRowDepth(byKey map[string]panel.HierarchyRow, key string) int {
	depth := 0
	seen := make(map[string]struct{}, len(byKey))
	current := key
	for {
		row, ok := byKey[current]
		if !ok || row.Parent == "" {
			return depth
		}
		if _, cycled := seen[current]; cycled {
			return depth
		}
		seen[current] = struct{}{}
		current = row.Parent
		depth++
	}
}

// buildMetricRelationship maps a metric_relationship panel's builder spec onto
// the wire config. An empty Direction defaults to bidirectional on the wire,
// matching the documented "never inferred from end order" contract.
func buildMetricRelationship(spec panel.Spec) *MetricRelationshipConfig {
	rel := spec.Relationship
	if rel == nil {
		return nil
	}
	config := &MetricRelationshipConfig{
		Source: convertRelationshipEnd(rel.Source), Target: convertRelationshipEnd(rel.Target),
		Type: MetricRelationshipType(rel.Type), Direction: MetricRelationshipDirection(rel.Direction), Note: rel.Note,
	}
	if config.Direction == "" {
		config.Direction = MetricRelationshipBidirectional
	}
	return config
}

func convertRelationshipEnd(end panel.RelationshipEnd) MetricRelationshipEnd {
	result := MetricRelationshipEnd{
		Key: end.Key, Label: end.Label, Confidence: Confidence(end.Confidence), Availability: Availability(end.Availability),
	}
	if end.Action != nil {
		if converted, ok := convertAction(*end.Action, true); ok {
			result.Action = &converted
		}
	}
	return result
}

// PanelKindOf reports the kind a spec is published to the runtime as. It is the
// only place the several Go kinds that share one runtime representation are
// folded together, so anything outside the builder that has to name the kind the
// runtime will see — server-rendered markup labelled for the runtime's
// stylesheet, for one — asks here instead of restating the mapping.
//
// Container kinds are not part of the wire contract and return an error.
func PanelKindOf(kind panel.Kind) (PanelKind, error) {
	//nolint:exhaustive // Container kinds are not part of the wire contract; default rejects them.
	switch kind {
	case panel.KindStat:
		return PanelKindStat, nil
	case panel.KindPie:
		return PanelKindPie, nil
	case panel.KindDonut:
		return PanelKindDonut, nil
	case panel.KindRadial:
		return PanelKindRadial, nil
	case panel.KindBar, panel.KindStackedBar:
		return PanelKindBar, nil
	case panel.KindHorizontalBar:
		return PanelKindHBar, nil
	case panel.KindSegmentBar:
		// A segment bar is a part-of-whole statement about one amount, which
		// the wire contract carries as its own composite kind rather than as
		// a bar chart.
		return PanelKindCoverage, nil
	case panel.KindTimeSeries:
		return PanelKindLine, nil
	case panel.KindGauge:
		return PanelKindGauge, nil
	case panel.KindHistogram:
		return PanelKindHistogram, nil
	case panel.KindBoxPlot:
		return PanelKindBoxPlot, nil
	case panel.KindHeatmap:
		return PanelKindHeatmap, nil
	case panel.KindMap:
		return PanelKindMap, nil
	case panel.KindCascade:
		return PanelKindCascade, nil
	case panel.KindTable:
		return PanelKindTable, nil
	case panel.KindMetricFlow:
		return PanelKindMetricFlow, nil
	case panel.KindMetricHierarchy:
		return PanelKindMetricHierarchy, nil
	case panel.KindMetricRelationship:
		return PanelKindMetricRelationship, nil
	default:
		return "", fmt.Errorf("unsupported document panel kind %q", kind)
	}
}

// inferSemantics returns a panel kind's default semantics. metric_relationship
// and metric_hierarchy need the panel's own config to settle their final
// semantics (relationship type; hierarchy reconciliation), so the leaf branch
// in appendPanelTree overrides this default once the panel spec is in scope.
//
// Deviation from the design doc: metric_hierarchy never resolves to
// SemanticsPartition, even when HierarchyReconcile is set. validatePartitionFrame
// (the shared partition-frame invariant used by pie/donut/coverage) rejects any
// negative row value, but a general keyed hierarchy frame commonly carries
// signed contributions (e.g. a contra-account child). Forcing partition
// semantics would incorrectly reject those valid hierarchies at the frame
// level, so metric_hierarchy stays series-shaped and the reconciliation
// summary line is a MetricHierarchy-config concern rendered independently of
// Semantics.
func inferSemantics(kind PanelKind) Semantics {
	return inferPanelSemantics(kind)
}

func buildRadial(spec panel.Spec) *RadialConfig {
	if spec.Radial == nil {
		return nil
	}
	rings := make([]RadialRing, len(spec.Radial.Rings))
	for index, ring := range spec.Radial.Rings {
		rings[index] = RadialRing{Key: ring.Key, Label: ring.Label, Order: ring.Order, Total: ring.Total}
	}
	return &RadialConfig{
		Mode: RadialMode(spec.Radial.Mode), Max: spec.Radial.Max,
		Rings: rings, Tolerance: spec.Radial.Tolerance,
	}
}

func buildMap(spec panel.Spec) *MapConfig {
	if spec.Map == nil {
		return nil
	}
	var inline *GeoJSONFeatureCollection
	if source := spec.Map.Source.Inline; source != nil {
		features := make([]GeoJSONFeature, len(source.Features))
		for index, feature := range source.Features {
			features[index] = GeoJSONFeature{
				Type: feature.Type, Properties: feature.Properties, Geometry: feature.Geometry,
			}
		}
		inline = &GeoJSONFeatureCollection{Type: source.Type, Features: features}
	}
	return &MapConfig{
		Source: GeoJSONSource{
			Inline: inline, URL: spec.Map.Source.URL, MaxBytes: spec.Map.Source.MaxBytes,
		},
		FeatureProperty: spec.Map.FeatureProperty,
		LabelProperty:   spec.Map.LabelProperty,
		LabelProperties: cloneStringMap(spec.Map.LabelProperties),
		Attribution:     spec.Map.Attribution,
	}
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

// metricRelationshipSemantics resolves a metric_relationship panel's final
// semantics from its declared link type: reconciliation and derivation are
// reconciliation-shaped (one side explains the other), association is neutral
// series-shaped (no part-of/derivation claim).
func metricRelationshipSemantics(config *MetricRelationshipConfig) Semantics {
	if config == nil {
		return SemanticsSeries
	}
	switch config.Type {
	case MetricRelationshipReconciliation, MetricRelationshipDerivation:
		return SemanticsReconciliation
	case MetricRelationshipAssociation:
		return SemanticsSeries
	}
	return SemanticsSeries
}

// declaredEncoding maps a panel's declared fields into a wire encoding without
// consulting a frame. It backs lazy explore levels, whose frame does not exist
// at build time: the declaration is the contract the later query must satisfy.
func declaredEncoding(fields panel.FieldMapping) Encoding {
	encoding := Encoding{}
	assign := func(target *string, field panel.FieldRef) {
		if !field.Empty() {
			*target = field.Name()
		}
	}
	assign(&encoding.Label, fields.Label)
	assign(&encoding.Value, fields.Value)
	assign(&encoding.Previous, fields.Previous)
	assign(&encoding.Lower, fields.Lower)
	assign(&encoding.Q1, fields.Q1)
	assign(&encoding.Median, fields.Median)
	assign(&encoding.Q3, fields.Q3)
	assign(&encoding.Upper, fields.Upper)
	assign(&encoding.ID, fields.ID)
	assign(&encoding.Series, fields.Series)
	assign(&encoding.Category, fields.Category)
	assign(&encoding.Cut, fields.Cut)
	assign(&encoding.CutLabel, fields.CutLabel)
	assign(&encoding.Final, fields.Final)
	assign(&encoding.Annotation, fields.Annotation)
	assign(&encoding.Tone, fields.Tone)
	assign(&encoding.Split, fields.Split)
	assign(&encoding.SplitLabel, fields.SplitLabel)
	assign(&encoding.Share, fields.Share)
	assign(&encoding.Confidence, fields.Confidence)
	assign(&encoding.Availability, fields.Availability)
	return encoding
}

func buildEncoding(fields panel.FieldMapping, frame Frame) Encoding {
	encoding := Encoding{}
	available := make(map[string]struct{}, len(frame.Columns))
	for _, column := range frame.Columns {
		available[column.Name] = struct{}{}
	}
	assign := func(target *string, field panel.FieldRef) {
		if _, ok := available[field.Name()]; ok {
			*target = field.Name()
		}
	}
	assign(&encoding.Label, fields.Label)
	assign(&encoding.Value, fields.Value)
	assign(&encoding.Previous, fields.Previous)
	assign(&encoding.Lower, fields.Lower)
	assign(&encoding.Q1, fields.Q1)
	assign(&encoding.Median, fields.Median)
	assign(&encoding.Q3, fields.Q3)
	assign(&encoding.Upper, fields.Upper)
	assign(&encoding.ID, fields.ID)
	assign(&encoding.Series, fields.Series)
	assign(&encoding.Category, fields.Category)
	assign(&encoding.Cut, fields.Cut)
	assign(&encoding.CutLabel, fields.CutLabel)
	assign(&encoding.Final, fields.Final)
	assign(&encoding.Annotation, fields.Annotation)
	assign(&encoding.Tone, fields.Tone)
	assign(&encoding.Split, fields.Split)
	assign(&encoding.SplitLabel, fields.SplitLabel)
	assign(&encoding.Share, fields.Share)
	assign(&encoding.Confidence, fields.Confidence)
	assign(&encoding.Availability, fields.Availability)
	return encoding
}

func buildFormats(spec panel.Spec, resolveSymbol func(string) string) map[string]FieldFormat {
	formats := make(map[string]FieldFormat)
	if !spec.Fields.Value.Empty() && spec.Formatter != nil {
		if converted, ok := convertFormat(*spec.Formatter, resolveSymbol); ok {
			formats[spec.Fields.Value.Name()] = converted
		}
	}
	if !spec.Fields.Previous.Empty() && spec.Formatter != nil {
		if converted, ok := convertFormat(*spec.Formatter, resolveSymbol); ok {
			formats[spec.Fields.Previous.Name()] = converted
		}
	}
	if spec.Kind == panel.KindBoxPlot && spec.Formatter != nil {
		if converted, ok := convertFormat(*spec.Formatter, resolveSymbol); ok {
			for _, field := range []panel.FieldRef{spec.Fields.Lower, spec.Fields.Q1, spec.Fields.Median, spec.Fields.Q3, spec.Fields.Upper} {
				if !field.Empty() {
					formats[field.Name()] = converted
				}
			}
		}
	}
	if spec.Trend != nil && !spec.Trend.AbsoluteField.Empty() && spec.Formatter != nil {
		if converted, ok := convertFormat(*spec.Formatter, resolveSymbol); ok {
			formats[spec.Trend.AbsoluteField.Name()] = converted
		}
	}
	if spec.Trend != nil && !spec.Trend.PercentField.Empty() {
		formats[spec.Trend.PercentField.Name()] = FieldFormat{Kind: FormatPercent, Precision: PrecisionOf(1)}
	}
	for _, column := range spec.Columns {
		if column.Field.Empty() || column.Formatter == nil {
			continue
		}
		if converted, ok := convertFormat(*column.Formatter, resolveSymbol); ok {
			formats[column.Field.Name()] = converted
		}
	}
	for _, column := range spec.Columns {
		if column.Cell == nil || column.Cell.Kind != panel.TableCellDelta || column.Cell.PercentField.Empty() {
			continue
		}
		// Delta secondaries are percent changes by contract; default their wire
		// format so the runtime never renders a bare unlabeled number.
		if _, exists := formats[column.Cell.PercentField.Name()]; !exists {
			formats[column.Cell.PercentField.Name()] = FieldFormat{Kind: FormatPercent, Precision: PrecisionOf(1)}
		}
	}
	return formats
}

func buildTableColumns(spec panel.Spec, resolveSymbol func(string) string) []TableColumn {
	if spec.Kind != panel.KindTable {
		return nil
	}
	columns := make([]TableColumn, 0, len(spec.Columns))
	for _, column := range spec.Columns {
		wireColumn := TableColumn{
			Field: column.Field.Name(), Label: column.Label, Align: TableAlign(column.Align),
			Cell: TableCell{Kind: TableCellPlain}, Text: column.Text,
			WidthPx: column.WidthPx, Clamp: column.ClampLines,
			Affordance: TableAffordance(column.Affordance),
			BadgeField: column.BadgeField.Name(),
			Heat:       column.Heat, SampleSizeField: column.SampleSizeField.Name(),
			MinSampleSize: column.MinSampleSize, Total: column.Total, ShareOf: column.ShareOf.Name(),
			Group: column.Group, Hidden: column.Hidden,
		}
		if column.Cell != nil {
			wireColumn.Cell.Kind = TableCellKind(column.Cell.Kind)
			if column.Cell.Kind == panel.TableCellDelta {
				wireColumn.Cell.SecondaryField = column.Cell.PercentField.Name()
			}
			if column.Cell.Stacked {
				wireColumn.Cell.Layout = TableCellStacked
			}
		}
		// Tone lives on the column (a plain cell has no TableCellSpec), so map it
		// onto the wire cell regardless of the rich-cell kind.
		wireColumn.Cell.ToneField = column.ToneField.Name()
		if column.Action != nil {
			if converted, ok := convertAction(*column.Action, true); ok {
				wireColumn.Action = &converted
			}
		}
		if column.SecondaryAction != nil {
			if converted, ok := convertAction(column.SecondaryAction.Action, true); ok {
				icon := TableActionIcon(column.SecondaryAction.Icon)
				if icon == "" {
					icon = TableActionIconExternal
				}
				wireColumn.SecondaryAction = &TableColumnSecondaryAction{
					Label: column.SecondaryAction.Label, Icon: icon, Action: converted,
				}
			}
		}
		wireColumn.Formula = buildFormula(fmt.Sprintf("%s column %s", spec.ID, column.Field.Name()), column.Formula, resolveSymbol)
		columns = append(columns, wireColumn)
	}
	return columns
}

func convertFormat(spec format.Spec, resolveSymbol func(string) string) (FieldFormat, bool) {
	result := FieldFormat{Precision: PrecisionOf(spec.Precision), Layout: spec.Layout}
	//nolint:exhaustive // Formats without a wire representation are dropped via default.
	switch spec.Kind {
	case format.KindMoney, format.KindAbbreviatedMoney:
		code := strings.ToUpper(strings.TrimSpace(spec.Currency))
		result.Compact = spec.Kind == format.KindAbbreviatedMoney
		result.Kind = FormatMoney
		result.Currency = code
		if code != "" {
			result.Symbol = resolveSymbol(code)
		} else if result.Compact {
			result.Kind = FormatNumber
		}
	case format.KindPercent:
		result.Kind = FormatPercent
	case format.KindDate, format.KindMonthLabel:
		result.Kind = FormatDate
		if spec.Kind == format.KindMonthLabel && result.Layout == "" {
			result.Layout = "Jan 2006"
		}
	case format.KindInteger:
		result.Kind = FormatNumber
	default:
		return FieldFormat{}, false
	}
	return result, true
}

func defaultCurrencySymbol(code, locale string) string {
	if code != "UZS" {
		return code
	}
	tag := strings.ToLower(strings.ReplaceAll(locale, "_", "-"))
	base, subtags, _ := strings.Cut(tag, "-")
	switch base {
	case "ru", "oz":
		return "сум"
	case "uz":
		script, _, _ := strings.Cut(subtags, "-")
		if script == "cyrl" {
			return "сум"
		}
		return "so'm"
	default:
		return code
	}
}

func buildFrame(source *frame.Frame) (Frame, error) {
	result := Frame{Columns: make([]Column, 0, len(source.Fields)), Rows: make([][]any, source.RowCount)}
	for _, field := range source.Fields {
		columnType, err := columnType(field.Type)
		if err != nil {
			return Frame{}, fmt.Errorf("field %s: %w", field.Name, err)
		}
		result.Columns = append(result.Columns, Column{Name: field.Name, Type: columnType})
	}
	for rowIndex := 0; rowIndex < source.RowCount; rowIndex++ {
		row := make([]any, len(source.Fields))
		for columnIndex := range source.Fields {
			row[columnIndex] = cloneAny(source.Fields[columnIndex].Values[rowIndex])
		}
		result.Rows[rowIndex] = row
	}
	return result, nil
}

// ProjectPanelFrame applies the panel's wire projection to a runtime frame.
// Live query responses must use the same column order as the initial document.
func ProjectPanelFrame(spec panel.Spec, source *frame.Frame, dynamicChildren *explore.DynamicChildren) (Frame, error) {
	const op serrors.Op = "lens/document.ProjectPanelFrame"
	if source == nil {
		return Frame{}, serrors.Wrap(op, fmt.Errorf("source frame is required"))
	}
	projected, err := buildPanelFrame(spec, source, dynamicChildFrameDependencies(dynamicChildren))
	if err != nil {
		return Frame{}, serrors.Wrap(op, err)
	}
	return projected, nil
}

type frameDependencies struct {
	sources []action.ValueSource
	actions []*action.Spec
}

func dynamicChildFrameDependencies(children *explore.DynamicChildren) frameDependencies {
	if children == nil {
		return frameDependencies{}
	}
	dependencies := frameDependencies{sources: []action.ValueSource{children.Key, children.Label}}
	if children.Target != nil {
		dependencies.sources = append(dependencies.sources, *children.Target)
	}
	if children.Action != nil {
		dependencies.actions = append(dependencies.actions, children.Action)
	}
	return dependencies
}

func buildPanelFrame(spec panel.Spec, source *frame.Frame, extra ...frameDependencies) (Frame, error) {
	// Projection is driven by the declared columns. A table that declares
	// none has no projection to apply, and projecting anyway would emit an
	// empty frame and silently drop every row's data.
	if spec.Kind != panel.KindTable || len(spec.Columns) == 0 {
		built, err := buildFrame(source)
		if err != nil {
			return Frame{}, err
		}
		built.Total = frameTotal(spec)
		built.Caption = strings.TrimSpace(spec.Description)
		// A served frame's presentation outranks the panel's in the runtime, so
		// the two are built the same way. Anything less and a frame that
		// carries one hint silently drops every other: a stack becomes a
		// group, a legend disappears.
		built.Presentation = buildPresentation(spec)
		built.Colors = panelFrameColors(spec, source)
		return built, nil
	}

	selected := make([]string, 0, len(spec.Columns)+1)
	wanted := make(map[string]struct{})
	appendVisible := func(field panel.FieldRef) {
		name := field.Name()
		if strings.TrimSpace(name) == "" {
			return
		}
		if _, exists := wanted[name]; exists {
			return
		}
		wanted[name] = struct{}{}
		selected = append(selected, name)
	}
	addDependency := func(source action.ValueSource) {
		if source.Kind == action.SourceField && strings.TrimSpace(source.Name) != "" {
			wanted[source.Name] = struct{}{}
		}
	}
	addActionDependencies := func(spec *action.Spec) {
		if spec == nil {
			return
		}
		if _, ok := convertAction(*spec, true); !ok {
			return
		}
		if spec.URLSource != nil {
			addDependency(*spec.URLSource)
		}
		if spec.DrawerKey != nil {
			addDependency(*spec.DrawerKey)
		}
		for _, param := range spec.Params {
			addDependency(param.Source)
		}
		for _, source := range spec.Payload {
			addDependency(source)
		}
	}

	// A formula's variables are read from the served frame; keep their columns
	// (and the availability companions) even when the table does not show them.
	addFormulaDependencies := func(spec *formula.Spec) {
		if spec == nil {
			return
		}
		for _, variable := range spec.Variables {
			if variable.Ref == nil || variable.Ref.Kind == formula.RefStage {
				continue
			}
			addDependency(action.FieldValue(variable.Ref.Name))
			if variable.Ref.Availability != "" {
				addDependency(action.FieldValue(variable.Ref.Availability))
			}
		}
	}

	for _, column := range spec.Columns {
		appendVisible(column.Field)
	}
	appendVisible(spec.Fields.ID)
	for _, column := range spec.Columns {
		if column.Cell != nil {
			addDependency(action.FieldValue(column.Cell.PercentField.Name()))
		}
		// Companion columns (tone, badge, sample size) are read per row by the renderer but
		// never rendered as their own column, so retain them explicitly or the
		// projection drops them.
		if !column.ToneField.Empty() {
			addDependency(action.FieldValue(column.ToneField.Name()))
		}
		if !column.BadgeField.Empty() {
			addDependency(action.FieldValue(column.BadgeField.Name()))
		}
		if !column.SampleSizeField.Empty() {
			addDependency(action.FieldValue(column.SampleSizeField.Name()))
		}
		if !column.ShareOf.Empty() {
			addDependency(action.FieldValue(column.ShareOf.Name()))
		}
		addActionDependencies(column.Action)
		if column.SecondaryAction != nil {
			addActionDependencies(&column.SecondaryAction.Action)
		}
		// A column formula binds each row's operands, which are often not
		// columns of their own (the premium behind a ratio, say).
		addFormulaDependencies(column.Formula)
	}
	if spec.Presentation.RowGroupField != "" {
		addDependency(action.FieldValue(spec.Presentation.RowGroupField))
	}
	addActionDependencies(spec.Action)
	// A formula's variables are read from the served frame; keep their columns
	// even when the table does not show them.
	addFormulaDependencies(spec.Formula)
	for _, dependencies := range extra {
		for _, source := range dependencies.sources {
			addDependency(source)
		}
		for _, actionSpec := range dependencies.actions {
			addActionDependencies(actionSpec)
		}
	}
	for _, field := range source.Fields {
		if _, ok := wanted[field.Name]; !ok || slices.Contains(selected, field.Name) {
			continue
		}
		selected = append(selected, field.Name)
	}

	result := Frame{Columns: make([]Column, 0, len(selected)), Rows: make([][]any, source.RowCount)}
	indexes := make([]int, 0, len(selected))
	for _, name := range selected {
		index := -1
		for candidateIndex, field := range source.Fields {
			if field.Name == name {
				index = candidateIndex
				break
			}
		}
		if index < 0 {
			return Frame{}, fmt.Errorf("projected table field %q is missing", name)
		}
		columnType, err := columnType(source.Fields[index].Type)
		if err != nil {
			return Frame{}, fmt.Errorf("field %s: %w", name, err)
		}
		indexes = append(indexes, index)
		result.Columns = append(result.Columns, Column{Name: name, Type: columnType})
	}
	for rowIndex := 0; rowIndex < source.RowCount; rowIndex++ {
		row := make([]any, len(indexes))
		for columnIndex, sourceIndex := range indexes {
			row[columnIndex] = cloneAny(source.Fields[sourceIndex].Values[rowIndex])
		}
		result.Rows[rowIndex] = row
	}
	result.Total = frameTotal(spec)
	result.Caption = strings.TrimSpace(spec.Description)
	return result, nil
}

func panelFrameColors(spec panel.Spec, source *frame.Frame) []string {
	if source != nil && spec.ColorField.Name() != "" {
		if field, ok := source.Field(spec.ColorField.Name()); ok {
			colors := make([]string, len(field.Values))
			for index, value := range field.Values {
				key := strings.TrimSpace(fmt.Sprint(value))
				if strings.EqualFold(spec.ColorScale, "literal") {
					colors[index] = key
				} else if key != "" {
					colors[index] = lenscolor.CategoricalKey(spec.ColorScale, key)
				}
			}
			return colors
		}
	}
	return append([]string(nil), spec.Colors...)
}

// frameTotal is the authoritative whole a panel's rows are shares of. Only an
// explicit producer-supplied total qualifies: deriving one by summing the rows
// would reproduce the very number Frame.Total exists to correct.
func frameTotal(spec panel.Spec) *float64 {
	if spec.TotalBadgeValue == nil {
		return nil
	}
	total := *spec.TotalBadgeValue
	return &total
}

func columnType(kind frame.FieldType) (ColumnType, error) {
	//nolint:exhaustive // FieldTypeUnknown is rejected via default.
	switch kind {
	case frame.FieldTypeString, frame.FieldTypeLocalized:
		return ColumnString, nil
	case frame.FieldTypeNumber:
		return ColumnNumber, nil
	case frame.FieldTypeBoolean:
		return ColumnBool, nil
	case frame.FieldTypeTime:
		return ColumnTime, nil
	default:
		return "", fmt.Errorf("unsupported frame field type %q", kind)
	}
}

func panelActions(spec panel.Spec) []Action {
	actions := make([]Action, 0)
	if spec.Action != nil {
		if converted, ok := convertAction(*spec.Action, spec.Kind == panel.KindTable); ok {
			actions = append(actions, converted)
		}
	}
	return actions
}

func convertAction(spec action.Spec, leaf bool) (Action, bool) {
	result := Action{
		Method: spec.Method, URLTemplate: spec.URL, Event: spec.Event, PreserveQuery: spec.PreserveQuery,
		Params: make([]ActionParam, 0, len(spec.Params)), Payload: make(map[string]Source),
	}
	if spec.URLSource != nil {
		converted := convertSource(*spec.URLSource)
		result.URLSource = &converted
	}
	if spec.DrawerKey != nil {
		converted := convertSource(*spec.DrawerKey)
		result.DrawerKey = &converted
	}
	//nolint:exhaustive // Explore actions become drill graph state; HTMX actions have no document representation.
	switch spec.Kind {
	case action.KindNavigate:
		if leaf {
			result.Kind = ActionNavigateToLeaf
		} else {
			result.Kind = ActionNavigate
		}
	case action.KindOpenDrawer:
		result.Kind = ActionOpenDrawer
	case action.KindEmitEvent:
		result.Kind = ActionEmitEvent
	case action.KindCubeDrill, action.KindCrossFilter:
		if spec.Drill == nil {
			return Action{}, false
		}
		if spec.Kind == action.KindCubeDrill {
			result.Kind = ActionCubeDrill
		} else {
			result.Kind = ActionCrossFilter
		}
		result.Filter = &ActionFilter{
			Dimension: spec.Drill.Dimension, Value: convertSource(spec.Drill.Value), GroupBy: spec.Drill.GroupBy,
		}
	default:
		return Action{}, false
	}
	for _, param := range spec.Params {
		result.Params = append(result.Params, ActionParam{Name: param.Name, Source: convertSource(param.Source)})
	}
	for name, source := range spec.Payload {
		result.Payload[name] = convertSource(source)
	}
	return result, true
}

func convertSource(source action.ValueSource) Source {
	result := Source{Name: source.Name, Value: cloneAny(source.Value), Fallback: cloneAny(source.Fallback)}
	switch source.Kind {
	case action.SourceField:
		result.Kind = ValueSourceField
	case action.SourceVariable:
		result.Kind = ValueSourceVariable
	case action.SourceLiteral:
		result.Kind = ValueSourceLiteral
	}
	return result
}

func explorerHosts(specs []explore.Spec) map[string]explore.Spec {
	result := make(map[string]explore.Spec, len(specs))
	for _, spec := range specs {
		result[spec.HostPanelID] = spec
	}
	return result
}

func defaultExplorerSemantics(spec explore.Spec, fallback Semantics) Semantics {
	if len(spec.Branches) == 0 {
		return fallback
	}
	branch := spec.Branches[0]
	perspective, ok := branch.Perspective(branch.DefaultPerspective)
	if !ok {
		return fallback
	}
	return Semantics(perspective.Semantics)
}

func buildExplorer(doc *DashboardDocument, spec explore.Spec, result *runtime.Result, resolveSymbol func(string) string) error {
	rootKey := explorerRootKey(spec.ID)
	rootPath := NodePath{rootKey}
	root := Level{Path: rootPath, Label: "", Children: make([]Node, 0, len(spec.Branches)), Perspectives: make([]PerspectiveRef, 0)}
	if host := findDocumentPanel(doc.Panels, spec.HostPanelID); host != nil {
		root.Frame = host.Frame
		// The host panel's focus mode is a property of the whole exploration:
		// the React runtime reads it from the drill ROOT level (isFocusCanvas),
		// so a panel-level `.FocusCanvas()` must reach the root or the chrome
		// never activates.
		if host.Presentation != nil && host.Presentation.Focus != "" {
			root.Presentation = &Presentation{Focus: host.Presentation.Focus}
		}
	}
	for _, branch := range spec.Branches {
		branchKey := qualifiedKey(spec.ID, branch.Key)
		branchPath := appendPath(rootPath, branchKey)
		branchLevel := Level{
			Path: branchPath, Label: branch.Label, Children: make([]Node, 0),
			Perspectives:       make([]PerspectiveRef, 0, len(branch.Perspectives)),
			DefaultPerspective: string(qualifiedKey(spec.ID, branch.Key, branch.DefaultPerspective)),
		}
		root.Children = append(root.Children, Node{Key: branchKey, Path: branchPath, Label: branch.Label, Target: branchKey})
		for _, view := range branch.Perspectives {
			perspectiveID := string(qualifiedKey(spec.ID, branch.Key, view.Key))
			rootNode := qualifiedKey(spec.ID, branch.Key, view.Key, view.RootNode)
			depths := explorationDepths(view)
			doc.Perspectives = append(doc.Perspectives, Perspective{
				ID: perspectiveID, ExplorerID: spec.ID, BranchKey: branchKey, Key: view.Key,
				Label: view.Label, Semantics: Semantics(view.Semantics), Root: rootNode,
			})
			branchLevel.Perspectives = append(branchLevel.Perspectives, PerspectiveRef{ID: perspectiveID})
			for _, nodeSpec := range view.Nodes {
				nodeKey := qualifiedKey(spec.ID, branch.Key, view.Key, nodeSpec.Key)
				nodePath := appendPath(branchPath, qualifiedKey(spec.ID, branch.Key, view.Key), nodeKey)
				level := Level{Path: nodePath, Label: nodeSpec.Label, Children: make([]Node, 0, len(nodeSpec.Edges)), Perspectives: []PerspectiveRef{{ID: perspectiveID}}, Dimension: nodeSpec.Dimension}
				if nodeSpec.View != "" {
					viewKind, err := PanelKindOf(nodeSpec.View)
					if err != nil {
						return fmt.Errorf("explorer %s node %s view: %w", spec.ID, nodeSpec.Key, err)
					}
					level.View = viewKind
				}
				if nodeSpec.Presentation != nil {
					level.Presentation = convertPresentation(*nodeSpec.Presentation)
				}
				level.Status = convertStatus(nodeSpec.Status)
				// Static transitions come first: resolving dynamic children below
				// keeps them, and the frame stored in the document carries both.
				for _, edge := range nodeSpec.Edges {
					pointKey := qualifiedKey(spec.ID, branch.Key, view.Key, nodeSpec.Key, edge.PointKey)
					childPath := appendPath(nodePath, pointKey)
					child := Node{Key: pointKey, Path: childPath, Label: "", Value: edge.PointKey}
					if edge.ToNode != "" {
						child.Target = qualifiedKey(spec.ID, branch.Key, view.Key, edge.ToNode)
					}
					if edge.Action != nil {
						if converted, ok := convertAction(*edge.Action, true); ok {
							child.Action = &converted
						}
					}
					level.Children = append(level.Children, child)
				}
				if nodeSpec.DynamicChildren != nil {
					level.DynamicChildren = &DynamicChildren{
						Key:   convertSource(nodeSpec.DynamicChildren.Key),
						Label: convertSource(nodeSpec.DynamicChildren.Label),
					}
					if nodeSpec.DynamicChildren.Target != nil {
						target := convertSource(*nodeSpec.DynamicChildren.Target)
						level.DynamicChildren.Target = &target
					}
					if nodeSpec.DynamicChildren.Action != nil {
						if converted, ok := convertAction(*nodeSpec.DynamicChildren.Action, true); ok {
							level.DynamicChildren.Action = &converted
						}
					}
				}
				if level.View == PanelKindTable && nodeSpec.Panel != nil {
					level.Table = &LevelTable{
						Columns: buildTableColumns(*nodeSpec.Panel, resolveSymbol),
						Format:  buildFormats(*nodeSpec.Panel, resolveSymbol),
						Actions: panelActions(*nodeSpec.Panel),
					}
				}
				if nodeSpec.Panel != nil {
					// Every level with a panel declares its encoding, inlined or
					// not. A lazy level's frame arrives later via a query, and
					// the client renders it with `level.encoding ?? panel.encoding`
					// — without this, the host panel's field names leak in and
					// match nothing in the fetched frame, drawing an empty level.
					encoding := declaredEncoding(nodeSpec.Panel.Fields)
					level.Encoding = &encoding
				}
				if nodeSpec.Panel != nil && depths[nodeSpec.Key] <= doc.Drill.InlineDepth {
					if panelResult := result.Panel(nodeSpec.Panel.ID); panelResult != nil && panelResult.Error == nil && panelResult.Frames.Primary() != nil {
						frameRef := FrameRef("explore:" + perspectiveID + ":" + nodeSpec.Key)
						wireFrame, err := buildPanelFrame(
							*nodeSpec.Panel,
							panelResult.Frames.Primary(),
							dynamicChildFrameDependencies(nodeSpec.DynamicChildren),
						)
						if err != nil {
							return fmt.Errorf("explorer %s node %s: %w", spec.ID, nodeSpec.Key, err)
						}
						if caption := strings.TrimSpace(panelResult.Panel.Description); caption != "" {
							wireFrame.Caption = caption
						}
						// Children are resolved before the frame is stored: the map
						// holds the frame by value, so a later resolve would leave the
						// document's copy without its drill targets.
						if level.DynamicChildren != nil {
							if err := ResolveDynamicChildren(&wireFrame, level); err != nil {
								return fmt.Errorf("explorer %s node %s: %w", spec.ID, nodeSpec.Key, err)
							}
						}
						doc.Frames[frameRef] = wireFrame
						level.Frame = frameRef
						encoding := buildEncoding(nodeSpec.Panel.Fields, wireFrame)
						level.Encoding = &encoding
					}
				}
				// A declared audit table ships whenever the runtime result carries
				// its panel's execution, mirroring the inline-frame guard above: a
				// missing result drops the declaration instead of failing the build.
				if nodeSpec.SourceData != nil {
					if panelResult := result.Panel(nodeSpec.SourceData.Panel.ID); panelResult != nil && panelResult.Error == nil && panelResult.Frames.Primary() != nil {
						sourceFrame, err := buildPanelFrame(nodeSpec.SourceData.Panel, panelResult.Frames.Primary())
						if err != nil {
							return fmt.Errorf("explorer %s node %s source data: %w", spec.ID, nodeSpec.Key, err)
						}
						sourceRef := FrameRef("source:" + perspectiveID + ":" + nodeSpec.Key)
						doc.Frames[sourceRef] = sourceFrame
						level.Source = &LevelSource{
							Label:   nodeSpec.SourceData.Label,
							Frame:   sourceRef,
							Columns: buildTableColumns(nodeSpec.SourceData.Panel, resolveSymbol),
							Format:  buildFormats(nodeSpec.SourceData.Panel, resolveSymbol),
						}
					}
				}
				doc.Drill.Edges[nodeKey] = level
			}
		}
		doc.Drill.Edges[branchKey] = branchLevel
	}
	doc.Drill.Edges[rootKey] = root
	return nil
}

func findDocumentPanel(panels []Panel, id string) *Panel {
	for index := range panels {
		if panels[index].ID == id {
			return &panels[index]
		}
	}
	return nil
}

func explorationDepths(view explore.Perspective) map[string]int {
	const unseen = int(^uint(0) >> 1)
	depths := make(map[string]int, len(view.Nodes))
	for _, node := range view.Nodes {
		depths[node.Key] = unseen
	}
	depths[view.RootNode] = 0
	changed := true
	for changed {
		changed = false
		for _, node := range view.Nodes {
			depth := depths[node.Key]
			if depth == unseen {
				continue
			}
			for _, edge := range node.Edges {
				if edge.ToNode != "" && depth+1 < depths[edge.ToNode] {
					depths[edge.ToNode] = depth + 1
					changed = true
				}
			}
			for _, target := range node.DynamicTargets {
				if depth+1 < depths[target] {
					depths[target] = depth + 1
					changed = true
				}
			}
		}
	}
	return depths
}

func explorerRootKey(explorerID string) NodeKey { return qualifiedKey(explorerID) }

func qualifiedKey(parts ...string) NodeKey {
	escaped := make([]string, len(parts))
	for index, part := range parts {
		escaped[index] = url.PathEscape(part)
	}
	return NodeKey(strings.Join(escaped, "/"))
}

func appendPath(path NodePath, keys ...NodeKey) NodePath {
	result := append(NodePath(nil), path...)
	return append(result, keys...)
}

func newSnapshotID() (string, error) {
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate snapshot id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func buildRatio(ratio *panel.Ratio) *PanelRatio {
	if ratio == nil {
		return nil
	}
	return &PanelRatio{
		Numerator:   RatioPart{Field: ratio.NumeratorField, Label: strings.TrimSpace(ratio.NumeratorLabel)},
		Denominator: RatioPart{Field: ratio.DenominatorField, Label: strings.TrimSpace(ratio.DenominatorLabel)},
		Description: strings.TrimSpace(ratio.Description),
	}
}

func buildRenderer(renderer *panel.HostRenderer) *PanelRenderer {
	if renderer == nil {
		return nil
	}
	return &PanelRenderer{Name: renderer.Name, Options: bytes.Clone(renderer.Options)}
}
