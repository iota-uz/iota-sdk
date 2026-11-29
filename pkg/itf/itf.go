// Package itf provides this package.
package itf

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/jackc/pgx/v5"
)

// Setup creates a new test harness with database and application setup
func Setup(tb testing.TB, opts ...Option) *TestEnvironment {
	tb.Helper()
	return newTestContext().applyOptions(opts...).Build(tb)
}

// Excel creates a new Excel file builder
func Excel() *TestExcelBuilder {
	return NewTestExcelBuilder()
}

// User creates a test user with the given permissions
func User(permissions ...permission.Permission) user.User {
	r := role.New(
		"admin",
		role.WithID(1),
		role.WithPermissions(permissions),
		role.WithCreatedAt(time.Now()),
		role.WithUpdatedAt(time.Now()),
		role.WithTenantID(uuid.Nil), // tenant_id will be set correctly in repository
	)

	email, err := internet.NewEmail("test@example.com")
	if err != nil {
		panic(err)
	}

	return user.New(
		"", // firstName
		"", // lastName
		email,
		"", // uiLanguage
		user.WithID(1),
		user.WithRoles([]role.Role{r}),
		user.WithCreatedAt(time.Now()),
		user.WithUpdatedAt(time.Now()),
	)
}

// Transaction begins a new transaction for testing
func Transaction(tb testing.TB, env *TestEnvironment) pgx.Tx {
	tb.Helper()
	tx, err := env.Pool.Begin(env.Ctx)
	if err != nil {
		tb.Fatalf("Failed to begin transaction: %v", err)
	}
	rollbackOnCleanup(tb, env.Ctx, tx)
	return tx
}

func rollbackOnCleanup(tb testing.TB, ctx context.Context, tx pgx.Tx) {
	tb.Helper()
	type rollbackState struct {
		ctx context.Context
		tx  pgx.Tx
	}
	pending := rollbackState{ctx: ctx, tx: tx}
	tb.Cleanup(func() {
		rollback := pending
		// testing can retain cleanup closures after they have run.
		pending = rollbackState{}
		if err := rollback.tx.Rollback(rollback.ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			tb.Logf("warning: failed to roll back transaction: %v", err)
		}
	})
}

// Option configures the test setup
type Option func(*TestContext)

// WithComponents adds composition components to the test context.
func WithComponents(components ...composition.Component) Option {
	return func(tc *TestContext) {
		tc.components = append(tc.components, components...)
	}
}

// WithDatabase sets a custom database name
func WithDatabase(name string) Option {
	return func(tc *TestContext) {
		tc.dbName = name
	}
}

// WithTemplateDatabase clones the test database from a pre-migrated template
// instead of creating an empty one and replaying migrations. Overrides the
// [TemplateDBEnv] environment variable, which is the usual way to switch a
// whole CI run over; reach for this option when one suite needs a different
// template from the rest.
func WithTemplateDatabase(name string) Option {
	return func(tc *TestContext) {
		tc.templateDB = name
	}
}

// WithUser sets the default user for the test context
func WithUser(u user.User) Option {
	return func(tc *TestContext) {
		tc.user = u
	}
}

// WithSource attaches a config.Source to the test context so that components
// calling composition.ProvideConfig[T] inside their Build method can load typed
// configuration. Intended for tests that need to inject config values without
// relying on environment variables or the legacy configuration.Use() singleton.
func WithSource(src config.Source) Option {
	return func(tc *TestContext) {
		tc.source = src
	}
}

// WithCapabilities sets the composition capabilities used when compiling the
// test container. When unset (the default) the harness compiles with the
// historical [CapabilityAPI, CapabilityWorker] pair. Pass a narrower subset
// to verify capability gating — for example, compile with CapabilityAPI only
// to assert that worker-only contributions (NATS consumers, periodic tasks,
// file-locked indices, etc.) stay inactive in API/CLI contexts.
func WithCapabilities(caps ...composition.Capability) Option {
	return func(tc *TestContext) {
		tc.capabilities = append(tc.capabilities[:0], caps...)
	}
}

// applyOptions applies all options to the test context
func (tc *TestContext) applyOptions(opts ...Option) *TestContext {
	for _, opt := range opts {
		opt(tc)
	}
	return tc
}
