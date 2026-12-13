package runtimesettings

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
)

const (
	// NotifyChannel is the PostgreSQL LISTEN/NOTIFY channel used to broadcast
	// runtime setting changes across replicas after commit.
	NotifyChannel = "runtime_settings_changed"

	// DefaultCacheTTL is the default in-memory cache lifetime per process.
	DefaultCacheTTL = 10 * time.Second

	defaultHistoryLimit = 20
	maxHistoryLimit     = 100
)

// StoreOption configures a PostgresStore.
type StoreOption func(*PostgresStore)

// WithCacheTTL sets the per-process in-memory cache TTL. A duration <= 0
// disables caching.
func WithCacheTTL(ttl time.Duration) StoreOption {
	return func(s *PostgresStore) {
		s.cacheTTL = ttl
	}
}

// WithLogger attaches a logger for listener diagnostics.
func WithLogger(logger logrus.FieldLogger) StoreOption {
	return func(s *PostgresStore) {
		s.logger = logger
	}
}

// WithNow injects a clock function for testing TTL expiration deterministically.
func WithNow(now func() time.Time) StoreOption {
	return func(s *PostgresStore) {
		if now != nil {
			s.now = now
		}
	}
}

// PostgresStore is the canonical PostgreSQL-backed runtime settings Store.
// Reads consult the per-process short-TTL cache first, falling back to
// PostgreSQL and then to the code-registered Default. Writes commit the
// override + append-only history row + pg_notify atomically, then invalidate
// the local cache immediately.
type PostgresStore struct {
	registry *Registry
	pool     *pgxpool.Pool
	cache    *ttlCache
	cacheTTL time.Duration
	logger   logrus.FieldLogger
	now      func() time.Time

	readyOnce sync.Once
	readyCh   chan struct{}
}

var (
	_ Store  = (*PostgresStore)(nil)
	_ Reader = (*PostgresStore)(nil)
)

// NewStore creates a PostgreSQL-backed runtime settings store for registry.
func NewStore(registry *Registry, pool *pgxpool.Pool, opts ...StoreOption) *PostgresStore {
	if registry == nil {
		registry = NewRegistry()
	}
	s := &PostgresStore{
		registry: registry,
		pool:     pool,
		cache:    newTTLCache(),
		cacheTTL: DefaultCacheTTL,
		now:      time.Now,
		readyCh:  make(chan struct{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Registry returns the backing setting definition registry.
func (s *PostgresStore) Registry() *Registry {
	return s.registry
}

// ListenReady returns a channel that is closed once the first PostgreSQL LISTEN
// session is active. Useful in tests to synchronize before issuing cross-replica writes.
func (s *PostgresStore) ListenReady() <-chan struct{} {
	return s.readyCh
}

// InvalidateKey drops a single (tenant, key) entry from the local cache.
func (s *PostgresStore) InvalidateKey(tenantID uuid.UUID, key string) {
	s.cache.invalidate(tenantID, key)
}

// InvalidateAll drops all entries from the local cache.
func (s *PostgresStore) InvalidateAll() {
	s.cache.invalidateAll()
}

// GetBool returns the effective bool value for key in the tenant from ctx.
func (s *PostgresStore) GetBool(ctx context.Context, key string) (bool, error) {
	const op serrors.Op = "runtimesettings.Store.GetBool"
	def, err := s.lookupForType(op, key, TypeBool)
	if err != nil {
		return false, err
	}
	res, err := s.resolveDefinition(ctx, op, def)
	if err != nil {
		return false, err
	}
	return res.Value.(bool), nil
}

// GetInt64 returns the effective int64 value for key in the tenant from ctx.
func (s *PostgresStore) GetInt64(ctx context.Context, key string) (int64, error) {
	const op serrors.Op = "runtimesettings.Store.GetInt64"
	def, err := s.lookupForType(op, key, TypeInt64)
	if err != nil {
		return 0, err
	}
	res, err := s.resolveDefinition(ctx, op, def)
	if err != nil {
		return 0, err
	}
	return res.Value.(int64), nil
}

// GetFloat64 returns the effective float64 value for key in the tenant from ctx.
func (s *PostgresStore) GetFloat64(ctx context.Context, key string) (float64, error) {
	const op serrors.Op = "runtimesettings.Store.GetFloat64"
	def, err := s.lookupForType(op, key, TypeFloat64)
	if err != nil {
		return 0, err
	}
	res, err := s.resolveDefinition(ctx, op, def)
	if err != nil {
		return 0, err
	}
	return res.Value.(float64), nil
}

// GetDuration returns the effective time.Duration value for key in the tenant from ctx.
func (s *PostgresStore) GetDuration(ctx context.Context, key string) (time.Duration, error) {
	const op serrors.Op = "runtimesettings.Store.GetDuration"
	def, err := s.lookupForType(op, key, TypeDuration)
	if err != nil {
		return 0, err
	}
	res, err := s.resolveDefinition(ctx, op, def)
	if err != nil {
		return 0, err
	}
	return res.Value.(time.Duration), nil
}

// GetString returns the effective string value for a TypeString or TypeEnum setting.
func (s *PostgresStore) GetString(ctx context.Context, key string) (string, error) {
	const op serrors.Op = "runtimesettings.Store.GetString"
	def, err := s.lookupForType(op, key, TypeString, TypeEnum)
	if err != nil {
		return "", err
	}
	res, err := s.resolveDefinition(ctx, op, def)
	if err != nil {
		return "", err
	}
	return res.Value.(string), nil
}

// Get returns the full resolved setting state for key in the tenant from ctx.
func (s *PostgresStore) Get(ctx context.Context, key string) (ResolvedSetting, error) {
	const op serrors.Op = "runtimesettings.Store.Get"
	def, err := s.lookupDefinition(op, key)
	if err != nil {
		return ResolvedSetting{}, err
	}
	return s.resolveDefinition(ctx, op, def)
}

// List returns all registered settings for the current tenant with their active
// overrides merged in a single SQL query.
func (s *PostgresStore) List(ctx context.Context, opts ListOptions) ([]ResolvedSetting, error) {
	const op serrors.Op = "runtimesettings.Store.List"
	tenantID, err := tenantIDFromContext(ctx, op)
	if err != nil {
		return nil, err
	}

	defs := s.registry.Definitions()
	if len(defs) == 0 {
		return []ResolvedSetting{}, nil
	}

	overrides, err := s.loadAllOverrides(ctx, op, tenantID)
	if err != nil {
		return nil, err
	}

	groupFilter := strings.TrimSpace(opts.Group)
	out := make([]ResolvedSetting, 0, len(defs))
	for _, def := range defs {
		if groupFilter != "" && def.Group.Key != groupFilter {
			continue
		}
		row := overrides[def.Key]
		if opts.OverriddenOnly && !row.hasOverride {
			continue
		}
		resolved, err := s.buildResolved(op, def, row)
		if err != nil {
			return nil, err
		}
		out = append(out, resolved)
	}
	return out, nil
}

// ListOverrides returns only the registered settings currently overridden in
// PostgreSQL for the tenant in ctx.
func (s *PostgresStore) ListOverrides(ctx context.Context) ([]ResolvedSetting, error) {
	return s.List(ctx, ListOptions{OverriddenOnly: true})
}

// Set saves a typed override for key in the current tenant, appends an audit
// history record, notifies other replicas via PostgreSQL NOTIFY after commit,
// and invalidates the local cache.
func (s *PostgresStore) Set(ctx context.Context, key string, value any, reason string, opts ...WriteOption) (ResolvedSetting, error) {
	const op serrors.Op = "runtimesettings.Store.Set"
	def, err := s.lookupDefinition(op, key)
	if err != nil {
		return ResolvedSetting{}, err
	}
	tenantID, err := tenantIDFromContext(ctx, op)
	if err != nil {
		return ResolvedSetting{}, err
	}
	if err := checkWritePermission(ctx, op, def); err != nil {
		return ResolvedSetting{}, err
	}

	cfg := applyWriteOptions(opts)
	reason, err = validateReason(op, def, reason)
	if err != nil {
		return ResolvedSetting{}, err
	}

	normalized, err := NormalizeValue(def, value)
	if err != nil {
		return ResolvedSetting{}, invalidValueError(op, err)
	}
	if def.Validate != nil {
		if err := def.Validate(normalized); err != nil {
			return ResolvedSetting{}, validationFailedError(op, err)
		}
	}

	newValueJSON, err := MarshalValue(def, normalized)
	if err != nil {
		return ResolvedSetting{}, serrors.Wrap(op, err)
	}
	defaultJSON, err := MarshalValue(def, def.Default)
	if err != nil {
		return ResolvedSetting{}, serrors.Wrap(op, err)
	}

	actorID, actorName := resolveActor(ctx, cfg)

	var (
		newRevision int64
		updatedAt   time.Time
	)

	err = s.withTx(ctx, op, func(txCtx context.Context, tx pgx.Tx) error {
		if err := lockSettingKey(txCtx, tx, op, tenantID, def.Key); err != nil {
			return err
		}

		var (
			existingJSON     []byte
			existingRevision int64
			hasExisting      bool
		)
		rowErr := tx.QueryRow(txCtx, `
			SELECT value_json, revision
			FROM public.runtime_settings
			WHERE tenant_id = $1 AND key = $2
			FOR UPDATE
		`, tenantID, def.Key).Scan(&existingJSON, &existingRevision)
		if rowErr == nil {
			hasExisting = true
		} else if !errors.Is(rowErr, pgx.ErrNoRows) {
			return serrors.Wrap(op, rowErr)
		}

		latestHistRev, err := latestHistoryRevision(txCtx, tx, op, tenantID, def.Key)
		if err != nil {
			return err
		}
		currentRev := max(existingRevision, latestHistRev)

		if cfg.hasExpectedRevision && currentRev != cfg.expectedRevision {
			return revisionConflictError(op, def.Key, cfg.expectedRevision, currentRev)
		}

		nextRev := currentRev + 1
		oldValueJSON := defaultJSON
		if hasExisting {
			oldValueJSON = existingJSON
			if err := tx.QueryRow(txCtx, `
				UPDATE public.runtime_settings
				SET value_json = $3,
				    revision = $4,
				    updated_by = $5,
				    updated_by_name = $6,
				    updated_at = clock_timestamp()
				WHERE tenant_id = $1 AND key = $2
				RETURNING revision, updated_at
			`, tenantID, def.Key, newValueJSON, nextRev, actorID, actorName).Scan(&newRevision, &updatedAt); err != nil {
				return serrors.Wrap(op, err)
			}
		} else {
			if err := tx.QueryRow(txCtx, `
				INSERT INTO public.runtime_settings (
					tenant_id, key, value_json, revision, updated_by, updated_by_name, updated_at
				) VALUES ($1, $2, $3, $4, $5, $6, clock_timestamp())
				RETURNING revision, updated_at
			`, tenantID, def.Key, newValueJSON, nextRev, actorID, actorName).Scan(&newRevision, &updatedAt); err != nil {
				return serrors.Wrap(op, err)
			}
		}

		if _, err := tx.Exec(txCtx, `
			INSERT INTO public.runtime_settings_history (
				tenant_id, key, action, revision, old_value_json, new_value_json, reason, changed_by, changed_by_name, changed_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, tenantID, def.Key, string(ActionSet), newRevision, oldValueJSON, newValueJSON, reason, actorID, actorName, updatedAt); err != nil {
			return serrors.Wrap(op, err)
		}

		if _, err := tx.Exec(txCtx, `SELECT pg_notify($1, $2)`, NotifyChannel, encodeNotifyPayload(tenantID, def.Key)); err != nil {
			return serrors.Wrap(op, err)
		}
		return nil
	}, func() {
		s.InvalidateKey(tenantID, def.Key)
	})
	if err != nil {
		return ResolvedSetting{}, err
	}

	ts := updatedAt
	var byCopy *int64
	if actorID != nil {
		v := *actorID
		byCopy = &v
	}

	return ResolvedSetting{
		Definition:    def,
		Value:         normalized,
		DefaultValue:  def.Default,
		IsOverridden:  true,
		Revision:      newRevision,
		UpdatedBy:     byCopy,
		UpdatedByName: actorName,
		UpdatedAt:     &ts,
	}, nil
}

// Reset removes the DB override for key in the current tenant so reads fall
// back to the code-defined Default, appends a reset history record, notifies
// other replicas via PostgreSQL NOTIFY after commit, and invalidates local cache.
func (s *PostgresStore) Reset(ctx context.Context, key string, reason string, opts ...WriteOption) (ResolvedSetting, error) {
	const op serrors.Op = "runtimesettings.Store.Reset"
	def, err := s.lookupDefinition(op, key)
	if err != nil {
		return ResolvedSetting{}, err
	}
	tenantID, err := tenantIDFromContext(ctx, op)
	if err != nil {
		return ResolvedSetting{}, err
	}
	if err := checkWritePermission(ctx, op, def); err != nil {
		return ResolvedSetting{}, err
	}

	cfg := applyWriteOptions(opts)
	reason, err = validateReason(op, def, reason)
	if err != nil {
		return ResolvedSetting{}, err
	}

	defaultJSON, err := MarshalValue(def, def.Default)
	if err != nil {
		return ResolvedSetting{}, serrors.Wrap(op, err)
	}

	actorID, actorName := resolveActor(ctx, cfg)

	var resultRevision int64
	err = s.withTx(ctx, op, func(txCtx context.Context, tx pgx.Tx) error {
		if err := lockSettingKey(txCtx, tx, op, tenantID, def.Key); err != nil {
			return err
		}

		var (
			existingJSON     []byte
			existingRevision int64
			hasExisting      bool
		)
		rowErr := tx.QueryRow(txCtx, `
			SELECT value_json, revision
			FROM public.runtime_settings
			WHERE tenant_id = $1 AND key = $2
			FOR UPDATE
		`, tenantID, def.Key).Scan(&existingJSON, &existingRevision)
		if rowErr == nil {
			hasExisting = true
		} else if !errors.Is(rowErr, pgx.ErrNoRows) {
			return serrors.Wrap(op, rowErr)
		}

		latestHistRev, err := latestHistoryRevision(txCtx, tx, op, tenantID, def.Key)
		if err != nil {
			return err
		}
		currentRev := max(existingRevision, latestHistRev)

		if cfg.hasExpectedRevision && currentRev != cfg.expectedRevision {
			return revisionConflictError(op, def.Key, cfg.expectedRevision, currentRev)
		}
		if !hasExisting {
			// Already at default: idempotent no-op preserving current durable revision.
			resultRevision = currentRev
			return nil
		}

		nextRev := currentRev + 1
		if _, err := tx.Exec(txCtx, `
			DELETE FROM public.runtime_settings
			WHERE tenant_id = $1 AND key = $2
		`, tenantID, def.Key); err != nil {
			return serrors.Wrap(op, err)
		}

		if _, err := tx.Exec(txCtx, `
			INSERT INTO public.runtime_settings_history (
				tenant_id, key, action, revision, old_value_json, new_value_json, reason, changed_by, changed_by_name, changed_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, clock_timestamp())
		`, tenantID, def.Key, string(ActionReset), nextRev, existingJSON, defaultJSON, reason, actorID, actorName); err != nil {
			return serrors.Wrap(op, err)
		}

		if _, err := tx.Exec(txCtx, `SELECT pg_notify($1, $2)`, NotifyChannel, encodeNotifyPayload(tenantID, def.Key)); err != nil {
			return serrors.Wrap(op, err)
		}
		resultRevision = nextRev
		return nil
	}, func() {
		s.InvalidateKey(tenantID, def.Key)
	})
	if err != nil {
		return ResolvedSetting{}, err
	}

	return ResolvedSetting{
		Definition:   def,
		Value:        def.Default,
		DefaultValue: def.Default,
		IsOverridden: false,
		Revision:     resultRevision,
	}, nil
}

// History returns paginated revision history for key in the current tenant, newest first.
func (s *PostgresStore) History(ctx context.Context, key string, opts HistoryOptions) (HistoryPage, error) {
	const op serrors.Op = "runtimesettings.Store.History"
	def, err := s.lookupDefinition(op, key)
	if err != nil {
		return HistoryPage{}, err
	}
	tenantID, err := tenantIDFromContext(ctx, op)
	if err != nil {
		return HistoryPage{}, err
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = defaultHistoryLimit
	}
	if limit > maxHistoryLimit {
		limit = maxHistoryLimit
	}
	offset := opts.Offset
	if offset < 0 {
		offset = 0
	}

	q, err := s.queryer(ctx, op)
	if err != nil {
		return HistoryPage{}, err
	}

	rows, err := q.Query(ctx, `
		WITH filtered AS (
			SELECT id, tenant_id, key, action, old_value_json, new_value_json, reason, changed_by, changed_by_name, changed_at
			FROM public.runtime_settings_history
			WHERE tenant_id = $1 AND key = $2
		),
		total_count AS (
			SELECT COUNT(*)::bigint AS total FROM filtered
		),
		page AS (
			SELECT id, tenant_id, key, action, old_value_json, new_value_json, reason, changed_by, changed_by_name, changed_at
			FROM filtered
			ORDER BY id DESC
			LIMIT $3 OFFSET $4
		)
		SELECT
			tc.total,
			p.id,
			p.tenant_id,
			p.key,
			p.action,
			p.old_value_json,
			p.new_value_json,
			p.reason,
			p.changed_by,
			p.changed_by_name,
			p.changed_at
		FROM total_count tc
		LEFT JOIN page p ON true
		ORDER BY p.id DESC
	`, tenantID, def.Key, limit, offset)
	if err != nil {
		return HistoryPage{}, serrors.Wrap(op, err)
	}
	defer rows.Close()

	var total int64
	items := make([]HistoryEntry, 0)
	for rows.Next() {
		var (
			idPtr         *int64
			rowTenantID   *uuid.UUID
			rowKey        *string
			actionStr     *string
			oldRaw        []byte
			newRaw        []byte
			reasonPtr     *string
			changedBy     *int64
			changedByName *string
			changedAt     *time.Time
		)
		if err := rows.Scan(
			&total,
			&idPtr,
			&rowTenantID,
			&rowKey,
			&actionStr,
			&oldRaw,
			&newRaw,
			&reasonPtr,
			&changedBy,
			&changedByName,
			&changedAt,
		); err != nil {
			return HistoryPage{}, serrors.Wrap(op, err)
		}
		if idPtr == nil {
			continue
		}
		entry := HistoryEntry{
			ID:        *idPtr,
			ChangedBy: changedBy,
		}
		if rowTenantID != nil {
			entry.TenantID = *rowTenantID
		}
		if rowKey != nil {
			entry.Key = *rowKey
		}
		if actionStr != nil {
			entry.Action = Action(*actionStr)
		}
		if reasonPtr != nil {
			entry.Reason = *reasonPtr
		}
		if changedByName != nil {
			entry.ChangedByName = *changedByName
		}
		if changedAt != nil {
			entry.ChangedAt = *changedAt
		}
		if len(oldRaw) > 0 {
			if parsed, parseErr := ParseJSONValue(def, oldRaw); parseErr == nil {
				entry.OldValue = parsed
			} else {
				entry.OldValue = string(oldRaw)
			}
		}
		if len(newRaw) > 0 {
			if parsed, parseErr := ParseJSONValue(def, newRaw); parseErr == nil {
				entry.NewValue = parsed
			} else {
				entry.NewValue = string(newRaw)
			}
		}
		items = append(items, entry)
	}
	if err := rows.Err(); err != nil {
		return HistoryPage{}, serrors.Wrap(op, err)
	}

	return HistoryPage{
		Items:   items,
		Total:   total,
		Limit:   limit,
		Offset:  offset,
		HasMore: int64(offset+len(items)) < total,
	}, nil
}

// Start launches the background PostgreSQL LISTEN/NOTIFY invalidation loop and
// returns a stop function compatible with composition.Hook.
func (s *PostgresStore) Start(ctx context.Context) (func(context.Context) error, error) {
	if s.pool == nil {
		return func(context.Context) error { return nil }, nil
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.Listen(runCtx)
	}()
	return func(stopCtx context.Context) error {
		cancel()
		select {
		case <-done:
			return nil
		case <-stopCtx.Done():
			return stopCtx.Err()
		}
	}, nil
}

// Listen holds a dedicated PostgreSQL LISTEN connection outside the pool and
// invalidates cached entries on every notification until ctx is canceled.
func (s *PostgresStore) Listen(ctx context.Context) error {
	if s.pool == nil {
		return nil
	}
	backoff := 200 * time.Millisecond
	const maxBackoff = 5 * time.Second

	for ctx.Err() == nil {
		err := s.listenOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && s.logger != nil {
			s.logger.WithError(err).Warn("runtimesettings: LISTEN connection lost; reconnecting")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
	return ctx.Err()
}

func (s *PostgresStore) listenOnce(ctx context.Context) error {
	conn, err := connectListen(ctx, s.pool)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()

	if _, err := conn.Exec(ctx, "LISTEN "+NotifyChannel); err != nil {
		return err
	}

	// Any notifications sent while disconnected may have been missed.
	s.InvalidateAll()
	s.readyOnce.Do(func() { close(s.readyCh) })

	for {
		notification, err := conn.WaitForNotification(ctx)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}
		if tenantID, key, ok := decodeNotifyPayload(notification.Payload); ok {
			s.InvalidateKey(tenantID, key)
		} else {
			s.InvalidateAll()
		}
	}
}

func connectListen(ctx context.Context, pool *pgxpool.Pool) (*pgx.Conn, error) {
	cfg := pool.Config()
	cc := cfg.ConnConfig.Copy()
	if cfg.BeforeConnect != nil {
		if err := cfg.BeforeConnect(ctx, cc); err != nil {
			return nil, err
		}
	}
	conn, err := pgx.ConnectConfig(ctx, cc)
	if err != nil {
		return nil, err
	}
	if cfg.AfterConnect != nil {
		if err := cfg.AfterConnect(ctx, conn); err != nil {
			_ = conn.Close(context.WithoutCancel(ctx))
			return nil, err
		}
	}
	return conn, nil
}

type overrideRow struct {
	key           string
	hasOverride   bool
	valueJSON     []byte
	revision      int64
	updatedBy     *int64
	updatedByName string
	updatedAt     *time.Time
}

func (s *PostgresStore) resolveDefinition(ctx context.Context, op serrors.Op, def Definition) (ResolvedSetting, error) {
	tenantID, err := tenantIDFromContext(ctx, op)
	if err != nil {
		return ResolvedSetting{}, err
	}

	// Only cache when bound to a fixed store pool and outside an active transaction
	// so nil-pool stores always honor the caller's context pool and uncommitted tx writes.
	useCache := s.pool != nil && s.cacheTTL > 0 && !hasActiveTx(ctx)
	var readGen uint64
	if useCache {
		if cached, ok := s.cache.get(tenantID, def.Key, s.now()); ok {
			return ResolvedSetting{
				Definition:    def,
				Value:         cached.value,
				DefaultValue:  def.Default,
				IsOverridden:  cached.overridden,
				Revision:      cached.revision,
				UpdatedBy:     cached.updatedBy,
				UpdatedByName: cached.updatedByName,
				UpdatedAt:     cached.updatedAt,
			}, nil
		}
		readGen = s.cache.version(tenantID, def.Key)
	}

	row, err := s.loadOverride(ctx, op, tenantID, def.Key)
	if err != nil {
		return ResolvedSetting{}, err
	}

	resolved, err := s.buildResolved(op, def, row)
	if err != nil {
		return ResolvedSetting{}, err
	}

	if useCache {
		s.cache.setIfVersion(tenantID, def.Key, readGen, cacheEntry{
			overridden:    resolved.IsOverridden,
			value:         resolved.Value,
			revision:      resolved.Revision,
			updatedBy:     resolved.UpdatedBy,
			updatedByName: resolved.UpdatedByName,
			updatedAt:     resolved.UpdatedAt,
			expiresAt:     s.now().Add(s.cacheTTL),
		})
	}

	return resolved, nil
}

func (s *PostgresStore) buildResolved(op serrors.Op, def Definition, row overrideRow) (ResolvedSetting, error) {
	if !row.hasOverride {
		return ResolvedSetting{
			Definition:   def,
			Value:        def.Default,
			DefaultValue: def.Default,
			IsOverridden: false,
			Revision:     row.revision,
		}, nil
	}
	parsed, err := ParseJSONValue(def, row.valueJSON)
	if err != nil {
		return ResolvedSetting{}, serrors.Wrap(op, err)
	}
	var ts *time.Time
	if row.updatedAt != nil {
		t := *row.updatedAt
		ts = &t
	}
	return ResolvedSetting{
		Definition:    def,
		Value:         parsed,
		DefaultValue:  def.Default,
		IsOverridden:  true,
		Revision:      row.revision,
		UpdatedBy:     row.updatedBy,
		UpdatedByName: row.updatedByName,
		UpdatedAt:     ts,
	}, nil
}

func (s *PostgresStore) loadOverride(ctx context.Context, op serrors.Op, tenantID uuid.UUID, key string) (overrideRow, error) {
	q, err := s.queryer(ctx, op)
	if err != nil {
		return overrideRow{}, err
	}
	var row overrideRow
	err = q.QueryRow(ctx, `
		SELECT
			k.key,
			(rs.key IS NOT NULL) AS has_override,
			rs.value_json,
			GREATEST(COALESCE(rs.revision, 0), COALESCE(h.revision, 0)) AS revision,
			rs.updated_by,
			COALESCE(rs.updated_by_name, '') AS updated_by_name,
			rs.updated_at
		FROM (SELECT $1::uuid AS tenant_id, $2::text AS key) k
		LEFT JOIN public.runtime_settings rs
			ON rs.tenant_id = k.tenant_id AND rs.key = k.key
		LEFT JOIN LATERAL (
			SELECT revision
			FROM public.runtime_settings_history
			WHERE tenant_id = k.tenant_id AND key = k.key
			ORDER BY id DESC
			LIMIT 1
		) h ON rs.key IS NULL
	`, tenantID, key).Scan(
		&row.key,
		&row.hasOverride,
		&row.valueJSON,
		&row.revision,
		&row.updatedBy,
		&row.updatedByName,
		&row.updatedAt,
	)
	if err != nil {
		return overrideRow{}, serrors.Wrap(op, err)
	}
	return row, nil
}

func (s *PostgresStore) loadAllOverrides(ctx context.Context, op serrors.Op, tenantID uuid.UUID) (map[string]overrideRow, error) {
	q, err := s.queryer(ctx, op)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		WITH overrides AS (
			SELECT key, value_json, revision, updated_by, updated_by_name, updated_at
			FROM public.runtime_settings
			WHERE tenant_id = $1
		),
		latest_history AS (
			SELECT DISTINCT ON (key) key, revision
			FROM public.runtime_settings_history
			WHERE tenant_id = $1
			ORDER BY key, id DESC
		)
		SELECT
			COALESCE(o.key, h.key) AS key,
			(o.key IS NOT NULL) AS has_override,
			o.value_json,
			GREATEST(COALESCE(o.revision, 0), COALESCE(h.revision, 0)) AS revision,
			o.updated_by,
			COALESCE(o.updated_by_name, '') AS updated_by_name,
			o.updated_at
		FROM overrides o
		FULL OUTER JOIN latest_history h ON h.key = o.key
	`, tenantID)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()

	result := make(map[string]overrideRow)
	for rows.Next() {
		var row overrideRow
		if err := rows.Scan(
			&row.key,
			&row.hasOverride,
			&row.valueJSON,
			&row.revision,
			&row.updatedBy,
			&row.updatedByName,
			&row.updatedAt,
		); err != nil {
			return nil, serrors.Wrap(op, err)
		}
		result[row.key] = row
	}
	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return result, nil
}

func lockSettingKey(ctx context.Context, tx pgx.Tx, op serrors.Op, tenantID uuid.UUID, key string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "runtime_settings|"+tenantID.String()+"|"+key); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func latestHistoryRevision(ctx context.Context, tx pgx.Tx, op serrors.Op, tenantID uuid.UUID, key string) (int64, error) {
	var rev int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE((
			SELECT revision
			FROM public.runtime_settings_history
			WHERE tenant_id = $1 AND key = $2
			ORDER BY id DESC
			LIMIT 1
		), 0)
	`, tenantID, key).Scan(&rev); err != nil {
		return 0, serrors.Wrap(op, err)
	}
	return rev, nil
}

type sqlQueryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *PostgresStore) queryer(ctx context.Context, op serrors.Op) (sqlQueryer, error) {
	if tx, ok := ctx.Value(constants.TxKey).(pgx.Tx); ok && tx != nil {
		return tx, nil
	}
	if s.pool != nil {
		return s.pool, nil
	}
	pool, err := composables.UsePool(ctx)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return pool, nil
}

func (s *PostgresStore) withTx(ctx context.Context, op serrors.Op, fn func(context.Context, pgx.Tx) error, afterCommit func()) error {
	if existingTx, ok := ctx.Value(constants.TxKey).(pgx.Tx); ok && existingTx != nil {
		if afterCommit != nil {
			if err := composables.CheckAfterCommit(ctx); err != nil {
				return serrors.Wrap(op, err)
			}
		}
		if err := fn(ctx, existingTx); err != nil {
			return err
		}
		if afterCommit != nil {
			if err := composables.AfterCommit(ctx, afterCommit); err != nil {
				return serrors.Wrap(op, err)
			}
		}
		return nil
	}

	pool := s.pool
	if pool == nil {
		var err error
		pool, err = composables.UsePool(ctx)
		if err != nil {
			return serrors.Wrap(op, err)
		}
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback(context.WithoutCancel(ctx))
			panic(r)
		}
	}()

	txCtx, callbacks := composables.OwnTx(ctx, tx)
	if err := fn(txCtx, tx); err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return serrors.Wrap(op, err)
	}
	callbacks.Run()
	if afterCommit != nil {
		afterCommit()
	}
	return nil
}

func hasActiveTx(ctx context.Context) bool {
	tx, ok := ctx.Value(constants.TxKey).(pgx.Tx)
	return ok && tx != nil
}

func (s *PostgresStore) lookupDefinition(op serrors.Op, key string) (Definition, error) {
	def, ok := s.registry.Get(key)
	if !ok {
		msg := fmt.Sprintf("runtime setting %q is not registered", key)
		return Definition{}, serrors.New(serrors.NotFound, msg).
			WithOp(op).
			WithCause(ErrKeyNotRegistered).
			WithPublic(serrors.Message{Text: msg})
	}
	return def, nil
}

func (s *PostgresStore) lookupForType(op serrors.Op, key string, allowed ...ValueType) (Definition, error) {
	def, err := s.lookupDefinition(op, key)
	if err != nil {
		return Definition{}, err
	}
	for _, t := range allowed {
		if def.Type == t {
			return def, nil
		}
	}
	msg := fmt.Sprintf("runtime setting %q has type %q", key, def.Type)
	return Definition{}, serrors.New(serrors.Invalid, msg).
		WithOp(op).
		WithCause(ErrTypeMismatch).
		WithPublic(serrors.Message{Text: msg})
}

func tenantIDFromContext(ctx context.Context, op serrors.Op) (uuid.UUID, error) {
	if tenantID, err := composables.UseTenantID(ctx); err == nil && tenantID != uuid.Nil {
		return tenantID, nil
	}
	if u, err := composables.UseUser(ctx); err == nil && u != nil && u.TenantID() != uuid.Nil {
		return u.TenantID(), nil
	}
	return uuid.Nil, serrors.New(serrors.Invalid, ErrMissingTenant.Error()).
		WithOp(op).
		WithCause(ErrMissingTenant).
		WithPublic(serrors.Message{Text: "tenant context is required"})
}

func checkWritePermission(ctx context.Context, op serrors.Op, def Definition) error {
	u, _ := composables.UseUser(ctx)
	if u == nil {
		// System/background contexts without a user bypass user-level RBAC.
		return nil
	}
	if !def.CanWrite(u) {
		msg := fmt.Sprintf("permission denied to modify setting %q", def.Key)
		return serrors.New(serrors.PermissionDenied, msg).
			WithOp(op).
			WithCause(ErrPermissionDenied).
			WithPublic(serrors.Message{Text: msg})
	}
	return nil
}

func resolveActor(ctx context.Context, cfg writeConfig) (*int64, string) {
	if cfg.hasActor {
		return cfg.actorID, strings.TrimSpace(cfg.actorName)
	}
	u, err := composables.UseUser(ctx)
	if err != nil || u == nil {
		return nil, "system"
	}
	var idPtr *int64
	if uid := u.ID(); uid > 0 && uid <= math.MaxInt64 {
		v := int64(uid)
		idPtr = &v
	}
	name := strings.TrimSpace(strings.TrimSpace(u.FirstName()) + " " + strings.TrimSpace(u.LastName()))
	if name == "" && u.Email() != nil {
		name = strings.TrimSpace(u.Email().Value())
	}
	return idPtr, name
}

func applyWriteOptions(opts []WriteOption) writeConfig {
	var cfg writeConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return cfg
}

func validateReason(op serrors.Op, def Definition, raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if def.RequireReason && reason == "" {
		return "", reasonRequiredError(op, def.Key)
	}
	if containsNUL(reason) {
		return "", invalidReasonError(op, "change reason cannot contain NUL characters")
	}
	return reason, nil
}

func invalidReasonError(op serrors.Op, msg string) error {
	return serrors.New(serrors.Invalid, msg).
		WithOp(op).
		WithCause(ErrValidationFailed).
		WithReason("invalid_reason").
		WithPublic(serrors.Message{Text: msg}).
		WithFields(serrors.FieldViolation{
			Field:   "reason",
			Reason:  "invalid",
			Message: serrors.Message{Text: msg},
		})
}

func reasonRequiredError(op serrors.Op, key string) error {
	msg := fmt.Sprintf("change reason is required for setting %q", key)
	return serrors.New(serrors.Invalid, msg).
		WithOp(op).
		WithCause(ErrReasonRequired).
		WithReason("reason_required").
		WithPublic(serrors.Message{Text: msg}).
		WithFields(serrors.FieldViolation{
			Field:   "reason",
			Reason:  "required",
			Message: serrors.Message{Text: msg},
		})
}

func invalidValueError(op serrors.Op, err error) error {
	return serrors.New(serrors.Invalid, err.Error()).
		WithOp(op).
		WithCause(err).
		WithReason("invalid_value").
		WithPublic(serrors.Message{Text: err.Error()}).
		WithFields(serrors.FieldViolation{
			Field:   "value",
			Reason:  "invalid",
			Message: serrors.Message{Text: err.Error()},
		})
}

func validationFailedError(op serrors.Op, err error) error {
	diagnostic := err.Error()
	message := serrors.MessageOf(err)
	var typed *serrors.Error
	if !errors.As(err, &typed) {
		message = serrors.Message{Text: diagnostic}
	}

	cause := fmt.Errorf("%w: %w", ErrValidationFailed, err)
	return serrors.New(serrors.Invalid, diagnostic).
		WithOp(op).
		WithCause(cause).
		WithReason("validation_failed").
		WithPublic(message).
		WithFields(serrors.FieldViolation{
			Field:   "value",
			Reason:  "validation_failed",
			Message: message,
		})
}

func revisionConflictError(op serrors.Op, key string, expected, actual int64) error {
	msg := fmt.Sprintf("setting %q was modified concurrently (expected revision %d, current revision %d)", key, expected, actual)
	return serrors.New(serrors.Conflict, msg).
		WithOp(op).
		WithCause(ErrRevisionConflict).
		WithReason("revision_conflict").
		WithPublic(serrors.Message{Text: msg})
}

func encodeNotifyPayload(tenantID uuid.UUID, key string) string {
	return tenantID.String() + "|" + key
}

func decodeNotifyPayload(payload string) (uuid.UUID, string, bool) {
	tenantStr, key, ok := strings.Cut(payload, "|")
	if !ok || key == "" {
		return uuid.Nil, "", false
	}
	tenantID, err := uuid.Parse(tenantStr)
	if err != nil {
		return uuid.Nil, "", false
	}
	return tenantID, key, true
}
