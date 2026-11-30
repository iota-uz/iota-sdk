package mcp_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

type forgiveFields struct {
	Status string `json:"status,omitempty"`
	Amount int    `json:"amount,omitempty"`
}

type forgiveIn struct {
	MaxBytes       int           `json:"max_bytes,omitempty"`
	WaitMS         int           `json:"wait_ms,omitempty"`
	Limit          int           `json:"limit,omitempty"`
	MaxOutputBytes int           `json:"max_output_bytes,omitempty"`
	Tags           []string      `json:"tags,omitempty"`
	IDs            []int         `json:"ids,omitempty"`
	Fields         forgiveFields `json:"fields,omitempty"`
}

func newForgiveEngine(t *testing.T, opts ...mcp.EngineOption) *mcp.Engine {
	t.Helper()
	reg := mcp.NewRegistry()
	schema := &jsonschema.Schema{
		Type:                 "object",
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		Properties: map[string]*jsonschema.Schema{
			"max_bytes":        {Type: "integer", Minimum: jsonschema.Ptr(1.0), Maximum: jsonschema.Ptr(1024.0)},
			"wait_ms":          {Type: "integer", Minimum: jsonschema.Ptr(1.0), Maximum: jsonschema.Ptr(5000.0)},
			"limit":            {Type: "integer", Minimum: jsonschema.Ptr(1.0), Maximum: jsonschema.Ptr(100.0)},
			"max_output_bytes": {Type: "integer", Minimum: jsonschema.Ptr(1.0), Maximum: jsonschema.Ptr(4096.0)},
			"tags":             {Type: "array", Items: &jsonschema.Schema{Type: "string"}},
			"ids":              {Type: "array", Items: &jsonschema.Schema{Type: "integer"}},
			"fields": {
				Type:                 "object",
				AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
				Properties: map[string]*jsonschema.Schema{
					"status": {Type: "string"},
					"amount": {Type: "integer"},
				},
			},
		},
	}
	require.NoError(t, reg.Register(mcp.MustNew(
		mcp.Spec{Name: "query", Input: schema},
		func(_ context.Context, in forgiveIn) (forgiveIn, error) { return in, nil },
	)))
	authz := mcp.AuthorizerFunc(func(ctx context.Context, _ mcp.Principal, _ mcp.Policy) (context.Context, error) {
		return ctx, nil
	})
	eng, err := mcp.NewEngine(reg, authz, opts...)
	require.NoError(t, err)
	return eng
}

func TestDefaultForgiver_AliasesClampingAndScalarWrapping(t *testing.T) {
	eng := newForgiveEngine(t)
	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(), UserID: 1, Scopes: mcp.AllScopes(),
	})

	t.Run("rewrites limit_bytes to max_bytes and clamps to maximum", func(t *testing.T) {
		res := eng.Call(ctx, "query", json.RawMessage(`{"limit_bytes":99999}`))
		require.True(t, res.OK, "unexpected failure: %+v", res.Error)
		var out forgiveIn
		require.NoError(t, json.Unmarshal(res.Data, &out))
		assert.Equal(t, 1024, out.MaxBytes)
	})

	t.Run("rewrites timeout_ms to wait_ms when schema has wait_ms", func(t *testing.T) {
		res := eng.Call(ctx, "query", json.RawMessage(`{"timeout_ms":12000}`))
		require.True(t, res.OK, "unexpected failure: %+v", res.Error)
		var out forgiveIn
		require.NoError(t, json.Unmarshal(res.Data, &out))
		assert.Equal(t, 5000, out.WaitMS)
	})

	t.Run("clamps limit and max_output_bytes to schema maximum", func(t *testing.T) {
		res := eng.Call(ctx, "query", json.RawMessage(`{"limit":500,"max_output_bytes":99999}`))
		require.True(t, res.OK, "unexpected failure: %+v", res.Error)
		var out forgiveIn
		require.NoError(t, json.Unmarshal(res.Data, &out))
		assert.Equal(t, 100, out.Limit)
		assert.Equal(t, 4096, out.MaxOutputBytes)
	})

	t.Run("does not clamp below minimum", func(t *testing.T) {
		res := eng.Call(ctx, "query", json.RawMessage(`{"limit":-5}`))
		require.False(t, res.OK)
		assert.Equal(t, mcp.CodeInvalidInput, res.Error.Code)
	})

	t.Run("wraps scalar into single-element array", func(t *testing.T) {
		res := eng.Call(ctx, "query", json.RawMessage(`{"tags":"urgent","ids":42}`))
		require.True(t, res.OK, "unexpected failure: %+v", res.Error)
		var out forgiveIn
		require.NoError(t, json.Unmarshal(res.Data, &out))
		assert.Equal(t, []string{"urgent"}, out.Tags)
		assert.Equal(t, []int{42}, out.IDs)
	})

	t.Run("can be disabled via WithInputForgiver(nil)", func(t *testing.T) {
		strictEng := newForgiveEngine(t, mcp.WithInputForgiver(nil))
		res := strictEng.Call(ctx, "query", json.RawMessage(`{"limit_bytes":500}`))
		require.False(t, res.OK)
		assert.Equal(t, mcp.CodeInvalidInput, res.Error.Code)
	})
}

func TestValidationEnrichment_LevenshteinAndNestedPath(t *testing.T) {
	eng := newForgiveEngine(t)
	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(), UserID: 1, Scopes: mcp.AllScopes(),
	})

	t.Run("suggests did you mean for close typo", func(t *testing.T) {
		res := eng.Call(ctx, "query", json.RawMessage(`{"limti":10}`))
		require.False(t, res.OK)
		assert.Equal(t, mcp.CodeInvalidInput, res.Error.Code)
		require.NotEmpty(t, res.Error.Issues)
		assert.Contains(t, res.Error.Issues[0].Message, `did you mean "limit"?`)
	})

	t.Run("suggests nested path when key belongs under child object", func(t *testing.T) {
		res := eng.Call(ctx, "query", json.RawMessage(`{"status":"open"}`))
		require.False(t, res.OK)
		assert.Equal(t, mcp.CodeInvalidInput, res.Error.Code)
		require.NotEmpty(t, res.Error.Issues)
		assert.Contains(t, res.Error.Issues[0].Message, `field "status" belongs under fields.status`)
	})

	t.Run("resolves $defs refs for nested struct search", func(t *testing.T) {
		type nestedRef struct {
			Currency string `json:"currency"`
		}
		type rootRef struct {
			Fields nestedRef `json:"fields"`
		}
		reg := mcp.NewRegistry()
		require.NoError(t, reg.Register(mcp.MustNew(
			mcp.Spec{Name: "pay"},
			func(_ context.Context, in rootRef) (rootRef, error) { return in, nil },
		)))
		authz := mcp.AuthorizerFunc(func(ctx context.Context, _ mcp.Principal, _ mcp.Policy) (context.Context, error) {
			return ctx, nil
		})
		e, err := mcp.NewEngine(reg, authz)
		require.NoError(t, err)
		res := e.Call(ctx, "pay", json.RawMessage(`{"fields":{"currency":"USD"},"currency":"UZS"}`))
		require.False(t, res.OK)
		require.NotEmpty(t, res.Error.Issues)
		assert.Contains(t, res.Error.Issues[0].Message, `field "currency" belongs under fields.currency`)
	})
}
