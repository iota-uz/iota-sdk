// Package mcpgateway serves the shared pkg/mcp registry over the Model Context
// Protocol using the official Go SDK. It lives in its own Go module so its Go
// and dependency requirements never leak into the main SDK module.
package mcpgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const principalKey = "iota.principal"

// ServerConfig configures an MCP server with optional instructions and
// VM-free MCP resources in addition to the shared engine tools.
type ServerConfig struct {
	Implementation *sdk.Implementation
	Options        *sdk.ServerOptions
	Instructions   string
	Resources      ResourceProvider
}

// NewServer publishes the registry's entry points (lookup and execute) when it
// has any, otherwise every registered tool; a call to an unpublished tool is
// an unknown-tool protocol error. Tool failures travel as structuredContent
// with isError; only protocol problems become MCP errors.
func NewServer(engine *mcp.Engine, impl *sdk.Implementation, opts *sdk.ServerOptions) (*sdk.Server, error) {
	return NewServerWithConfig(engine, ServerConfig{
		Implementation: impl,
		Options:        opts,
	})
}

// NewServerWithConfig creates an MCP server with optional server instructions
// (strictly capped at MaxInstructionsChars) and VM-free MCP resources.
func NewServerWithConfig(engine *mcp.Engine, cfg ServerConfig) (*sdk.Server, error) {
	const op serrors.Op = "mcpgateway.NewServerWithConfig"
	if engine == nil {
		return nil, serrors.New(serrors.Invalid, "engine is required").WithOp(op)
	}
	var opts *sdk.ServerOptions
	if cfg.Options != nil {
		cloned := *cfg.Options
		opts = &cloned
	}
	if cfg.Instructions != "" {
		if n := utf8.RuneCountInString(cfg.Instructions); n > MaxInstructionsChars {
			return nil, serrors.New(serrors.Invalid,
				fmt.Sprintf("server instructions length %d exceeds max %d chars", n, MaxInstructionsChars)).WithOp(op)
		}
		if opts == nil {
			opts = &sdk.ServerOptions{}
		}
		opts.Instructions = cfg.Instructions
	}

	server := sdk.NewServer(cfg.Implementation, opts)
	failure, err := jsonschema.For[mcp.Failure](nil)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	for _, spec := range engine.Registry().Published() {
		server.AddTool(toolOf(spec, failure), handler(engine, spec.Name))
	}
	if cfg.Resources != nil {
		RegisterResources(server, cfg.Resources)
	}
	return server, nil
}

func toolOf(spec mcp.Spec, failure *jsonschema.Schema) *sdk.Tool {
	destructive, openWorld := spec.Annotations.Destructive, spec.Annotations.OpenWorld
	t := &sdk.Tool{
		Name:        spec.Name,
		Description: spec.Description,
		InputSchema: spec.Input,
		Annotations: &sdk.ToolAnnotations{
			Title:           spec.Annotations.Title,
			ReadOnlyHint:    spec.Annotations.ReadOnly,
			DestructiveHint: &destructive,
			IdempotentHint:  spec.Annotations.Idempotent,
			OpenWorldHint:   &openWorld,
		},
		Meta: spec.Meta,
	}
	if spec.Output != nil {
		t.OutputSchema = OpenOutputSchema(ResultSchema(spec.Output, failure))
	}
	return t
}

// ResultSchema wraps a tool's data schema in the {ok, data} | {ok, error}
// envelope every adapter returns.
func ResultSchema(data, failure *jsonschema.Schema) *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		OneOf: []*jsonschema.Schema{
			{
				Required:   []string{"ok", "data"},
				Properties: map[string]*jsonschema.Schema{"ok": {Const: constant(true)}, "data": data},
			},
			{
				Required:   []string{"ok", "error"},
				Properties: map[string]*jsonschema.Schema{"ok": {Const: constant(false)}, "error": failure},
			},
		},
	}
}

func constant(v any) *any { return &v }

func handler(engine *mcp.Engine, name string) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		if p, ok := principalOf(req); ok {
			ctx = mcp.WithPrincipal(ctx, p)
		}
		ctx = mcp.WithRequestID(ctx, uuid.NewString())
		res := engine.Call(ctx, name, req.Params.Arguments)
		raw, err := json.Marshal(res)
		if err != nil {
			return nil, err
		}
		return &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: string(raw)}},
			StructuredContent: json.RawMessage(raw),
			IsError:           !res.OK,
		}, nil
	}
}

func principalOf(req *sdk.CallToolRequest) (mcp.Principal, bool) {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return mcp.Principal{}, false
	}
	p, ok := req.Extra.TokenInfo.Extra[principalKey].(mcp.Principal)
	return p, ok
}
