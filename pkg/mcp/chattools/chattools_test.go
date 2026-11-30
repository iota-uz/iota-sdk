package chattools_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/chattools"
)

func TestSessionPrincipal_SetsLocaleAndChatChannel(t *testing.T) {
	tenantID := uuid.New()
	u := user.New(
		"Diyor",
		"Khaydarov",
		internet.MustParseEmail("diyor@example.com"),
		user.UILanguageRU,
		user.WithID(42),
		user.WithTenantID(tenantID),
	)
	ctx := composables.WithUser(composables.WithTenantID(context.Background(), tenantID), u)

	out := chattools.SessionPrincipal(ctx)
	p, ok := mcp.PrincipalFrom(out)
	require.True(t, ok)
	assert.Equal(t, tenantID, p.TenantID)
	assert.Equal(t, uint(42), p.UserID)
	assert.True(t, p.Scopes.All())
	assert.Equal(t, "ru", p.Locale)
	assert.Equal(t, "chat", p.Channel)
}

func TestSessionPrincipal_PreservesExistingPrincipal(t *testing.T) {
	existing := mcp.Principal{
		TenantID: uuid.New(),
		UserID:   7,
		Scopes:   mcp.GrantedScopes("mcp:read"),
		Locale:   "uz",
		Channel:  "mcp",
	}
	ctx := mcp.WithPrincipal(context.Background(), existing)
	out := chattools.SessionPrincipal(ctx)
	got, ok := mcp.PrincipalFrom(out)
	require.True(t, ok)
	assert.Equal(t, existing, got)
}
