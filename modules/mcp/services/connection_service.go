package services

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	oidcpersistence "github.com/iota-uz/iota-sdk/modules/oidc/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

var (
	// ErrConnectionRevoked is returned by CheckAlive when a client's tokens were revoked.
	ErrConnectionRevoked = serrors.New(serrors.Unauthenticated, "MCP client connection was revoked")
	// ErrConnectionNotFound indicates no connection metadata row exists for the client.
	ErrConnectionNotFound = serrors.New(serrors.NotFound, "MCP client connection not found")
)

// ClientConnection describes one connected OAuth MCP client for a user in a tenant.
type ClientConnection struct {
	TenantID      uuid.UUID
	UserID        uint
	ClientID      string
	Name          string
	Software      string
	Scopes        []string
	AutonomyMode  changes.ExecutionMode
	ConnectedAt   *time.Time
	ExpiresAt     *time.Time
	LastUsedAt    *time.Time
	LastIP        string
	UserAgent     string
	RevokedBefore *time.Time
	UpdatedAt     time.Time
}

// ConnectionStore persists per-(tenant, user, client) MCP OAuth connection state.
type ConnectionStore interface {
	ListClients(ctx context.Context, tenantID uuid.UUID, userID uint) ([]ClientConnection, error)
	Get(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string) (ClientConnection, error)
	UpdateAutonomyMode(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string, mode changes.ExecutionMode, at time.Time) error
	RevokeClient(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string, at time.Time) error
	Touch(ctx context.Context, tenantID uuid.UUID, userID uint, clientID, clientName, ip, userAgent string, at time.Time) error
}

// ConnectionServiceOption configures ConnectionService.
type ConnectionServiceOption func(*ConnectionService)

// WithConnectionClock overrides time.Now for deterministic tests.
func WithConnectionClock(fn func() time.Time) ConnectionServiceOption {
	return func(s *ConnectionService) {
		if fn != nil {
			s.now = fn
		}
	}
}

// ConnectionService manages connected MCP OAuth clients, autonomy modes, and instant revocation.
type ConnectionService struct {
	store ConnectionStore
	now   func() time.Time
}

// NewConnectionService constructs a ConnectionService backed by store.
func NewConnectionService(store ConnectionStore, opts ...ConnectionServiceOption) *ConnectionService {
	if store == nil {
		store = NewMemoryConnectionStore()
	}
	s := &ConnectionService{
		store: store,
		now:   func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// ListClients returns active OAuth client connections for userID in tenantID.
func (s *ConnectionService) ListClients(ctx context.Context, tenantID uuid.UUID, userID uint) ([]ClientConnection, error) {
	const op serrors.Op = "mcp.services.ConnectionService.ListClients"
	if tenantID == uuid.Nil || userID == 0 {
		return nil, serrors.New(serrors.Invalid, "tenant_id and user_id are required").WithOp(op)
	}
	clients, err := s.store.ListClients(ctx, tenantID, userID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return clients, nil
}

// UpdateAutonomyMode updates the client's configured execution mode.
func (s *ConnectionService) UpdateAutonomyMode(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string, mode changes.ExecutionMode) error {
	const op serrors.Op = "mcp.services.ConnectionService.UpdateAutonomyMode"
	clientID = strings.TrimSpace(clientID)
	if tenantID == uuid.Nil || userID == 0 || clientID == "" {
		return serrors.New(serrors.Invalid, "tenant_id, user_id, and client_id are required").WithOp(op)
	}
	if !mode.Valid() {
		return serrors.New(serrors.Invalid, "invalid autonomy_mode").WithOp(op)
	}
	if err := s.store.UpdateAutonomyMode(ctx, tenantID, userID, clientID, mode, s.now().UTC()); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// RevokeClient revokes an OAuth client connection immediately by setting revoked_before = now()
// and removing matching OIDC refresh tokens when available.
func (s *ConnectionService) RevokeClient(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string) error {
	const op serrors.Op = "mcp.services.ConnectionService.RevokeClient"
	clientID = strings.TrimSpace(clientID)
	if tenantID == uuid.Nil || userID == 0 || clientID == "" {
		return serrors.New(serrors.Invalid, "tenant_id, user_id, and client_id are required").WithOp(op)
	}
	if err := s.store.RevokeClient(ctx, tenantID, userID, clientID, s.now().UTC()); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// CheckAlive rejects OAuth tokens issued at or before the connection's revoked_before timestamp.
// Consumers plug it into mcpgateway.OAuth.RevocationChecker using p.TenantID, p.UserID, meta.ClientID, and meta.IssuedAt.
func (s *ConnectionService) CheckAlive(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string, issuedAt time.Time) error {
	const op serrors.Op = "mcp.services.ConnectionService.CheckAlive"
	clientID = strings.TrimSpace(clientID)
	if tenantID == uuid.Nil || userID == 0 || clientID == "" {
		return nil
	}
	conn, err := s.store.Get(ctx, tenantID, userID, clientID)
	if errors.Is(err, ErrConnectionNotFound) || serrors.CodeOf(err) == serrors.NotFound {
		return nil
	}
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if conn.RevokedBefore != nil {
		if issuedAt.IsZero() || !issuedAt.After(*conn.RevokedBefore) {
			return ErrConnectionRevoked
		}
	}
	return nil
}

// Touch records recent activity (timestamp, IP, User-Agent) for an OAuth client connection.
func (s *ConnectionService) Touch(ctx context.Context, tenantID uuid.UUID, userID uint, clientID, ip, ua string) error {
	const op serrors.Op = "mcp.services.ConnectionService.Touch"
	clientID = strings.TrimSpace(clientID)
	if tenantID == uuid.Nil || userID == 0 || clientID == "" {
		return serrors.New(serrors.Invalid, "tenant_id, user_id, and client_id are required").WithOp(op)
	}
	if err := s.store.Touch(ctx, tenantID, userID, clientID, "", strings.TrimSpace(ip), strings.TrimSpace(ua), s.now().UTC()); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// PostgresConnectionStore persists connections in mcp.connections and integrates with oidc tables when present.
type PostgresConnectionStore struct {
	pool *pgxpool.Pool
}

// NewPostgresConnectionStore constructs a Postgres-backed ConnectionStore.
func NewPostgresConnectionStore(pool *pgxpool.Pool) *PostgresConnectionStore {
	return &PostgresConnectionStore{pool: pool}
}

func (s *PostgresConnectionStore) db(ctx context.Context) repo.Tx {
	if tx, err := composables.UseTx(ctx); err == nil {
		return tx
	}
	return s.pool
}

func (s *PostgresConnectionStore) withDB(ctx context.Context) context.Context {
	if _, err := composables.UseTx(ctx); err == nil {
		return ctx
	}
	return composables.WithPool(ctx, s.pool)
}

func isMissingRelation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		// 42P01 = undefined_table, 3F000 = invalid_schema_name
		return pgErr.Code == "42P01" || pgErr.Code == "3F000"
	}
	return false
}

func (s *PostgresConnectionStore) ListClients(ctx context.Context, tenantID uuid.UUID, userID uint) ([]ClientConnection, error) {
	const op serrors.Op = "mcp.services.PostgresConnectionStore.ListClients"
	// Join mcp.connections with oidc.refresh_tokens and oidc.clients when the OIDC schema exists.
	rows, err := s.db(ctx).Query(ctx, `
		WITH active_rt AS (
			SELECT
				client_id,
				MIN(created_at) AS connected_at,
				MAX(expires_at) AS expires_at,
				COALESCE(
					(SELECT ARRAY(SELECT DISTINCT unnest_scope FROM unnest(array_agg(scopes)) AS unnest_scope ORDER BY 1)),
					'{}'::text[]
				) AS scopes
			FROM oidc.refresh_tokens
			WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL AND expires_at > NOW()
			GROUP BY client_id
		),
		all_clients AS (
			SELECT client_id FROM mcp.connections WHERE tenant_id = $1 AND user_id = $2
			UNION
			SELECT client_id FROM active_rt
		)
		SELECT
			ac.client_id,
			COALESCE(NULLIF(c.client_name, ''), NULLIF(oc.name, ''), ac.client_id) AS name,
			COALESCE(oc.application_type, '') AS software,
			COALESCE(rt.scopes, '{}'::text[]) AS scopes,
			COALESCE(NULLIF(c.autonomy_mode, ''), 'auto_guarded') AS autonomy_mode,
			rt.connected_at,
			rt.expires_at,
			c.last_used_at,
			COALESCE(c.last_ip, ''),
			COALESCE(c.user_agent, ''),
			c.revoked_before,
			COALESCE(c.updated_at, rt.connected_at, NOW()) AS updated_at
		FROM all_clients ac
		LEFT JOIN mcp.connections c
			ON c.tenant_id = $1 AND c.user_id = $2 AND c.client_id = ac.client_id
		LEFT JOIN active_rt rt
			ON rt.client_id = ac.client_id
		LEFT JOIN oidc.clients oc
			ON oc.client_id = ac.client_id
		WHERE c.revoked_before IS NULL
		   OR rt.connected_at > c.revoked_before
		   OR (c.last_used_at IS NOT NULL AND c.last_used_at > c.revoked_before)
		ORDER BY COALESCE(c.last_used_at, rt.connected_at, c.updated_at) DESC`,
		tenantID, int64(userID),
	)
	if err != nil {
		if isMissingRelation(err) {
			return s.listWithoutOIDC(ctx, tenantID, userID)
		}
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()

	out := make([]ClientConnection, 0)
	for rows.Next() {
		var item ClientConnection
		var mode string
		item.TenantID = tenantID
		item.UserID = userID
		if err := rows.Scan(
			&item.ClientID, &item.Name, &item.Software, &item.Scopes, &mode,
			&item.ConnectedAt, &item.ExpiresAt, &item.LastUsedAt,
			&item.LastIP, &item.UserAgent, &item.RevokedBefore, &item.UpdatedAt,
		); err != nil {
			return nil, serrors.Wrap(op, err)
		}
		item.AutonomyMode = changes.ExecutionMode(mode)
		if !item.AutonomyMode.Valid() {
			item.AutonomyMode = changes.ModeAutoGuarded
		}
		if item.Scopes == nil {
			item.Scopes = []string{}
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return out, nil
}

func (s *PostgresConnectionStore) listWithoutOIDC(ctx context.Context, tenantID uuid.UUID, userID uint) ([]ClientConnection, error) {
	const op serrors.Op = "mcp.services.PostgresConnectionStore.listWithoutOIDC"
	rows, err := s.db(ctx).Query(ctx, `
		SELECT client_id, client_name, autonomy_mode, last_used_at, last_ip, user_agent, revoked_before, updated_at
		FROM mcp.connections
		WHERE tenant_id = $1 AND user_id = $2
		  AND (revoked_before IS NULL OR (last_used_at IS NOT NULL AND last_used_at > revoked_before))
		ORDER BY COALESCE(last_used_at, updated_at) DESC`,
		tenantID, int64(userID),
	)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()

	out := make([]ClientConnection, 0)
	for rows.Next() {
		var item ClientConnection
		var mode string
		item.TenantID = tenantID
		item.UserID = userID
		item.Scopes = []string{}
		if err := rows.Scan(
			&item.ClientID, &item.Name, &mode, &item.LastUsedAt,
			&item.LastIP, &item.UserAgent, &item.RevokedBefore, &item.UpdatedAt,
		); err != nil {
			return nil, serrors.Wrap(op, err)
		}
		if item.Name == "" {
			item.Name = item.ClientID
		}
		item.AutonomyMode = changes.ExecutionMode(mode)
		if !item.AutonomyMode.Valid() {
			item.AutonomyMode = changes.ModeAutoGuarded
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return out, nil
}

func (s *PostgresConnectionStore) Get(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string) (ClientConnection, error) {
	const op serrors.Op = "mcp.services.PostgresConnectionStore.Get"
	row := s.db(ctx).QueryRow(ctx, `
		SELECT client_id, client_name, autonomy_mode, last_used_at, last_ip, user_agent, revoked_before, updated_at
		FROM mcp.connections
		WHERE tenant_id = $1 AND user_id = $2 AND client_id = $3`,
		tenantID, int64(userID), clientID,
	)
	var item ClientConnection
	var mode string
	item.TenantID = tenantID
	item.UserID = userID
	item.Scopes = []string{}
	err := row.Scan(
		&item.ClientID, &item.Name, &mode, &item.LastUsedAt,
		&item.LastIP, &item.UserAgent, &item.RevokedBefore, &item.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClientConnection{}, ErrConnectionNotFound
	}
	if err != nil {
		return ClientConnection{}, serrors.Wrap(op, err)
	}
	if item.Name == "" {
		item.Name = item.ClientID
	}
	item.AutonomyMode = changes.ExecutionMode(mode)
	if !item.AutonomyMode.Valid() {
		item.AutonomyMode = changes.ModeAutoGuarded
	}
	return item, nil
}

func (s *PostgresConnectionStore) UpdateAutonomyMode(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string, mode changes.ExecutionMode, at time.Time) error {
	const op serrors.Op = "mcp.services.PostgresConnectionStore.UpdateAutonomyMode"
	_, err := s.db(ctx).Exec(ctx, `
		INSERT INTO mcp.connections (tenant_id, user_id, client_id, client_name, autonomy_mode, updated_at)
		VALUES ($1, $2, $3, $3, $4, $5)
		ON CONFLICT (tenant_id, user_id, client_id) DO UPDATE
		SET autonomy_mode = EXCLUDED.autonomy_mode,
		    updated_at = EXCLUDED.updated_at`,
		tenantID, int64(userID), clientID, string(mode), at,
	)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// RevokeClient changes everything in one transaction: on an error the
// connection and its tokens stay as they were. When the oidc schema exists,
// its access token table must exist too.
func (s *PostgresConnectionStore) RevokeClient(ctx context.Context, tenantID uuid.UUID, userID uint, clientID string, at time.Time) error {
	const op serrors.Op = "mcp.services.PostgresConnectionStore.RevokeClient"
	return serrors.Wrap(op, composables.InTx(s.withDB(ctx), func(ctx context.Context) error {
		if err := oidcpersistence.NewTokenRepository().LockGrant(ctx, int(userID), clientID); err != nil {
			return err
		}
		if _, err := s.db(ctx).Exec(ctx, `
			INSERT INTO mcp.connections (tenant_id, user_id, client_id, client_name, revoked_before, updated_at)
			VALUES ($1, $2, $3, $3, $4, $4)
			ON CONFLICT (tenant_id, user_id, client_id) DO UPDATE
			SET revoked_before = EXCLUDED.revoked_before,
			    updated_at = EXCLUDED.updated_at`,
			tenantID, int64(userID), clientID, at,
		); err != nil {
			return err
		}
		var hasTokens bool
		if err := s.db(ctx).QueryRow(ctx, `SELECT to_regclass('oidc.refresh_tokens') IS NOT NULL`).Scan(&hasTokens); err != nil {
			return err
		}
		if !hasTokens {
			return nil
		}
		if _, err := s.db(ctx).Exec(ctx, `
			DELETE FROM oidc.refresh_tokens
			WHERE tenant_id = $1 AND user_id = $2 AND client_id = $3`,
			tenantID, int64(userID), clientID,
		); err != nil {
			return err
		}
		return oidcpersistence.NewAccessTokenRepository().RevokeByUserAndClient(ctx, int(userID), clientID)
	}))
}

func (s *PostgresConnectionStore) Touch(ctx context.Context, tenantID uuid.UUID, userID uint, clientID, clientName, ip, userAgent string, at time.Time) error {
	const op serrors.Op = "mcp.services.PostgresConnectionStore.Touch"
	name := strings.TrimSpace(clientName)
	if name == "" {
		name = clientID
	}
	_, err := s.db(ctx).Exec(ctx, `
		INSERT INTO mcp.connections (tenant_id, user_id, client_id, client_name, last_used_at, last_ip, user_agent, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $5)
		ON CONFLICT (tenant_id, user_id, client_id) DO UPDATE
		SET client_name = CASE WHEN $8 <> '' THEN $8 ELSE mcp.connections.client_name END,
		    last_used_at = EXCLUDED.last_used_at,
		    last_ip = CASE WHEN EXCLUDED.last_ip <> '' THEN EXCLUDED.last_ip ELSE mcp.connections.last_ip END,
		    user_agent = CASE WHEN EXCLUDED.user_agent <> '' THEN EXCLUDED.user_agent ELSE mcp.connections.user_agent END,
		    updated_at = EXCLUDED.updated_at`,
		tenantID, int64(userID), clientID, name, at, ip, userAgent, strings.TrimSpace(clientName),
	)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// MemoryConnectionStore is a thread-safe in-memory ConnectionStore for unit tests.
type MemoryConnectionStore struct {
	mu    sync.RWMutex
	items map[string]*ClientConnection
}

// NewMemoryConnectionStore constructs an in-memory ConnectionStore.
func NewMemoryConnectionStore() *MemoryConnectionStore {
	return &MemoryConnectionStore{
		items: make(map[string]*ClientConnection),
	}
}

func connKey(tenantID uuid.UUID, userID uint, clientID string) string {
	return tenantID.String() + "|" + strconv.FormatUint(uint64(userID), 10) + "|" + clientID
}

func cloneConnection(c ClientConnection) ClientConnection {
	cp := c
	cp.Scopes = slices.Clone(c.Scopes)
	if cp.Scopes == nil {
		cp.Scopes = []string{}
	}
	if c.ConnectedAt != nil {
		t := *c.ConnectedAt
		cp.ConnectedAt = &t
	}
	if c.ExpiresAt != nil {
		t := *c.ExpiresAt
		cp.ExpiresAt = &t
	}
	if c.LastUsedAt != nil {
		t := *c.LastUsedAt
		cp.LastUsedAt = &t
	}
	if c.RevokedBefore != nil {
		t := *c.RevokedBefore
		cp.RevokedBefore = &t
	}
	return cp
}

// Seed inserts or replaces a ClientConnection in memory (primarily for tests).
func (m *MemoryConnectionStore) Seed(conn ClientConnection) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if conn.AutonomyMode == "" {
		conn.AutonomyMode = changes.ModeAutoGuarded
	}
	if conn.Name == "" {
		conn.Name = conn.ClientID
	}
	cp := cloneConnection(conn)
	m.items[connKey(conn.TenantID, conn.UserID, conn.ClientID)] = &cp
}

func (m *MemoryConnectionStore) ListClients(_ context.Context, tenantID uuid.UUID, userID uint) ([]ClientConnection, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]ClientConnection, 0)
	for _, item := range m.items {
		if item.TenantID != tenantID || item.UserID != userID {
			continue
		}
		if item.RevokedBefore != nil {
			reconnected := (item.ConnectedAt != nil && item.ConnectedAt.After(*item.RevokedBefore)) ||
				(item.LastUsedAt != nil && item.LastUsedAt.After(*item.RevokedBefore))
			if !reconnected {
				continue
			}
		}
		out = append(out, cloneConnection(*item))
	}
	sort.Slice(out, func(i, j int) bool {
		ti := connActivityTime(out[i])
		tj := connActivityTime(out[j])
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return out[i].ClientID < out[j].ClientID
	})
	return out, nil
}

func connActivityTime(c ClientConnection) time.Time {
	if c.LastUsedAt != nil {
		return *c.LastUsedAt
	}
	if c.ConnectedAt != nil {
		return *c.ConnectedAt
	}
	return c.UpdatedAt
}

func (m *MemoryConnectionStore) Get(_ context.Context, tenantID uuid.UUID, userID uint, clientID string) (ClientConnection, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	item, ok := m.items[connKey(tenantID, userID, clientID)]
	if !ok {
		return ClientConnection{}, ErrConnectionNotFound
	}
	return cloneConnection(*item), nil
}

func (m *MemoryConnectionStore) UpdateAutonomyMode(_ context.Context, tenantID uuid.UUID, userID uint, clientID string, mode changes.ExecutionMode, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := connKey(tenantID, userID, clientID)
	item, ok := m.items[k]
	if !ok {
		item = &ClientConnection{
			TenantID: tenantID,
			UserID:   userID,
			ClientID: clientID,
			Name:     clientID,
			Scopes:   []string{},
		}
		m.items[k] = item
	}
	item.AutonomyMode = mode
	item.UpdatedAt = at.UTC()
	return nil
}

func (m *MemoryConnectionStore) RevokeClient(_ context.Context, tenantID uuid.UUID, userID uint, clientID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := connKey(tenantID, userID, clientID)
	item, ok := m.items[k]
	if !ok {
		item = &ClientConnection{
			TenantID:     tenantID,
			UserID:       userID,
			ClientID:     clientID,
			Name:         clientID,
			Scopes:       []string{},
			AutonomyMode: changes.ModeAutoGuarded,
		}
		m.items[k] = item
	}
	t := at.UTC()
	item.RevokedBefore = &t
	item.UpdatedAt = t
	return nil
}

func (m *MemoryConnectionStore) Touch(_ context.Context, tenantID uuid.UUID, userID uint, clientID, clientName, ip, userAgent string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := connKey(tenantID, userID, clientID)
	item, ok := m.items[k]
	if !ok {
		name := clientName
		if name == "" {
			name = clientID
		}
		item = &ClientConnection{
			TenantID:     tenantID,
			UserID:       userID,
			ClientID:     clientID,
			Name:         name,
			Scopes:       []string{},
			AutonomyMode: changes.ModeAutoGuarded,
		}
		m.items[k] = item
	}
	if clientName != "" {
		item.Name = clientName
	}
	t := at.UTC()
	item.LastUsedAt = &t
	if ip != "" {
		item.LastIP = ip
	}
	if userAgent != "" {
		item.UserAgent = userAgent
	}
	item.UpdatedAt = t
	return nil
}
