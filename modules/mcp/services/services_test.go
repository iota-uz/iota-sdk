package services_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/mcp/services"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
)

func makeTestUser(t *testing.T, tenantID uuid.UUID, id uint, lang user.UILanguage, blocked bool) user.User {
	t.Helper()
	email, err := internet.NewEmail("alice@example.com")
	require.NoError(t, err)
	u := user.New("Alice", "Tester", email, lang, user.WithID(id), user.WithTenantID(tenantID))
	if blocked {
		u = u.Block("disabled", id, tenantID)
	}
	return u
}

func TestTokenService_LifecycleAndVerification(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenantA := uuid.New()
	tenantB := uuid.New()
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	activeUser := makeTestUser(t, tenantA, 42, user.UILanguageRU, false)
	blockedUser := makeTestUser(t, tenantA, 42, user.UILanguageRU, true)
	currentUser := activeUser
	var loadErr error

	store := services.NewMemoryTokenStore()
	svc := services.NewTokenService(store, func(_ context.Context, _ uuid.UUID, _ uint) (user.User, error) {
		if loadErr != nil {
			return nil, loadErr
		}
		return currentUser, nil
	}, services.WithTokenClock(func() time.Time { return now }))

	days := 7
	created, err := svc.Create(ctx, tenantA, 42, services.CreateTokenInput{
		Name:          "Claude Code",
		Scopes:        []string{"mcp:read", "mcp:write", "mcp:read"},
		AutonomyMode:  changes.ModeAutoGuarded,
		ExpiresInDays: &days,
	})
	require.NoError(t, err)
	assert.Contains(t, created.Token, services.TokenPrefixPersonal)
	assert.Equal(t, created.Token[:12], created.Record.Prefix)
	assert.Empty(t, created.Record.TokenHash, "returned record must never expose token_hash")
	assert.Equal(t, []string{"mcp:read", "mcp:write"}, created.Record.Scopes)
	require.NotNil(t, created.Record.ExpiresAt)
	assert.Equal(t, now.Add(7*24*time.Hour), *created.Record.ExpiresAt)

	// Verify domain-separated hash is stored and differs across classes.
	personalHash := services.HashToken(services.TokenClassPersonal, created.Token)
	contractorHash := services.HashToken(services.TokenClassContractor, created.Token)
	assert.NotEqual(t, personalHash, contractorHash)
	stored, err := store.FindByHash(ctx, personalHash)
	require.NoError(t, err)
	assert.Equal(t, created.Record.ID, stored.ID)

	// Contractor token uses iotac_ prefix.
	contractor, err := svc.Create(ctx, tenantA, 42, services.CreateTokenInput{
		Name:         "External auditor",
		TokenClass:   services.TokenClassContractor,
		Scopes:       []string{"mcp:read"},
		AutonomyMode: changes.ModeApprove,
	})
	require.NoError(t, err)
	assert.Contains(t, contractor.Token, services.TokenPrefixContractor)
	assert.Nil(t, contractor.Record.ExpiresAt)

	// Verify active token updates last_used metadata and returns live principal.
	metaCtx := services.WithRequestMeta(ctx, "203.0.113.10", "claude-code/1.0")
	p, exp, err := svc.VerifyToken(metaCtx, created.Token)
	require.NoError(t, err)
	assert.Equal(t, tenantA, p.TenantID)
	assert.Equal(t, uint(42), p.UserID)
	assert.Equal(t, "ru", p.Locale)
	assert.Equal(t, created.Record.ID.String(), p.TokenID)
	assert.Equal(t, []string{"mcp:read", "mcp:write"}, p.Scopes.Granted())
	assert.Equal(t, *created.Record.ExpiresAt, exp)

	// List returns both active tokens with last_used metadata populated on the first.
	list, err := svc.List(ctx, tenantA, 42)
	require.NoError(t, err)
	require.Len(t, list, 2)
	var found *services.TokenRecord
	for i := range list {
		if list[i].ID == created.Record.ID {
			found = &list[i]
		}
	}
	require.NotNil(t, found)
	require.NotNil(t, found.LastUsedAt)
	assert.Equal(t, "203.0.113.10", found.LastIP)
	assert.Equal(t, "claude-code/1.0", found.UserAgent)

	// Other tenant sees nothing.
	otherList, err := svc.List(ctx, tenantB, 42)
	require.NoError(t, err)
	assert.Empty(t, otherList)

	// Blocked user is rejected immediately.
	currentUser = blockedUser
	_, _, err = svc.VerifyToken(ctx, created.Token)
	require.ErrorIs(t, err, services.ErrInvalidToken)

	// Missing/deleted user is rejected immediately.
	currentUser = activeUser
	loadErr = errors.New("deleted")
	_, _, err = svc.VerifyToken(ctx, created.Token)
	require.ErrorIs(t, err, services.ErrInvalidToken)
	loadErr = nil

	// Expired token is rejected.
	now = now.Add(8 * 24 * time.Hour)
	_, _, err = svc.VerifyToken(ctx, created.Token)
	require.ErrorIs(t, err, services.ErrInvalidToken)

	// Contractor token without expiry still works until revoked.
	_, exp2, err := svc.VerifyPersonalToken(ctx, contractor.Token)
	require.NoError(t, err)
	assert.True(t, exp2.IsZero())

	// Cross-tenant revoke fails.
	require.Error(t, svc.Revoke(ctx, tenantB, 42, contractor.Record.ID))

	// Owner revoke succeeds and immediately invalidates token.
	require.NoError(t, svc.Revoke(ctx, tenantA, 42, contractor.Record.ID))
	_, _, err = svc.VerifyToken(ctx, contractor.Token)
	require.ErrorIs(t, err, services.ErrInvalidToken)

	// Revoked token is excluded from List.
	afterList, err := svc.List(ctx, tenantA, 42)
	require.NoError(t, err)
	require.Len(t, afterList, 1)
	assert.Equal(t, created.Record.ID, afterList[0].ID)
}

func TestConnectionService_ModeRevocationAndCheckAlive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tenantID := uuid.New()
	otherTenant := uuid.New()
	now := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

	store := services.NewMemoryConnectionStore()
	connectedAt := now.Add(-1 * time.Hour)
	store.Seed(services.ClientConnection{
		TenantID:     tenantID,
		UserID:       7,
		ClientID:     "claude-desktop",
		Name:         "Claude Desktop",
		Software:     "native",
		Scopes:       []string{"mcp:read", "mcp:write"},
		AutonomyMode: changes.ModeAutoGuarded,
		ConnectedAt:  &connectedAt,
	})

	svc := services.NewConnectionService(store, services.WithConnectionClock(func() time.Time { return now }))

	// Unknown client passes CheckAlive.
	require.NoError(t, svc.CheckAlive(ctx, tenantID, 7, "unknown-client", now.Add(-time.Minute)))

	// Update autonomy mode & touch activity.
	require.NoError(t, svc.UpdateAutonomyMode(ctx, tenantID, 7, "claude-desktop", changes.ModeApprove))
	require.Error(t, svc.UpdateAutonomyMode(ctx, tenantID, 7, "claude-desktop", changes.ExecutionMode("bogus")))
	require.NoError(t, svc.Touch(ctx, tenantID, 7, "claude-desktop", "198.51.100.5", "Claude/1.2"))

	clients, err := svc.ListClients(ctx, tenantID, 7)
	require.NoError(t, err)
	require.Len(t, clients, 1)
	assert.Equal(t, changes.ModeApprove, clients[0].AutonomyMode)
	assert.Equal(t, "198.51.100.5", clients[0].LastIP)
	assert.Equal(t, "Claude/1.2", clients[0].UserAgent)

	// Tenant isolation.
	otherClients, err := svc.ListClients(ctx, otherTenant, 7)
	require.NoError(t, err)
	assert.Empty(t, otherClients)

	// Token issued before revocation is alive initially.
	issuedBefore := now.Add(-5 * time.Minute)
	require.NoError(t, svc.CheckAlive(ctx, tenantID, 7, "claude-desktop", issuedBefore))

	// Revoke client at now.
	require.NoError(t, svc.RevokeClient(ctx, tenantID, 7, "claude-desktop"))

	// Tokens issued before or at revocation timestamp (or missing iat) are rejected.
	require.ErrorIs(t, svc.CheckAlive(ctx, tenantID, 7, "claude-desktop", issuedBefore), services.ErrConnectionRevoked)
	require.ErrorIs(t, svc.CheckAlive(ctx, tenantID, 7, "claude-desktop", now), services.ErrConnectionRevoked)
	require.ErrorIs(t, svc.CheckAlive(ctx, tenantID, 7, "claude-desktop", time.Time{}), services.ErrConnectionRevoked)

	// A freshly re-authorized token issued strictly after revoked_before is accepted.
	require.NoError(t, svc.CheckAlive(ctx, tenantID, 7, "claude-desktop", now.Add(time.Second)))

	// Revoked client disappears from active ListClients.
	afterRevoke, err := svc.ListClients(ctx, tenantID, 7)
	require.NoError(t, err)
	assert.Empty(t, afterRevoke)
}

func TestSSEHub_TenantScopedFanOut(t *testing.T) {
	t.Parallel()
	hub := services.NewSSEHub()
	tenantA := uuid.New()
	tenantB := uuid.New()

	chA, unsubA := hub.Subscribe(tenantA)
	defer unsubA()
	chB, unsubB := hub.Subscribe(tenantB)
	defer unsubB()

	assert.Equal(t, 1, hub.SubscriberCount(tenantA))
	assert.Equal(t, 1, hub.SubscriberCount(tenantB))

	hub.Publish(tenantA, services.EventPlanUpdated, map[string]any{"plan_id": "p-1", "status": "applied"})

	select {
	case ev := <-chA:
		assert.Equal(t, services.EventPlanUpdated, ev.Type)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(ev.Data, &decoded))
		assert.Equal(t, "p-1", decoded["plan_id"])
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SSE event on tenantA")
	}

	select {
	case ev := <-chB:
		t.Fatalf("tenantB should not receive tenantA event, got %+v", ev)
	default:
	}

	unsubA()
	assert.Equal(t, 0, hub.SubscriberCount(tenantA))
}
