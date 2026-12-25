// Package persistence provides this package.
package persistence

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence/models"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"

	"github.com/go-faster/errors"
)

var (
	ErrSessionNotFound = errors.New("session not found")
	sessionTokenDigest = "CASE WHEN s.token ~ '^[0-9a-f]{64}$' THEN s.token ELSE " + legacyTokenHash("s.token") + " END"
)

const (
	selectSessionQuery = `SELECT token, user_id, expires_at, ip, user_agent, created_at, tenant_id, audience, status, is_restricted, COALESCE(last_activity_at, created_at) FROM sessions`
	sessionActivity    = "COALESCE(s.last_activity_at, s.created_at)"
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
        WHERE tenant_id = $7
          AND (status <> 'pending_2fa' OR $5 <> 'active' OR expires_at > clock_timestamp())
          AND `
	updateSessionStatusQuery  = `UPDATE sessions SET status = $1 WHERE user_id = $2 AND tenant_id = $3`
	deleteUserSessionQuery    = `DELETE FROM sessions WHERE user_id = $1 AND tenant_id = $2`
	deleteSessionQuery        = `DELETE FROM sessions WHERE token = ANY($1) AND tenant_id = $2`
	deleteAllExceptTokenQuery = `DELETE FROM sessions WHERE user_id = $1 AND NOT (token = ANY($2)) AND tenant_id = $3 RETURNING token`
)

// Rows written by releases before hashed storage (v0.68.1 and earlier) keep the
// client credential itself in sessions.token. With WithLegacyTokens, the
// repository serves such rows next to hashed ones for the length of a rolling
// upgrade: credential operations match either row, reference operations hash
// legacy rows in SQL, and lists show a session once, from its hashed row.

// legacyTokenHash is the SQL hash of a legacy raw token in column.
func legacyTokenHash(column string) string {
	return fmt.Sprintf("encode(sha256(convert_to(%s, 'UTF8')), 'hex')", column)
}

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

// SessionRepositoryOption configures a SessionRepository.
type SessionRepositoryOption func(*SessionRepository)

// WithLegacyTokens makes the repository also serve unhashed session rows written
// by v0.68.1 and earlier, for hosts that run old and new instances side by side
// during a rolling upgrade. Credential operations then send the raw credential to
// PostgreSQL next to its hash, so enable it only for that window.
func WithLegacyTokens(enabled bool) SessionRepositoryOption {
	return func(r *SessionRepository) { r.legacyTokens = enabled }
}

// mayBeLegacyCredential reports whether rawToken may match a legacy unhashed row.
// A credential shaped like a stored digest or a management reference never does,
// so a leaked hash or reference cannot authenticate; neither does one PostgreSQL
// cannot store as text.
func (g *SessionRepository) mayBeLegacyCredential(rawToken string) bool {
	return g.legacyTokens &&
		!isStoredHash(rawToken) &&
		!strings.HasPrefix(rawToken, "sha256:") &&
		utf8.ValidString(rawToken) &&
		!strings.ContainsRune(rawToken, 0)
}

// credentialTokens lists the stored token values that may belong to rawToken:
// its hash, and the raw value itself when it can be a legacy credential.
func (g *SessionRepository) credentialTokens(rawToken string) []string {
	hash := session.HashToken(rawToken)
	if !g.mayBeLegacyCredential(rawToken) {
		return []string{hash}
	}
	return []string{hash, rawToken}
}

// credentialPredicate renders a condition on the token of table (its name or
// alias in the query) selecting the row stored for rawToken, appending its
// arguments to args, and an ORDER BY that puts a hashed row first. A legacy raw
// row is matched only when its tenant holds no hashed row for the credential.
func (g *SessionRepository) credentialPredicate(table, rawToken string, args []interface{}) (string, string, []interface{}) {
	args = append(args, session.HashToken(rawToken))
	hashPos := len(args)
	if !g.mayBeLegacyCredential(rawToken) {
		return fmt.Sprintf("%s.token = $%d", table, hashPos), "", args
	}
	args = append(args, rawToken)
	predicate := fmt.Sprintf(
		"(%[1]s.token = $%[2]d OR (%[1]s.token = $%[3]d AND NOT EXISTS ("+
			"SELECT 1 FROM sessions hashed WHERE hashed.token = $%[2]d AND hashed.tenant_id IS NOT DISTINCT FROM %[1]s.tenant_id)))",
		table, hashPos, len(args),
	)
	return predicate, fmt.Sprintf("ORDER BY %s.token = $%d DESC", table, hashPos), args
}

// referencePredicate renders a condition on the token of table matching the
// reference hash at argument position pos: the hashed row and, with legacy
// tokens, every unhashed row whose SHA-256 matches and whose tenant holds no
// hashed row of another user for it, so one authorization never reaches another
// user's session. It is one condition, so a mutation still finds a session whose
// token a contract step rewrites meanwhile.
func (g *SessionRepository) referencePredicate(table string, pos int) string {
	column := table + ".token"
	if !g.legacyTokens {
		return fmt.Sprintf("%s = $%d", column, pos)
	}
	return fmt.Sprintf(
		"(%[1]s = $%[2]d OR (%[1]s !~ '^[0-9a-f]{64}$' AND %[3]s = $%[2]d AND NOT EXISTS ("+
			"SELECT 1 FROM sessions hashed WHERE hashed.token = $%[2]d AND hashed.tenant_id IS NOT DISTINCT FROM %[4]s.tenant_id AND hashed.user_id <> %[4]s.user_id)))",
		column, pos, legacyTokenHash(column), table,
	)
}

// storedReference returns the reference hash of a stored token, hashed or legacy.
func storedReference(token string) string {
	if isStoredHash(token) {
		return token
	}
	return session.HashToken(token)
}

// listedPredicate hides, with legacy tokens, an unhashed row of table whose
// tenant also holds its hashed row, so lists and counts hold each session once.
func (g *SessionRepository) listedPredicate(table string) []string {
	if !g.legacyTokens {
		return nil
	}
	return []string{fmt.Sprintf(
		"NOT (%[1]s.token !~ '^[0-9a-f]{64}$' AND EXISTS ("+
			"SELECT 1 FROM sessions hashed WHERE hashed.token = %[2]s AND hashed.tenant_id IS NOT DISTINCT FROM %[1]s.tenant_id))",
		table, legacyTokenHash(table+".token"),
	)}
}

type SessionRepository struct {
	fieldMap        map[session.Field]string
	aliasedFieldMap map[session.Field]string // for queries that use "s" as sessions alias
	legacyTokens    bool
}

func NewSessionRepository(opts ...SessionRepositoryOption) session.Repository {
	r := &SessionRepository{
		fieldMap: map[session.Field]string{
			session.ExpiresAt: "sessions.expires_at",
			session.CreatedAt: "sessions.created_at",
			session.UserID:    "sessions.user_id",
			session.Status:    "sessions.status",
		},
		aliasedFieldMap: map[session.Field]string{
			session.ExpiresAt:    "s.expires_at",
			session.CreatedAt:    "s.created_at",
			session.UserID:       "s.user_id",
			session.Status:       "s.status",
			session.LastActivity: sessionActivity,
			session.TokenDigest:  sessionTokenDigest,
		},
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

func (g *SessionRepository) GetPaginated(ctx context.Context, params *session.FindParams) ([]session.Session, error) {
	joinClause, where, args, err := g.findWhere(ctx, params)
	if err != nil {
		return nil, err
	}

	selectQuery := "SELECT s.token, s.user_id, s.expires_at, s.ip, s.user_agent, s.created_at, s.tenant_id, s.audience, s.status, s.is_restricted, " + sessionActivity + " FROM sessions s"
	query := repo.Join(
		selectQuery,
		joinClause,
		repo.JoinWhere(where...),
		params.SortBy.ToSQL(g.aliasedFieldMap),
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)

	return g.querySessions(ctx, query, args...)
}

func (g *SessionRepository) GetActivityPage(ctx context.Context, params *session.FindParams, expectedPrefix string) (session.ActivityPage, error) {
	var result session.ActivityPage
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return result, err
	}
	filter := *params
	filter.BeforeActivity = nil
	join, where, args, err := g.findWhere(ctx, &filter)
	if err != nil {
		return result, err
	}

	pageWhere := ""
	previous := "''"
	if cursor := params.BeforeActivity; cursor != nil {
		at, digest := fmt.Sprintf("$%d", len(args)+1), fmt.Sprintf("$%d", len(args)+2)
		args = append(args, cursor.At, cursor.Digest)
		pageWhere = fmt.Sprintf(`WHERE ("LastActivityAt", digest) < (%s, %s)`, at, digest)
		previous = activityPrefixSQL(at, digest)
	}

	// The page and both prefix fingerprints share one statement snapshot, including inside a caller's transaction.
	query := fmt.Sprintf(`
		WITH eligible AS NOT MATERIALIZED (
			SELECT s.token AS "Token", s.user_id AS "UserID", s.expires_at AS "ExpiresAt",
			       s.ip AS "IP", s.user_agent AS "UserAgent", s.created_at AS "CreatedAt",
			       s.tenant_id AS "TenantID", s.audience AS "Audience", s.status AS "Status",
			       s.is_restricted AS "Restricted", %s AS "LastActivityAt", %s AS digest
			  FROM sessions s %s %s
		), page AS (
			SELECT * FROM eligible %s ORDER BY "LastActivityAt" DESC, digest DESC %s
		), boundary AS (
			SELECT "LastActivityAt", digest FROM page
			 ORDER BY "LastActivityAt" DESC, digest DESC OFFSET %d LIMIT 1
		)
		SELECT COALESCE(jsonb_agg(to_jsonb(page) - 'digest' ORDER BY "LastActivityAt" DESC, digest DESC), '[]'),
		       %s, CASE WHEN count(*) = %d THEN %s ELSE '' END
		  FROM page`,
		sessionActivity, sessionTokenDigest, join, repo.JoinWhere(where...), pageWhere, repo.FormatLimitOffset(params.Limit, 0),
		max(params.Limit-2, 0), previous, params.Limit,
		activityPrefixSQL(`(SELECT "LastActivityAt" FROM boundary)`, "(SELECT digest FROM boundary)"),
	)
	var rows []models.Session
	var foundPrefix string
	if err := tx.QueryRow(ctx, query, args...).Scan(&rows, &foundPrefix, &result.NextFingerprint); err != nil {
		return result, err
	}
	if params.BeforeActivity != nil && foundPrefix != expectedPrefix {
		result.Restart = true
		return result, nil
	}
	for i := range rows {
		result.Sessions = append(result.Sessions, ToDomainSession(&rows[i]))
	}
	return result, nil
}

// The fingerprint tracks membership regardless of order and excludes the cursor row, which may have been revoked.
func activityPrefixSQL(at, digest string) string {
	return fmt.Sprintf(`(SELECT encode(sha256(convert_to(COALESCE(string_agg(digest, '' ORDER BY digest), ''), 'UTF8')), 'hex')
			FROM eligible WHERE ("LastActivityAt", digest) >= (%[1]s, %[2]s) AND digest <> %[2]s)`, at, digest)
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
		predicate, _, args = g.credentialPredicate("s", params.Token, args)
		where = append(where, predicate)
	}
	where = append(where, g.listedPredicate("s")...)
	if cursor := params.BeforeActivity; cursor != nil {
		where = append(where, fmt.Sprintf("(%s, %s) < ($%d, $%d)", sessionActivity, sessionTokenDigest, len(args)+1, len(args)+2))
		args = append(args, cursor.At, cursor.Digest)
	}
	if params.ExcludeToken != "" {
		args = append(args, session.HashToken(params.ExcludeToken))
		where = append(where, fmt.Sprintf("%s <> $%d", sessionTokenDigest, len(args)))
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

	query := repo.Join(countSessionQuery, repo.JoinWhere(append([]string{"tenant_id = $1"}, g.listedPredicate("sessions")...)...))
	var count int64
	if err := tx.QueryRow(ctx, query, tenantID).Scan(&count); err != nil {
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

	return g.querySessions(ctx, repo.Join(selectSessionQuery, repo.JoinWhere(append([]string{"tenant_id = $1"}, g.listedPredicate("sessions")...)...)), tenantID)
}

func (g *SessionRepository) GetByToken(ctx context.Context, token string) (session.Session, error) {
	rawToken := token
	match, order, args := g.credentialPredicate("sessions", rawToken, nil)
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
		sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, order), args...)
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
	sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, fmt.Sprintf("AND tenant_id = $%d", len(args)), order), args...)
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
	match, order, args := g.credentialPredicate("sessions", rawToken, nil)
	sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, order), args...)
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
	match, order, args := g.credentialPredicate("sessions", rawToken, nil)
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
		sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, audienceClause, order), args...)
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
	sessions, err := g.querySessions(ctx, repo.Join(selectSessionQuery, "WHERE", match, audienceClause, fmt.Sprintf("AND tenant_id = $%d", len(args)), order), args...)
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
	query := selectSessionQuery + " WHERE token = $1 AND tenant_id = $2"
	if g.legacyTokens {
		// One statement, so one snapshot; the hashed branch runs first and
		// usually ends the scan, and a legacy row is read only without it.
		query = fmt.Sprintf("(%s LIMIT 1) UNION ALL (%s LIMIT 1) LIMIT 1",
			query,
			selectSessionQuery+" WHERE tenant_id = $2 AND "+g.referencePredicate("sessions", 1))
	}
	sessions, err := g.querySessions(ctx, query, hash, tenantID)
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
	return g.update(ctx, data, "sessions.token = ANY($6)", g.credentialTokens(data.Token()))
}

func (g *SessionRepository) UpdateByReference(ctx context.Context, reference string, data session.Session) error {
	hash, err := session.ReferenceHash(reference)
	if err != nil {
		return err
	}
	if _, err := composables.UseTenantID(ctx); err != nil {
		return err
	}
	return g.update(ctx, data, g.referencePredicate("sessions", 6), hash)
}

// update writes data to the rows of the tenant matched by match, a condition on
// argument $6 that holds matchArg.
func (g *SessionRepository) update(ctx context.Context, data session.Session, match string, matchArg interface{}) error {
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
		updateSessionQuery+match,
		dbSession.ExpiresAt,
		dbSession.IP,
		dbSession.UserAgent,
		dbSession.Audience,
		dbSession.Status,
		matchArg,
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
	return g.execQuery(ctx, deleteSessionQuery, g.credentialTokens(token), sess.TenantID())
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
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	// Revoke every stored format of the session in one statement.
	result, err := tx.Exec(ctx, "DELETE FROM sessions WHERE tenant_id = $2 AND "+g.referencePredicate("sessions", 1), hash, tenantID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrSessionNotFound
	}
	return nil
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
		repo.JoinWhere(append([]string{"sessions.user_id = $1", "sessions.tenant_id = $2"}, g.listedPredicate("sessions")...)...),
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
		repo.JoinWhere(append([]string{"user_id = $1", "tenant_id = $2"}, g.listedPredicate("sessions")...)...),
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

	rows, err := tx.Query(ctx, deleteAllExceptTokenQuery, userID, g.credentialTokens(exceptToken), tenantID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	// Count sessions, not rows: both stored formats of one session count once.
	revoked := make(map[string]struct{})
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return 0, err
		}
		revoked[storedReference(token)] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return len(revoked), nil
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
			&sessionRow.LastActivityAt,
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

func (g *SessionRepository) RecordActivity(ctx context.Context, tenantID uuid.UUID, token string, at, before time.Time) error {
	pool, err := composables.UsePool(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	match, _, args := g.credentialPredicate("sessions", token, []interface{}{tenantID, at, before})
	_, err = pool.Exec(ctx, `UPDATE sessions SET last_activity_at = $2
		WHERE tenant_id = $1 AND status = 'active' AND expires_at > $2
		  AND COALESCE(last_activity_at, created_at) <= $3 AND `+match, args...)
	return err
}

func (g *SessionRepository) execQuery(ctx context.Context, query string, args ...interface{}) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, query, args...)
	return err
}
