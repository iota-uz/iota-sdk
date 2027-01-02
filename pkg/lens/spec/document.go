// Package spec defines the JSON-serializable Lens document model and helpers.
package spec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/lens"
	"github.com/iota-uz/iota-sdk/pkg/lens/action"
	"github.com/iota-uz/iota-sdk/pkg/lens/chrome"
	"github.com/iota-uz/iota-sdk/pkg/lens/cube"
	"github.com/iota-uz/iota-sdk/pkg/lens/exportmeta"
	"github.com/iota-uz/iota-sdk/pkg/lens/format"
	"github.com/iota-uz/iota-sdk/pkg/lens/formula"
	"github.com/iota-uz/iota-sdk/pkg/lens/frame"
	"github.com/iota-uz/iota-sdk/pkg/lens/panel"
	"github.com/iota-uz/iota-sdk/pkg/lens/transform"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const DocumentVersion = 2

type BodyPosition string

const (
	BodyPositionAppend  BodyPosition = "append"
	BodyPositionPrepend BodyPosition = "prepend"
)

type Document struct {
	Version          int                        `json:"version"`
	ID               string                     `json:"id"`
	Title            Text                       `json:"title"`
	Description      Text                       `json:"description"`
	Variables        []VariableSpec             `json:"variables,omitempty"`
	BodyPosition     BodyPosition               `json:"bodyPosition,omitempty"`
	Datasets         []DatasetSpec              `json:"datasets,omitempty"`
	Rows             []RowSpec                  `json:"rows,omitempty"`
	Drill            *lens.DrillMeta            `json:"drill,omitempty"`
	DataMode         cube.DataMode              `json:"dataMode,omitempty"`
	DataSource       string                     `json:"dataSource,omitempty"`
	FromSQL          string                     `json:"fromSQL,omitempty"`
	DataRef          string                     `json:"dataRef,omitempty"`
	Params           map[string]lens.ParamValue `json:"params,omitempty"`
	Where            []string                   `json:"where,omitempty"`
	Joins            []cube.JoinSpec            `json:"joins,omitempty"`
	Dimensions       []DimensionSpec            `json:"dimensions,omitempty"`
	Measures         []MeasureSpec              `json:"measures,omitempty"`
	DefaultDimension string                     `json:"defaultDimension,omitempty"`
	Leaf             *cube.LeafSpec             `json:"leaf,omitempty"`
	Cache            CachePolicy                `json:"cache,omitempty"`
	Export           exportmeta.Spec            `json:"export,omitempty"`
	Explorers        []ExplorerSpec             `json:"explorers,omitempty"`
}

type CachePolicy struct {
	Mode lens.CacheMode `json:"mode,omitempty"`
	TTL  Duration       `json:"ttl,omitempty"`
}

type VariableSpec struct {
	Name            string            `json:"name"`
	Label           Text              `json:"label"`
	Kind            lens.VariableKind `json:"kind"`
	Component       string            `json:"component,omitempty"`
	RequestKeys     []string          `json:"requestKeys,omitempty"`
	Default         any               `json:"default,omitempty"`
	Required        bool              `json:"required,omitempty"`
	Description     Text              `json:"description"`
	Options         []VariableOption  `json:"options,omitempty"`
	AllowAllTime    bool              `json:"allowAllTime,omitempty"`
	DefaultDuration Duration          `json:"defaultDuration,omitempty"`
	CompareTo       string            `json:"compareTo,omitempty"`
}

type VariableOption struct {
	Label Text   `json:"label"`
	Value string `json:"value"`
}

type DimensionSpec struct {
	Name         string                  `json:"name"`
	Label        Text                    `json:"label"`
	Type         cube.DimensionType      `json:"type,omitempty"`
	Column       string                  `json:"column,omitempty"`
	LabelColumn  string                  `json:"labelColumn,omitempty"`
	ColorColumn  string                  `json:"colorColumn,omitempty"`
	Field        string                  `json:"field,omitempty"`
	LabelField   string                  `json:"labelField,omitempty"`
	ColorField   string                  `json:"colorField,omitempty"`
	PanelKind    panel.Kind              `json:"panelKind,omitempty"`
	Height       string                  `json:"height,omitempty"`
	Description  Text                    `json:"description"`
	RequiresJoin []string                `json:"requiresJoin,omitempty"`
	Override     *DatasetSpec            `json:"override,omitempty"`
	Transforms   []transform.Spec        `json:"transforms,omitempty"`
	Colors       []string                `json:"colors,omitempty"`
	ValueAxis    panel.ValueAxis         `json:"valueAxis,omitempty"`
	ColorScale   string                  `json:"colorScale,omitempty"`
	Presentation panel.PresentationHints `json:"presentation,omitempty"`
	Map          *panel.MapSpec          `json:"map,omitempty"`
}

type MeasureSpec struct {
	Name         string           `json:"name"`
	Label        Text             `json:"label"`
	Column       string           `json:"column,omitempty"`
	Field        string           `json:"field,omitempty"`
	Aggregation  cube.Aggregation `json:"aggregation"`
	Formatter    *format.Spec     `json:"formatter,omitempty"`
	AccentColor  string           `json:"accentColor,omitempty"`
	Description  Text             `json:"description"`
	Info         Text             `json:"info"`
	RequiresJoin []string         `json:"requiresJoin,omitempty"`
	Override     *DatasetSpec     `json:"override,omitempty"`
	Action       *action.Spec     `json:"action,omitempty"`
	InvertTrend  bool             `json:"invertTrend,omitempty"`
	Formula      *formula.Spec    `json:"formula,omitempty"`
}

type DatasetSpec struct {
	Name                string                   `json:"name"`
	Title               Text                     `json:"title"`
	Kind                lens.DatasetKind         `json:"kind"`
	Source              string                   `json:"source,omitempty"`
	DependsOn           []string                 `json:"dependsOn,omitempty"`
	Query               *lens.QuerySpec          `json:"query,omitempty"`
	Transforms          []transform.Spec         `json:"transforms,omitempty"`
	StaticRef           string                   `json:"staticRef,omitempty"`
	Static              *frame.FrameSet          `json:"-"`
	Description         Text                     `json:"description"`
	Cache               CachePolicy              `json:"cache,omitempty"`
	Export              exportmeta.Spec          `json:"export,omitempty"`
	TimeRangeVariable   string                   `json:"timeRangeVariable,omitempty"`
	ComparisonAlignment lens.ComparisonAlignment `json:"comparisonAlignment,omitempty"`
}

type RowSpec struct {
	Panels []PanelSpec `json:"panels"`
	Class  string      `json:"class,omitempty"`
	// Anchor, when set, gives the rendered section an element id so anything
	// on the page can link to it with a fragment. A summary card whose subject
	// is expanded by a section further down should take the reader there
	// rather than reopen the same content in a drawer.
	Anchor string `json:"anchor,omitempty"`
	// Heading, when set, renders the row as a section header band instead of
	// a panel grid. Used to group panels into labeled sections.
	Heading Text `json:"heading,omitempty,omitzero"`
}

type PanelSpec struct {
	ID          string        `json:"id"`
	Title       Text          `json:"title"`
	Description Text          `json:"description"`
	Info        Text          `json:"info"`
	Formula     *formula.Spec `json:"formula,omitempty"`
	Kind        panel.Kind    `json:"kind"`
	Dataset     string        `json:"dataset,omitempty"`
	Span        int           `json:"span,omitempty"`
	// Height is retained for wire compatibility with existing server-side Lens
	// specs. Renderers that do not support an explicit height safely ignore it.
	Height          string               `json:"height,omitempty"`
	Colors          []string             `json:"colors,omitempty"`
	ShowLegend      bool                 `json:"showLegend,omitempty"`
	LegendPosition  panel.LegendPosition `json:"legendPosition,omitempty"`
	LegendWidthPx   int                  `json:"legendWidth,omitempty"`
	LegendOffsetY   int                  `json:"legendOffsetY,omitempty"`
	LegendFloating  bool                 `json:"legendFloating,omitempty"`
	CircularScale   float64              `json:"circularScale,omitempty"`
	CircularOffsetX int                  `json:"circularOffsetX,omitempty"`
	ShowTotalBadge  bool                 `json:"showTotalBadge,omitempty"`
	TotalBadgeValue *float64             `json:"totalBadgeValue,omitempty"`
	HeadlineValue   *float64             `json:"headlineValue,omitempty"`
	Trend           *panel.TrendSpec     `json:"trend,omitempty"`
	Status          *panel.StatusSpec    `json:"status,omitempty"`
	Sparkline       *panel.SparklineSpec `json:"sparkline,omitempty"`
	Target          *panel.TargetSpec    `json:"target,omitempty"`
	Temporal        *panel.TemporalSpec  `json:"temporal,omitempty"`
	GroupLayout     panel.GroupLayout    `json:"groupLayout,omitempty"`
	// Presentation carries opt-in renderer density hints (legend placement,
	// in-slice labels, total-badge placement, bar width, per-category color).
	// The zero value keeps today's rendering.
	Presentation panel.PresentationHints `json:"presentation,omitzero"`
	Fields       FieldMappingSpec        `json:"fields,omitempty"`
	Formatter    *format.Spec            `json:"formatter,omitempty"`
	Columns      []TableColumnSpec       `json:"columns,omitempty"`
	Table        *panel.TableOptions     `json:"table,omitempty"`
	Transforms   []transform.Spec        `json:"transforms,omitempty"`
	Action       *action.Spec            `json:"action,omitempty"`
	// Terminal explicitly declares that this leaf is an intentional end of the
	// interaction path. Every compiled leaf must set Terminal or expose an
	// action/drill path; the two states are mutually exclusive.
	Terminal bool `json:"terminal,omitempty"`
	// ComparisonUnsupported tells the renderer that this panel kind cannot
	// visualize the active comparison. The renderer owns localized messaging.
	ComparisonUnsupported bool            `json:"comparisonUnsupported,omitempty"`
	Children              []PanelSpec     `json:"children,omitempty"`
	ClassName             string          `json:"className,omitempty"`
	Chrome                chrome.Spec     `json:"-"`
	ChromeIcon            string          `json:"icon,omitempty"`
	AccentColor           string          `json:"accentColor,omitempty"`
	ValueAxis             panel.ValueAxis `json:"valueAxis,omitempty"`
	Distributed           bool            `json:"distributed,omitempty"`
	ColorField            string          `json:"colorField,omitempty"`
	ColorScale            string          `json:"colorScale,omitempty"`
	Export                exportmeta.Spec `json:"export,omitempty"`
	// FlowStages declares a metric_flow panel's ordered operand stages.
	FlowStages []panel.FlowStage `json:"flowStages,omitempty"`
	// FlowReconcile opts a metric_flow panel into a tolerance-based mismatch
	// note between the displayed operands and the supplied result.
	FlowReconcile *panel.FlowReconciliation `json:"flowReconcile,omitempty"`
	// HierarchyRows declares a metric_hierarchy panel's flat row list, linked
	// by HierarchyRow.Parent.
	HierarchyRows []panel.HierarchyRow `json:"hierarchyRows,omitempty"`
	// HierarchyReconcile opts a metric_hierarchy panel into per-parent
	// integrity checks against its children.
	HierarchyReconcile *panel.HierarchyReconciliation `json:"hierarchyReconcile,omitempty"`
	// Relationship declares a metric_relationship panel's two ends, link type,
	// and direction.
	Relationship *panel.RelationshipSpec `json:"relationship,omitempty"`
	// Radial configures a radial panel's progress or partition geometry.
	Radial *panel.RadialSpec `json:"radial,omitempty"`
	// Map configures a choropleth panel's geometry source and exact region join.
	Map *panel.MapSpec `json:"map,omitempty"`
	// Confidence is the panel-level default confidence for its elements; a
	// frame column value or an element's own confidence overrides it.
	Confidence panel.Confidence `json:"confidence,omitempty"`
	// Availability is the panel-level default availability for its elements;
	// a frame column value or an element's own availability overrides it.
	Availability panel.Availability `json:"availability,omitempty"`
}

type TableColumnSpec struct {
	Field     string               `json:"field,omitempty"`
	Label     Text                 `json:"label"`
	Formatter *format.Spec         `json:"formatter,omitempty"`
	Action    *action.Spec         `json:"action,omitempty"`
	Text      Text                 `json:"text"`
	Align     string               `json:"align,omitempty"`
	Cell      *panel.TableCellSpec `json:"cell,omitempty"`
	// WidthPx, when > 0, sets a min-width (px) on the column's cells.
	WidthPx int `json:"width,omitempty"`
	// ClampLines, when > 0, limits the cell text to that many rendered lines.
	ClampLines int `json:"clamp,omitempty"`
	// Affordance selects how an actionable cell advertises its action; "pill"
	// renders a compact pill with a drill arrow, "quiet" makes the whole cell
	// the drill target with hover-only chrome.
	Affordance string `json:"affordance,omitempty"`
	// ToneField names a frame column carrying a per-row status tone ("pos",
	// "warn", "neg") applied to the cell value's color.
	ToneField string `json:"toneField,omitempty"`
	// BadgeField names a frame column carrying a per-row badge tooltip; a
	// non-empty value renders a muted "?" badge after the cell value.
	BadgeField string `json:"badgeField,omitempty"`
	// Heat shades numeric cells by value intensity across the returned frame.
	Heat bool `json:"heat,omitempty"`
	// SampleSizeField carries the observation count behind a derived value.
	SampleSizeField string `json:"sampleSizeField,omitempty"`
	// MinSampleSize is the exclusive confidence threshold. Values below it are
	// retained but marked as a small sample. Zero defaults to five.
	MinSampleSize int    `json:"minSampleSize,omitempty"`
	Total         bool   `json:"total,omitempty"`
	ShareOf       string `json:"shareOf,omitempty"`
	// Formula explains the column's value; field and measure variables resolve
	// against each row.
	Formula *formula.Spec `json:"formula,omitempty"`
	// SecondaryAction renders a compact icon link beside the cell content.
	SecondaryAction *TableColumnSecondaryAction `json:"secondaryAction,omitempty"`
	// Group names the section of the column picker this column is listed under.
	Group Text `json:"group,omitzero"`
	// Hidden leaves the column out of the reader's first view; the column
	// picker offers it and exports carry it regardless.
	Hidden bool `json:"hidden,omitempty"`
}

// TableColumnSecondaryAction is an icon link rendered beside a column's cell.
type TableColumnSecondaryAction struct {
	Label  Text                  `json:"label"`
	Icon   panel.TableActionIcon `json:"icon,omitempty"`
	Action action.Spec           `json:"action"`
}

type FieldMappingSpec struct {
	Label        string `json:"label,omitempty"`
	Value        string `json:"value,omitempty"`
	Previous     string `json:"previous,omitempty"`
	Lower        string `json:"lower,omitempty"`
	Q1           string `json:"q1,omitempty"`
	Median       string `json:"median,omitempty"`
	Q3           string `json:"q3,omitempty"`
	Upper        string `json:"upper,omitempty"`
	Series       string `json:"series,omitempty"`
	Category     string `json:"category,omitempty"`
	ID           string `json:"id,omitempty"`
	StartTime    string `json:"startTime,omitempty"`
	EndTime      string `json:"endTime,omitempty"`
	Cut          string `json:"cut,omitempty"`
	CutLabel     string `json:"cutLabel,omitempty"`
	Final        string `json:"final,omitempty"`
	Annotation   string `json:"annotation,omitempty"`
	Tone         string `json:"tone,omitempty"`
	Split        string `json:"split,omitempty"`
	SplitLabel   string `json:"splitLabel,omitempty"`
	Share        string `json:"share,omitempty"`
	Confidence   string `json:"confidence,omitempty"`
	Availability string `json:"availability,omitempty"`
}

type ExplorerSpec struct {
	ID           string           `json:"id"`
	HostPanelID  string           `json:"hostPanelId"`
	ExpandedSpan int              `json:"expandedSpan,omitempty"`
	Branches     []ExplorerBranch `json:"branches"`
}

type ExplorerBranch struct {
	Key                string                `json:"key"`
	Label              Text                  `json:"label"`
	DefaultPerspective string                `json:"defaultPerspective"`
	Perspectives       []ExplorerPerspective `json:"perspectives"`
}

type ExplorerPerspective struct {
	Key       string          `json:"key"`
	Label     Text            `json:"label"`
	Semantics string          `json:"semantics"`
	RootNode  string          `json:"rootNode"`
	Nodes     []ExplorerNode  `json:"nodes"`
	Export    exportmeta.Spec `json:"export,omitempty"`
}

type ExplorerNode struct {
	Key             string                   `json:"key"`
	Label           Text                     `json:"label"`
	Panel           *PanelSpec               `json:"panel,omitempty"`
	Load            *ExplorerLoadSpec        `json:"load,omitempty"`
	Edges           []ExplorerEdge           `json:"edges,omitempty"`
	DynamicEdges    bool                     `json:"dynamicEdges,omitempty"`
	DynamicTargets  []string                 `json:"dynamicTargets,omitempty"`
	DynamicChildren *ExplorerDynamicChildren `json:"dynamicChildren,omitempty"`
	Check           *ExplorerBalanceCheck    `json:"check,omitempty"`
	// SourceData, when set, declares this level's audit table: the source rows
	// behind the level's aggregate, rendered behind a collapsed disclosure.
	// It compiles into explore.Node.SourceData; unset keeps existing specs
	// byte-identical.
	SourceData *ExplorerSourceData `json:"sourceData,omitempty"`
}

// ExplorerSourceData mirrors explore.SourceData at the spec layer. Panel must
// be a table panel; its executed frame, declared columns and formats are
// carried onto the wire level behind the disclosure.
type ExplorerSourceData struct {
	// Label is the disclosure heading (e.g. "Исходные данные").
	Label Text      `json:"label,omitempty"`
	Panel PanelSpec `json:"panel"`
}

type ExplorerDynamicChildren struct {
	Key    action.ValueSource  `json:"key"`
	Label  action.ValueSource  `json:"label"`
	Target *action.ValueSource `json:"target,omitempty"`
	Action *action.Spec        `json:"action,omitempty"`
}

type ExplorerLoadSpec struct {
	URL           string `json:"url"`
	Method        string `json:"method,omitempty"`
	PreserveQuery bool   `json:"preserveQuery,omitempty"`
}

type ExplorerEdge struct {
	PointKey string       `json:"pointKey"`
	ToNode   string       `json:"toNode,omitempty"`
	Action   *action.Spec `json:"action,omitempty"`
}

type ExplorerBalanceCheck struct {
	Expected  float64 `json:"expected"`
	Actual    float64 `json:"actual"`
	Tolerance float64 `json:"tolerance,omitempty"`
}

func Load(data []byte) (Document, error) {
	const op serrors.Op = "lens.spec.Load"

	var doc Document
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	//nolint:musttag // Document is the canonical Lens JSON payload owned by this package.
	if err := decoder.Decode(&doc); err != nil {
		return Document{}, serrors.Wrap(op, err)
	}
	if err := doc.Validate(); err != nil {
		return Document{}, serrors.Wrap(op, err)
	}
	return doc, nil
}

func LoadFS(fsys fs.FS, name string) (Document, error) {
	const op serrors.Op = "lens.spec.LoadFS"

	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return Document{}, serrors.Wrap(op, err)
	}
	doc, err := Load(data)
	if err != nil {
		return Document{}, serrors.Wrap(op, err)
	}
	return doc, nil
}

func (d Document) EffectiveVersion() int {
	if d.Version == 0 {
		return DocumentVersion
	}
	return d.Version
}

func (d Document) Validate() error {
	if version := d.EffectiveVersion(); version != DocumentVersion {
		return fmt.Errorf("unsupported lens document version %d", version)
	}
	if strings.TrimSpace(d.ID) == "" {
		return fmt.Errorf("document id is required")
	}
	if strings.TrimSpace(d.Title.Resolve("")) == "" {
		return fmt.Errorf("document title is required")
	}
	switch d.BodyPosition {
	case "", BodyPositionAppend, BodyPositionPrepend:
	default:
		return fmt.Errorf("unsupported bodyPosition %q", d.BodyPosition)
	}
	return nil
}

func (d Document) HasSemantic() bool {
	return d.DataMode != "" ||
		strings.TrimSpace(d.DataSource) != "" ||
		strings.TrimSpace(d.FromSQL) != "" ||
		strings.TrimSpace(d.DataRef) != "" ||
		len(d.Dimensions) > 0 ||
		len(d.Measures) > 0
}
