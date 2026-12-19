// Package persistence provides this package.
package persistence

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence/models"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"

	"github.com/go-faster/errors"
)

var (
	ErrSessionNotFound = errors.New("session not found")
)

const (
	selectSessionQuery = `SELECT token, user_id, expires_at, ip, user_agent, created_at, tenant_id, audience, status, is_restricted FROM sessions`
	countSessionQuery  = `SELECT COUNT(*) as count FROM sessions`
	insertSessionQuery = `
        INSERT INTO sessions (
            token,
            user_id,
            expires_at,
            ip,
            user_agent,
            created_at,
            tenant_id,
            audience,
            status,
            is_restricted
        )
        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	updateSessionQuery = `
        UPDATE sessions
        SET expires_at = $1,
            ip = $2,
            user_agent = $3,
            audience = $4,
            status = $5
        WHERE token = ANY($6) AND tenant_id = $7`
	updateSessionStatusQuery  = `UPDATE sessions SET status = $1 WHERE user_id = $2 AND tenant_id = $3`
	deleteUserSessionQuery    = `DELETE FROM sessions WHERE user_id = $1 AND tenant_id = $2`
	deleteSessionQuery        = `DELETE FROM sessions WHERE token = ANY($1) AND tenant_id = $2`
	deleteAllExceptTokenQuery = `DELETE FROM sessions WHERE user_id = $1 AND NOT (token = ANY($2)) AND tenant_id = $3`
	// Hashed rows resolve through the primary key; only a miss scans the
	// tenant's unhashed rows.
	selectHashedReferenceQuery = `SELECT token FROM sessions WHERE token = $1 AND tenant_id = $2`
	selectLegacyReferenceQuery = `SELECT token FROM sessions
        WHERE tenant_id = $2 AND token !~ '^[0-9a-f]{64}$' AND encode(sha256(convert_to(token, 'UTF8')), 'hex') = $1
        LIMIT 1`
)

// Rows written by releases before hashed storage (v0.68.1 and earlier) keep the
// client credential itself in sessions.token. During a rolling upgrade or a
// rollback both formats coexist, so credential lookups match either the hashed
// row or the legacy raw row, and reference lookups hash legacy rows in SQL.

// isStoredHash reports whether token has the shape of a stored SHA-256 digest.
func isStoredHash(token string) bool {
	if len(token) != 64 {
		return false
	}
	for i := 0; i < len(token); i++ {
		c := token[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// mayBeLegacyCredential reports whether rawToken may match a legacy unhashed row.
// A credential shaped like a stored digest or a management reference never does,
// so a leaked hash or reference cannot authenticate.
func mayBeLegacyCredential(rawToken string) bool {
	return !isStoredHash(rawToken) && !strings.HasPrefix(rawToken, "sha256:")
}

// credentialTokens lists the stored token values that may belong to rawToken:
// its hash, and the raw value itself when it can be a legacy credential.
func credentialTokens(rawToken string) []string {
	hash := session.HashToken(rawToken)
	if !mayBeLegacyCredential(rawToken) {
		return []string{hash}
	}
	return []string{hash, rawToken}
}

// credentialPredicate renders a condition on the token of table (its name or
// alias in the query) selecting the row stored for rawToken, appending its
// arguments to args. A legacy raw row is matched only when its tenant holds no
// hashed row for the same credential, so a credential lookup reads such a
// session from its hashed row.
func credentialPredicate(table, rawToken string, args []interface{}) (string, []interface{}) {
	args = append(args, session.HashToken(rawToken))
	hashPos := len(args)
	if !mayBeLegacyCredential(rawToken) {
		return fmt.Sprintf("%s.token = $%d", table, hashPos), args
	}
	args = append(args, rawToken)
	return fmt.Sprintf(
		"(%[1]s.token = $%[2]d OR (%[1]s.token = $%[3]d AND NOT EXISTS ("+
			"SELECT 1 FROM sessions hashed WHERE hashed.token = $%[2]d AND hashed.tenant_id IS NOT DISTINCT FROM %[1]s.tenant_id)))",
		table, hashPos, len(args),
	), args
}

// storedTokenForReference resolves a management reference to the token stored
// for it in the tenant: the hashed row, otherwise a legacy raw row whose
// SHA-256 matches the reference.
func (g *SessionRepository) storedTokenForReference(ctx context.Context, hash string, tenantID uuid.UUID) (string, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return "", err
	}
	var stored string
	err = tx.QueryRow(ctx, selectHashedReferenceQuery, hash, tenantID).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, selectLegacyReferenceQuery, hash, tenantID).Scan(&stored)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSessionNotFound
	}
	if err != nil {
		return "", err
	}
	return stored, nil
}

type SessionRepository struct {
	fieldMap        map[session.Field]string
	aliasedFieldMap map[session.Field]string // for queries that use "s" as sessions alias
}

func NewSessionRepository() session.Repository {
	return &SessionRepository{
		fieldMap: map[session.Field]string{
			session.ExpiresAt: "sessions.expires_at",
			session.CreatedAt: "sessions.created_at",
			session.UserID:    "sessions.user_id",
			session.Status:    "sessions.status",
		},
		aliasedFieldMap: map[session.Field]string{
			session.ExpiresAt: "s.expires_at",
			session.CreatedAt: "s.created_at",
			session.UserID:    "s.user_id",
			session.Status:    "s.status",
		},
	}
}

func (g *SessionRepository) GetPaginated(ctx context.Context, params *session.FindParams) ([]session.Session, error) {
	joinClause, where, args, err := g.findWhere(ctx, params)
	if err != nil {
		return nil, err
	}

	selectQuery := "SELECT s.token, s.user_id, s.expires_at, s.ip, s.user_agent, s.created_at, s.tenant_id, s.audience, s.status, s.is_restricted FROM sessions s"

	query := repo.Join(
		selectQuery,
		joinClause,
		repo.JoinWhere(where...),
		params.SortBy.ToSQL(g.aliasedFieldMap),
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)

	return g.querySessions(ctx, query, args...)
}

// findWhere renders the tenant scope, token, search and filters of params
// against the "s" alias, shared by GetPaginated and CountFound so the list and
// its total describe the same sessions.
func (g *SessionRepository) findWhere(ctx context.Context, params *session.FindParams) (string, []string, []interface{}, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return "", nil, nil, err
	}

	args := []interface{}{tenantID}
	where := []string{fmt.Sprintf("s.tenant_id = $%d", len(args))}

	if params.Token != "" {
		var predicate string
		predicate, args = credentialPredicate("s", params.Token, args)
		where = append(where, predicate)
	}

	// Add search filter with JOIN if search query provided
	var joinClause string
	if params.Search != "" {
		joinClause = "JOIN users u ON s.user_id = u.id"
		searchPattern := "%" + params.Search + "%"
		args = append(args, searchPattern)
		pos := len(args)
		where = append(where, fmt.Sprintf("(u.first_name ILIKE $%d OR u.last_name ILIKE $%d OR u.email ILIKE $%d)", pos, pos, pos))
	}

	for _, filter := range params.Filters {
		column, ok := g.aliasedFieldMap[filter.Column]
		if !ok {
			return "", nil, nil, errors.Errorf("unknown session filter field: %v", filter.Column)
		}
		where = append(where, filter.Filter.String(column, len(args)+1))
		args = append(args, filter.Filter.Value()...)
	}
	return joinClause, where, args, nil
}

func (g *SessionRepository) Count(ctx context.Context) (int64, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, err
	}

	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, err
	}

	var count int64
	if err := tx.QueryRow(ctx, countSessionQuery+" WHERE tenant_id = $1", tenantID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (g *SessionRepository) CountFiltered(ctx context.Context, search string) (int64, error) {
	return g.CountFound(ctx, &session.FindParams{Search: search})
}

func (g *SessionRepository) CountFound(ctx context.Context, params *session.FindParams) (int64, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, err
	}
	joinClause, where, args, err := g.findWhere(ctx, params)
	if err != nil {
		return 0, err
	}
	query := repo.Join("SELECT COUNT(*) FROM sessions s", joinClause, repo.JoinWhere(where...))
	var count int64
	if err := tx.QueryRow(ctx, query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (g *SessionRepository) GetAll(ctx context.Context) ([]session.Session, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, err
	}

	return g.querySessions(ctx, selectSessionQuery+" WHERE tenant_id = $1", tenantID)
}

func (g *SessionRepository) GetByToken(ctx context.Context, token string) (session.Session, error) {
	rawToken := token
	match, args := credentialPredicate("sessions", rawToken, nil)
	// First try with tenant from context
	tenantID, err := composables.UseTenantID(ctx)

	// If tenant is not in context (like during login), get the session regardless of tenant
	if err != nil {
		// Ensure we have a transaction context
		_, err := composables.UseTx(ctx)
		if err != nil {
			return nil, err
		}

		// Query without tenant filter during login
		sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match), args...)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get session by token")
		}
		if len(sessions) == 0 {
			return nil, ErrSessionNotFound
		}
		return session.WithToken(sessions[0], rawToken), nil
	}

	// Normal flow with tenant from context
	args = append(args, tenantID)
	sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, fmt.Sprintf("AND tenant_id = $%d", len(args))), args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get session by token")
	}
	if len(sessions) == 0 {
		return nil, ErrSessionNotFound
	}
	return session.WithToken(sessions[0], rawToken), nil
}

// GetByTokenAnyTenant intentionally bypasses tenant filtering for opaque browser-cookie resolution.
// Callers must re-scope subsequent tenant access with the returned session's TenantID.
// Use GetByToken for ordinary tenant-scoped lookups.
func (g *SessionRepository) GetByTokenAnyTenant(ctx context.Context, token string) (session.Session, error) {
	rawToken := token
	match, args := credentialPredicate("sessions", rawToken, nil)
	sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match), args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get browser session by token")
	}
	if len(sessions) == 0 {
		return nil, ErrSessionNotFound
	}
	return session.WithToken(sessions[0], rawToken), nil
}

func (g *SessionRepository) GetByTokenAndAudience(ctx context.Context, token string, audience session.SessionAudience) (session.Session, error) {
	rawToken := token
	match, args := credentialPredicate("sessions", rawToken, nil)
	args = append(args, audience)
	audienceClause := fmt.Sprintf("AND audience = $%d", len(args))
	// First try with tenant from context
	tenantID, err := composables.UseTenantID(ctx)

	// If tenant is not in context (like during login), get the session regardless of tenant
	if err != nil {
		// Ensure we have a transaction context
		_, err := composables.UseTx(ctx)
		if err != nil {
			return nil, err
		}

		// Query without tenant filter during login
		sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, audienceClause), args...)
		if err != nil {
			return nil, errors.Wrap(err, "failed to get session by token and audience")
		}
		if len(sessions) == 0 {
			return nil, ErrSessionNotFound
		}
		return session.WithToken(sessions[0], rawToken), nil
	}

	// Normal flow with tenant from context
	args = append(args, tenantID)
	sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, audienceClause, fmt.Sprintf("AND tenant_id = $%d", len(args))), args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get session by token and audience")
	}
	if len(sessions) == 0 {
		return nil, ErrSessionNotFound
	}
	return session.WithToken(sessions[0], rawToken), nil
}

// GetByReference is for management operations, never authentication.
func (g *SessionRepository) GetByReference(ctx context.Context, reference string) (session.Session, error) {
	const op serrors.Op = "SessionRepository.GetByReference"
	hash, err := session.ReferenceHash(reference)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	stored, err := g.storedTokenForReference(ctx, hash, tenantID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	sessions, err := g.querySessions(ctx, selectSessionQuery+" WHERE token = $1 AND tenant_id = $2", stored, tenantID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if len(sessions) == 0 {
		return nil, ErrSessionNotFound
	}
	return sessions[0], nil
}

func (g *SessionRepository) Create(ctx context.Context, data session.Session) error {
	if !data.HasCredential() {
		return session.ErrCredentialUnavailable
	}
	dbSession := ToDBSession(data)
	dbSession.Token = session.HashToken(data.Token())

	// First try to get tenant from context
	tenantID, err := composables.UseTenantID(ctx)
	if err == nil {
		dbSession.TenantID = tenantID.String()
	}
	// If tenant is not in context but session has TenantID set (from session.CreateDTO), use that
	return g.execQuery(
		ctx,
		insertSessionQuery,
		dbSession.Token,
		dbSession.UserID,
		dbSession.ExpiresAt,
		dbSession.IP,
		dbSession.UserAgent,
		dbSession.CreatedAt,
		dbSession.TenantID,
		dbSession.Audience,
		dbSession.Status,
		dbSession.Restricted,
	)
}

func (g *SessionRepository) Update(ctx context.Context, data session.Session) error {
	if !data.HasCredential() {
		return session.ErrCredentialUnavailable
	}
	return g.update(ctx, data, credentialTokens(data.Token()))
}

func (g *SessionRepository) UpdateByReference(ctx context.Context, reference string, data session.Session) error {
	hash, err := session.ReferenceHash(reference)
	if err != nil {
		return err
	}
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return err
	}
	stored, err := g.storedTokenForReference(ctx, hash, tenantID)
	if errors.Is(err, ErrSessionNotFound) {
		// Updating a missing session changes nothing, as for a credential.
		return nil
	}
	if err != nil {
		return err
	}
	return g.update(ctx, data, []string{stored})
}

// update writes data to the rows holding any of the stored tokens.
func (g *SessionRepository) update(ctx context.Context, data session.Session, tokens []string) error {
	dbSession := ToDBSession(data)

	// First try to get tenant from context
	tenantID, err := composables.UseTenantID(ctx)
	if err == nil {
		dbSession.TenantID = tenantID.String()
	} else if dbSession.TenantID == uuid.Nil.String() {
		// If tenant is not in context and session has no TenantID, get the current session's tenant ID
		existingSession, err := g.GetByToken(ctx, data.Token())
		if err != nil {
			return err
		}
		dbSession.TenantID = existingSession.TenantID().String()
	}
	return g.execQuery(
		ctx,
		updateSessionQuery,
		dbSession.ExpiresAt,
		dbSession.IP,
		dbSession.UserAgent,
		dbSession.Audience,
		dbSession.Status,
		tokens,
		dbSession.TenantID,
	)
}

func (g *SessionRepository) Delete(ctx context.Context, token string) error {
	sess, err := g.GetByToken(ctx, token)
	if err != nil {
		return err
	}
	// Revoke every stored format of the credential, so no replica still reading
	// the legacy row keeps the session alive.
	return g.execQuery(ctx, deleteSessionQuery, credentialTokens(token), sess.TenantID())
}

func (g *SessionRepository) DeleteByReference(ctx context.Context, reference string) error {
	hash, err := session.ReferenceHash(reference)
	if err != nil {
		return err
	}
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return err
	}
	stored, err := g.storedTokenForReference(ctx, hash, tenantID)
	if err != nil {
		return err
	}
	return g.execQuery(ctx, deleteSessionQuery, []string{stored}, tenantID)
}

func (g *SessionRepository) UpdateStatus(ctx context.Context, id uint, status session.SessionStatus) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get tenant from context")
	}

	return g.execQuery(ctx, updateSessionStatusQuery, string(status), id, tenantID.String())
}

func (g *SessionRepository) DeleteByUserID(ctx context.Context, userID uint) ([]session.Session, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, err
	}
	sql := repo.Join(
		selectSessionQuery,
		repo.JoinWhere("sessions.user_id = $1", "sessions.tenant_id = $2"),
	)
	sessions, err := g.querySessions(
		ctx,
		sql,
		userID,
		tenantID,
	)
	if err != nil {
		return nil, err
	}
	if len(sessions) == 0 {
		return nil, nil
	}
	err = g.execQuery(ctx, deleteUserSessionQuery, userID, tenantID)
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

func (g *SessionRepository) GetByUserID(ctx context.Context, userID uint) ([]session.Session, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, err
	}

	query := repo.Join(
		selectSessionQuery,
		repo.JoinWhere("user_id = $1", "tenant_id = $2"),
	)

	return g.querySessions(ctx, query, userID, tenantID)
}

func (g *SessionRepository) DeleteAllExceptToken(ctx context.Context, userID uint, exceptToken string) (int, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, err
	}

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, err
	}

	result, err := tx.Exec(ctx, deleteAllExceptTokenQuery, userID, credentialTokens(exceptToken), tenantID)
	if err != nil {
		return 0, err
	}

	return int(result.RowsAffected()), nil
}

func (g *SessionRepository) querySessions(ctx context.Context, query string, args ...interface{}) ([]session.Session, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var sessions []session.Session
	for rows.Next() {
		var sessionRow models.Session
		if err := rows.Scan(
			&sessionRow.Token,
			&sessionRow.UserID,
			&sessionRow.ExpiresAt,
			&sessionRow.IP,
			&sessionRow.UserAgent,
			&sessionRow.CreatedAt,
			&sessionRow.TenantID,
			&sessionRow.Audience,
			&sessionRow.Status,
			&sessionRow.Restricted,
		); err != nil {
			return nil, err
		}
		sessions = append(sessions, ToDomainSession(&sessionRow))
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return sessions, nil
}

func (g *SessionRepository) execQuery(ctx context.Context, query string, args ...interface{}) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, query, args...)
	return err
}
