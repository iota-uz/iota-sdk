package spec

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	validator "github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

// DefaultMaxInstructionsChars is the strict ceiling enforced on MCP server instructions.
const DefaultMaxInstructionsChars = 2040

// VerifyOptions configures VerifyRegistry CI contract checks.
type VerifyOptions struct {
	Catalog            *Catalog
	Registry           *mcp.Registry
	Localizer          func(key string) string
	ServerInstructions string
	MaxInstructions    int
	// ToolExamples maps standalone MCP tool names (outside EntitySpec) to examples to validate.
	ToolExamples map[string][]Example
}

// VerifyRegistry is a CI contract gate checking:
//   - ServerInstructions length <= MaxInstructions (default 2040 chars);
//   - no duplicate entity or operation names, and no missing handlers;
//   - every declared LabelKey / NavKey / EnumLabelKey resolves non-empty via Localizer;
//   - every Example validates cleanly against its operation or tool JSON schema.
func VerifyRegistry(tb testing.TB, opts VerifyOptions) {
	tb.Helper()

	maxInstr := opts.MaxInstructions
	if maxInstr <= 0 {
		maxInstr = DefaultMaxInstructionsChars
	}
	if n := utf8.RuneCountInString(opts.ServerInstructions); n > maxInstr {
		tb.Errorf("spec.VerifyRegistry: ServerInstructions length %d exceeds max %d chars", n, maxInstr)
	}

	checkKey := func(owner, key string) {
		if strings.TrimSpace(key) == "" || opts.Localizer == nil {
			return
		}
		if strings.TrimSpace(opts.Localizer(key)) == "" {
			tb.Errorf("spec.VerifyRegistry: %s translation key %q resolved to empty string", owner, key)
		}
	}

	if opts.Catalog != nil {
		seenEntities := make(map[string]bool)
		for _, e := range opts.Catalog.Entities() {
			if seenEntities[e.Name] {
				tb.Errorf("spec.VerifyRegistry: duplicate entity %q", e.Name)
			}
			seenEntities[e.Name] = true

			checkKey("entity "+e.Name, e.LabelKey)
			checkKey("entity "+e.Name+" nav", e.NavKey)

			seenFields := make(map[string]bool)
			for _, f := range e.Fields {
				if seenFields[f.Name] {
					tb.Errorf("spec.VerifyRegistry: duplicate field %s.%s", e.Name, f.Name)
				}
				seenFields[f.Name] = true
				checkKey("field "+e.Name+"."+f.Name, f.LabelKey)
				for ev, ek := range f.EnumLabelKeys {
					checkKey("enum "+e.Name+"."+f.Name+"."+ev, ek)
				}
			}

			seenOps := make(map[string]bool)
			for _, o := range e.Ops {
				fullName := e.Name + "." + o.Name
				if seenOps[o.Name] {
					tb.Errorf("spec.VerifyRegistry: duplicate op %s", fullName)
				}
				seenOps[o.Name] = true
				checkKey("op "+fullName, o.LabelKey)

				var schema *jsonschema.Schema
				if o.InputSchema != nil {
					schema = o.InputSchema
				}
				hasRegistryTool := false
				if opts.Registry != nil {
					if sp, ok := opts.Registry.Spec(fullName); ok {
						hasRegistryTool = true
						if schema == nil {
							schema = sp.Input
						}
					} else if sp, ok := opts.Registry.Spec(e.Name + "_" + o.Name); ok {
						hasRegistryTool = true
						if schema == nil {
							schema = sp.Input
						}
					}
				}
				if o.Handler == nil && !hasRegistryTool {
					tb.Errorf("spec.VerifyRegistry: op %s is missing a handler", fullName)
				}
				validateExamples(tb, fullName, schema, o.Examples)
			}
		}
	}

	if opts.Registry != nil {
		for toolName, examples := range opts.ToolExamples {
			sp, ok := opts.Registry.Spec(toolName)
			if !ok {
				tb.Errorf("spec.VerifyRegistry: tool %q in ToolExamples is not registered", toolName)
				continue
			}
			validateExamples(tb, toolName, sp.Input, examples)
		}
	}
}

func validateExamples(tb testing.TB, owner string, schema *jsonschema.Schema, examples []Example) {
	tb.Helper()
	if len(examples) == 0 {
		return
	}
	if schema == nil {
		tb.Errorf("spec.VerifyRegistry: %s has %d example(s) but no InputSchema", owner, len(examples))
		return
	}
	compiled, err := compileSchema(schema)
	if err != nil {
		tb.Errorf("spec.VerifyRegistry: %s InputSchema failed to compile: %v", owner, err)
		return
	}
	for i, ex := range examples {
		raw := bytes.TrimSpace(ex.Input)
		if len(raw) == 0 {
			raw = []byte("{}")
		}
		inst, err := validator.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			tb.Errorf("spec.VerifyRegistry: %s example[%d] (%q) is invalid JSON: %v", owner, i, ex.Title, err)
			continue
		}
		if err := compiled.Validate(inst); err != nil {
			tb.Errorf("spec.VerifyRegistry: %s example[%d] (%q) failed schema validation: %v", owner, i, ex.Title, err)
		}
	}
}

func compileSchema(s *jsonschema.Schema) (*validator.Schema, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	doc, err := validator.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := validator.NewCompiler()
	c.DefaultDraft(validator.Draft2020)
	if err := c.AddResource("urn:iota:mcp:spec-verify", doc); err != nil {
		return nil, err
	}
	return c.Compile("urn:iota:mcp:spec-verify")
}
