package lookup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/agnivade/levenshtein"
	"github.com/google/jsonschema-go/jsonschema"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/glossary"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// HelpName is the progressive 4-tier discovery operation name.
const HelpName = "help"

const (
	DetailSummary   = "summary"
	DetailBrief     = "brief"
	DetailSignature = "signature"
	DetailSchema    = "schema"

	// BriefMaxChars is the strict character cap on serialized "brief" responses.
	BriefMaxChars     = 2000
	signatureMaxChars = 4000
)

// Guide is a long-form workflow or domain guide returned by help({topic: "guide:<id>"}).
type Guide struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Body    string `json:"body"`
}

// GuideSummary is the compact guide entry shown in topic="guides" and catalogs.
type GuideSummary struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

// Example is a verified input invocation example for an operation, entity op, or report.
type Example struct {
	Title string          `json:"title,omitempty"`
	Input json.RawMessage `json:"input"`
	Note  string          `json:"note,omitempty"`
}

// HelpEntry supplies rich documentation for a tool, entity.op, or report.
type HelpEntry struct {
	Name         string
	Module       string
	Kind         string
	Summary      string
	Description  string
	UILabel      string
	LabelKey     string
	UINav        string
	NavKey       string
	Aliases      []string
	Examples     []Example
	RiskSummary  string
	SideEffects  bool
	Idempotent   bool
	Destructive  bool
	Via          []string
	InputSchema  *jsonschema.Schema
	OutputSchema *jsonschema.Schema
	Meta         map[string]any
}

// HelpConfig configures the progressive 4-tier help operation.
type HelpConfig struct {
	Policy    mcp.Policy
	Guides    map[string]Guide
	Entries   func(ctx context.Context) []HelpEntry
	Localizer func(ctx context.Context, key string) string
	Glossary  *glossary.TermLookup
}

// HelpInput is the input schema of the help operation.
type HelpInput struct {
	Topic  string `json:"topic,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// HelpSummaryItem is the Tier 1 ("summary") representation of one capability.
type HelpSummaryItem struct {
	Name        string   `json:"name"`
	Module      string   `json:"module,omitempty"`
	Kind        string   `json:"kind,omitempty"`
	UILabel     string   `json:"ui_label,omitempty"`
	UINav       string   `json:"ui_nav,omitempty"`
	Summary     string   `json:"summary"`
	SideEffects bool     `json:"side_effects"`
	Via         []string `json:"via"`
}

// HelpCatalog is returned for topic="" or topic="catalog".
type HelpCatalog struct {
	Detail  string                       `json:"detail"`
	Modules map[string][]HelpSummaryItem `json:"modules"`
	Guides  []GuideSummary               `json:"guides,omitempty"`
	Usage   map[string]string            `json:"usage"`
}

// HelpModuleResult is returned when topic matches a module name.
type HelpModuleResult struct {
	Module string `json:"module"`
	Detail string `json:"detail"`
	Items  []any  `json:"items"`
}

// HelpSearchResult is returned when topic matches via free-text search.
type HelpSearchResult struct {
	Query  string         `json:"query"`
	Detail string         `json:"detail"`
	Items  []any          `json:"items"`
	Guides []GuideSummary `json:"guides,omitempty"`
}

// HelpBrief is the Tier 2 ("brief") representation, strictly capped at <= 2000 chars.
type HelpBrief struct {
	Name          string   `json:"name"`
	Module        string   `json:"module,omitempty"`
	UILabel       string   `json:"ui_label,omitempty"`
	UINav         string   `json:"ui_nav,omitempty"`
	Summary       string   `json:"summary"`
	SideEffects   bool     `json:"side_effects"`
	Via           []string `json:"via"`
	Signature     string   `json:"signature"`
	RequiredInput []string `json:"required_input,omitempty"`
	RiskSummary   string   `json:"risk_summary,omitempty"`
	Example       *Example `json:"example,omitempty"`
	NextDetail    string   `json:"next_detail"`
}

// HelpSignature is the Tier 3 ("signature") representation.
type HelpSignature struct {
	Name        string    `json:"name"`
	Module      string    `json:"module,omitempty"`
	UILabel     string    `json:"ui_label,omitempty"`
	UINav       string    `json:"ui_nav,omitempty"`
	Description string    `json:"description"`
	SideEffects bool      `json:"side_effects"`
	Idempotent  bool      `json:"idempotent"`
	Destructive bool      `json:"destructive"`
	Via         []string  `json:"via"`
	InputType   string    `json:"input_type"`
	OutputType  string    `json:"output_type,omitempty"`
	DepthUsed   int       `json:"depth_used"`
	RiskSummary string    `json:"risk_summary,omitempty"`
	Examples    []Example `json:"examples,omitempty"`
	NextDetail  string    `json:"next_detail"`
}

// HelpSchema is the Tier 4 ("schema") representation.
type HelpSchema struct {
	Name         string             `json:"name"`
	Module       string             `json:"module,omitempty"`
	UILabel      string             `json:"ui_label,omitempty"`
	UINav        string             `json:"ui_nav,omitempty"`
	Description  string             `json:"description"`
	SideEffects  bool               `json:"side_effects"`
	Idempotent   bool               `json:"idempotent"`
	Destructive  bool               `json:"destructive"`
	Via          []string           `json:"via"`
	Aliases      []string           `json:"aliases,omitempty"`
	RiskSummary  string             `json:"risk_summary,omitempty"`
	Examples     []Example          `json:"examples,omitempty"`
	InputSchema  *jsonschema.Schema `json:"input_schema,omitempty"`
	OutputSchema *jsonschema.Schema `json:"output_schema,omitempty"`
	Meta         map[string]any     `json:"meta,omitempty"`
}

// HelpNotFound is returned with fuzzy Levenshtein suggestions when topic has no matches.
type HelpNotFound struct {
	Found      bool     `json:"found"`
	Topic      string   `json:"topic"`
	Message    string   `json:"message"`
	DidYouMean []string `json:"did_you_mean"`
}

// Help returns the 4-tier progressive discovery operation ("help"). It is a
// read-only operation in the shared registry, leaving describe intact for
// backwards compatibility.
func Help(engine *mcp.Engine, cfg HelpConfig) (mcp.Tool, error) {
	const op serrors.Op = "lookup.Help"
	if engine == nil {
		return nil, serrors.New(serrors.Invalid, "engine is required").WithOp(op)
	}
	guides := make(map[string]Guide, len(cfg.Guides))
	for k, g := range cfg.Guides {
		if g.ID == "" {
			g.ID = k
		}
		guides[g.ID] = g
	}
	cfg.Guides = guides

	return &helpTool{
		engine: engine,
		cfg:    cfg,
		spec: mcp.Spec{
			Name: HelpName,
			Description: "Progressive 4-tier discovery for operations, entity actions, reports, and guides. " +
				"Omit topic (or pass \"catalog\") for the grouped summary; pass a module, tool, entity.op, " +
				"\"guides\", \"guide:<id>\", or a localized search phrase (such as a UI label or alias). " +
				"Use detail: summary | brief | signature | schema.",
			Input: &jsonschema.Schema{
				Type:                 "object",
				AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
				Properties: map[string]*jsonschema.Schema{
					"topic": {
						Type:        "string",
						Description: "catalog (default), <module>, <tool>, <entity>.<op>, guides, guide:<id>, or free-text search",
					},
					"detail": {
						Type:        "string",
						Enum:        []any{DetailSummary, DetailBrief, DetailSignature, DetailSchema},
						Description: "progressive detail tier: summary, brief (default for single item), signature, or schema",
					},
				},
			},
			Annotations: mcp.Annotations{Title: "Help", ReadOnly: true, Idempotent: true},
			Policy:      cfg.Policy,
		},
	}, nil
}

type helpTool struct {
	engine *mcp.Engine
	cfg    HelpConfig
	spec   mcp.Spec
}

func (h *helpTool) Spec() mcp.Spec { return h.spec }

func (h *helpTool) Call(ctx context.Context, raw json.RawMessage) (any, error) {
	var in HelpInput
	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&in); err != nil {
			return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
		}
	}

	topic := strings.TrimSpace(in.Topic)
	detail := strings.TrimSpace(in.Detail)
	if detail != "" && detail != DetailSummary && detail != DetailBrief && detail != DetailSignature && detail != DetailSchema {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput,
			"detail must be one of summary, brief, signature, schema",
			mcp.Issue{Path: "/detail", Code: "enum", Message: "invalid detail tier"})
	}

	items := h.collectItems(ctx)

	if topic == "" || strings.EqualFold(topic, "catalog") {
		return h.buildCatalog(ctx, items), nil
	}

	if strings.EqualFold(topic, "guides") {
		return map[string]any{"guides": h.guideSummaries()}, nil
	}

	if strings.HasPrefix(strings.ToLower(topic), "guide:") {
		id := strings.TrimSpace(topic[len("guide:"):])
		if g, ok := h.cfg.Guides[id]; ok {
			return g, nil
		}
		return h.notFound(topic, h.guideSuggestions(id)), nil
	}

	// Exact match by item name (case-sensitive first, then case-insensitive).
	if item, ok := findExactItem(items, topic); ok {
		tier := detail
		if tier == "" {
			tier = DetailBrief
		}
		return h.renderItem(item, tier), nil
	}

	// Exact match by module name (case-insensitive).
	if modItems, modName := filterByModule(items, topic); len(modItems) > 0 {
		tier := detail
		if tier == "" {
			tier = DetailSummary
		}
		rendered := make([]any, 0, len(modItems))
		for _, it := range modItems {
			rendered = append(rendered, h.renderItem(it, tier))
		}
		return HelpModuleResult{
			Module: modName,
			Detail: tier,
			Items:  rendered,
		}, nil
	}

	// Free-text search across names, summaries, descriptions, localized UI labels, nav, aliases, and guides.
	matchedItems, matchedGuides := h.search(items, topic)
	if len(matchedItems) > 0 || len(matchedGuides) > 0 {
		tier := detail
		if tier == "" {
			if len(matchedItems) == 1 && len(matchedGuides) == 0 && isExactAliasOrLabel(matchedItems[0], topic) {
				tier = DetailBrief
			} else {
				tier = DetailSummary
			}
		}
		if len(matchedItems) == 1 && len(matchedGuides) == 0 && tier != DetailSummary {
			return h.renderItem(matchedItems[0], tier), nil
		}
		rendered := make([]any, 0, len(matchedItems))
		for _, it := range matchedItems {
			rendered = append(rendered, h.renderItem(it, tier))
		}
		return HelpSearchResult{
			Query:  topic,
			Detail: tier,
			Items:  rendered,
			Guides: matchedGuides,
		}, nil
	}

	return h.notFound(topic, h.fuzzySuggestions(items, topic)), nil
}

func (h *helpTool) executable(ctx context.Context) bool {
	spec, ok := h.engine.Registry().Spec(ExecuteName)
	return ok && spec.EntryPoint && h.engine.Allows(ctx, spec.Policy)
}

func (h *helpTool) collectItems(ctx context.Context) []HelpEntry {
	executable := h.executable(ctx)
	byName := make(map[string]HelpEntry)
	order := make([]string, 0)

	for _, spec := range h.engine.Operations(ctx) {
		ways := via(spec, executable)
		if len(ways) == 0 {
			continue
		}
		mod := inferModule(spec.Name, spec.Meta)
		entry := HelpEntry{
			Name:         spec.Name,
			Module:       mod,
			Kind:         "tool",
			Summary:      summary(spec.Description),
			Description:  spec.Description,
			UILabel:      spec.Annotations.Title,
			SideEffects:  !spec.Annotations.ReadOnly,
			Idempotent:   spec.Annotations.Idempotent,
			Destructive:  spec.Annotations.Destructive,
			Via:          ways,
			InputSchema:  spec.Input,
			OutputSchema: spec.Output,
			Meta:         maps.Clone(spec.Meta),
		}
		byName[spec.Name] = entry
		order = append(order, spec.Name)
	}

	if h.cfg.Entries != nil {
		for _, custom := range h.cfg.Entries(ctx) {
			name := strings.TrimSpace(custom.Name)
			if name == "" {
				continue
			}
			custom.Name = name
			if existing, ok := byName[name]; ok {
				byName[name] = mergeEntry(existing, custom)
			} else {
				if custom.Module == "" {
					custom.Module = inferModule(name, custom.Meta)
				}
				if custom.Summary == "" {
					custom.Summary = summary(custom.Description)
				}
				if custom.Description == "" {
					custom.Description = custom.Summary
				}
				if len(custom.Via) == 0 {
					if !custom.SideEffects {
						custom.Via = []string{ToolName}
						if executable {
							custom.Via = append(custom.Via, ExecuteName)
						}
					} else if executable {
						custom.Via = []string{ExecuteName}
					}
				}
				byName[name] = custom
				order = append(order, name)
			}
		}
	}

	slices.Sort(order)
	out := make([]HelpEntry, 0, len(order))
	for _, name := range order {
		e := byName[name]
		e = h.localizeEntry(ctx, e)
		out = append(out, e)
	}
	return out
}

func mergeEntry(base, over HelpEntry) HelpEntry {
	if over.Module != "" {
		base.Module = over.Module
	}
	if over.Kind != "" {
		base.Kind = over.Kind
	}
	if over.Summary != "" {
		base.Summary = over.Summary
	}
	if over.Description != "" {
		base.Description = over.Description
	}
	if over.UILabel != "" {
		base.UILabel = over.UILabel
	}
	if over.LabelKey != "" {
		base.LabelKey = over.LabelKey
	}
	if over.UINav != "" {
		base.UINav = over.UINav
	}
	if over.NavKey != "" {
		base.NavKey = over.NavKey
	}
	if len(over.Aliases) > 0 {
		base.Aliases = appendUniqueStrings(base.Aliases, over.Aliases...)
	}
	if len(over.Examples) > 0 {
		base.Examples = slices.Clone(over.Examples)
	}
	if over.RiskSummary != "" {
		base.RiskSummary = over.RiskSummary
	}
	if over.InputSchema != nil {
		base.InputSchema = over.InputSchema
	}
	if over.OutputSchema != nil {
		base.OutputSchema = over.OutputSchema
	}
	if len(over.Meta) > 0 {
		if base.Meta == nil {
			base.Meta = make(map[string]any, len(over.Meta))
		}
		maps.Copy(base.Meta, over.Meta)
	}
	return base
}

func (h *helpTool) localizeEntry(ctx context.Context, e HelpEntry) HelpEntry {
	if h.cfg.Localizer != nil {
		if e.LabelKey != "" {
			if v := strings.TrimSpace(h.cfg.Localizer(ctx, e.LabelKey)); v != "" {
				e.UILabel = v
			}
		}
		if e.NavKey != "" {
			if v := strings.TrimSpace(h.cfg.Localizer(ctx, e.NavKey)); v != "" {
				e.UINav = v
			}
		}
	}
	if h.cfg.Glossary != nil {
		if term, ok := h.cfg.Glossary.Resolve(ctx, e.Name); ok {
			if e.UILabel == "" {
				e.UILabel = term.UILabel
			}
			if e.UINav == "" {
				e.UINav = term.UINav
			}
			if e.Module == "" && term.Module != "" {
				e.Module = term.Module
			}
			e.Aliases = appendUniqueStrings(e.Aliases, term.Aliases...)
			if term.UILabel != "" && term.UILabel != e.UILabel {
				e.Aliases = appendUniqueStrings(e.Aliases, term.UILabel)
			}
		}
	}
	if e.Summary == "" {
		e.Summary = summary(e.Description)
	}
	return e
}

func (h *helpTool) buildCatalog(ctx context.Context, items []HelpEntry) HelpCatalog {
	modules := make(map[string][]HelpSummaryItem)
	for _, it := range items {
		mod := it.Module
		if mod == "" {
			mod = "general"
		}
		modules[mod] = append(modules[mod], h.renderSummary(it))
	}
	usage := map[string]string{
		"summary":   `lookup({method: "help", input: {topic: "<module or query>", detail: "summary"}})`,
		"brief":     `lookup({method: "help", input: {topic: "<name>"}}) — compact <=2000 char card with signature and example`,
		"signature": `lookup({method: "help", input: {topic: "<name>", detail: "signature"}}) — full TS-style types + all examples`,
		"schema":    `lookup({method: "help", input: {topic: "<name>", detail: "schema"}}) — full JSON Input/Output schema`,
	}
	if h.executable(ctx) {
		usage["execute"] = `execute({code: "r = await tools.<name>(...)\nemit(r)"}) — writes and multi-step composition`
	}
	return HelpCatalog{
		Detail:  DetailSummary,
		Modules: modules,
		Guides:  h.guideSummaries(),
		Usage:   usage,
	}
}

func (h *helpTool) guideSummaries() []GuideSummary {
	if len(h.cfg.Guides) == 0 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(h.cfg.Guides))
	out := make([]GuideSummary, 0, len(keys))
	for _, k := range keys {
		g := h.cfg.Guides[k]
		out = append(out, GuideSummary{ID: g.ID, Title: g.Title, Summary: g.Summary})
	}
	return out
}

func (h *helpTool) renderItem(e HelpEntry, detail string) any {
	switch detail {
	case DetailSummary:
		return h.renderSummary(e)
	case DetailSignature:
		return h.renderSignature(e)
	case DetailSchema:
		return h.renderSchema(e)
	default:
		return h.renderBrief(e)
	}
}

func (h *helpTool) renderSummary(e HelpEntry) HelpSummaryItem {
	return HelpSummaryItem{
		Name:        e.Name,
		Module:      e.Module,
		Kind:        e.Kind,
		UILabel:     e.UILabel,
		UINav:       e.UINav,
		Summary:     e.Summary,
		SideEffects: e.SideEffects,
		Via:         slices.Clone(e.Via),
	}
}

func (h *helpTool) renderBrief(e HelpEntry) HelpBrief {
	var req []string
	if e.InputSchema != nil && len(e.InputSchema.Required) > 0 {
		req = slices.Clone(e.InputSchema.Required)
		slices.Sort(req)
	}
	var ex *Example
	if len(e.Examples) > 0 {
		first := e.Examples[0]
		ex = &first
	}

	next := fmt.Sprintf(`help({topic: %q, detail: "signature"}) or help({topic: %q, detail: "schema"})`, e.Name, e.Name)
	b := HelpBrief{
		Name:          e.Name,
		Module:        e.Module,
		UILabel:       e.UILabel,
		UINav:         e.UINav,
		Summary:       e.Summary,
		SideEffects:   e.SideEffects,
		Via:           slices.Clone(e.Via),
		Signature:     compactOneLineSignature(e.Name, e.InputSchema, e.OutputSchema, 2),
		RequiredInput: req,
		RiskSummary:   e.RiskSummary,
		Example:       ex,
		NextDetail:    next,
	}
	return capBrief(b, e)
}

// capBrief enforces the strict <= 2000 char ceiling on serialized brief responses.
func capBrief(b HelpBrief, e HelpEntry) HelpBrief {
	fits := func(v HelpBrief) bool {
		raw, err := json.Marshal(v)
		return err == nil && utf8.RuneCount(raw) <= BriefMaxChars && len(raw) <= BriefMaxChars
	}
	if fits(b) {
		return b
	}
	for depth := 1; depth >= 0; depth-- {
		b.Signature = compactOneLineSignature(e.Name, e.InputSchema, e.OutputSchema, depth)
		if fits(b) {
			return b
		}
	}
	b.Summary = truncateRunes(b.Summary, 160)
	b.RiskSummary = truncateRunes(b.RiskSummary, 120)
	if fits(b) {
		return b
	}
	if b.Example != nil {
		b.Example = &Example{Title: truncateRunes(b.Example.Title, 60), Input: b.Example.Input}
		if !fits(b) {
			b.Example = nil
		}
	}
	if fits(b) {
		return b
	}
	b.Signature = truncateRunes(b.Signature, 400)
	if fits(b) {
		return b
	}
	b.RequiredInput = nil
	b.RiskSummary = ""
	b.UINav = truncateRunes(b.UINav, 80)
	b.Signature = truncateRunes(b.Signature, 200)
	return b
}

func (h *helpTool) renderSignature(e HelpEntry) HelpSignature {
	depthUsed := 4
	var inSig, outSig string
	for d := 4; d >= 0; d-- {
		depthUsed = d
		inSig = renderTSSchema(e.InputSchema, e.InputSchema, d)
		if e.OutputSchema != nil {
			outSig = renderTSSchema(e.OutputSchema, e.OutputSchema, d)
		}
		if utf8.RuneCountInString(inSig)+utf8.RuneCountInString(outSig) <= signatureMaxChars {
			break
		}
	}
	return HelpSignature{
		Name:        e.Name,
		Module:      e.Module,
		UILabel:     e.UILabel,
		UINav:       e.UINav,
		Description: e.Description,
		SideEffects: e.SideEffects,
		Idempotent:  e.Idempotent,
		Destructive: e.Destructive,
		Via:         slices.Clone(e.Via),
		InputType:   inSig,
		OutputType:  outSig,
		DepthUsed:   depthUsed,
		RiskSummary: e.RiskSummary,
		Examples:    slices.Clone(e.Examples),
		NextDetail:  fmt.Sprintf(`help({topic: %q, detail: "schema"})`, e.Name),
	}
}

func (h *helpTool) renderSchema(e HelpEntry) HelpSchema {
	return HelpSchema{
		Name:         e.Name,
		Module:       e.Module,
		UILabel:      e.UILabel,
		UINav:        e.UINav,
		Description:  e.Description,
		SideEffects:  e.SideEffects,
		Idempotent:   e.Idempotent,
		Destructive:  e.Destructive,
		Via:          slices.Clone(e.Via),
		Aliases:      slices.Clone(e.Aliases),
		RiskSummary:  e.RiskSummary,
		Examples:     slices.Clone(e.Examples),
		InputSchema:  e.InputSchema,
		OutputSchema: e.OutputSchema,
		Meta:         maps.Clone(e.Meta),
	}
}

func (h *helpTool) search(items []HelpEntry, query string) ([]HelpEntry, []GuideSummary) {
	q := strings.ToLower(strings.TrimSpace(query))
	type scored struct {
		entry HelpEntry
		score int
	}
	var hits []scored
	for _, it := range items {
		score := scoreEntry(it, q)
		if score > 0 {
			hits = append(hits, scored{entry: it, score: score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].entry.Name < hits[j].entry.Name
	})
	matched := make([]HelpEntry, 0, len(hits))
	for _, hit := range hits {
		matched = append(matched, hit.entry)
	}

	var matchedGuides []GuideSummary
	for _, g := range h.guideSummaries() {
		if strings.Contains(strings.ToLower(g.ID), q) ||
			strings.Contains(strings.ToLower(g.Title), q) ||
			strings.Contains(strings.ToLower(g.Summary), q) {
			matchedGuides = append(matchedGuides, g)
		}
	}
	return matched, matchedGuides
}

func scoreEntry(it HelpEntry, q string) int {
	nameLow := strings.ToLower(it.Name)
	labelLow := strings.ToLower(it.UILabel)
	if nameLow == q || labelLow == q {
		return 100
	}
	for _, a := range it.Aliases {
		al := strings.ToLower(strings.TrimSpace(a))
		if al == q {
			return 95
		}
	}
	if strings.HasPrefix(nameLow, q) || (labelLow != "" && strings.HasPrefix(labelLow, q)) {
		return 80
	}
	for _, a := range it.Aliases {
		if strings.Contains(strings.ToLower(a), q) {
			return 75
		}
	}
	if strings.Contains(nameLow, q) || strings.Contains(labelLow, q) || strings.Contains(strings.ToLower(it.UINav), q) {
		return 60
	}
	if strings.Contains(strings.ToLower(it.Summary), q) || strings.Contains(strings.ToLower(it.Description), q) {
		return 30
	}
	return 0
}

func isExactAliasOrLabel(it HelpEntry, topic string) bool {
	q := strings.ToLower(strings.TrimSpace(topic))
	if strings.ToLower(it.UILabel) == q {
		return true
	}
	for _, a := range it.Aliases {
		if strings.ToLower(strings.TrimSpace(a)) == q {
			return true
		}
	}
	return false
}

func (h *helpTool) notFound(topic string, suggestions []string) HelpNotFound {
	if suggestions == nil {
		suggestions = []string{}
	}
	msg := fmt.Sprintf("unknown help topic %q; call help({topic: \"catalog\"}) for available topics", topic)
	if len(suggestions) > 0 {
		msg = fmt.Sprintf("unknown help topic %q; did you mean: %s", topic, strings.Join(suggestions, ", "))
	}
	return HelpNotFound{
		Found:      false,
		Topic:      topic,
		Message:    msg,
		DidYouMean: suggestions,
	}
}

func (h *helpTool) guideSuggestions(id string) []string {
	cands := make([]string, 0, len(h.cfg.Guides))
	for k := range h.cfg.Guides {
		cands = append(cands, "guide:"+k)
	}
	return rankFuzzy("guide:"+id, cands, 5)
}

func (h *helpTool) fuzzySuggestions(items []HelpEntry, query string) []string {
	seen := make(map[string]struct{})
	var cands []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			cands = append(cands, s)
		}
	}
	for _, it := range items {
		add(it.Name)
		add(it.Module)
		for _, a := range it.Aliases {
			add(a)
		}
	}
	for k := range h.cfg.Guides {
		add("guide:" + k)
	}
	return rankFuzzy(query, cands, 5)
}

func rankFuzzy(query string, candidates []string, maxResults int) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	qLen := utf8.RuneCountInString(q)
	if qLen == 0 || len(candidates) == 0 {
		return []string{}
	}
	maxDist := max(2, qLen/2)
	type scored struct {
		val  string
		dist int
	}
	var matches []scored
	for _, c := range candidates {
		cl := strings.ToLower(c)
		d := levenshtein.ComputeDistance(q, cl)
		limit := maxDist
		if cLen := utf8.RuneCountInString(cl); cLen > qLen {
			limit = max(limit, cLen/2)
		}
		if d <= limit {
			matches = append(matches, scored{val: c, dist: d})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].dist != matches[j].dist {
			return matches[i].dist < matches[j].dist
		}
		return matches[i].val < matches[j].val
	})
	if len(matches) > maxResults {
		matches = matches[:maxResults]
	}
	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.val
	}
	return out
}

func findExactItem(items []HelpEntry, topic string) (HelpEntry, bool) {
	for _, it := range items {
		if it.Name == topic {
			return it, true
		}
	}
	for _, it := range items {
		if strings.EqualFold(it.Name, topic) {
			return it, true
		}
	}
	return HelpEntry{}, false
}

func filterByModule(items []HelpEntry, topic string) ([]HelpEntry, string) {
	var out []HelpEntry
	var canonical string
	for _, it := range items {
		if strings.EqualFold(it.Module, topic) {
			if canonical == "" {
				canonical = it.Module
			}
			out = append(out, it)
		}
	}
	return out, canonical
}

func inferModule(name string, meta map[string]any) string {
	if meta != nil {
		if m, ok := meta["module"].(string); ok && strings.TrimSpace(m) != "" {
			return strings.TrimSpace(m)
		}
	}
	if i := strings.IndexByte(name, '.'); i > 0 {
		return name[:i]
	}
	if i := strings.IndexByte(name, '_'); i > 0 {
		return name[:i]
	}
	return "general"
}

func compactOneLineSignature(name string, in, out *jsonschema.Schema, depth int) string {
	inStr := renderTSSchema(in, in, depth)
	if out == nil {
		return fmt.Sprintf("%s(%s) => Result<any>", name, inStr)
	}
	outStr := renderTSSchema(out, out, depth)
	return fmt.Sprintf("%s(%s) => Result<%s>", name, inStr, outStr)
}

func renderTSSchema(root, s *jsonschema.Schema, depth int) string {
	if s == nil {
		return "any"
	}
	if s.Ref != "" {
		if resolved := resolveRef(root, s.Ref); resolved != nil && resolved != s {
			if depth <= 0 {
				return refName(s.Ref)
			}
			return renderTSSchema(root, resolved, depth-1)
		}
		return refName(s.Ref)
	}
	if s.Const != nil {
		if b, err := json.Marshal(*s.Const); err == nil {
			return string(b)
		}
		return "unknown"
	}
	if len(s.Enum) > 0 {
		parts := make([]string, 0, len(s.Enum))
		for _, v := range s.Enum {
			if b, err := json.Marshal(v); err == nil {
				parts = append(parts, string(b))
			}
		}
		return strings.Join(parts, " | ")
	}
	if len(s.OneOf) > 0 {
		return renderUnion(root, s.OneOf, depth)
	}
	if len(s.AnyOf) > 0 {
		return renderUnion(root, s.AnyOf, depth)
	}
	if len(s.AllOf) > 0 {
		parts := make([]string, 0, len(s.AllOf))
		for _, sub := range s.AllOf {
			parts = append(parts, renderTSSchema(root, sub, depth))
		}
		return strings.Join(parts, " & ")
	}
	if len(s.Types) > 0 {
		parts := make([]string, 0, len(s.Types))
		for _, t := range s.Types {
			parts = append(parts, tsPrimitive(t))
		}
		return strings.Join(parts, " | ")
	}

	switch s.Type {
	case "object", "":
		if len(s.Properties) > 0 {
			if depth <= 0 {
				return "{...}"
			}
			reqSet := make(map[string]bool, len(s.Required))
			for _, r := range s.Required {
				reqSet[r] = true
			}
			keys := slices.Sorted(maps.Keys(s.Properties))
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				opt := "?"
				if reqSet[k] {
					opt = ""
				}
				parts = append(parts, fmt.Sprintf("%s%s: %s", k, opt, renderTSSchema(root, s.Properties[k], depth-1)))
			}
			return "{ " + strings.Join(parts, ", ") + " }"
		}
		if s.AdditionalProperties != nil && s.AdditionalProperties.Not == nil {
			if depth <= 0 {
				return "Record<string, any>"
			}
			return fmt.Sprintf("Record<string, %s>", renderTSSchema(root, s.AdditionalProperties, depth-1))
		}
		if s.Type == "object" {
			return "{}"
		}
		return "any"
	case "array":
		if s.Items == nil {
			return "any[]"
		}
		if depth <= 0 {
			return "Array<...>"
		}
		elem := renderTSSchema(root, s.Items, depth-1)
		if strings.Contains(elem, " | ") || strings.Contains(elem, " & ") {
			return "Array<" + elem + ">"
		}
		return elem + "[]"
	default:
		return tsPrimitive(s.Type)
	}
}

func renderUnion(root *jsonschema.Schema, members []*jsonschema.Schema, depth int) string {
	parts := make([]string, 0, len(members))
	for _, m := range members {
		parts = append(parts, renderTSSchema(root, m, depth))
	}
	return strings.Join(parts, " | ")
}

func tsPrimitive(t string) string {
	switch t {
	case "integer", "number":
		return "number"
	case "string":
		return "string"
	case "boolean":
		return "boolean"
	case "null":
		return "null"
	default:
		return t
	}
}

func resolveRef(root *jsonschema.Schema, ref string) *jsonschema.Schema {
	if root == nil {
		return nil
	}
	if name, ok := strings.CutPrefix(ref, "#/$defs/"); ok {
		return root.Defs[name]
	}
	if name, ok := strings.CutPrefix(ref, "#/definitions/"); ok {
		return root.Definitions[name]
	}
	return nil
}

func refName(ref string) string {
	if i := strings.LastIndexByte(ref, '/'); i >= 0 && i+1 < len(ref) {
		return ref[i+1:]
	}
	return ref
}

func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:limit-1])) + "…"
}

func appendUniqueStrings(dst []string, items ...string) []string {
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || slices.Contains(dst, item) {
			continue
		}
		dst = append(dst, item)
	}
	return dst
}
