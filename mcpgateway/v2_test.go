package mcpgateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/mcpgateway"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

func TestOpenOutputSchema_OpensWithoutMutatingInput(t *testing.T) {
	v := any("2.0")
	maxLen := 32
	maxNum := 100.0
	orig := &jsonschema.Schema{
		Type:                 "object",
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		Properties: map[string]*jsonschema.Schema{
			"version": {Const: &v},
			"name":    {Type: "string", MaxLength: &maxLen},
			"score":   {Type: "number", Maximum: &maxNum},
		},
		OneOf: []*jsonschema.Schema{
			{Type: "object", AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}}},
		},
	}

	opened := mcpgateway.OpenOutputSchema(orig)
	require.NotNil(t, opened)

	// Original must remain untouched.
	assert.NotNil(t, orig.AdditionalProperties)
	assert.Len(t, orig.OneOf, 1)
	assert.NotNil(t, orig.Properties["version"].Const)
	assert.NotNil(t, orig.Properties["name"].MaxLength)
	assert.NotNil(t, orig.Properties["score"].Maximum)

	// Opened schema has closed-world constraints relaxed.
	assert.Nil(t, opened.AdditionalProperties)
	assert.Empty(t, opened.OneOf)
	require.Len(t, opened.AnyOf, 1)
	assert.Nil(t, opened.AnyOf[0].AdditionalProperties)
	assert.Nil(t, opened.Properties["name"].MaxLength)
	assert.Nil(t, opened.Properties["score"].Maximum)
	assert.Nil(t, opened.Properties["version"].Const)
	assert.Equal(t, "string", opened.Properties["version"].Type)
	assert.Equal(t, []any{"2.0"}, opened.Properties["version"].Examples)
}

func TestBuildInstructions_EnforcesCapAndGuardrails(t *testing.T) {
	instr, err := mcpgateway.BuildInstructions(mcpgateway.InstructionsConfig{
		AppName:     "IOTA ERP",
		About:       "Multi-tenant ERP assistant.",
		EntryPoints: []string{"lookup", "execute"},
	})
	require.NoError(t, err)
	assert.LessOrEqual(t, len([]rune(instr)), mcpgateway.MaxInstructionsChars)
	assert.Contains(t, instr, "Report-First")
	assert.Contains(t, instr, "UI Terminology")
	assert.Contains(t, instr, "app://glossary")

	_, err = mcpgateway.BuildInstructions(mcpgateway.InstructionsConfig{
		About: strings.Repeat("x", mcpgateway.MaxInstructionsChars+1),
	})
	require.Error(t, err)
}

func TestServerWithConfig_ResourcesAndOpenOutputSchema(t *testing.T) {
	a := newApp(t)
	instr, err := mcpgateway.BuildInstructions(mcpgateway.InstructionsConfig{
		AppName: "Test ERP",
	})
	require.NoError(t, err)

	provider := mcpgateway.ResourceProviderFuncs{
		GlossaryFunc: func(ctx context.Context) (*mcpgateway.ResourceContent, error) {
			p, ok := mcp.PrincipalFrom(ctx)
			require.True(t, ok, "principal must be attached to resource handler context")
			return &mcpgateway.ResourceContent{
				MIMEType: "application/json",
				Text:     `{"locale":"` + p.Locale + `","subject":"` + p.Subject() + `"}`,
			}, nil
		},
		HelpFunc: func(_ context.Context, topic string) (*mcpgateway.ResourceContent, error) {
			return &mcpgateway.ResourceContent{Text: `{"topic":"` + topic + `"}`}, nil
		},
		GuideFunc: func(_ context.Context, id string) (*mcpgateway.ResourceContent, error) {
			if id == "missing" {
				return nil, serrors.New(serrors.NotFound, "guide not found")
			}
			return &mcpgateway.ResourceContent{MIMEType: "text/markdown", Text: "# Guide " + id}, nil
		},
		EntityFunc: func(_ context.Context, kind, id string) (*mcpgateway.ResourceContent, error) {
			return &mcpgateway.ResourceContent{Text: `{"kind":"` + kind + `","id":"` + id + `"}`}, nil
		},
		ArtifactFunc: func(_ context.Context, id string) (*mcpgateway.ResourceContent, error) {
			return &mcpgateway.ResourceContent{MIMEType: "text/plain", Text: "artifact-" + id}, nil
		},
	}

	server, err := mcpgateway.NewServerWithConfig(a.engine, mcpgateway.ServerConfig{
		Implementation: &sdk.Implementation{Name: "test-erp", Version: "v2"},
		Instructions:   instr,
		Resources:      provider,
	})
	require.NoError(t, err)

	a.oauth.Accounts = mcpgateway.AccountResolverFunc(func(_ context.Context, _ string) (mcp.Principal, error) {
		return mcp.Principal{TenantID: a.tenant, UserID: 42, Locale: "ru"}, nil
	})
	mux := http.NewServeMux()
	mux.Handle("/mcp", a.oauth.Handler(server, nil))
	a.server.Config.Handler = mux

	cs := a.connect(t, a.token(t, nil))
	ctx := context.Background()

	// Listed tool has closed InputSchema and opened OutputSchema (anyOf, no oneOf).
	listed, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	require.Len(t, listed.Tools, 1)
	outJSON, err := json.Marshal(listed.Tools[0].OutputSchema)
	require.NoError(t, err)
	assert.Contains(t, string(outJSON), `"anyOf"`)
	assert.NotContains(t, string(outJSON), `"oneOf"`)
	assert.NotContains(t, string(outJSON), `"additionalProperties":false`)

	// Read every VM-free resource URI.
	gloss, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "app://glossary"})
	require.NoError(t, err)
	require.Len(t, gloss.Contents, 1)
	assert.JSONEq(t, `{"locale":"ru","subject":"user:42"}`, gloss.Contents[0].Text)

	help, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "app://help/finance"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"topic":"finance"}`, help.Contents[0].Text)

	guide, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "app://guides/writes"})
	require.NoError(t, err)
	assert.Equal(t, "# Guide writes", guide.Contents[0].Text)

	entity, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "app://entities/payment/pay-1"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"kind":"payment","id":"pay-1"}`, entity.Contents[0].Text)

	artifact, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "app://artifacts/art-9"})
	require.NoError(t, err)
	assert.Equal(t, "artifact-art-9", artifact.Contents[0].Text)

	_, err = cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "app://guides/missing"})
	assert.Error(t, err)
}

func TestOAuth_TokenMetaRevocationAndPersonalTokens(t *testing.T) {
	a := newApp(t)
	var seenMeta mcpgateway.TokenMeta
	revokedJTIs := map[string]bool{"jti-revoked": true}

	a.oauth.RevocationChecker = func(_ context.Context, _ mcp.Principal, meta mcpgateway.TokenMeta) error {
		seenMeta = meta
		if revokedJTIs[meta.JTI] {
			return errors.New("revoked")
		}
		return nil
	}
	a.oauth.PersonalTokens = mcpgateway.PersonalTokenVerifierFunc(func(_ context.Context, raw string) (mcp.Principal, time.Time, error) {
		switch raw {
		case "iota_live_secret":
			return mcp.Principal{
				TenantID: a.tenant,
				UserID:   77,
				TokenID:  "tok-1",
				Locale:   "en",
				Scopes:   mcp.GrantedScopes(scope),
			}, time.Now().Add(time.Hour), nil
		case "iotac_contractor_key":
			return mcp.Principal{
				TenantID: a.tenant,
				UserID:   88,
				TokenID:  "tok-2",
				Scopes:   mcp.GrantedScopes(scope),
			}, time.Now().Add(time.Hour), nil
		case "iota_expired":
			return mcp.Principal{
				TenantID: a.tenant,
				UserID:   77,
				Scopes:   mcp.GrantedScopes(scope),
			}, time.Now().Add(-time.Minute), nil
		default:
			return mcp.Principal{}, time.Time{}, errors.New("unknown token")
		}
	})

	server, err := mcpgateway.NewServer(a.engine, &sdk.Implementation{Name: "test-erp", Version: "v2"}, nil)
	require.NoError(t, err)
	mux := http.NewServeMux()
	mux.Handle("/mcp", a.oauth.Handler(server, nil))
	a.server.Config.Handler = mux

	// 1. Valid JWT passes RevocationChecker with populated TokenMeta.
	validJWT := a.token(t, func(c jwt.MapClaims) {
		c["jti"] = "jti-ok"
		c["client_id"] = "cli-1"
	})
	info, err := a.oauth.Verify(context.Background(), validJWT, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	require.NoError(t, err)
	assert.Equal(t, "jti-ok", seenMeta.JTI)
	assert.Equal(t, "cli-1", seenMeta.ClientID)
	assert.Equal(t, "42", seenMeta.Subject)
	assert.Equal(t, []string{scope}, seenMeta.Scopes)
	storedMeta, ok := mcpgateway.TokenMetaFrom(info)
	require.True(t, ok)
	assert.Equal(t, "jti-ok", storedMeta.JTI)

	// 2. Revoked JWT is rejected with 401.
	revokedJWT := a.token(t, func(c jwt.MapClaims) { c["jti"] = "jti-revoked" })
	status, _ := post(t, a.oauth.Resource, revokedJWT)
	assert.Equal(t, http.StatusUnauthorized, status)

	// 3. Personal token (iota_ and iotac_) works over the same /mcp endpoint.
	for _, tok := range []string{"iota_live_secret", "iotac_contractor_key"} {
		cs := a.connect(t, tok)
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{
			Name:      "quote",
			Arguments: json.RawMessage(`{"customer":"acme","amount":"5"}`),
		})
		require.NoError(t, err)
		assert.False(t, res.IsError)
		assert.JSONEq(t, `{"ok":true,"data":{"total":"5 UZS"}}`, mustJSON(t, res.StructuredContent))
	}

	// 4. Expired or unknown personal tokens are rejected with 401.
	for _, bad := range []string{"iota_expired", "iota_bogus"} {
		status, _ := post(t, a.oauth.Resource, bad)
		assert.Equal(t, http.StatusUnauthorized, status)
	}
}
