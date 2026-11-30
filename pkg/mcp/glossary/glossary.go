// Package glossary provides locale-aware terminology mapping between machine
// identifiers, UI labels, navigation paths, aliases, and enum display labels.
package glossary

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// TermKind classifies an entry in the glossary.
type TermKind string

const (
	KindEntity TermKind = "entity"
	KindField  TermKind = "field"
	KindEnum   TermKind = "enum"
	KindReport TermKind = "report"
	KindScreen TermKind = "screen"
)

func (k TermKind) valid() bool {
	switch k {
	case KindEntity, KindField, KindEnum, KindReport, KindScreen:
		return true
	default:
		return false
	}
}

// Term declares a single domain concept in machine and UI-localizable form.
type Term struct {
	ID           string
	Kind         TermKind
	Module       string
	LabelKey     string
	DefaultLabel string
	NavKey       string
	DefaultNav   string
	Aliases      []string
	URLPattern   string
	EnumLabels   map[string]string
}

// LocalizedTerm is the projected form of a Term for a specific user locale.
type LocalizedTerm struct {
	ID         string            `json:"id"`
	Kind       TermKind          `json:"kind"`
	Module     string            `json:"module,omitempty"`
	UILabel    string            `json:"ui_label"`
	UINav      string            `json:"ui_nav,omitempty"`
	Aliases    []string          `json:"aliases,omitempty"`
	URLPattern string            `json:"url_pattern,omitempty"`
	Enums      map[string]string `json:"enums,omitempty"`
}

// Snapshot is the compact localized glossary projected for a single locale.
type Snapshot struct {
	Locale string          `json:"locale"`
	Terms  []LocalizedTerm `json:"terms"`
}

// LocalizeFunc resolves an i18n key for a given locale. Returning an empty
// string signals that the key has no translation and callers should fall back.
type LocalizeFunc func(locale, key string) string

// Registry stores domain terminology definitions.
type Registry struct {
	mu    sync.RWMutex
	terms map[string]Term
}

// NewRegistry creates an empty terminology registry.
func NewRegistry() *Registry {
	return &Registry{terms: make(map[string]Term)}
}

// Register validates and adds terms to the registry.
func (r *Registry) Register(terms ...Term) error {
	const op serrors.Op = "glossary.Registry.Register"
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, t := range terms {
		id := strings.TrimSpace(t.ID)
		if id == "" {
			return serrors.New(serrors.Invalid, "glossary term ID is required").WithOp(op)
		}
		if !t.Kind.valid() {
			return serrors.New(serrors.Invalid, "invalid glossary term kind "+string(t.Kind)).WithOp(op)
		}
		if _, dup := r.terms[id]; dup {
			return serrors.New(serrors.AlreadyExists, "glossary term "+id+" is already registered").WithOp(op)
		}
		t.ID = id
		t.Aliases = slices.Clone(t.Aliases)
		t.EnumLabels = maps.Clone(t.EnumLabels)
		r.terms[id] = t
	}
	return nil
}

// MustRegister registers terms and panics on error.
func (r *Registry) MustRegister(terms ...Term) {
	if err := r.Register(terms...); err != nil {
		panic(err)
	}
}

// Get returns a registered term by its machine ID.
func (r *Registry) Get(id string) (Term, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.terms[id]
	if !ok {
		return Term{}, false
	}
	t.Aliases = slices.Clone(t.Aliases)
	t.EnumLabels = maps.Clone(t.EnumLabels)
	return t, true
}

// Terms returns all registered terms ordered by ID.
func (r *Registry) Terms() []Term {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Term, 0, len(r.terms))
	for _, t := range r.terms {
		t.Aliases = slices.Clone(t.Aliases)
		t.EnumLabels = maps.Clone(t.EnumLabels)
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Term) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// ForLocale projects the entire registry into a compact Snapshot for locale.
func (r *Registry) ForLocale(locale string, localize func(locale, key string) string) Snapshot {
	if strings.TrimSpace(locale) == "" {
		locale = "en"
	}
	terms := r.Terms()
	localized := make([]LocalizedTerm, 0, len(terms))
	for _, t := range terms {
		localized = append(localized, projectTerm(t, locale, localize))
	}
	return Snapshot{
		Locale: locale,
		Terms:  localized,
	}
}

func projectTerm(t Term, locale string, localize func(locale, key string) string) LocalizedTerm {
	label := resolveText(locale, t.LabelKey, t.DefaultLabel, t.ID, localize)
	nav := resolveText(locale, t.NavKey, t.DefaultNav, "", localize)
	var enums map[string]string
	if len(t.EnumLabels) > 0 {
		enums = make(map[string]string, len(t.EnumLabels))
		for k, v := range t.EnumLabels {
			enums[k] = resolveText(locale, v, v, k, localize)
		}
	}
	return LocalizedTerm{
		ID:         t.ID,
		Kind:       t.Kind,
		Module:     t.Module,
		UILabel:    label,
		UINav:      nav,
		Aliases:    slices.Clone(t.Aliases),
		URLPattern: t.URLPattern,
		Enums:      enums,
	}
}

func resolveText(locale, key, defaultVal, fallback string, localize func(locale, key string) string) string {
	if key != "" && localize != nil {
		if v := strings.TrimSpace(localize(locale, key)); v != "" {
			return v
		}
	}
	if strings.TrimSpace(defaultVal) != "" {
		return defaultVal
	}
	return fallback
}

// TermLookup bridges Registry and a localizer so help search and the
// app://glossary resource share identical localized terminology with zero drift.
type TermLookup struct {
	registry      *Registry
	localize      func(locale, key string) string
	defaultLocale string
}

// NewTermLookup creates a TermLookup backed by reg and localize.
func NewTermLookup(reg *Registry, localize func(locale, key string) string) *TermLookup {
	return &TermLookup{
		registry:      reg,
		localize:      localize,
		defaultLocale: "en",
	}
}

// LocaleFrom extracts the caller's locale from ctx, falling back to defaultLocale.
func (l *TermLookup) LocaleFrom(ctx context.Context) string {
	if p, ok := mcp.PrincipalFrom(ctx); ok && strings.TrimSpace(p.Locale) != "" {
		return strings.TrimSpace(p.Locale)
	}
	if l != nil && l.defaultLocale != "" {
		return l.defaultLocale
	}
	return "en"
}

// Snapshot returns the localized glossary snapshot for the caller in ctx.
func (l *TermLookup) Snapshot(ctx context.Context) Snapshot {
	if l == nil || l.registry == nil {
		return Snapshot{Locale: l.LocaleFrom(ctx), Terms: []LocalizedTerm{}}
	}
	return l.registry.ForLocale(l.LocaleFrom(ctx), l.localize)
}

// Resolve returns a single localized term by machine ID for the caller in ctx.
func (l *TermLookup) Resolve(ctx context.Context, id string) (LocalizedTerm, bool) {
	if l == nil || l.registry == nil {
		return LocalizedTerm{}, false
	}
	t, ok := l.registry.Get(id)
	if !ok {
		return LocalizedTerm{}, false
	}
	return projectTerm(t, l.LocaleFrom(ctx), l.localize), true
}

// Search matches query case-insensitively across ID, UILabel, UINav, Aliases,
// Module, and localized enum values.
func (l *TermLookup) Search(ctx context.Context, query string) []LocalizedTerm {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return l.Snapshot(ctx).Terms
	}
	snap := l.Snapshot(ctx)
	var out []LocalizedTerm
	for _, term := range snap.Terms {
		if matchesTerm(term, q) {
			out = append(out, term)
		}
	}
	return out
}

func matchesTerm(term LocalizedTerm, q string) bool {
	if strings.Contains(strings.ToLower(term.ID), q) ||
		strings.Contains(strings.ToLower(term.UILabel), q) ||
		strings.Contains(strings.ToLower(term.UINav), q) ||
		strings.Contains(strings.ToLower(term.Module), q) {
		return true
	}
	for _, alias := range term.Aliases {
		if strings.Contains(strings.ToLower(alias), q) {
			return true
		}
	}
	for k, v := range term.Enums {
		if strings.Contains(strings.ToLower(k), q) || strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	return false
}
