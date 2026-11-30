package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/changes"
	"github.com/iota-uz/iota-sdk/pkg/mcp/rbacauth"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	TokenClassPersonal   = "personal"
	TokenClassContractor = "contractor"

	TokenPrefixPersonal   = "iota_"
	TokenPrefixContractor = "iotac_"

	tokenSecretBytes   = 32
	tokenVisibleLength = 12
	maxTokenNameRunes  = 80
)

var (
	// ErrInvalidToken indicates an unknown, malformed, expired, or revoked personal/contractor token.
	ErrInvalidToken = serrors.New(serrors.Unauthenticated, "invalid MCP token")
	// ErrTokenNotFound indicates no matching active token exists for the tenant and user.
	ErrTokenNotFound = serrors.New(serrors.NotFound, "token not found")
)

// RequestMeta carries optional caller IP and User-Agent metadata into VerifyToken.
type RequestMeta struct {
	IP        string
	UserAgent string
}

type requestMetaKey struct{}

// WithRequestMeta attaches IP and User-Agent metadata to ctx for last-used tracking.
func WithRequestMeta(ctx context.Context, ip, userAgent string) context.Context {
	return context.WithValue(ctx, requestMetaKey{}, RequestMeta{
		IP:        strings.TrimSpace(ip),
		UserAgent: strings.TrimSpace(userAgent),
	})
}

func requestMetaFrom(ctx context.Context) RequestMeta {
	m, _ := ctx.Value(requestMetaKey{}).(RequestMeta)
	return m
}

// TokenRecord maps one row of mcp.tokens.
type TokenRecord struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	UserID       uint
	Name         string
	Prefix       string
	TokenHash    string
	TokenClass   string
	Scopes       []string
	AutonomyMode changes.ExecutionMode
	LastUsedAt   *time.Time
	LastIP       string
	UserAgent    string
	ExpiresAt    *time.Time
	RevokedAt    *time.Time
	CreatedAt    time.Time
}

// CreateTokenInput configures a newly minted personal or contractor token.
type CreateTokenInput struct {
	Name          string
	TokenClass    string
	Scopes        []string
	AutonomyMode  changes.ExecutionMode
	ExpiresInDays *int
	ExpiresAt     *time.Time
}

// CreatedToken returns the secret once alongside the persisted TokenRecord.
type CreatedToken struct {
	Token  string
	Record TokenRecord
}

// TokenStore persists scoped MCP tokens in mcp.tokens.
type TokenStore interface {
	Create(ctx context.Context, rec TokenRecord) error
	ListByUser(ctx context.Context, tenantID uuid.UUID, userID uint) ([]TokenRecord, error)
	FindByHash(ctx context.Context, tokenHash string) (TokenRecord, error)
	Revoke(ctx context.Context, tenantID uuid.UUID, userID uint, id uuid.UUID, at time.Time) error
	Touch(ctx context.Context, id uuid.UUID, at time.Time, ip, userAgent string) error
}

// TokenServiceOption configures TokenService.
type TokenServiceOption func(*TokenService)

// WithTokenClock overrides the clock used by TokenService (for deterministic tests).
func WithTokenClock(fn func() time.Time) TokenServiceOption {
	return func(s *TokenService) {
		if fn != nil {
			s.now = fn
		}
	}
}

// TokenService manages personal and contractor MCP bearer tokens.
// It satisfies mcpgateway.PersonalTokenVerifier structurally via VerifyPersonalToken,
// and VerifyToken matches mcpgateway.PersonalTokenVerifierFunc directly.
type TokenService struct {
	store    TokenStore
	loadUser rbacauth.UserLoader
	now      func() time.Time
}

// NewTokenService builds a TokenService backed by store and a live user loader.
func NewTokenService(store TokenStore, loadUser rbacauth.UserLoader, opts ...TokenServiceOption) *TokenService {
	if store == nil {
		store = NewMemoryTokenStore()
	}
	s := &TokenService{
		store:    store,
		loadUser: loadUser,
		now:      func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// HashToken computes the domain-separated SHA-256 hex digest stored in mcp.tokens.token_hash.
func HashToken(class, raw string) string {
	sum := sha256.Sum256([]byte("iota-mcp-token:" + class + ":" + raw))
	return hex.EncodeToString(sum[:])
}

// TokenClassFromRaw infers the token class from a raw bearer token prefix.
func TokenClassFromRaw(raw string) (string, bool) {
	switch {
	case strings.HasPrefix(raw, TokenPrefixContractor):
		return TokenClassContractor, true
	case strings.HasPrefix(raw, TokenPrefixPersonal):
		return TokenClassPersonal, true
	default:
		return "", false
	}
}

// Create mints a new token, persists only its domain-separated hash, and returns the secret once.
func (s *TokenService) Create(ctx context.Context, tenantID uuid.UUID, userID uint, in CreateTokenInput) (CreatedToken, error) {
	const op serrors.Op = "mcp.services.TokenService.Create"
	if tenantID == uuid.Nil || userID == 0 {
		return CreatedToken{}, serrors.New(serrors.Invalid, "tenant_id and user_id are required").WithOp(op)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CreatedToken{}, serrors.New(serrors.Invalid, "token name is required").WithOp(op)
	}
	if utf8.RuneCountInString(name) > maxTokenNameRunes {
		return CreatedToken{}, serrors.New(serrors.Invalid, "token name is too long").WithOp(op)
	}

	scopes := normalizeScopes(in.Scopes)
	if len(scopes) == 0 {
		return CreatedToken{}, serrors.New(serrors.Invalid, "at least one scope is required").WithOp(op)
	}

	class := strings.TrimSpace(in.TokenClass)
	if class == "" {
		class = TokenClassPersonal
	}
	var prefix string
	switch class {
	case TokenClassPersonal:
		prefix = TokenPrefixPersonal
	case TokenClassContractor:
		prefix = TokenPrefixContractor
	default:
		return CreatedToken{}, serrors.New(serrors.Invalid, "token_class must be personal or contractor").WithOp(op)
	}

	mode := in.AutonomyMode
	if mode == "" {
		mode = changes.ModeAutoGuarded
	}
	if !mode.Valid() {
		return CreatedToken{}, serrors.New(serrors.Invalid, "invalid autonomy_mode").WithOp(op)
	}

	now := s.now().UTC()
	var expiresAt *time.Time
	if in.ExpiresAt != nil {
		exp := in.ExpiresAt.UTC()
		if !exp.After(now) {
			return CreatedToken{}, serrors.New(serrors.Invalid, "expires_at must be in the future").WithOp(op)
		}
		expiresAt = &exp
	} else if in.ExpiresInDays != nil {
		if *in.ExpiresInDays <= 0 {
			return CreatedToken{}, serrors.New(serrors.Invalid, "expires_in_days must be positive").WithOp(op)
		}
		exp := now.Add(time.Duration(*in.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &exp
	}

	buf := make([]byte, tokenSecretBytes)
	if _, err := rand.Read(buf); err != nil {
		return CreatedToken{}, serrors.Wrap(op, err)
	}
	raw := prefix + base64.RawURLEncoding.EncodeToString(buf)
	visiblePrefix := raw
	if len(visiblePrefix) > tokenVisibleLength {
		visiblePrefix = visiblePrefix[:tokenVisibleLength]
	}

	rec := TokenRecord{
		ID:           uuid.New(),
		TenantID:     tenantID,
		UserID:       userID,
		Name:         name,
		Prefix:       visiblePrefix,
		TokenHash:    HashToken(class, raw),
		TokenClass:   class,
		Scopes:       scopes,
		AutonomyMode: mode,
		ExpiresAt:    expiresAt,
		CreatedAt:    now,
	}
	if err := s.store.Create(ctx, rec); err != nil {
		return CreatedToken{}, serrors.Wrap(op, err)
	}
	rec.TokenHash = ""
	return CreatedToken{Token: raw, Record: rec}, nil
}

// List returns active (non-revoked) tokens owned by userID in tenantID.
func (s *TokenService) List(ctx context.Context, tenantID uuid.UUID, userID uint) ([]TokenRecord, error) {
	const op serrors.Op = "mcp.services.TokenService.List"
	if tenantID == uuid.Nil || userID == 0 {
		return nil, serrors.New(serrors.Invalid, "tenant_id and user_id are required").WithOp(op)
	}
	records, err := s.store.ListByUser(ctx, tenantID, userID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	for i := range records {
		records[i].TokenHash = ""
	}
	return records, nil
}

// Revoke marks the user's token revoked immediately.
func (s *TokenService) Revoke(ctx context.Context, tenantID uuid.UUID, userID uint, id uuid.UUID) error {
	const op serrors.Op = "mcp.services.TokenService.Revoke"
	if tenantID == uuid.Nil || userID == 0 || id == uuid.Nil {
		return serrors.New(serrors.Invalid, "tenant_id, user_id, and token id are required").WithOp(op)
	}
	if err := s.store.Revoke(ctx, tenantID, userID, id, s.now().UTC()); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

// VerifyToken validates a raw personal or contractor token, checks live user state via
// rbacauth.UserLoader, updates last-used metadata, and returns an authenticated mcp.Principal.
// Its signature matches mcpgateway.PersonalTokenVerifierFunc directly.
func (s *TokenService) VerifyToken(ctx context.Context, raw string) (mcp.Principal, time.Time, error) {
	class, ok := TokenClassFromRaw(raw)
	if !ok {
		return mcp.Principal{}, time.Time{}, ErrInvalidToken
	}
	hash := HashToken(class, raw)
	rec, err := s.store.FindByHash(ctx, hash)
	if err != nil {
		return mcp.Principal{}, time.Time{}, ErrInvalidToken
	}
	if rec.RevokedAt != nil {
		return mcp.Principal{}, time.Time{}, ErrInvalidToken
	}
	now := s.now().UTC()
	var exp time.Time
	if rec.ExpiresAt != nil {
		if !now.Before(*rec.ExpiresAt) {
			return mcp.Principal{}, time.Time{}, ErrInvalidToken
		}
		exp = *rec.ExpiresAt
	}
	if s.loadUser == nil {
		return mcp.Principal{}, time.Time{}, ErrInvalidToken
	}
	userCtx := composables.WithTenantID(ctx, rec.TenantID)
	u, err := s.loadUser(userCtx, rec.TenantID, rec.UserID)
	if err != nil || u == nil || u.TenantID() != rec.TenantID || u.IsBlocked() {
		return mcp.Principal{}, time.Time{}, ErrInvalidToken
	}

	meta := requestMetaFrom(ctx)
	_ = s.store.Touch(ctx, rec.ID, now, meta.IP, meta.UserAgent)

	p := mcp.Principal{
		TenantID: rec.TenantID,
		UserID:   rec.UserID,
		ClientID: "token:" + rec.ID.String(),
		Scopes:   mcp.GrantedScopes(rec.Scopes...),
		Locale:   string(u.UILanguage()),
		TokenID:  rec.ID.String(),
		Channel:  "mcp",
	}
	return p, exp, nil
}

// VerifyPersonalToken implements mcpgateway.PersonalTokenVerifier.
func (s *TokenService) VerifyPersonalToken(ctx context.Context, raw string) (mcp.Principal, time.Time, error) {
	return s.VerifyToken(ctx, raw)
}

func normalizeScopes(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// PostgresTokenStore stores tokens in mcp.tokens via pgxpool.Pool.
type PostgresTokenStore struct {
	pool *pgxpool.Pool
}

// NewPostgresTokenStore constructs a Postgres-backed TokenStore.
func NewPostgresTokenStore(pool *pgxpool.Pool) *PostgresTokenStore {
	return &PostgresTokenStore{pool: pool}
}

func (s *PostgresTokenStore) db(ctx context.Context) repo.Tx {
	if tx, err := composables.UseTx(ctx); err == nil {
		return tx
	}
	return s.pool
}

func (s *PostgresTokenStore) Create(ctx context.Context, rec TokenRecord) error {
	const op serrors.Op = "mcp.services.PostgresTokenStore.Create"
	_, err := s.db(ctx).Exec(ctx, `
		INSERT INTO mcp.tokens (
			id, tenant_id, user_id, name, prefix, token_hash, token_class,
			scopes, autonomy_mode, expires_at, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		rec.ID, rec.TenantID, int64(rec.UserID), rec.Name, rec.Prefix, rec.TokenHash, rec.TokenClass,
		rec.Scopes, string(rec.AutonomyMode), rec.ExpiresAt, rec.CreatedAt,
	)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func (s *PostgresTokenStore) ListByUser(ctx context.Context, tenantID uuid.UUID, userID uint) ([]TokenRecord, error) {
	const op serrors.Op = "mcp.services.PostgresTokenStore.ListByUser"
	rows, err := s.db(ctx).Query(ctx, `
		SELECT id, tenant_id, user_id, name, prefix, token_hash, token_class,
		       scopes, autonomy_mode, last_used_at, last_ip, user_agent,
		       expires_at, revoked_at, created_at
		FROM mcp.tokens
		WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NULL
		ORDER BY created_at DESC`,
		tenantID, int64(userID),
	)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()

	var out []TokenRecord
	for rows.Next() {
		rec, err := scanTokenRecord(rows)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if out == nil {
		out = []TokenRecord{}
	}
	return out, nil
}

func (s *PostgresTokenStore) FindByHash(ctx context.Context, tokenHash string) (TokenRecord, error) {
	const op serrors.Op = "mcp.services.PostgresTokenStore.FindByHash"
	row := s.db(ctx).QueryRow(ctx, `
		SELECT id, tenant_id, user_id, name, prefix, token_hash, token_class,
		       scopes, autonomy_mode, last_used_at, last_ip, user_agent,
		       expires_at, revoked_at, created_at
		FROM mcp.tokens
		WHERE token_hash = $1`,
		tokenHash,
	)
	rec, err := scanTokenRecord(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return TokenRecord{}, ErrTokenNotFound
	}
	if err != nil {
		return TokenRecord{}, serrors.Wrap(op, err)
	}
	return rec, nil
}

func (s *PostgresTokenStore) Revoke(ctx context.Context, tenantID uuid.UUID, userID uint, id uuid.UUID, at time.Time) error {
	const op serrors.Op = "mcp.services.PostgresTokenStore.Revoke"
	tag, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.tokens
		SET revoked_at = $4
		WHERE id = $1 AND tenant_id = $2 AND user_id = $3 AND revoked_at IS NULL`,
		id, tenantID, int64(userID), at,
	)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrTokenNotFound
	}
	return nil
}

func (s *PostgresTokenStore) Touch(ctx context.Context, id uuid.UUID, at time.Time, ip, userAgent string) error {
	const op serrors.Op = "mcp.services.PostgresTokenStore.Touch"
	_, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.tokens
		SET last_used_at = $2,
		    last_ip = CASE WHEN $3 <> '' THEN $3 ELSE last_ip END,
		    user_agent = CASE WHEN $4 <> '' THEN $4 ELSE user_agent END
		WHERE id = $1`,
		id, at, ip, userAgent,
	)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func scanTokenRecord(row pgx.Row) (TokenRecord, error) {
	var rec TokenRecord
	var userID int64
	var mode string
	err := row.Scan(
		&rec.ID, &rec.TenantID, &userID, &rec.Name, &rec.Prefix, &rec.TokenHash, &rec.TokenClass,
		&rec.Scopes, &mode, &rec.LastUsedAt, &rec.LastIP, &rec.UserAgent,
		&rec.ExpiresAt, &rec.RevokedAt, &rec.CreatedAt,
	)
	if err != nil {
		return TokenRecord{}, err
	}
	if userID > 0 {
		rec.UserID = uint(userID)
	}
	rec.AutonomyMode = changes.ExecutionMode(mode)
	if rec.Scopes == nil {
		rec.Scopes = []string{}
	}
	return rec, nil
}

// MemoryTokenStore is a thread-safe in-memory TokenStore for unit tests.
type MemoryTokenStore struct {
	mu     sync.RWMutex
	byID   map[uuid.UUID]*TokenRecord
	byHash map[string]uuid.UUID
}

// NewMemoryTokenStore constructs an in-memory TokenStore.
func NewMemoryTokenStore() *MemoryTokenStore {
	return &MemoryTokenStore{
		byID:   make(map[uuid.UUID]*TokenRecord),
		byHash: make(map[string]uuid.UUID),
	}
}

func cloneTokenRecord(r TokenRecord) TokenRecord {
	cp := r
	cp.Scopes = slices.Clone(r.Scopes)
	if r.LastUsedAt != nil {
		t := *r.LastUsedAt
		cp.LastUsedAt = &t
	}
	if r.ExpiresAt != nil {
		t := *r.ExpiresAt
		cp.ExpiresAt = &t
	}
	if r.RevokedAt != nil {
		t := *r.RevokedAt
		cp.RevokedAt = &t
	}
	return cp
}

func (m *MemoryTokenStore) Create(_ context.Context, rec TokenRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, dup := m.byHash[rec.TokenHash]; dup {
		return serrors.New(serrors.AlreadyExists, "duplicate token hash")
	}
	cp := cloneTokenRecord(rec)
	m.byID[rec.ID] = &cp
	m.byHash[rec.TokenHash] = rec.ID
	return nil
}

func (m *MemoryTokenStore) ListByUser(_ context.Context, tenantID uuid.UUID, userID uint) ([]TokenRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TokenRecord, 0)
	for _, rec := range m.byID {
		if rec.TenantID == tenantID && rec.UserID == userID && rec.RevokedAt == nil {
			out = append(out, cloneTokenRecord(*rec))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	return out, nil
}

func (m *MemoryTokenStore) FindByHash(_ context.Context, tokenHash string) (TokenRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	id, ok := m.byHash[tokenHash]
	if !ok {
		return TokenRecord{}, ErrTokenNotFound
	}
	return cloneTokenRecord(*m.byID[id]), nil
}

func (m *MemoryTokenStore) Revoke(_ context.Context, tenantID uuid.UUID, userID uint, id uuid.UUID, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.byID[id]
	if !ok || rec.TenantID != tenantID || rec.UserID != userID || rec.RevokedAt != nil {
		return ErrTokenNotFound
	}
	t := at.UTC()
	rec.RevokedAt = &t
	return nil
}

func (m *MemoryTokenStore) Touch(_ context.Context, id uuid.UUID, at time.Time, ip, userAgent string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.byID[id]
	if !ok {
		return ErrTokenNotFound
	}
	t := at.UTC()
	rec.LastUsedAt = &t
	if ip != "" {
		rec.LastIP = ip
	}
	if userAgent != "" {
		rec.UserAgent = userAgent
	}
	return nil
}
