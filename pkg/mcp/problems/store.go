package problems

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

var errNotFound = serrors.New(serrors.NotFound, "problem not found")

// Store persists deduplicated MCP problem records scoped by tenant_id.
type Store interface {
	Upsert(ctx context.Context, in RecordInput) (Problem, error)
	List(ctx context.Context, tenantID uuid.UUID, filter ListFilter) ([]Problem, error)
	Resolve(ctx context.Context, tenantID, id uuid.UUID) error
}

// MemoryStore is an in-memory Store implementation for unit tests and local
// development without PostgreSQL.
type MemoryStore struct {
	mu      sync.Mutex
	byKey   map[string]uuid.UUID
	records map[uuid.UUID]*Problem
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byKey:   make(map[string]uuid.UUID),
		records: make(map[uuid.UUID]*Problem),
	}
}

func memDedupKey(tenantID uuid.UUID, dedupKey string) string {
	return tenantID.String() + "|" + dedupKey
}

func (m *MemoryStore) Upsert(_ context.Context, in RecordInput) (Problem, error) {
	const op serrors.Op = "problems.MemoryStore.Upsert"
	if in.TenantID == uuid.Nil {
		return Problem{}, serrors.New(serrors.Invalid, "tenant_id is required").WithOp(op)
	}
	seenAt := in.SeenAt
	if seenAt.IsZero() {
		seenAt = time.Now().UTC()
	}
	details := in.Details
	if len(details) == 0 {
		details = json.RawMessage("{}")
	}
	recent := slices.Clone(in.RecentCalls)
	if recent == nil {
		recent = []RecentCall{}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	k := memDedupKey(in.TenantID, in.DedupKey)
	if id, ok := m.byKey[k]; ok {
		existing := m.records[id]
		if existing.Origin != in.Origin {
			existing.Origin = OriginMerged
		}
		existing.Occurrences++
		existing.TotalMS += in.DurationMS
		if in.DurationMS > existing.MaxMS {
			existing.MaxMS = in.DurationMS
		}
		if seenAt.After(existing.LastSeenAt) {
			existing.LastSeenAt = seenAt
		}
		existing.ResolvedAt = nil
		if in.Origin == OriginAgent {
			if in.Summary != "" {
				existing.Summary = in.Summary
			}
			existing.Details = append(json.RawMessage(nil), details...)
		}
		if len(recent) > 0 {
			existing.RecentCalls = recent
		}
		return cloneProblem(*existing), nil
	}

	p := &Problem{
		ID:          uuid.New(),
		TenantID:    in.TenantID,
		Subject:     in.Subject,
		ClientID:    in.ClientID,
		DedupKey:    in.DedupKey,
		Origin:      in.Origin,
		Kind:        in.Kind,
		Method:      in.Method,
		ErrorCode:   in.ErrorCode,
		Summary:     in.Summary,
		Details:     append(json.RawMessage(nil), details...),
		RecentCalls: recent,
		Occurrences: 1,
		TotalMS:     in.DurationMS,
		MaxMS:       in.DurationMS,
		FirstSeenAt: seenAt,
		LastSeenAt:  seenAt,
	}
	m.byKey[k] = p.ID
	m.records[p.ID] = p
	return cloneProblem(*p), nil
}

func (m *MemoryStore) List(_ context.Context, tenantID uuid.UUID, filter ListFilter) ([]Problem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]Problem, 0)
	for _, p := range m.records {
		if p.TenantID != tenantID {
			continue
		}
		if !filter.IncludeResolved && p.ResolvedAt != nil {
			continue
		}
		if filter.Origin != "" && p.Origin != filter.Origin {
			continue
		}
		if filter.Kind != "" && p.Kind != filter.Kind {
			continue
		}
		if filter.Method != "" && p.Method != filter.Method {
			continue
		}
		if filter.ErrorCode != "" && p.ErrorCode != filter.ErrorCode {
			continue
		}
		out = append(out, cloneProblem(*p))
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeenAt.Equal(out[j].LastSeenAt) {
			return out[i].LastSeenAt.After(out[j].LastSeenAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})

	limit := normalizeLimit(filter.Limit)
	offset := max(filter.Offset, 0)
	if offset >= len(out) {
		return []Problem{}, nil
	}
	end := min(offset+limit, len(out))
	return out[offset:end], nil
}

func (m *MemoryStore) Resolve(_ context.Context, tenantID, id uuid.UUID) error {
	const op serrors.Op = "problems.MemoryStore.Resolve"
	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.records[id]
	if !ok || p.TenantID != tenantID {
		return serrors.Wrap(op, errNotFound)
	}
	if p.ResolvedAt == nil {
		now := time.Now().UTC()
		p.ResolvedAt = &now
	}
	return nil
}

func cloneProblem(p Problem) Problem {
	p.Details = append(json.RawMessage(nil), p.Details...)
	p.RecentCalls = slices.Clone(p.RecentCalls)
	if p.ResolvedAt != nil {
		t := *p.ResolvedAt
		p.ResolvedAt = &t
	}
	return p
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return defaultListLimit
	}
	if limit > maxListLimit {
		return maxListLimit
	}
	return limit
}

// PostgresStore persists problems in table mcp.problems.
type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) db(ctx context.Context) repo.Tx {
	if tx, err := composables.UseTx(ctx); err == nil {
		return tx
	}
	return s.pool
}

const problemColumns = `id, tenant_id, subject, client_id, dedup_key, origin, kind, method, error_code, summary, details, recent_calls, occurrences, total_ms, max_ms, first_seen_at, last_seen_at, resolved_at`

func scanProblem(row pgx.Row) (Problem, error) {
	var p Problem
	var detailsRaw, recentRaw []byte
	if err := row.Scan(
		&p.ID, &p.TenantID, &p.Subject, &p.ClientID, &p.DedupKey,
		&p.Origin, &p.Kind, &p.Method, &p.ErrorCode, &p.Summary,
		&detailsRaw, &recentRaw, &p.Occurrences, &p.TotalMS, &p.MaxMS,
		&p.FirstSeenAt, &p.LastSeenAt, &p.ResolvedAt,
	); err != nil {
		return Problem{}, err
	}
	if len(detailsRaw) > 0 {
		p.Details = append(json.RawMessage(nil), detailsRaw...)
	} else {
		p.Details = json.RawMessage("{}")
	}
	if len(recentRaw) > 0 {
		if err := json.Unmarshal(recentRaw, &p.RecentCalls); err != nil {
			return Problem{}, err
		}
	}
	if p.RecentCalls == nil {
		p.RecentCalls = []RecentCall{}
	}
	return p, nil
}

func (s *PostgresStore) Upsert(ctx context.Context, in RecordInput) (Problem, error) {
	const op serrors.Op = "problems.PostgresStore.Upsert"
	if in.TenantID == uuid.Nil {
		return Problem{}, serrors.New(serrors.Invalid, "tenant_id is required").WithOp(op)
	}
	seenAt := in.SeenAt
	if seenAt.IsZero() {
		seenAt = time.Now().UTC()
	}
	details := in.Details
	if len(details) == 0 {
		details = json.RawMessage("{}")
	}
	recent := in.RecentCalls
	if recent == nil {
		recent = []RecentCall{}
	}
	recentJSON, err := json.Marshal(recent)
	if err != nil {
		return Problem{}, serrors.Wrap(op, err)
	}

	p, err := scanProblem(s.db(ctx).QueryRow(ctx, `
		INSERT INTO mcp.problems (
			id, tenant_id, subject, client_id, dedup_key, origin, kind, method,
			error_code, summary, details, recent_calls, occurrences, total_ms, max_ms,
			first_seen_at, last_seen_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8,
			$9, $10, $11::jsonb, $12::jsonb, 1, $13, $13,
			$14, $14
		)
		ON CONFLICT (tenant_id, dedup_key) DO UPDATE SET
			origin = CASE
				WHEN mcp.problems.origin = EXCLUDED.origin THEN mcp.problems.origin
				ELSE 'merged'
			END,
			occurrences = mcp.problems.occurrences + 1,
			total_ms = mcp.problems.total_ms + EXCLUDED.total_ms,
			max_ms = GREATEST(mcp.problems.max_ms, EXCLUDED.max_ms),
			last_seen_at = GREATEST(mcp.problems.last_seen_at, EXCLUDED.last_seen_at),
			resolved_at = NULL,
			summary = CASE
				WHEN EXCLUDED.origin = 'agent' AND EXCLUDED.summary <> '' THEN EXCLUDED.summary
				ELSE mcp.problems.summary
			END,
			details = CASE
				WHEN EXCLUDED.origin = 'agent' THEN EXCLUDED.details
				ELSE mcp.problems.details
			END,
			recent_calls = CASE
				WHEN jsonb_array_length(EXCLUDED.recent_calls) > 0 THEN EXCLUDED.recent_calls
				ELSE mcp.problems.recent_calls
			END
		RETURNING `+problemColumns,
		uuid.New(), in.TenantID, in.Subject, in.ClientID, in.DedupKey,
		in.Origin, in.Kind, in.Method, in.ErrorCode, in.Summary,
		[]byte(details), recentJSON, in.DurationMS, seenAt,
	))
	return p, serrors.FromDB(op, err)
}

func (s *PostgresStore) List(ctx context.Context, tenantID uuid.UUID, filter ListFilter) ([]Problem, error) {
	const op serrors.Op = "problems.PostgresStore.List"
	var where []string
	args := []any{tenantID}
	where = append(where, "tenant_id = $1")

	addArg := func(clause string, val any) {
		args = append(args, val)
		where = append(where, fmt.Sprintf(clause, len(args)))
	}
	if !filter.IncludeResolved {
		where = append(where, "resolved_at IS NULL")
	}
	if filter.Origin != "" {
		addArg("origin = $%d", filter.Origin)
	}
	if filter.Kind != "" {
		addArg("kind = $%d", filter.Kind)
	}
	if filter.Method != "" {
		addArg("method = $%d", filter.Method)
	}
	if filter.ErrorCode != "" {
		addArg("error_code = $%d", filter.ErrorCode)
	}

	limit := normalizeLimit(filter.Limit)
	offset := max(filter.Offset, 0)
	args = append(args, limit, offset)
	query := fmt.Sprintf(
		`SELECT %s FROM mcp.problems WHERE %s ORDER BY last_seen_at DESC, id DESC LIMIT $%d OFFSET $%d`,
		problemColumns, strings.Join(where, " AND "), len(args)-1, len(args),
	)

	rows, err := s.db(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, serrors.FromDB(op, err)
	}
	defer rows.Close()

	out := make([]Problem, 0)
	for rows.Next() {
		p, err := scanProblem(rows)
		if err != nil {
			return nil, serrors.FromDB(op, err)
		}
		out = append(out, p)
	}
	return out, serrors.FromDB(op, rows.Err())
}

func (s *PostgresStore) Resolve(ctx context.Context, tenantID, id uuid.UUID) error {
	const op serrors.Op = "problems.PostgresStore.Resolve"
	tag, err := s.db(ctx).Exec(ctx, `
		UPDATE mcp.problems SET resolved_at = COALESCE(resolved_at, now())
		WHERE tenant_id = $1 AND id = $2`, tenantID, id)
	if err != nil {
		return serrors.FromDB(op, err)
	}
	if tag.RowsAffected() == 0 {
		return serrors.Wrap(op, errNotFound)
	}
	return nil
}

// Ensure pgx.ErrNoRows import is used consistently if needed in callers.
var _ = errors.Is
