package spec

import (
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/lens/action"
	"github.com/iota-uz/iota-sdk/pkg/lens/chrome"
	"github.com/iota-uz/iota-sdk/pkg/lens/format"
	"github.com/iota-uz/iota-sdk/pkg/lens/formula"
	"github.com/iota-uz/iota-sdk/pkg/lens/frame"
	"github.com/iota-uz/iota-sdk/pkg/lens/panel"
	"github.com/iota-uz/iota-sdk/pkg/lens/transform"
)

type PanelBuilder struct {
	panel PanelSpec
}

func Stat(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindStat, id, title, dataset)
}
func TimeSeries(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindTimeSeries, id, title, dataset)
}
func Bar(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindBar, id, title, dataset)
}
func HorizontalBar(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindHorizontalBar, id, title, dataset)
}
func StackedBar(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindStackedBar, id, title, dataset)
}
func SegmentBar(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindSegmentBar, id, title, dataset)
}
func Cascade(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindCascade, id, title, dataset)
}
func Pie(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindPie, id, title, dataset)
}
func Donut(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindDonut, id, title, dataset)
}
func RadialBars(id, title, dataset string, maximum float64) *PanelBuilder {
	b := newPanelBuilder(panel.KindRadial, id, title, dataset)
	b.panel.Radial = &panel.RadialSpec{Mode: panel.RadialProgress, Max: maximum}
	b.panel.Presentation.LegendBelow = true
	return b
}
func MultiRingDonut(id, title, dataset string, rings ...panel.RadialRing) *PanelBuilder {
	b := newPanelBuilder(panel.KindRadial, id, title, dataset)
	b.panel.Radial = &panel.RadialSpec{Mode: panel.RadialPartition, Rings: append([]panel.RadialRing(nil), rings...)}
	b.panel.Presentation.LegendBelow = true
	b.panel.Presentation.SliceLabelsPercent = true
	return b
}
func Table(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindTable, id, title, dataset)
}
func Gauge(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindGauge, id, title, dataset)
}
func Histogram(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindHistogram, id, title, dataset)
}
func BoxPlot(id, title, dataset string) *PanelBuilder {
	b := newPanelBuilder(panel.KindBoxPlot, id, title, dataset)
	// A box plot is encoded by its five-number summary, not by the generic
	// scalar value field installed by newPanelBuilder. Keeping that default
	// makes Format attach a phantom "value" formatter which document validation
	// correctly rejects when the frame only contains the box fields.
	b.panel.Fields.Value = ""
	return b
}
func Heatmap(id, title, dataset string) *PanelBuilder {
	return newPanelBuilder(panel.KindHeatmap, id, title, dataset)
}
func Choropleth(id, title, dataset string, source panel.GeoJSONSource, featureProperty string) *PanelBuilder {
	builder := newPanelBuilder(panel.KindMap, id, title, dataset)
	builder.panel.Map = &panel.MapSpec{Source: source, FeatureProperty: featureProperty}
	return builder
}

// MapLabelProperty chooses a human-readable feature property for map labels.
// Region identity still joins exactly through FeatureProperty and IDField.
func (b *PanelBuilder) MapLabelProperty(name string) *PanelBuilder {
	if b.panel.Map != nil {
		b.panel.Map.LabelProperty = strings.TrimSpace(name)
	}
	return b
}

func (b *PanelBuilder) MapLabelProperties(properties map[string]string) *PanelBuilder {
	if b.panel.Map != nil {
		b.panel.Map.LabelProperties = make(map[string]string, len(properties))
		for locale, property := range properties {
			b.panel.Map.LabelProperties[locale] = property
		}
	}
	return b
}

// MapAttribution declares the map source or licence credit.
func (b *PanelBuilder) MapAttribution(attribution string) *PanelBuilder {
	if b.panel.Map != nil {
		b.panel.Map.Attribution = strings.TrimSpace(attribution)
	}
	return b
}

// MetricFlow builds a result-formula panel: an ordered sequence of signed
// operand stages reading left-to-right to a single supplied result.
func MetricFlow(id, title, dataset string, stages ...panel.FlowStage) *PanelBuilder {
	b := newPanelBuilder(panel.KindMetricFlow, id, title, dataset)
	b.panel.Span = 12
	b.panel.FlowStages = stages
	return b
}

// MetricHierarchy builds a compact decomposition of one parent metric into
// child rows linked by HierarchyRow.Parent. Depth is derived at document
// build time.
func MetricHierarchy(id, title, dataset string, rows ...panel.HierarchyRow) *PanelBuilder {
	b := newPanelBuilder(panel.KindMetricHierarchy, id, title, dataset)
	b.panel.Span = 6
	b.panel.HierarchyRows = rows
	return b
}

// MetricRelationship builds an explicit, non-arithmetic link between two
// metrics: a neutral association, a derivation, or a reconciliation.
func MetricRelationship(id, title, dataset string, rel panel.RelationshipSpec) *PanelBuilder {
	b := newPanelBuilder(panel.KindMetricRelationship, id, title, dataset)
	b.panel.Span = 6
	b.panel.Relationship = &rel
	return b
}

func Tabs(id, title string, children ...PanelSpec) PanelSpec {
	return PanelSpec{
		ID:       id,
		Title:    LiteralText(title),
		Kind:     panel.KindTabs,
		Span:     6,
		Children: children,
	}
}

func Grid(id, title string, children ...PanelSpec) PanelSpec {
	return PanelSpec{
		ID:       id,
		Title:    LiteralText(title),
		Kind:     panel.KindGrid,
		Span:     12,
		Children: children,
	}
}

// StatGroup builds a container that renders its Stat children inside one
// shared card, separated by hairlines (columns by default; see Layout).
func StatGroup(id, title string, children ...PanelSpec) *PanelBuilder {
	return &PanelBuilder{
		panel: PanelSpec{
			ID:          id,
			Title:       LiteralText(title),
			Kind:        panel.KindStatGroup,
			Span:        12,
			GroupLayout: panel.GroupColumns,
			Children:    children,
		},
	}
}

func newPanelBuilder(kind panel.Kind, id, title, dataset string) *PanelBuilder {
	return &PanelBuilder{
		panel: PanelSpec{
			ID:      id,
			Title:   LiteralText(title),
			Kind:    kind,
			Dataset: dataset,
			Span:    6,
			Fields: FieldMappingSpec{
				Label:        string(panel.DefaultLabelField),
				Value:        string(panel.DefaultValueField),
				Series:       string(panel.DefaultSeriesField),
				Category:     string(panel.DefaultCategoryField),
				ID:           string(panel.DefaultIDField),
				Cut:          string(panel.DefaultCutField),
				CutLabel:     string(panel.DefaultCutLabelField),
				Final:        string(panel.DefaultFinalField),
				Share:        string(panel.DefaultShareField),
				Confidence:   string(panel.DefaultConfidenceField),
				Availability: string(panel.DefaultAvailabilityField),
			},
		},
	}
}

func (b *PanelBuilder) Span(span int) *PanelBuilder { b.panel.Span = span; return b }

// Height retains compatibility with existing Lens specifications.
func (b *PanelBuilder) Height(height string) *PanelBuilder    { b.panel.Height = height; return b }
func (b *PanelBuilder) Colors(colors ...string) *PanelBuilder { b.panel.Colors = colors; return b }
func (b *PanelBuilder) Legend() *PanelBuilder                 { b.panel.ShowLegend = true; return b }
func (b *PanelBuilder) LegendAt(position panel.LegendPosition) *PanelBuilder {
	b.panel.ShowLegend = true
	b.panel.LegendPosition = position
	return b
}
func (b *PanelBuilder) LegendWidth(px int) *PanelBuilder {
	b.panel.ShowLegend = true
	b.panel.LegendWidthPx = px
	return b
}
func (b *PanelBuilder) LegendOffsetY(px int) *PanelBuilder {
	b.panel.ShowLegend = true
	b.panel.LegendOffsetY = px
	return b
}
func (b *PanelBuilder) FloatingLegend() *PanelBuilder {
	b.panel.ShowLegend = true
	b.panel.LegendFloating = true
	return b
}
func (b *PanelBuilder) CircularScale(scale float64) *PanelBuilder {
	b.panel.CircularScale = scale
	return b
}
func (b *PanelBuilder) CircularOffsetX(px int) *PanelBuilder {
	b.panel.CircularOffsetX = px
	return b
}
func (b *PanelBuilder) TotalBadge() *PanelBuilder { b.panel.ShowTotalBadge = true; return b }

// TotalBadgeValue shows the total badge with a server-computed value instead
// of the client-side sum of plotted points. Use when the plotted series are
// not the raw amounts (e.g. log-scaled panels).
func (b *PanelBuilder) TotalBadgeValue(v float64) *PanelBuilder {
	b.panel.TotalBadgeValue = &v
	return b
}

// HeadlineValue overrides the computed headline of native summary panels
// while leaving their plotted denominator and segment shares unchanged.
func (b *PanelBuilder) HeadlineValue(v float64) *PanelBuilder {
	b.panel.HeadlineValue = &v
	return b
}

func (b *PanelBuilder) Trend(percent float64, label string) *PanelBuilder {
	b.panel.Trend = &panel.TrendSpec{Percent: percent, Label: label}
	return b
}

// TrendWithInvert is Trend for down-is-good metrics: invert flips the
// good/bad color mapping while the arrow still follows the sign.
func (b *PanelBuilder) TrendWithInvert(percent float64, label string, invert bool) *PanelBuilder {
	b.panel.Trend = &panel.TrendSpec{Percent: percent, Label: label, Invert: invert}
	return b
}

func (b *PanelBuilder) TrendAbsoluteDeltaUnit(unit panel.TrendDeltaUnit) *PanelBuilder {
	if b.panel.Trend != nil {
		b.panel.Trend.AbsoluteDeltaUnit = unit
	}
	return b
}

// Status renders a small tone-colored chip in the stat card's label row.
func (b *PanelBuilder) Status(label string, tone panel.StatusTone) *PanelBuilder {
	b.panel.Status = &panel.StatusSpec{Label: label, Tone: tone}
	return b
}

// Sparkline renders an inline trend polyline in the stat card's footer row
// using the default accent stroke.
func (b *PanelBuilder) Sparkline(values []float64) *PanelBuilder {
	b.panel.Sparkline = &panel.SparklineSpec{Values: values}
	return b
}

// SparklineColored is Sparkline with an explicit stroke color.
func (b *PanelBuilder) SparklineColored(values []float64, color string) *PanelBuilder {
	b.panel.Sparkline = &panel.SparklineSpec{Values: values, Color: color}
	return b
}

// Target renders a target/threshold marker on a SegmentBar or HorizontalBar
// panel (bullet-style): a tick at value with label beside it.
func (b *PanelBuilder) Target(value float64, label string) *PanelBuilder {
	b.panel.Target = &panel.TargetSpec{Value: value, Label: label}
	return b
}

// Layout selects a StatGroup's child arrangement (columns or rows).
func (b *PanelBuilder) Layout(l panel.GroupLayout) *PanelBuilder {
	b.panel.GroupLayout = l
	return b
}
func (b *PanelBuilder) Format(spec format.Spec) *PanelBuilder { b.panel.Formatter = &spec; return b }
func (b *PanelBuilder) Action(spec action.Spec) *PanelBuilder { b.panel.Action = &spec; return b }

// Terminal marks this leaf as an intentional end of the interaction path.
func (b *PanelBuilder) Terminal() *PanelBuilder { b.panel.Terminal = true; return b }

// ComparisonUnsupported marks a panel kind that cannot visualize comparison.
func (b *PanelBuilder) ComparisonUnsupported() *PanelBuilder {
	b.panel.ComparisonUnsupported = true
	return b
}
func (b *PanelBuilder) Description(text string) *PanelBuilder {
	b.panel.Description = LiteralText(text)
	return b
}
func (b *PanelBuilder) Info(text string) *PanelBuilder {
	b.panel.Info = LiteralText(text)
	return b
}
func (b *PanelBuilder) Formula(spec formula.Spec) *PanelBuilder {
	b.panel.Formula = &spec
	return b
}
func (b *PanelBuilder) ClassName(name string) *PanelBuilder { b.panel.ClassName = name; return b }
func (b *PanelBuilder) ValueAxisScale(scale panel.AxisScale, base int) *PanelBuilder {
	b.panel.ValueAxis.Scale = scale
	if base > 1 {
		b.panel.ValueAxis.LogBase = base
	}
	return b
}
func (b *PanelBuilder) LogarithmicValueAxis(base int) *PanelBuilder {
	return b.ValueAxisScale(panel.AxisScaleLogarithmic, base)
}
func (b *PanelBuilder) Icon(icon chrome.Icon) *PanelBuilder {
	b.panel.Chrome.Icon = icon
	return b
}
func (b *PanelBuilder) AccentColor(color string) *PanelBuilder {
	b.panel.Chrome.AccentColor = color
	return b
}
func (b *PanelBuilder) DistributedColors() *PanelBuilder {
	b.panel.Distributed = true
	return b
}
func (b *PanelBuilder) SemanticColors(scale, field string) *PanelBuilder {
	b.panel.ColorScale = strings.TrimSpace(scale)
	b.panel.ColorField = field
	return b
}
func (b *PanelBuilder) Fields(mapping FieldMappingSpec) *PanelBuilder {
	b.panel.Fields = mapping
	return b
}
func (b *PanelBuilder) LabelField(name string) *PanelBuilder {
	b.panel.Fields.Label = name
	return b
}
func (b *PanelBuilder) ValueField(name string) *PanelBuilder {
	b.panel.Fields.Value = name
	return b
}

func (b *PanelBuilder) PreviousField(name string) *PanelBuilder {
	b.panel.Fields.Previous = name
	return b
}

func (b *PanelBuilder) BoxFields(lower, q1, median, q3, upper string) *PanelBuilder {
	b.panel.Fields.Lower = lower
	b.panel.Fields.Q1 = q1
	b.panel.Fields.Median = median
	b.panel.Fields.Q3 = q3
	b.panel.Fields.Upper = upper
	return b
}
func (b *PanelBuilder) SeriesField(name string) *PanelBuilder {
	b.panel.Fields.Series = name
	return b
}
func (b *PanelBuilder) CategoryField(name string) *PanelBuilder {
	b.panel.Fields.Category = name
	return b
}
func (b *PanelBuilder) IDField(name string) *PanelBuilder {
	b.panel.Fields.ID = name
	return b
}
func (b *PanelBuilder) StartField(name string) *PanelBuilder {
	b.panel.Fields.StartTime = name
	return b
}
func (b *PanelBuilder) EndField(name string) *PanelBuilder {
	b.panel.Fields.EndTime = name
	return b
}
func (b *PanelBuilder) CutField(name string) *PanelBuilder {
	b.panel.Fields.Cut = name
	return b
}
func (b *PanelBuilder) CutLabelField(name string) *PanelBuilder {
	b.panel.Fields.CutLabel = name
	return b
}
func (b *PanelBuilder) FinalField(name string) *PanelBuilder {
	b.panel.Fields.Final = name
	return b
}

// AnnotationField declares a short, preformatted per-stage note rendered as a
// compact badge. It is generic metadata: producers choose the business text.
func (b *PanelBuilder) AnnotationField(name string) *PanelBuilder {
	b.panel.Fields.Annotation = name
	return b
}

// ToneField declares the frame column carrying a per-row semantic tone for a
// cascade panel's stages ("neutral", "positive", "negative", "inflow"). It
// overrides the flow-direction default color; absent keeps direction coloring.
func (b *PanelBuilder) ToneField(name string) *PanelBuilder {
	b.panel.Fields.Tone = name
	return b
}

// SplitField declares the frame column carrying the part of a cascade stage's
// own movement that differs in kind from the rest of it. Waterfall renderers
// band it separately inside the same bar; a value outside (0, |movement|) is
// not a part of the movement and leaves the bar whole.
func (b *PanelBuilder) SplitField(name string) *PanelBuilder {
	b.panel.Fields.Split = name
	return b
}

// SplitLabelField declares the frame column naming that band.
func (b *PanelBuilder) SplitLabelField(name string) *PanelBuilder {
	b.panel.Fields.SplitLabel = name
	return b
}

func (b *PanelBuilder) ShareField(name string) *PanelBuilder {
	b.panel.Fields.Share = name
	return b
}
func (b *PanelBuilder) ConfidenceField(name string) *PanelBuilder {
	b.panel.Fields.Confidence = name
	return b
}
func (b *PanelBuilder) AvailabilityField(name string) *PanelBuilder {
	b.panel.Fields.Availability = name
	return b
}

// Confidence sets the panel-level default confidence for its elements.
func (b *PanelBuilder) Confidence(confidence panel.Confidence) *PanelBuilder {
	b.panel.Confidence = confidence
	return b
}

// Availability sets the panel-level default availability for its elements.
func (b *PanelBuilder) Availability(availability panel.Availability) *PanelBuilder {
	b.panel.Availability = availability
	return b
}

// RadialTolerance permits small source-rounding differences when reconciling
// partition rows to each ring's declared total.
func (b *PanelBuilder) RadialTolerance(tolerance float64) *PanelBuilder {
	if b.panel.Radial != nil {
		b.panel.Radial.Tolerance = tolerance
	}
	return b
}

// FlowReconcile opts a metric_flow panel into a tolerance-based mismatch note
// between the displayed operands and the supplied result.
func (b *PanelBuilder) FlowReconcile(tolerance float64) *PanelBuilder {
	b.panel.FlowReconcile = &panel.FlowReconciliation{Tolerance: tolerance}
	return b
}

// HierarchyReconcile opts a metric_hierarchy panel into per-parent integrity
// checks: SUM(direct children incl. unallocated) compared against the parent
// within tolerance.
func (b *PanelBuilder) HierarchyReconcile(tolerance float64) *PanelBuilder {
	b.panel.HierarchyReconcile = &panel.HierarchyReconciliation{Tolerance: tolerance}
	return b
}
func (b *PanelBuilder) Columns(columns ...TableColumnSpec) *PanelBuilder {
	b.panel.Columns = columns
	return b
}
func (b *PanelBuilder) Transforms(specs ...transform.Spec) *PanelBuilder {
	b.panel.Transforms = append(b.panel.Transforms, specs...)
	return b
}
func (b *PanelBuilder) Children(children ...PanelSpec) *PanelBuilder {
	b.panel.Children = append(b.panel.Children, children...)
	return b
}

// Presentation sets the panel's opt-in renderer density hints.
func (b *PanelBuilder) Presentation(hints panel.PresentationHints) *PanelBuilder {
	b.panel.Presentation = hints
	return b
}

// Waterfall renders this Cascade as vertical total/delta columns instead of
// narrowing horizontal running-total rows.
func (b *PanelBuilder) Waterfall() *PanelBuilder {
	b.panel.Presentation.Waterfall = true
	return b
}

// BarWidth pins the rendered column thickness in CSS pixels. Five yearly
// columns across a full-width card otherwise read as blocks of colour rather
// than as a series.
func (b *PanelBuilder) BarWidth(pixels int) *PanelBuilder {
	b.panel.Presentation.BarWidthPx = pixels
	return b
}

// LineSeries draws the named series as a line over a stacked bar's columns.
// A measure on another basis — earned against written, actual against plan —
// belongs beside the stack; inside it, it would claim to be one of its parts.
func (b *PanelBuilder) LineSeries(names ...string) *PanelBuilder {
	b.panel.Presentation.LineSeries = append(b.panel.Presentation.LineSeries, names...)
	return b
}

// FocusCanvas opts this drill-hosting panel into focus chrome in the wire
// runtime (breadcrumb, parent-context header, standalone lens selector).
func (b *PanelBuilder) FocusCanvas() *PanelBuilder {
	b.panel.Presentation.FocusCanvas = true
	return b
}

// NonSortable removes a table panel's sort affordances — for a fixed
// decomposition whose rows have an inherent order, not a record list.
func (b *PanelBuilder) NonSortable() *PanelBuilder {
	b.panel.Presentation.NonSortable = true
	return b
}

// NonExpandable removes the panel's expand-to-overlay control. Every panel
// rendered inside a drawer sets it — an overlay over a modal is meaningless.
func (b *PanelBuilder) NonExpandable() *PanelBuilder {
	b.panel.Presentation.NonExpandable = true
	return b
}

// NonExportable removes the panel's export control, e.g. a small derived table
// that is already the drawer's whole point.
func (b *PanelBuilder) NonExportable() *PanelBuilder {
	b.panel.Presentation.NonExportable = true
	return b
}

func (b *PanelBuilder) Build() PanelSpec { return b.panel }

func StaticDataset(name string, static *frame.FrameSet, transforms ...transform.Spec) DatasetSpec {
	return DatasetSpec{
		Name:       name,
		Kind:       "static",
		Static:     static,
		Transforms: append([]transform.Spec(nil), transforms...),
	}
}

func Row(panels ...PanelSpec) RowSpec {
	return RowSpec{Panels: panels}
}

// HeadingRow returns a panel-less row that renders as a section header band,
// used to group the following panel rows under a labeled section.
func HeadingRow(heading string) RowSpec {
	return RowSpec{Heading: LiteralText(heading)}
}

func Column(field, label string) TableColumnSpec {
	return TableColumnSpec{
		Field: field,
		Label: LiteralText(label),
	}
}

func (c TableColumnSpec) WithFormatter(spec *format.Spec) TableColumnSpec {
	c.Formatter = spec
	return c
}

func (c TableColumnSpec) WithAction(spec *action.Spec) TableColumnSpec {
	c.Action = spec
	return c
}

func (c TableColumnSpec) WithText(text string) TableColumnSpec {
	c.Text = LiteralText(text)
	return c
}

// AlignRight right-aligns the column's header and cell text.
func (c TableColumnSpec) AlignRight() TableColumnSpec {
	c.Align = "right"
	return c
}

// Width sets a min-width (px) on the column's cells.
func (c TableColumnSpec) Width(px int) TableColumnSpec {
	c.WidthPx = px
	return c
}

// Bar renders the column as a numeric value with a proportional mini-bar,
// scaled against the column's max absolute value across rows.
func (c TableColumnSpec) Bar() TableColumnSpec {
	c.Cell = &panel.TableCellSpec{Kind: panel.TableCellBar}
	return c
}

// Delta renders the column as a signed delta plus a percent change read from
// percentField, colored by the delta's sign.
func (c TableColumnSpec) Delta(percentField string) TableColumnSpec {
	c.Cell = &panel.TableCellSpec{Kind: panel.TableCellDelta, PercentField: panel.FieldRef(percentField)}
	return c
}

// Underline renders the column as a value over a thin rule colored by sign.
//
// The rule spans the value, not the magnitude: it encodes direction only. A
// column whose numbers should be comparable at a glance wants Bar, which
// scales against the column's own maximum — an underline there reads as a data
// bar that happens to be wrong.
func (c TableColumnSpec) Underline() TableColumnSpec {
	c.Cell = &panel.TableCellSpec{Kind: panel.TableCellUnderline}
	return c
}

// Stacked puts a rich cell's secondary value on its own line under the primary
// one. It is a no-op on columns without a rich cell.
func (c TableColumnSpec) Stacked() TableColumnSpec {
	if c.Cell == nil {
		return c
	}
	cell := *c.Cell
	cell.Stacked = true
	c.Cell = &cell
	return c
}

// Pill marks an actionable column's cells as compact drill pills.
func (c TableColumnSpec) Pill() TableColumnSpec {
	c.Affordance = "pill"
	return c
}

// Quiet makes an actionable column's whole cell the drill target with no
// standing chrome; the drill arrow and value underline appear only on hover.
func (c TableColumnSpec) Quiet() TableColumnSpec {
	c.Affordance = "quiet"
	return c
}

// Tone colors the cell value by a per-row status read from toneField ("pos",
// "warn", "neg"; empty keeps the default text color).
func (c TableColumnSpec) Tone(toneField string) TableColumnSpec {
	c.ToneField = toneField
	return c
}

// Badge renders a muted "?" badge after the cell value for rows whose
// badgeField value is non-empty, using that value as the badge's title.
func (c TableColumnSpec) Badge(badgeField string) TableColumnSpec {
	c.BadgeField = badgeField
	return c
}

// Clamp limits the column's cell text to lines rendered lines.
func (c TableColumnSpec) Clamp(lines int) TableColumnSpec {
	c.ClampLines = lines
	return c
}

// Heatmap opts a numeric column into a value-intensity background.
func (c TableColumnSpec) Heatmap() TableColumnSpec {
	c.Heat = true
	return c
}

// InGroup lists the column under a named section of the column picker.
func (c TableColumnSpec) InGroup(name string) TableColumnSpec {
	c.Group = LiteralText(name)
	return c
}

// HiddenByDefault leaves the column out of the reader's first view; the column
// picker offers it and exports carry it regardless.
func (c TableColumnSpec) HiddenByDefault() TableColumnSpec {
	c.Hidden = true
	return c
}

// LowSample qualifies values backed by fewer than minimum observations.
func (c TableColumnSpec) LowSample(sampleSizeField string, minimum int) TableColumnSpec {
	c.SampleSizeField = sampleSizeField
	c.MinSampleSize = minimum
	return c
}

// WithTotal includes this numeric column in the server-computed total row.
func (c TableColumnSpec) WithTotal() TableColumnSpec {
	c.Total = true
	return c
}

// AsShareOf computes this percentage column from sourceField after filtering.
func (c TableColumnSpec) AsShareOf(sourceField string) TableColumnSpec {
	c.ShareOf = sourceField
	return c
}

// WithFormula attaches a per-row methodology to the column: the header shows
// its definition and every cell shows it bound to that row's operands.
func (c TableColumnSpec) WithFormula(f formula.Spec) TableColumnSpec {
	c.Formula = &f
	return c
}

// WithSecondaryAction adds a compact icon link beside the cell content. An
// empty icon defaults to panel.TableActionIconExternal.
func (c TableColumnSpec) WithSecondaryAction(act action.Spec, label string, icon string) TableColumnSpec {
	c.SecondaryAction = &TableColumnSecondaryAction{Label: LiteralText(label), Icon: panel.TableActionIcon(icon), Action: act}
	return c
}

// PinnedBottom keeps the rows with these ID-field values after every other
// ordinary table row, regardless of sort, and above collapsed row groups.
func (b *PanelBuilder) PinnedBottom(ids ...string) *PanelBuilder {
	b.panel.Presentation.PinnedBottomIDs = append(b.panel.Presentation.PinnedBottomIDs, ids...)
	return b
}

// RowGroupField names the frame column carrying per-row group tags; see
// panel.PresentationHints.RowGroupField.
func (b *PanelBuilder) RowGroupField(field string) *PanelBuilder {
	b.panel.Presentation.RowGroupField = field
	return b
}

// Searchable enables server-side substring search for a table panel.
func (b *PanelBuilder) Searchable() *PanelBuilder {
	b.panel.Table = &panel.TableOptions{Searchable: true}
	return b
}

func Ref(name string) string {
	return name
}
