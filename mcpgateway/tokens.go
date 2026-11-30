package mcpgateway

import (
	"context"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
)

const tokenMetaKey = "iota.token_meta"

var defaultPersonalTokenPrefixes = []string{"iota_", "iotac_"}

// TokenMeta exposes verified JWT metadata to revocation checkers and downstream
// hooks so consumers never need to re-parse bearer tokens with ParseUnverified.
type TokenMeta struct {
	ClientID  string
	Subject   string
	IssuedAt  time.Time
	ExpiresAt time.Time
	JTI       string
	Scopes    []string
}

// TokenMetaFrom returns the verified TokenMeta stored in an auth.TokenInfo, if present.
func TokenMetaFrom(info *auth.TokenInfo) (TokenMeta, bool) {
	if info == nil || info.Extra == nil {
		return TokenMeta{}, false
	}
	meta, ok := info.Extra[tokenMetaKey].(TokenMeta)
	return meta, ok
}

// PersonalTokenVerifier authenticates scoped personal or contractor tokens
// (such as iota_ or iotac_ prefixed keys) on the same MCP endpoint as OAuth 2.1 JWTs.
type PersonalTokenVerifier interface {
	VerifyPersonalToken(ctx context.Context, raw string) (mcp.Principal, time.Time, error)
}

// PersonalTokenVerifierFunc adapts a function to PersonalTokenVerifier.
type PersonalTokenVerifierFunc func(ctx context.Context, raw string) (mcp.Principal, time.Time, error)

func (f PersonalTokenVerifierFunc) VerifyPersonalToken(ctx context.Context, raw string) (mcp.Principal, time.Time, error) {
	return f(ctx, raw)
}

// IsPersonalToken reports whether raw begins with any of the configured personal
// token prefixes (defaulting to "iota_" and "iotac_").
func IsPersonalToken(raw string, prefixes ...string) bool {
	if len(prefixes) == 0 {
		prefixes = defaultPersonalTokenPrefixes
	}
	for _, p := range prefixes {
		if p != "" && strings.HasPrefix(raw, p) {
			return true
		}
	}
	return false
}
