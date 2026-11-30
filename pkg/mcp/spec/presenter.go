package spec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

// DefaultTableGroupThreshold is the minimum number of consecutive same-entity
// create items that PlanPresenter collapses into a table with hoisted shared fields.
const DefaultTableGroupThreshold = 3

// PlanItem is the decoupled input item presented by PlanPresenter.
type PlanItem struct {
	Index  int              `json:"index"`
	Entity string           `json:"entity"`
	Op     string           `json:"op"`
	ID     string           `json:"id,omitempty"`
	URL    string           `json:"url,omitempty"`
	Diff   []fielddiff.Diff `json:"diff"`
}

// PresentedField is one localized field entry or diff line.
type PresentedField struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	State  string `json:"state,omitempty"`
}

// PresentedRow is one item or table row in a PresentedGroup.
type PresentedRow struct {
	Index  int               `json:"index"`
	ID     string            `json:"id,omitempty"`
	URL    string            `json:"url,omitempty"`
	Fields []PresentedField  `json:"fields,omitempty"`
	Values map[string]string `json:"values,omitempty"`
}

// PresentedGroup is either a single item ("item") or a compact table ("table")
// for >= TableThreshold consecutive same-entity creates with hoisted shared fields.
type PresentedGroup struct {
	Kind         string           `json:"kind"`
	Entity       string           `json:"entity"`
	EntityLabel  string           `json:"entity_label"`
	Op           string           `json:"op"`
	OpLabel      string           `json:"op_label"`
	Title        string           `json:"title"`
	Count        int              `json:"count"`
	SharedFields []PresentedField `json:"shared_fields,omitempty"`
	Columns      []PresentedField `json:"columns,omitempty"`
	Rows         []PresentedRow   `json:"rows"`
}

// PresentedPlan is the localized, UI-ready presentation of a change plan.
type PresentedPlan struct {
	Locale        string           `json:"locale"`
	Summary       string           `json:"summary"`
	Groups        []PresentedGroup `json:"groups"`
	Warnings      []string         `json:"warnings,omitempty"`
	PolicyReasons []string         `json:"policy_reasons,omitempty"`
}

// PresenterConfig configures a PlanPresenter.
type PresenterConfig struct {
	Catalog        *Catalog
	Localizer      func(locale, key string) string
	DefaultLocale  string
	TableThreshold int
}

// PlanPresenter converts raw PlanItems into localized, UI-ready PresentedPlans.
type PlanPresenter struct {
	catalog        *Catalog
	localizer      func(locale, key string) string
	defaultLocale  string
	tableThreshold int
}

// NewPlanPresenter creates a PlanPresenter with sensible defaults.
func NewPlanPresenter(cfg PresenterConfig) *PlanPresenter {
	loc := strings.TrimSpace(cfg.DefaultLocale)
	if loc == "" {
		loc = "en"
	}
	threshold := cfg.TableThreshold
	if threshold <= 0 {
		threshold = DefaultTableGroupThreshold
	}
	return &PlanPresenter{
		catalog:        cfg.Catalog,
		localizer:      cfg.Localizer,
		defaultLocale:  loc,
		tableThreshold: threshold,
	}
}

// Present transforms items, warnings, and policy reasons into a localized PresentedPlan.
func (p *PlanPresenter) Present(ctx context.Context, items []PlanItem, warnings, policyReasons []string) PresentedPlan {
	locale := p.localeFrom(ctx)
	groups := make([]PresentedGroup, 0, len(items))

	for i := 0; i < len(items); {
		if items[i].Op == "create" {
			j := i + 1
			for j < len(items) && items[j].Op == "create" && items[j].Entity == items[i].Entity {
				j++
			}
			if j-i >= p.tableThreshold {
				groups = append(groups, p.buildCreateTableGroup(locale, items[i:j]))
				i = j
				continue
			}
		}
		groups = append(groups, p.buildItemGroup(locale, items[i]))
		i++
	}

	return PresentedPlan{
		Locale:        locale,
		Summary:       p.buildSummary(locale, items),
		Groups:        groups,
		Warnings:      slices.Clone(warnings),
		PolicyReasons: slices.Clone(policyReasons),
	}
}

func (p *PlanPresenter) localeFrom(ctx context.Context) string {
	if pr, ok := mcp.PrincipalFrom(ctx); ok && strings.TrimSpace(pr.Locale) != "" {
		return strings.TrimSpace(pr.Locale)
	}
	return p.defaultLocale
}

func (p *PlanPresenter) localize(locale, key, fallback string) string {
	if key != "" && p.localizer != nil {
		if v := strings.TrimSpace(p.localizer(locale, key)); v != "" {
			return v
		}
	}
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	return key
}

func (p *PlanPresenter) entityLabel(locale, entity string) string {
	if p.catalog != nil {
		if e, ok := p.catalog.Entity(entity); ok {
			return p.localize(locale, e.LabelKey, firstNonEmpty(e.DefaultLabel, e.Name))
		}
	}
	return entity
}

func (p *PlanPresenter) opLabel(locale, entity, op string) string {
	if p.catalog != nil {
		if o, ok := p.catalog.Op(entity, op); ok {
			return p.localize(locale, o.LabelKey, firstNonEmpty(o.DefaultLabel, o.Name))
		}
	}
	return op
}

func (p *PlanPresenter) fieldLabel(locale, entity, field string) string {
	if p.catalog != nil {
		if f, ok := p.catalog.Field(entity, field); ok {
			return p.localize(locale, f.LabelKey, firstNonEmpty(f.DefaultLabel, f.Name))
		}
	}
	return field
}

func (p *PlanPresenter) formatValue(locale, entity, field string, fv fielddiff.FieldValue) string {
	switch fv.State {
	case fielddiff.StateAbsent, "":
		return ""
	case fielddiff.StateRedacted:
		return "•••"
	case fielddiff.StateValue:
		raw := bytes.TrimSpace(fv.Value)
		if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
			return ""
		}
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			if p.catalog != nil {
				if fm, ok := p.catalog.Field(entity, field); ok && len(fm.EnumLabelKeys) > 0 {
					if key, ok := fm.EnumLabelKeys[s]; ok {
						return p.localize(locale, key, s)
					}
				}
			}
			return s
		}
		return string(raw)
	default:
		return ""
	}
}

func (p *PlanPresenter) buildItemGroup(locale string, item PlanItem) PresentedGroup {
	entLabel := p.entityLabel(locale, item.Entity)
	opLabel := p.opLabel(locale, item.Entity, item.Op)
	fields := make([]PresentedField, 0, len(item.Diff))
	for _, d := range item.Diff {
		fields = append(fields, PresentedField{
			Field:  d.Field,
			Label:  p.fieldLabel(locale, item.Entity, d.Field),
			Before: p.formatValue(locale, item.Entity, d.Field, d.Before),
			After:  p.formatValue(locale, item.Entity, d.Field, d.After),
			State:  string(d.After.State),
		})
	}
	title := fmt.Sprintf("%s %s", opLabel, entLabel)
	if item.ID != "" {
		title += " (" + item.ID + ")"
	}
	return PresentedGroup{
		Kind:        "item",
		Entity:      item.Entity,
		EntityLabel: entLabel,
		Op:          item.Op,
		OpLabel:     opLabel,
		Title:       title,
		Count:       1,
		Rows: []PresentedRow{{
			Index:  item.Index,
			ID:     item.ID,
			URL:    item.URL,
			Fields: fields,
		}},
	}
}

func (p *PlanPresenter) buildCreateTableGroup(locale string, run []PlanItem) PresentedGroup {
	entity := run[0].Entity
	entLabel := p.entityLabel(locale, entity)
	opLabel := p.opLabel(locale, entity, run[0].Op)

	// Collect ordered field names and per-row formatted values.
	var fieldOrder []string
	seenField := make(map[string]bool)
	rowMaps := make([]map[string]string, len(run))
	rowPresent := make([]map[string]bool, len(run))
	for i, item := range run {
		rowMaps[i] = make(map[string]string, len(item.Diff))
		rowPresent[i] = make(map[string]bool, len(item.Diff))
		for _, d := range item.Diff {
			if !seenField[d.Field] {
				seenField[d.Field] = true
				fieldOrder = append(fieldOrder, d.Field)
			}
			rowMaps[i][d.Field] = p.formatValue(locale, entity, d.Field, d.After)
			rowPresent[i][d.Field] = d.After.State == fielddiff.StateValue || d.After.State == fielddiff.StateRedacted
		}
	}

	// Hoist fields whose formatted value is identical and present across every row.
	var shared []PresentedField
	var columns []PresentedField
	sharedSet := make(map[string]bool)
	for _, f := range fieldOrder {
		allSame := true
		firstVal := rowMaps[0][f]
		for i := range run {
			if !rowPresent[i][f] || rowMaps[i][f] != firstVal {
				allSame = false
				break
			}
		}
		pf := PresentedField{
			Field: f,
			Label: p.fieldLabel(locale, entity, f),
		}
		if allSame && firstVal != "" {
			pf.After = firstVal
			shared = append(shared, pf)
			sharedSet[f] = true
		} else {
			columns = append(columns, pf)
		}
	}

	rows := make([]PresentedRow, 0, len(run))
	for i, item := range run {
		vals := make(map[string]string, len(columns))
		rowFields := make([]PresentedField, 0, len(columns))
		for _, col := range columns {
			v := rowMaps[i][col.Field]
			vals[col.Field] = v
			rowFields = append(rowFields, PresentedField{
				Field: col.Field,
				Label: col.Label,
				After: v,
			})
		}
		rows = append(rows, PresentedRow{
			Index:  item.Index,
			ID:     item.ID,
			URL:    item.URL,
			Values: vals,
			Fields: rowFields,
		})
	}

	return PresentedGroup{
		Kind:         "table",
		Entity:       entity,
		EntityLabel:  entLabel,
		Op:           run[0].Op,
		OpLabel:      opLabel,
		Title:        fmt.Sprintf("%s %s (%d)", opLabel, entLabel, len(run)),
		Count:        len(run),
		SharedFields: shared,
		Columns:      columns,
		Rows:         rows,
	}
}

func (p *PlanPresenter) buildSummary(locale string, items []PlanItem) string {
	if len(items) == 0 {
		return "0 changes"
	}
	type bucket struct {
		key   string
		label string
		count int
	}
	var buckets []*bucket
	byKey := make(map[string]*bucket)
	for _, item := range items {
		k := item.Op + ":" + item.Entity
		b, ok := byKey[k]
		if !ok {
			b = &bucket{
				key:   k,
				label: fmt.Sprintf("%s %s", p.opLabel(locale, item.Entity, item.Op), p.entityLabel(locale, item.Entity)),
			}
			byKey[k] = b
			buckets = append(buckets, b)
		}
		b.count++
	}
	parts := make([]string, 0, len(buckets))
	for _, b := range buckets {
		parts = append(parts, fmt.Sprintf("%s (%d)", b.label, b.count))
	}
	return fmt.Sprintf("%d changes: %s", len(items), strings.Join(parts, ", "))
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
