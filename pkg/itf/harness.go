// Package itf provides this package.
package itf

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	opCreateDB           = serrors.Op("itf.createDB")
	opCreatePool         = serrors.Op("itf.createPool")
	opSetupApplication   = serrors.Op("itf.setupApplication")
	opResolveTenant      = serrors.Op("itf.resolveTenant")
	opRunMigrationPolicy = serrors.Op("itf.runMigrationPolicy")
	opOncePerHarnessSeed = serrors.Op("itf.seedOncePerHarness")
	opDropDB             = serrors.Op("itf.dropDB")
	opCloseControllers   = serrors.Op("itf.closeControllers")
	opSchemaReadiness    = serrors.Op("itf.schemaReadiness")
)

type ProvisioningMode string

const (
	ProvisioningSharedPerPackage ProvisioningMode = "shared_per_package"
	ProvisioningPerTestDatabase  ProvisioningMode = "per_test_database"
)

type CleanupMode string

const (
	CleanupDropOnExit CleanupMode = "drop_on_exit"
	CleanupKeep       CleanupMode = "keep"
)

type MigrationPolicy string

const (
	MigrationApplyOnce MigrationPolicy = "apply_once"
	MigrationSkip      MigrationPolicy = "skip"
)

// TemplateDBEnv names a pre-migrated template database. When it is set and
// [MigrationConfig.TemplateDB] is empty, every harness clones its database from
// that template instead of creating an empty one, turning a ~1s migration
// replay into a ~10ms catalog copy. Unset (the default) keeps the historical
// behaviour, so a developer's `go test ./...` needs no extra preparation.
//
// CREATE DATABASE ... TEMPLATE copies everything database-local: schema,
// extensions, RLS policies - and ROWS. Whatever sits in the template's tables
// lands in every clone, so a template must be built from migrations alone and
// never from a seeded or restored database, unless every test is meant to see
// that data.
//
// What it does NOT copy is cluster-global: roles, and the role-level settings
// and grants attached to them. Migrations that create them (the ai_readonly
// ROLE behind the RLS policies, for one) therefore have to be run against the
// same cluster the tests use, not just into the template.
//
// Set datallowconn = false on the template once it is built, the way template0
// protects itself. CREATE DATABASE ... TEMPLATE fails outright while any
// backend is connected to the source, and the backend nobody remembers is
// autovacuum.
const TemplateDBEnv = "ITF_TEMPLATE_DB"

// AutoTemplateEnv turns the automatic migrated template off when set to "0",
// "false" or "off".
//
// With MigrationApplyOnce and no explicit template, a harness by default
// migrates one template database per migration set (named after the hash of
// the migration files, shared by every test binary on the cluster and kept
// between runs) and clones each test database from it with CREATE DATABASE ...
// TEMPLATE. Turning it off restores a full migration replay into every test
// database.
const AutoTemplateEnv = "ITF_AUTO_TEMPLATE"

type IsolationMode string

const (
	IsolationRollback  IsolationMode = "rollback"
	IsolationCommitted IsolationMode = "committed"
)

type SeedPolicy string

const (
	SeedNone           SeedPolicy = "none"
	SeedOncePerHarness SeedPolicy = "once_per_harness"
	SeedPerTest        SeedPolicy = "per_test"
)

type PoolConfig struct {
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

type DatabaseConfig struct {
	Provisioning ProvisioningMode
	Cleanup      CleanupMode
	Pool         PoolConfig
}

type MigrationConfig struct {
	Policy MigrationPolicy
	// TemplateDB names a pre-migrated database to clone instead of creating an
	// empty one. Empty falls back to the [TemplateDBEnv] environment variable,
	// and then to creating an empty database.
	//
	// Cloning is orthogonal to Policy. With the default MigrationApplyOnce the
	// harness still runs the migrator over the clone, which plans zero
	// migrations and therefore costs almost nothing - and brings THIS CLONE
	// current when the template was built before the newest migration landed.
	// It does not touch the template: a stale template stays stale, and every
	// clone keeps paying for the missing migrations until it is rebuilt.
	// MigrationSkip drops even that, at the price of trusting the template.
	TemplateDB string
}

type TxConfig struct {
	LockTimeout      time.Duration
	IdleInTxTimeout  time.Duration
	StatementTimeout time.Duration
}

type IsolationConfig struct {
	Mode IsolationMode
	Tx   TxConfig
}

type SeedConfig struct {
	Policy SeedPolicy
	Run    func(ctx context.Context, app application.Application) error
}

type ContextConfig struct {
	User     user.User
	TenantID *uuid.UUID
	Locales  []string
}

type HarnessConfig struct {
	Name       string
	Components []composition.Component
	// Source is optional; forwarded to SetupApplication for ProvideConfig[T].
	Source config.Source
	// Capabilities controls which composition capabilities are active when
	// the harness compiles its container. Empty defaults to the historical
	// behaviour of [CapabilityAPI, CapabilityWorker]. Set to a narrower
	// subset (e.g. just CapabilityAPI) to test capability gating — useful
	// for verifying that worker-only contributions (NATS consumers,
	// periodic-task managers, file-locked indices, etc.) stay inactive in
	// API-only contexts.
	Capabilities []composition.Capability
	Database     DatabaseConfig
	Migration    MigrationConfig
	Isolation    IsolationConfig
	Seed         SeedConfig
	Context      ContextConfig
}

type Scope struct {
	Ctx  context.Context
	Pool *pgxpool.Pool
	Tx   pgx.Tx
	// TxConfig carries the isolation transaction settings so consumers that
	// replace the scope transaction (TestEnvironment.CommitTx / FreshTx) can
	// reapply them; the settings themselves only take effect per transaction.
	TxConfig  TxConfig
	App       application.Application
	Container *composition.Container
	Tenant    *composables.Tenant
	User      user.User
}

type Harness interface {
	Scope(tb testing.TB) *Scope
	Close() error
}

type harnessImpl struct {
	cfg       HarnessConfig
	state     *harnessState
	shared    bool
	closed    bool
	mu        sync.RWMutex
	closeErr  error
	closeDone chan struct{}
}

type harnessState struct {
	key       string
	dbName    string
	pool      *pgxpool.Pool
	app       application.Application
	container *composition.Container
	tenant    *composables.Tenant
	baseCtx   context.Context
	closeOnce sync.Once
}

type harnessManager struct {
	mu      sync.Mutex
	entries map[string]*managedHarnessState
}

type managedHarnessState struct {
	state   *harnessState
	refs    int
	closing bool
	cond    *sync.Cond
}

type schemaReadinessQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var sharedHarnessManager = &harnessManager{
	entries: map[string]*managedHarnessState{},
}

func NewHarness(tb testing.TB, cfg HarnessConfig) Harness {
	tb.Helper()
	h := OpenHarness(tb, cfg)
	tb.Cleanup(func() { _ = h.Close() })
	return h
}

// OpenHarness creates a harness whose lifetime is managed by its caller.
// Close it after all scopes have finished; each scope still owns its rollback.
func OpenHarness(tb testing.TB, cfg HarnessConfig) Harness {
	tb.Helper()

	cfg = normalizeHarnessConfig(tb, cfg)
	key := buildHarnessKey(cfg)

	if cfg.Database.Provisioning == ProvisioningPerTestDatabase {
		state, err := createHarnessState(key, cfg, true)
		if err != nil {
			tb.Fatalf("failed to create per-test harness: %v", err)
		}
		h := &harnessImpl{cfg: cfg, state: state, shared: false}
		return h
	}

	state, err := sharedHarnessManager.getOrCreate(key, cfg)
	if err != nil {
		tb.Fatalf("failed to create shared harness: %v", err)
	}

	h := &harnessImpl{cfg: cfg, state: state, shared: true}
	return h
}

func (h *harnessImpl) Scope(tb testing.TB) *Scope {
	tb.Helper()

	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed {
		tb.Fatal("cannot create a scope from a closed harness")
	}

	ctx := h.state.baseCtx
	if h.cfg.Context.User != nil {
		ctx = composables.WithUser(ctx, h.cfg.Context.User)
		ctx = TestExecution(ctx)
	} else {
		ctx = history.SystemExecution(ctx, "itf", "Integration test")
	}
	switch h.cfg.Isolation.Mode {
	case IsolationCommitted:
		if h.cfg.Seed.Policy == SeedPerTest && h.cfg.Seed.Run != nil {
			if err := composables.InTx(ctx, func(seedCtx context.Context) error {
				return h.cfg.Seed.Run(seedCtx, h.state.app)
			}); err != nil {
				tb.Fatalf("failed to run per-test seed in committed mode: %v", err)
			}
		}
		return &Scope{
			Ctx:       ctx,
			Pool:      h.state.pool,
			App:       h.state.app,
			Container: h.state.container,
			Tenant:    h.state.tenant,
			User:      h.cfg.Context.User,
		}
	case IsolationRollback:
		tx, err := h.state.pool.Begin(ctx)
		if err != nil {
			tb.Fatalf("failed to begin rollback scope transaction: %v", err)
		}
		tx = repo.NewGuardedTx(tx)

		scopeCtx := ScopeTx(ctx, tx)
		if err := applyTxSettings(scopeCtx, tx, h.cfg.Isolation.Tx); err != nil {
			_ = tx.Rollback(scopeCtx)
			tb.Fatalf("failed to apply rollback scope tx settings: %v", err)
		}

		if h.cfg.Seed.Policy == SeedPerTest && h.cfg.Seed.Run != nil {
			if err := h.cfg.Seed.Run(scopeCtx, h.state.app); err != nil {
				_ = tx.Rollback(scopeCtx)
				tb.Fatalf("failed to run per-test seed: %v", err)
			}
		}

		rollbackOnCleanup(tb, scopeCtx, tx)

		return &Scope{
			Ctx:       scopeCtx,
			Pool:      h.state.pool,
			Tx:        tx,
			TxConfig:  h.cfg.Isolation.Tx,
			App:       h.state.app,
			Container: h.state.container,
			Tenant:    h.state.tenant,
			User:      h.cfg.Context.User,
		}
	default:
		tb.Fatalf("unsupported isolation mode: %s", h.cfg.Isolation.Mode)
		return nil
	}
}

func (h *harnessImpl) Close() error {
	h.mu.Lock()
	if h.closed {
		done := h.closeDone
		h.mu.Unlock()
		if done != nil {
			<-done
		}
		h.mu.Lock()
		err := h.closeErr
		h.mu.Unlock()
		return err
	}
	h.closed = true
	done := make(chan struct{})
	h.closeDone = done
	h.mu.Unlock()

	var err error
	if h.shared {
		err = sharedHarnessManager.close(h.state.key, h.cfg.Database.Cleanup)
	} else {
		err = h.state.close(h.cfg.Database.Cleanup)
	}

	h.mu.Lock()
	h.state = nil
	h.cfg = HarnessConfig{}
	h.closeErr = err
	h.closeDone = nil
	close(done)
	h.mu.Unlock()
	return err
}

func (m *harnessManager) getOrCreate(key string, cfg HarnessConfig) (*harnessState, error) {
	m.mu.Lock()

	for {
		if entry, ok := m.entries[key]; ok {
			for entry.closing {
				entry.cond.Wait()
			}
			if m.entries[key] != entry {
				continue
			}
			if entry.state == nil {
				delete(m.entries, key)
				continue
			}
			entry.refs++
			m.mu.Unlock()
			return entry.state, nil
		}

		entry := &managedHarnessState{
			refs:    1,
			closing: true,
			cond:    sync.NewCond(&m.mu),
		}
		m.entries[key] = entry
		m.mu.Unlock()

		state, err := createHarnessState(key, cfg, false)

		m.mu.Lock()
		if err != nil {
			delete(m.entries, key)
			entry.closing = false
			entry.cond.Broadcast()
			m.mu.Unlock()
			return nil, err
		}

		entry.state = state
		entry.closing = false
		entry.cond.Broadcast()
		m.mu.Unlock()
		return state, nil
	}
}

func (m *harnessManager) close(key string, cleanup CleanupMode) error {
	m.mu.Lock()
	entry, ok := m.entries[key]
	if !ok {
		m.mu.Unlock()
		return nil
	}

	for entry.closing {
		entry.cond.Wait()
	}

	// Waiting released the lock, so the entry this call is holding may have been
	// settled meanwhile - by another closer, or by a failed getOrCreate, which
	// drops the entry from the map and leaves its state nil. Either way there is
	// no state left to release, and dereferencing it below is a nil panic in the
	// harness teardown of whatever test happened to be last.
	if entry.state == nil || m.entries[key] != entry {
		m.mu.Unlock()
		return nil
	}

	entry.refs--
	if entry.refs > 0 {
		m.mu.Unlock()
		return nil
	}

	entry.closing = true
	m.mu.Unlock()

	err := entry.state.close(cleanup)

	m.mu.Lock()
	delete(m.entries, key)
	entry.state = nil
	entry.closing = false
	entry.cond.Broadcast()
	m.mu.Unlock()

	return err
}

func (s *harnessState) close(cleanup CleanupMode) error {
	var closeErr error
	s.closeOnce.Do(func() {
		defer func() {
			s.app = nil
			s.container = nil
			s.pool = nil
			s.tenant = nil
			s.baseCtx = nil
		}()
		if s.app != nil {
			closeErr = mergeCloseErrors(closeErr, closeApplication(s.app, s.container))
		}
		if s.pool != nil {
			s.pool.Close()
		}
		if cleanup == CleanupDropOnExit {
			db := LoadDBConfigFromEnv()
			if err := DropDBE(s.dbName, db); err != nil {
				closeErr = mergeCloseErrors(closeErr, serrors.WrapContext(opDropDB, err, "drop database on close"))
			}
		}
	})
	return closeErr
}

func mergeCloseErrors(existing, next error) error {
	if next == nil {
		return existing
	}
	if existing == nil {
		return next
	}
	return errors.Join(existing, next)
}

func createHarnessState(key string, cfg HarnessConfig, isPerTest bool) (*harnessState, error) {
	db := LoadDBConfigFromEnv()

	dbName := buildDBName(cfg.Name, key, isPerTest)
	template := cfg.Migration.TemplateDB
	autoTemplate := false
	var autoTemplateIDs []string
	if template == "" && cfg.Migration.Policy == MigrationApplyOnce && autoTemplateEnabled() {
		name, ids, err := ensureAutoTemplate(context.Background(), db, cfg.Source)
		if err != nil {
			return nil, serrors.WrapContext(opCreateDB, err, "build migrated template")
		}
		template, autoTemplate, autoTemplateIDs = name, name != "", ids
	}
	if err := CreateDBFromTemplateE(dbName, template, db); err != nil {
		return nil, serrors.WrapContext(opCreateDB, err, "create database")
	}

	pool, err := newPoolWithConfig(DBOpts(dbName, db), cfg.Database.Pool)
	if err != nil {
		if cleanupErr := DropDBE(dbName, db); cleanupErr != nil {
			return nil, serrors.WrapContext(opCreatePool, cleanupErr, "cleanup database after pool creation failure")
		}
		return nil, serrors.WrapContext(opCreatePool, err, "create pool")
	}

	// The migration policy runs before the start hooks, not after them: a hook
	// that reads its tables at start must find them (see setupApplicationWithSource).
	migrate := func(ctx context.Context, app application.Application) error {
		if cfg.Migration.Policy == MigrationApplyOnce && !autoTemplate {
			// Serialize concurrent migration runs across all parallel harnesses
			// by holding an advisory lock on the shared "postgres" admin DB for
			// the whole run; the per-test pool below applies the migrations.
			return withMigrationAdvisoryLock(db, func() error {
				return runMigrationPolicy(ctx, pool, app, cfg.Migration)
			})
		}
		if autoTemplate {
			// A clone of the auto template already carries exactly this
			// migration set (the template is named after its hash), so its
			// history is checked, not migrated again. Running the migrator here
			// would also be wrong, not just slow: the clone gets the template's
			// database settings, and a migration that changed search_path
			// would send the migrator's unqualified ledger lookup to another
			// schema, where it would replay everything.
			return verifyAutoClone(ctx, pool, autoTemplateIDs)
		}
		return runMigrationPolicy(ctx, pool, app, cfg.Migration)
	}
	app, container, err := setupApplicationWithSource(pool, nil, cfg.Components, cfg.Source, migrate, cfg.Capabilities...)
	if err != nil {
		pool.Close()
		_ = DropDBE(dbName, db)
		return nil, serrors.WrapContext(opSetupApplication, err, "setup application")
	}

	tenant, err := resolveTenant(context.Background(), pool, cfg.Context.TenantID)
	if err != nil {
		closeErr := closeApplication(app, container)
		pool.Close()
		_ = DropDBE(dbName, db)
		if closeErr != nil {
			return nil, serrors.WrapContext(opResolveTenant, closeErr, "failed to close controllers before tenant resolve failure")
		}
		return nil, serrors.WrapContext(opResolveTenant, err, "resolve tenant")
	}

	baseCtx := buildBaseContext(pool, app, container, tenant, cfg.Context)

	if cfg.Seed.Policy == SeedOncePerHarness && cfg.Seed.Run != nil {
		if err := composables.InTx(baseCtx, func(seedCtx context.Context) error {
			return cfg.Seed.Run(seedCtx, app)
		}); err != nil {
			closeErr := closeApplication(app, container)
			pool.Close()
			_ = DropDBE(dbName, db)
			if closeErr != nil {
				return nil, serrors.WrapContext(opOncePerHarnessSeed, closeErr, "failed to close controllers before seed failure")
			}
			return nil, serrors.WrapContext(opOncePerHarnessSeed, err, "once-per-harness seed")
		}
	}

	return &harnessState{
		key:       key,
		dbName:    dbName,
		pool:      pool,
		app:       app,
		container: container,
		tenant:    tenant,
		baseCtx:   baseCtx,
	}, nil
}

func normalizeHarnessConfig(tb testing.TB, cfg HarnessConfig) HarnessConfig {
	tb.Helper()
	if cfg.Database.Provisioning == "" {
		cfg.Database.Provisioning = ProvisioningSharedPerPackage
	}
	if cfg.Name == "" {
		if cfg.Database.Provisioning == ProvisioningSharedPerPackage {
			cfg.Name = inferSharedHarnessName()
			if cfg.Name == "" {
				cfg.Name = "itf_harness_shared"
			}
		} else {
			cfg.Name = "itf_harness_" + tb.Name()
		}
	}
	if cfg.Database.Cleanup == "" {
		cfg.Database.Cleanup = CleanupDropOnExit
	}
	if cfg.Migration.Policy == "" {
		cfg.Migration.Policy = MigrationApplyOnce
	}
	if cfg.Migration.TemplateDB == "" {
		cfg.Migration.TemplateDB = os.Getenv(TemplateDBEnv)
	}
	if cfg.Isolation.Mode == "" {
		cfg.Isolation.Mode = IsolationRollback
	}
	if cfg.Seed.Policy == "" {
		cfg.Seed.Policy = SeedNone
	}
	if len(cfg.Context.Locales) == 0 {
		cfg.Context.Locales = []string{"en"}
	}
	return cfg
}

func inferSharedHarnessName() string {
	const defaultName = "itf_harness_shared"

	for depth := 2; ; depth++ {
		_, file, _, ok := runtime.Caller(depth)
		if !ok || file == "" {
			return defaultName
		}
		dir := filepath.Dir(file)
		if !strings.Contains(dir, "/pkg/itf") {
			// Hash the caller path so different packages that share a folder name do not collide.
			hash := sha1.Sum([]byte(dir))
			return fmt.Sprintf("itf_harness_shared_%s", hex.EncodeToString(hash[:])[:8])
		}
	}
}

func buildHarnessKey(cfg HarnessConfig) string {
	componentTypes := make([]string, 0, len(cfg.Components))
	for _, component := range cfg.Components {
		componentTypes = append(componentTypes, reflect.TypeOf(component).String())
	}

	return fmt.Sprintf(
		"name=%s|components=%v|prov=%s|migrate=%s|template=%s|iso=%s|cleanup=%s|seed=%s|pool=%d/%d/%s/%s|tx=%s/%s/%s|tenant=%s|locales=%v",
		cfg.Name,
		componentTypes,
		cfg.Database.Provisioning,
		cfg.Migration.Policy,
		cfg.Migration.TemplateDB,
		cfg.Isolation.Mode,
		cfg.Database.Cleanup,
		cfg.Seed.Policy,
		cfg.Database.Pool.MaxConns,
		cfg.Database.Pool.MinConns,
		cfg.Database.Pool.MaxConnLifetime,
		cfg.Database.Pool.MaxConnIdleTime,
		cfg.Isolation.Tx.LockTimeout,
		cfg.Isolation.Tx.IdleInTxTimeout,
		cfg.Isolation.Tx.StatementTimeout,
		tenantID(cfg.Context.TenantID),
		cfg.Context.Locales,
	)
}

func tenantID(t *uuid.UUID) string {
	if t == nil {
		return ""
	}
	return t.String()
}

func buildDBName(base, key string, perTest bool) string {
	hash := sha1.Sum([]byte(key))
	suffix := hex.EncodeToString(hash[:])[:8]
	if perTest {
		return fmt.Sprintf("%s_%s_%s", base, suffix, uuid.New().String()[:8])
	}
	return fmt.Sprintf("%s_%s", base, suffix)
}

func runMigrationPolicy(ctx context.Context, pool schemaReadinessQuerier, app application.Application, cfg MigrationConfig) error {
	switch cfg.Policy {
	case MigrationApplyOnce:
		// Cross-process serialization is handled by the caller
		// (createHarnessState) via withMigrationAdvisoryLock on the shared
		// "postgres" admin DB; a lock on this per-test pool would be
		// database-local and would not serialize sibling harnesses.
		return app.Migrations().Run(ctx)
	case MigrationSkip:
		if pool == nil {
			return serrors.New(serrors.Invalid, "schema readiness requires a database pool").WithOp(opSchemaReadiness)
		}
		return ensureSchemaReady(ctx, pool)
	default:
		return serrors.New(serrors.Invalid, fmt.Sprintf("unsupported migration policy: %s", cfg.Policy)).WithOp(opRunMigrationPolicy)
	}
}

func ensureSchemaReady(ctx context.Context, pool schemaReadinessQuerier) error {
	const query = `
		SELECT EXISTS(
			SELECT 1
			FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name = 'gorp_migrations'
		)
	`
	var ok bool
	if err := pool.QueryRow(ctx, query).Scan(&ok); err != nil {
		return serrors.WrapContext(opSchemaReadiness, err, "schema readiness probe failed")
	}
	if !ok {
		return serrors.New(serrors.Invalid, "schema not ready: public.gorp_migrations is missing").WithOp(opSchemaReadiness)
	}
	return nil
}

func resolveTenant(ctx context.Context, pool *pgxpool.Pool, tenantID *uuid.UUID) (*composables.Tenant, error) {
	if tenantID == nil {
		return CreateTestTenant(ctx, pool)
	}
	t := &composables.Tenant{
		ID:     *tenantID,
		Name:   "Test Tenant " + tenantID.String()[:8],
		Domain: tenantID.String()[:8] + ".test.com",
	}
	_, err := pool.Exec(
		ctx,
		"INSERT INTO tenants (id, name, domain, created_at, updated_at) VALUES ($1, $2, $3, NOW(), NOW()) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, domain = EXCLUDED.domain, updated_at = NOW()",
		t.ID,
		t.Name,
		t.Domain,
	)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func buildBaseContext(pool *pgxpool.Pool, app application.Application, container *composition.Container, tenant *composables.Tenant, cfg ContextConfig) context.Context {
	ctx := context.Background()
	ctx = composables.WithPool(ctx, pool)
	ctx = composables.WithTenantID(ctx, tenant.ID)
	ctx = composables.WithParams(ctx, DefaultParams())
	ctx = composables.WithSession(ctx, MockSession())
	ctx = context.WithValue(ctx, constants.AppKey, app)
	if container != nil {
		ctx = context.WithValue(ctx, constants.ContainerKey, container)
	}

	locale := "en"
	if len(cfg.Locales) > 0 && cfg.Locales[0] != "" {
		locale = cfg.Locales[0]
	}
	localizer := i18n.NewLocalizer(app.Bundle(), locale)
	ctx = intl.WithLocalizer(ctx, localizer)
	return ctx
}

func applyTxSettings(ctx context.Context, tx pgx.Tx, cfg TxConfig) error {
	lockTimeout := cfg.LockTimeout
	if lockTimeout == 0 {
		lockTimeout = 2 * time.Second
	}
	idleTimeout := cfg.IdleInTxTimeout
	if idleTimeout == 0 {
		idleTimeout = 60 * time.Second
	}

	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL lock_timeout = '%d'", lockTimeout.Milliseconds())); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL idle_in_transaction_session_timeout = '%d'", idleTimeout.Milliseconds())); err != nil {
		return err
	}
	if cfg.StatementTimeout > 0 {
		if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%d'", cfg.StatementTimeout.Milliseconds())); err != nil {
			return err
		}
	}

	return nil
}

func newPoolWithConfig(dbOpts string, cfg PoolConfig) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	parsed, err := pgxpool.ParseConfig(dbOpts)
	if err != nil {
		return nil, err
	}

	parsed.MaxConns = 4
	parsed.MinConns = 0
	parsed.MaxConnLifetime = 5 * time.Minute
	parsed.MaxConnIdleTime = 30 * time.Second

	if cfg.MaxConns > 0 {
		parsed.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns > 0 {
		parsed.MinConns = cfg.MinConns
	}
	if cfg.MaxConnLifetime > 0 {
		parsed.MaxConnLifetime = cfg.MaxConnLifetime
	}
	if cfg.MaxConnIdleTime > 0 {
		parsed.MaxConnIdleTime = cfg.MaxConnIdleTime
	}

	return pgxpool.NewWithConfig(ctx, parsed)
}

func closeControllers(controllers []application.Controller) error {
	var closeErr error
	for _, controller := range controllers {
		closer, ok := controller.(controllerCloser)
		if !ok {
			continue
		}
		if err := closer.Close(); err != nil {
			closeErr = mergeCloseErrors(
				closeErr, serrors.WrapContext(opCloseControllers, err, fmt.Sprintf("failed to close controller %T", controller)),
			)
		}
	}
	return closeErr
}

func closeApplication(app application.Application, container *composition.Container) error {
	if app == nil {
		return nil
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	controllers := app.Controllers()
	var closeErr error
	if container != nil {
		closeErr = composition.Stop(stopCtx, container)
	}
	if binder, ok := app.(application.RuntimeBinder); ok {
		binder.DetachRuntimeSource()
	}
	return mergeCloseErrors(closeErr, closeControllers(controllers))
}
