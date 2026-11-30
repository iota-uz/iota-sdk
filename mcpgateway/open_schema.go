package mcpgateway

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
)

// OpenOutputSchema deep-clones s and relaxes closed-world validation constraints
// for published MCP output schemas while leaving InputSchema strictly closed:
//   - removes AdditionalProperties: false (represented as {not: {}})
//   - converts OneOf unions to AnyOf
//   - clears restrictive upper bounds (MaxLength, Maximum, ExclusiveMaximum, MaxItems, MaxProperties)
//   - turns Const pins into Examples (preserving the inferred JSON type when unset)
func OpenOutputSchema(s *jsonschema.Schema) *jsonschema.Schema {
	if s == nil {
		return nil
	}
	return openSchema(cloneSchema(s))
}

func openSchema(s *jsonschema.Schema) *jsonschema.Schema {
	if s == nil {
		return nil
	}
	if isFalseSchema(s.AdditionalProperties) {
		s.AdditionalProperties = nil
	} else if s.AdditionalProperties != nil {
		s.AdditionalProperties = openSchema(s.AdditionalProperties)
	}

	if len(s.OneOf) > 0 {
		for _, sub := range s.OneOf {
			s.AnyOf = append(s.AnyOf, openSchema(sub))
		}
		s.OneOf = nil
	}
	for i, sub := range s.AnyOf {
		s.AnyOf[i] = openSchema(sub)
	}
	for i, sub := range s.AllOf {
		s.AllOf[i] = openSchema(sub)
	}

	s.MaxLength = nil
	s.Maximum = nil
	s.ExclusiveMaximum = nil
	s.MaxItems = nil
	s.MaxProperties = nil

	if s.Const != nil {
		val := *s.Const
		if s.Type == "" && len(s.Types) == 0 {
			s.Type = inferJSONType(val)
		}
		if !containsExample(s.Examples, val) {
			s.Examples = append(s.Examples, val)
		}
		s.Const = nil
	}

	openSchemaMap(s.Defs)
	openSchemaMap(s.Definitions)
	openSchemaMap(s.Properties)
	openSchemaMap(s.PatternProperties)
	openSchemaMap(s.DependentSchemas)
	openSchemaMap(s.DependencySchemas)

	for i, sub := range s.PrefixItems {
		s.PrefixItems[i] = openSchema(sub)
	}
	for i, sub := range s.ItemsArray {
		s.ItemsArray[i] = openSchema(sub)
	}
	s.Items = openSchema(s.Items)
	s.AdditionalItems = openSchema(s.AdditionalItems)
	s.Contains = openSchema(s.Contains)
	s.UnevaluatedItems = openSchema(s.UnevaluatedItems)
	s.PropertyNames = openSchema(s.PropertyNames)
	s.UnevaluatedProperties = openSchema(s.UnevaluatedProperties)
	s.Not = openSchema(s.Not)
	s.If = openSchema(s.If)
	s.Then = openSchema(s.Then)
	s.Else = openSchema(s.Else)
	s.ContentSchema = openSchema(s.ContentSchema)
	return s
}

func openSchemaMap(m map[string]*jsonschema.Schema) {
	for k, v := range m {
		m[k] = openSchema(v)
	}
}

func isFalseSchema(s *jsonschema.Schema) bool {
	if s == nil {
		return false
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return false
	}
	switch string(raw) {
	case "false", `{"not":{}}`, `{"not":true}`:
		return true
	default:
		return false
	}
}

func inferJSONType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, json.Number:
		return "number"
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Slice, reflect.Array:
			return "array"
		case reflect.Map, reflect.Struct:
			return "object"
		default:
			return ""
		}
	}
}

func containsExample(examples []any, target any) bool {
	for _, ex := range examples {
		if reflect.DeepEqual(ex, target) {
			return true
		}
	}
	return false
}

func cloneSchema(s *jsonschema.Schema) *jsonschema.Schema {
	if s == nil {
		return nil
	}
	c := *s
	c.Defs = cloneSchemaMap(s.Defs)
	c.Definitions = cloneSchemaMap(s.Definitions)
	c.DependencySchemas = cloneSchemaMap(s.DependencySchemas)
	c.DependencyStrings = cloneStringSliceMap(s.DependencyStrings)
	c.Vocabulary = maps.Clone(s.Vocabulary)
	c.Default = slices.Clone(s.Default)
	c.Examples = slices.Clone(s.Examples)
	c.Types = slices.Clone(s.Types)
	c.Enum = slices.Clone(s.Enum)
	if s.Const != nil {
		v := *s.Const
		c.Const = &v
	}
	c.MultipleOf = clonePtr(s.MultipleOf)
	c.Minimum = clonePtr(s.Minimum)
	c.Maximum = clonePtr(s.Maximum)
	c.ExclusiveMinimum = clonePtr(s.ExclusiveMinimum)
	c.ExclusiveMaximum = clonePtr(s.ExclusiveMaximum)
	c.MinLength = clonePtr(s.MinLength)
	c.MaxLength = clonePtr(s.MaxLength)
	c.PrefixItems = cloneSchemaSlice(s.PrefixItems)
	c.Items = cloneSchema(s.Items)
	c.ItemsArray = cloneSchemaSlice(s.ItemsArray)
	c.MinItems = clonePtr(s.MinItems)
	c.MaxItems = clonePtr(s.MaxItems)
	c.AdditionalItems = cloneSchema(s.AdditionalItems)
	c.Contains = cloneSchema(s.Contains)
	c.MinContains = clonePtr(s.MinContains)
	c.MaxContains = clonePtr(s.MaxContains)
	c.UnevaluatedItems = cloneSchema(s.UnevaluatedItems)
	c.MinProperties = clonePtr(s.MinProperties)
	c.MaxProperties = clonePtr(s.MaxProperties)
	c.Required = slices.Clone(s.Required)
	c.DependentRequired = cloneStringSliceMap(s.DependentRequired)
	c.Properties = cloneSchemaMap(s.Properties)
	c.PatternProperties = cloneSchemaMap(s.PatternProperties)
	c.AdditionalProperties = cloneSchema(s.AdditionalProperties)
	c.PropertyNames = cloneSchema(s.PropertyNames)
	c.UnevaluatedProperties = cloneSchema(s.UnevaluatedProperties)
	c.AllOf = cloneSchemaSlice(s.AllOf)
	c.AnyOf = cloneSchemaSlice(s.AnyOf)
	c.OneOf = cloneSchemaSlice(s.OneOf)
	c.Not = cloneSchema(s.Not)
	c.If = cloneSchema(s.If)
	c.Then = cloneSchema(s.Then)
	c.Else = cloneSchema(s.Else)
	c.DependentSchemas = cloneSchemaMap(s.DependentSchemas)
	c.ContentSchema = cloneSchema(s.ContentSchema)
	c.Extra = maps.Clone(s.Extra)
	c.PropertyOrder = slices.Clone(s.PropertyOrder)
	return &c
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSchemaSlice(in []*jsonschema.Schema) []*jsonschema.Schema {
	if in == nil {
		return nil
	}
	out := make([]*jsonschema.Schema, len(in))
	for i, s := range in {
		out[i] = cloneSchema(s)
	}
	return out
}

func cloneSchemaMap(in map[string]*jsonschema.Schema) map[string]*jsonschema.Schema {
	if in == nil {
		return nil
	}
	out := make(map[string]*jsonschema.Schema, len(in))
	for k, v := range in {
		out[k] = cloneSchema(v)
	}
	return out
}

func cloneStringSliceMap(in map[string][]string) map[string][]string {
	if in == nil {
		return nil
	}
	out := make(map[string][]string, len(in))
	for k, v := range in {
		out[k] = slices.Clone(v)
	}
	return out
}
