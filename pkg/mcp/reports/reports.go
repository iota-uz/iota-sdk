// Package reports provides a single-computation reporting engine so UI screens,
// exports, and MCP agents share identical formulas, formatting, and drill-downs.
package reports

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// ReportBasis explains how a report's numbers were calculated.
type ReportBasis struct {
	DateField      string   `json:"date_field,omitempty"`
	Currency       string   `json:"currency,omitempty"`
	FXPolicy       string   `json:"fx_policy,omitempty"`
	Excludes       []string `json:"excludes,omitempty"`
	FormulaSummary string   `json:"formula_summary,omitempty"`
}

// Cell carries an exact lossless value alongside its UI-formatted display string
// and an optional opaque drill token to fetch underlying source rows.
type Cell struct {
	Raw     string `json:"raw"`
	Display string `json:"display"`
	Drill   string `json:"drill,omitempty"`
}

// MatrixRow is a single line in a tabular/hierarchical report matrix.
type MatrixRow struct {
	Label string `json:"label"`
	Sub   string `json:"sub,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Cells []Cell `json:"cells,omitempty"`
	Total Cell   `json:"total"`
	Share string `json:"share,omitempty"`
	Count int    `json:"count,omitempty"`
}

// Matrix represents a multi-column report table shared across UI and MCP.
type Matrix struct {
	Title    string      `json:"title,omitempty"`
	Subtitle string      `json:"subtitle,omitempty"`
	Columns  []string    `json:"columns"`
	Rows     []MatrixRow `json:"rows"`
}

// Card represents a top-level KPI summary card on a report screen.
type Card struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value Cell   `json:"value"`
	Delta string `json:"delta,omitempty"`
	Sub   string `json:"sub,omitempty"`
}

// ReportDocument is the canonical single-computation output of a report.
type ReportDocument struct {
	ReportID  string      `json:"report_id"`
	Title     string      `json:"title"`
	NavPath   string      `json:"nav_path,omitempty"`
	ScreenURL string      `json:"screen_url,omitempty"`
	AsOf      string      `json:"as_of,omitempty"`
	From      string      `json:"from,omitempty"`
	To        string      `json:"to,omitempty"`
	Basis     ReportBasis `json:"basis"`
	Matrix    *Matrix     `json:"matrix,omitempty"`
	Cards     []Card      `json:"cards,omitempty"`
	Data      any         `json:"data,omitempty"`
	Note      string      `json:"note,omitempty"`
}

// DrillRow is one underlying source record contributing to a drilled Cell.
type DrillRow struct {
	ID     string         `json:"id"`
	Entity string         `json:"entity"`
	Date   string         `json:"date,omitempty"`
	Label  string         `json:"label"`
	Amount Cell           `json:"amount"`
	URL    string         `json:"url,omitempty"`
	Fields map[string]any `json:"fields,omitempty"`
}

// DrillResult is returned when drilling into a Cell's opaque Drill token.
type DrillResult struct {
	ReportID  string     `json:"report_id"`
	Title     string     `json:"title"`
	Total     Cell       `json:"total"`
	Rows      []DrillRow `json:"rows"`
	Truncated bool       `json:"truncated,omitempty"`
}

// Spec defines a single report backed by one shared computation and drill-down.
type Spec interface {
	ID() string
	TitleKey() string
	NavKey() string
	Aliases() []string
	ParamsSchema() *jsonschema.Schema
	Policy() mcp.Policy
	ScreenURL(params json.RawMessage) string
	Compute(ctx context.Context, params json.RawMessage) (*ReportDocument, error)
	Drill(ctx context.Context, token string) (*DrillResult, error)
}

// Registry stores registered report specifications.
type Registry struct {
	mu    sync.RWMutex
	specs map[string]Spec
}

// NewRegistry creates an empty report registry.
func NewRegistry() *Registry {
	return &Registry{specs: make(map[string]Spec)}
}

// Register validates and adds one or more report specs.
func (r *Registry) Register(specs ...Spec) error {
	const op serrors.Op = "reports.Registry.Register"
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range specs {
		if s == nil {
			return serrors.New(serrors.Invalid, "nil report spec").WithOp(op)
		}
		id := strings.TrimSpace(s.ID())
		if id == "" {
			return serrors.New(serrors.Invalid, "report spec ID is required").WithOp(op)
		}
		if _, dup := r.specs[id]; dup {
			return serrors.New(serrors.AlreadyExists, "report "+id+" is already registered").WithOp(op)
		}
		r.specs[id] = s
	}
	return nil
}

// MustRegister registers specs and panics on error.
func (r *Registry) MustRegister(specs ...Spec) {
	if err := r.Register(specs...); err != nil {
		panic(err)
	}
}

// Get looks up a report by its exact machine ID.
func (r *Registry) Get(id string) (Spec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.specs[strings.TrimSpace(id)]
	return s, ok
}

// Find looks up a report by exact ID or case-insensitive alias.
func (r *Registry) Find(query string) (Spec, bool) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, false
	}
	if s, ok := r.Get(q); ok {
		return s, true
	}
	low := strings.ToLower(q)
	for _, s := range r.List() {
		if strings.ToLower(s.ID()) == low {
			return s, true
		}
		for _, a := range s.Aliases() {
			if strings.ToLower(strings.TrimSpace(a)) == low {
				return s, true
			}
		}
	}
	return nil, false
}

// List returns all registered report specs ordered by ID.
func (r *Registry) List() []Spec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Spec, 0, len(r.specs))
	for _, s := range r.specs {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Spec) int { return strings.Compare(a.ID(), b.ID()) })
	return out
}
