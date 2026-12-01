package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/agnivade/levenshtein"
	"github.com/google/jsonschema-go/jsonschema"
)

// InputForgiver rewrites unambiguous, harmless caller mistakes (such as common
// parameter aliases, over-maximum limits, or scalar-where-array-is-expected)
// before strict JSON Schema validation runs.
type InputForgiver interface {
	Forgive(toolName string, schema *jsonschema.Schema, raw json.RawMessage) json.RawMessage
}

// InputForgiverFunc adapts a function to InputForgiver.
type InputForgiverFunc func(toolName string, schema *jsonschema.Schema, raw json.RawMessage) json.RawMessage

func (f InputForgiverFunc) Forgive(toolName string, schema *jsonschema.Schema, raw json.RawMessage) json.RawMessage {
	return f(toolName, schema, raw)
}

type defaultForgiver struct{}

// DefaultForgiver returns the built-in InputForgiver used by Engine unless
// overridden with WithInputForgiver.
func DefaultForgiver() InputForgiver { return defaultForgiver{} }

// commonAliases maps well-known parameter aliases to their candidate canonical
// schema property names. A rewrite only occurs when the alias is absent from
// the schema, exactly one candidate exists in the schema, and that candidate is
// not already present in the caller's object.
var commonAliases = map[string][]string{
	"limit_bytes": {"max_bytes"},
	"max_len":     {"max_bytes"},
	"max_length":  {"max_bytes"},
	"timeout_ms":  {"wait_ms"},
	"timeout":     {"wait_ms"},
	"page_size":   {"limit"},
	"per_page":    {"limit"},
	"count":       {"limit"},
	"q":           {"query"},
	"search":      {"query"},
	"report":      {"report_id"},
}

var clampableNumericKeys = map[string]bool{
	"limit":            true,
	"max_bytes":        true,
	"wait_ms":          true,
	"max_output_bytes": true,
}

func (defaultForgiver) Forgive(_ string, schema *jsonschema.Schema, raw json.RawMessage) json.RawMessage {
	if schema == nil || len(bytes.TrimSpace(raw)) == 0 {
		return raw
	}
	obj, ok := decodeJSONObject(raw)
	if !ok {
		return raw
	}
	if !forgiveObject(schema, schema, obj) {
		return raw
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

func decodeJSONObject(raw json.RawMessage) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	obj, ok := v.(map[string]any)
	return obj, ok
}

func forgiveObject(root, s *jsonschema.Schema, obj map[string]any) bool {
	s = resolveSchema(root, s)
	if s == nil || len(s.Properties) == 0 {
		return false
	}
	changed := false

	// 1. Rewrite unambiguous common aliases.
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, declared := s.Properties[k]; declared {
			continue
		}
		candidates, ok := commonAliases[k]
		if !ok {
			continue
		}
		var matches []string
		for _, cand := range candidates {
			if _, exists := s.Properties[cand]; exists {
				matches = append(matches, cand)
			}
		}
		if len(matches) != 1 {
			continue
		}
		target := matches[0]
		if _, alreadySet := obj[target]; alreadySet {
			continue
		}
		obj[target] = obj[k]
		delete(obj, k)
		changed = true
	}

	// 2. Clamp over-maximum numeric limits, wrap scalars for array fields, and recurse.
	for k, val := range obj {
		prop := resolveSchema(root, s.Properties[k])
		if prop == nil {
			continue
		}
		if clampableNumericKeys[k] && prop.Maximum != nil {
			if clamped, ok := clampToMaximum(val, prop); ok {
				obj[k] = clamped
				val = clamped
				changed = true
			}
		}
		if schemaExpectsArray(prop) {
			if wrapped, ok := wrapScalarAsArray(root, prop, val); ok {
				obj[k] = wrapped
				val = wrapped
				changed = true
			}
		}
		if subObj, ok := val.(map[string]any); ok {
			if forgiveObject(root, prop, subObj) {
				changed = true
			}
		}
	}
	return changed
}

func clampToMaximum(val any, prop *jsonschema.Schema) (any, bool) {
	if prop.Maximum == nil {
		return nil, false
	}
	var num float64
	switch v := val.(type) {
	case json.Number:
		f, err := v.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		num = f
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, false
		}
		num = v
	default:
		return nil, false
	}
	if num <= *prop.Maximum {
		return nil, false
	}
	if schemaIsInteger(prop) {
		return json.Number(strconv.FormatInt(int64(math.Floor(*prop.Maximum)), 10)), true
	}
	return *prop.Maximum, true
}

func schemaIsInteger(s *jsonschema.Schema) bool {
	if s.Type == "integer" {
		return true
	}
	return slices.Contains(s.Types, "integer") && !slices.Contains(s.Types, "number")
}

func schemaExpectsArray(s *jsonschema.Schema) bool {
	if s.Type == "array" {
		return true
	}
	return slices.Contains(s.Types, "array")
}

func wrapScalarAsArray(root, prop *jsonschema.Schema, val any) ([]any, bool) {
	if val == nil {
		return nil, false
	}
	if _, isArr := val.([]any); isArr {
		return nil, false
	}
	if prop.Items != nil {
		itemSchema := resolveSchema(root, prop.Items)
		if itemSchema != nil && !valueMatchesScalarItemType(itemSchema, val) {
			return nil, false
		}
	}
	return []any{val}, true
}

func valueMatchesScalarItemType(itemSchema *jsonschema.Schema, val any) bool {
	types := itemSchema.Types
	if itemSchema.Type != "" {
		types = []string{itemSchema.Type}
	}
	if len(types) == 0 {
		return true
	}
	switch v := val.(type) {
	case string:
		return slices.Contains(types, "string")
	case bool:
		return slices.Contains(types, "boolean")
	case json.Number:
		if slices.Contains(types, "number") {
			return true
		}
		if slices.Contains(types, "integer") {
			_, err := v.Int64()
			return err == nil
		}
		return false
	case float64:
		if slices.Contains(types, "number") {
			return true
		}
		return slices.Contains(types, "integer") && v == math.Trunc(v)
	case map[string]any:
		return slices.Contains(types, "object")
	default:
		return false
	}
}

func resolveSchema(root, s *jsonschema.Schema) *jsonschema.Schema {
	if s == nil {
		return nil
	}
	seen := make(map[*jsonschema.Schema]bool)
	for s != nil && s.Ref != "" {
		if seen[s] {
			break
		}
		seen[s] = true
		next := lookupLocalRef(root, s.Ref)
		if next == nil {
			break
		}
		s = next
	}
	return s
}

func lookupLocalRef(root *jsonschema.Schema, ref string) *jsonschema.Schema {
	if root == nil || !strings.HasPrefix(ref, "#/") {
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	if len(parts) != 2 {
		return nil
	}
	name := unescapeJSONPointer(parts[1])
	switch parts[0] {
	case "$defs":
		if root.Defs != nil {
			return root.Defs[name]
		}
	case "definitions":
		if root.Definitions != nil {
			return root.Definitions[name]
		}
	}
	return nil
}

func unescapeJSONPointer(tok string) string {
	tok = strings.ReplaceAll(tok, "~1", "/")
	return strings.ReplaceAll(tok, "~0", "~")
}

// enrichValidationIssues enhances additionalProperties validation issues with
// Levenshtein "did you mean ...?" hints and recursive nested-path suggestions
// ("field X belongs under fields.X").
func enrichValidationIssues(root *jsonschema.Schema, raw json.RawMessage, issues []Issue) []Issue {
	if root == nil || len(issues) == 0 {
		return issues
	}
	var rootVal any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&rootVal); err != nil {
		return issues
	}

	out := make([]Issue, len(issues))
	copy(out, issues)
	for i := range out {
		if out[i].Code != "additionalProperties" {
			continue
		}
		subSchema := schemaAtPointer(root, out[i].Path)
		subVal := valueAtPointer(rootVal, out[i].Path)
		obj, ok := subVal.(map[string]any)
		if !ok || subSchema == nil {
			continue
		}
		subSchema = resolveSchema(root, subSchema)
		if subSchema == nil {
			continue
		}
		var unknown []string
		for k := range obj {
			if _, declared := subSchema.Properties[k]; !declared {
				unknown = append(unknown, k)
			}
		}
		sort.Strings(unknown)
		var hints []string
		for _, unk := range unknown {
			if nested := findNestedPropertyPath(root, subSchema, unk); nested != "" {
				hints = append(hints, fmt.Sprintf("field %q belongs under %s", unk, nested))
			}
			if suggestion := closestProperty(unk, subSchema.Properties); suggestion != "" {
				hints = append(hints, fmt.Sprintf("did you mean %q?", suggestion))
			}
		}
		if len(hints) > 0 {
			out[i].Message = out[i].Message + " (" + strings.Join(hints, "; ") + ")"
		}
	}
	return out
}

func schemaAtPointer(root *jsonschema.Schema, ptr string) *jsonschema.Schema {
	cur := resolveSchema(root, root)
	if ptr == "" || ptr == "/" {
		return cur
	}
	for _, rawTok := range strings.Split(strings.TrimPrefix(ptr, "/"), "/") {
		if cur == nil {
			return nil
		}
		tok := unescapeJSONPointer(rawTok)
		if cur.Properties != nil {
			if next, ok := cur.Properties[tok]; ok {
				cur = resolveSchema(root, next)
				continue
			}
		}
		if cur.Items != nil {
			if _, err := strconv.Atoi(tok); err == nil {
				cur = resolveSchema(root, cur.Items)
				continue
			}
		}
		return nil
	}
	return cur
}

func valueAtPointer(root any, ptr string) any {
	cur := root
	if ptr == "" || ptr == "/" {
		return cur
	}
	for _, rawTok := range strings.Split(strings.TrimPrefix(ptr, "/"), "/") {
		tok := unescapeJSONPointer(rawTok)
		switch node := cur.(type) {
		case map[string]any:
			var ok bool
			cur, ok = node[tok]
			if !ok {
				return nil
			}
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil
			}
			cur = node[idx]
		default:
			return nil
		}
	}
	return cur
}

func closestProperty(unknown string, props map[string]*jsonschema.Schema) string {
	if len(props) == 0 || unknown == "" {
		return ""
	}
	maxDist := 3
	switch {
	case len(unknown) <= 3:
		maxDist = 1
	case len(unknown) <= 6:
		maxDist = 2
	}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	unkLower := strings.ToLower(unknown)
	best := ""
	bestDist := maxDist + 1
	for _, cand := range keys {
		d := levenshtein.ComputeDistance(unkLower, strings.ToLower(cand))
		if d < bestDist && d <= maxDist {
			bestDist = d
			best = cand
		}
	}
	return best
}

func findNestedPropertyPath(root, s *jsonschema.Schema, target string) string {
	visited := make(map[*jsonschema.Schema]bool)
	return searchNestedProperty(root, s, target, nil, visited)
}

func searchNestedProperty(root, s *jsonschema.Schema, target string, prefix []string, visited map[*jsonschema.Schema]bool) string {
	s = resolveSchema(root, s)
	if s == nil || visited[s] {
		return ""
	}
	visited[s] = true

	keys := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Breadth-first preference: check direct children of nested objects before going deeper.
	if len(prefix) > 0 {
		for _, k := range keys {
			if k == target {
				return strings.Join(append(slices.Clone(prefix), k), ".")
			}
		}
	}
	for _, k := range keys {
		child := resolveSchema(root, s.Properties[k])
		if child == nil {
			continue
		}
		if len(child.Properties) > 0 {
			if hit := searchNestedProperty(root, child, target, append(slices.Clone(prefix), k), visited); hit != "" {
				return hit
			}
		}
		if child.Items != nil {
			item := resolveSchema(root, child.Items)
			if item != nil && len(item.Properties) > 0 {
				if hit := searchNestedProperty(root, item, target, append(slices.Clone(prefix), k+"[]"), visited); hit != "" {
					return hit
				}
			}
		}
	}
	return ""
}

// sanitizeCallInput masks secret values and sensitive fields in raw tool input
// and bounds its size before handing it to a CallObserver.
const maxObservedInputBytes = 4096

var (
	sensitiveInputKeys = map[string]bool{
		"password":      true,
		"passwd":        true,
		"secret":        true,
		"token":         true,
		"api_key":       true,
		"apikey":        true,
		"authorization": true,
		"access_token":  true,
		"refresh_token": true,
		"private_key":   true,
		"client_secret": true,
	}
	secretTokenPattern = regexp.MustCompile(`(?i)\b(Bearer\s+[A-Za-z0-9._~+/=-]+|iota_[A-Za-z0-9_-]+|sk-[A-Za-z0-9_-]+|sk_(?:live|test)_[A-Za-z0-9_-]+)\b`)
)

func sanitizeCallInput(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage("{}")
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil
	}
	sanitized := sanitizeValue(v)
	out, err := json.Marshal(sanitized)
	if err != nil {
		return nil
	}
	if len(out) > maxObservedInputBytes {
		return json.RawMessage(`{"_truncated":true}`)
	}
	return out
}

func sanitizeValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if isSensitiveKey(k) {
				out[k] = "***"
			} else {
				out[k] = sanitizeValue(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = sanitizeValue(elem)
		}
		return out
	case string:
		return maskInlineSecrets(x)
	default:
		return x
	}
}

func isSensitiveKey(k string) bool {
	lk := strings.ToLower(strings.TrimSpace(k))
	if sensitiveInputKeys[lk] {
		return true
	}
	return strings.Contains(lk, "password") || strings.Contains(lk, "secret") || strings.HasSuffix(lk, "_token")
}

func maskInlineSecrets(s string) string {
	return secretTokenPattern.ReplaceAllStringFunc(s, func(match string) string {
		lower := strings.ToLower(match)
		switch {
		case strings.HasPrefix(lower, "bearer "):
			return "Bearer ***"
		case strings.HasPrefix(lower, "iota_"):
			return "iota_***"
		case strings.HasPrefix(lower, "sk-"):
			return "sk-***"
		default:
			return "***"
		}
	})
}
