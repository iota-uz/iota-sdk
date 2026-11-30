// Package spec provides a declarative Go capability DSL, reference resolution
// helpers, a locale-aware plan presenter, and CI contract verification gates.
package spec

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/glossary"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// FieldMeta describes a single entity field for UI localization, enum display,
// and glossary projection.
type FieldMeta struct {
	Name          string            `json:"name"`
	LabelKey      string            `json:"label_key,omitempty"`
	DefaultLabel  string            `json:"default_label,omitempty"`
	EnumLabelKeys map[string]string `json:"enum_label_keys,omitempty"`
	Type          string            `json:"type,omitempty"`
}

// Example is a schema-verifiable invocation example for an operation.
type Example struct {
	Title string          `json:"title"`
	Input json.RawMessage `json:"input"`
}

// RefResolver resolves human-friendly input (name, code, ID) into a canonical
// entity ID and display label. Implementations MUST reject ambiguous matches.
type RefResolver interface {
	Resolve(ctx context.Context, input string) (id string, display string, err error)
}

// RefResolverFunc adapts a function to RefResolver.
type RefResolverFunc func(ctx context.Context, input string) (id string, display string, err error)

func (f RefResolverFunc) Resolve(ctx context.Context, input string) (string, string, error) {
	return f(ctx, input)
}

// RefCandidate represents one candidate returned during reference resolution.
type RefCandidate struct {
	ID      string
	Display string
}

// ResolveUnique enforces strict unique resolution, rejecting empty or ambiguous
// candidate sets with actionable mcp.Failure errors.
func ResolveUnique(input string, candidates []RefCandidate) (string, string, error) {
	switch len(candidates) {
	case 0:
		return "", "", mcp.Fail(mcp.CodeNotFound, mcp.RecoveryFixInput,
			fmt.Sprintf("no match found for reference %q", input))
	case 1:
		return candidates[0].ID, candidates[0].Display, nil
	default:
		labels := make([]string, 0, len(candidates))
		for _, c := range candidates {
			if c.Display != "" {
				labels = append(labels, fmt.Sprintf("%s (%s)", c.Display, c.ID))
			} else {
				labels = append(labels, c.ID)
			}
		}
		return "", "", mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
			fmt.Sprintf("ambiguous reference %q matches multiple records: %s", input, strings.Join(labels, ", "))).
			WithNext("specify the exact ID or a more specific name")
	}
}

// OpSpec declaratively describes one operation on an entity.
type OpSpec struct {
	Name         string
	Description  string
	LabelKey     string
	DefaultLabel string
	ReadOnly     bool
	Idempotent   bool
	Destructive  bool
	Policy       mcp.Policy
	InputSchema  *jsonschema.Schema
	OutputSchema *jsonschema.Schema
	Examples     []Example
	RiskSummary  string
	Handler      func(ctx context.Context, input json.RawMessage) (any, error)
}

// EntitySpec declaratively describes a domain entity, its localized metadata,
// fields, reference resolvers, and operations.
type EntitySpec struct {
	Name         string
	Module       string
	LabelKey     string
	DefaultLabel string
	NavKey       string
	DefaultNav   string
	Aliases      []string
	URLPattern   string
	Fields       []FieldMeta
	Resolvers    map[string]RefResolver
	Ops          []OpSpec
}

// Catalog holds registered EntitySpecs as the single source of truth for
// presentation, glossary projection, and CI verification.
type Catalog struct {
	mu       sync.RWMutex
	entities map[string]EntitySpec
	order    []string
}

// NewCatalog creates an empty EntitySpec catalog.
func NewCatalog() *Catalog {
	return &Catalog{entities: make(map[string]EntitySpec)}
}

// Register validates and adds entity specs to the catalog.
func (c *Catalog) Register(entities ...EntitySpec) error {
	const op serrors.Op = "spec.Catalog.Register"
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range entities {
		name := strings.TrimSpace(e.Name)
		if name == "" {
			return serrors.New(serrors.Invalid, "entity spec Name is required").WithOp(op)
		}
		if _, dup := c.entities[name]; dup {
			return serrors.New(serrors.AlreadyExists, "entity "+name+" is already registered").WithOp(op)
		}
		seenOps := make(map[string]struct{}, len(e.Ops))
		for _, o := range e.Ops {
			opName := strings.TrimSpace(o.Name)
			if opName == "" {
				return serrors.New(serrors.Invalid, "op Name is required on entity "+name).WithOp(op)
			}
			if _, dup := seenOps[opName]; dup {
				return serrors.New(serrors.AlreadyExists, "duplicate op "+name+"."+opName).WithOp(op)
			}
			seenOps[opName] = struct{}{}
		}
		e.Name = name
		e.Aliases = slices.Clone(e.Aliases)
		e.Fields = slices.Clone(e.Fields)
		e.Ops = slices.Clone(e.Ops)
		e.Resolvers = maps.Clone(e.Resolvers)
		c.entities[name] = e
		c.order = append(c.order, name)
	}
	return nil
}

// MustRegister registers entity specs and panics on error.
func (c *Catalog) MustRegister(entities ...EntitySpec) {
	if err := c.Register(entities...); err != nil {
		panic(err)
	}
}

// Entity returns one registered EntitySpec by name.
func (c *Catalog) Entity(name string) (EntitySpec, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entities[name]
	return e, ok
}

// Entities returns all registered EntitySpecs in registration order.
func (c *Catalog) Entities() []EntitySpec {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]EntitySpec, 0, len(c.order))
	for _, name := range c.order {
		out = append(out, c.entities[name])
	}
	return out
}

// Field looks up FieldMeta on an entity.
func (c *Catalog) Field(entityName, fieldName string) (FieldMeta, bool) {
	e, ok := c.Entity(entityName)
	if !ok {
		return FieldMeta{}, false
	}
	for _, f := range e.Fields {
		if f.Name == fieldName {
			return f, true
		}
	}
	return FieldMeta{}, false
}

// Op looks up OpSpec on an entity.
func (c *Catalog) Op(entityName, opName string) (OpSpec, bool) {
	e, ok := c.Entity(entityName)
	if !ok {
		return OpSpec{}, false
	}
	for _, o := range e.Ops {
		if o.Name == opName {
			return o, true
		}
	}
	return OpSpec{}, false
}

// ToGlossaryTerms projects every entity, field, and enum in the catalog into
// glossary.Term entries so help search and app://glossary stay in lockstep.
func (c *Catalog) ToGlossaryTerms() []glossary.Term {
	entities := c.Entities()
	terms := make([]glossary.Term, 0, len(entities))
	for _, e := range entities {
		terms = append(terms, glossary.Term{
			ID:           e.Name,
			Kind:         glossary.KindEntity,
			Module:       e.Module,
			LabelKey:     e.LabelKey,
			DefaultLabel: e.DefaultLabel,
			NavKey:       e.NavKey,
			DefaultNav:   e.DefaultNav,
			Aliases:      slices.Clone(e.Aliases),
			URLPattern:   e.URLPattern,
		})
		for _, f := range e.Fields {
			kind := glossary.KindField
			if len(f.EnumLabelKeys) > 0 {
				kind = glossary.KindEnum
			}
			terms = append(terms, glossary.Term{
				ID:           e.Name + "." + f.Name,
				Kind:         kind,
				Module:       e.Module,
				LabelKey:     f.LabelKey,
				DefaultLabel: f.DefaultLabel,
				EnumLabels:   maps.Clone(f.EnumLabelKeys),
			})
		}
	}
	return terms
}
