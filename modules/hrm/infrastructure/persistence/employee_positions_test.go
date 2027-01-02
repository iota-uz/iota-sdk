package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/currency"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/hrm/domain/aggregates/employee"
	"github.com/iota-uz/iota-sdk/modules/hrm/domain/entities/position"
	"github.com/iota-uz/iota-sdk/modules/hrm/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func positionNames(e employee.Employee) []string {
	names := make([]string, 0, len(e.Positions()))
	for _, p := range e.Positions() {
		names = append(names, p.Name)
	}
	return names
}

func TestEmployeeRepository_JobInfo(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	require.NoError(t, corepersistence.NewCurrencyRepository().Create(f.Ctx, currency.USD))
	repo, positions := persistence.NewEmployeeRepository(), persistence.NewPositionRepository()

	created := createEmployee(t, f.Ctx, repo, "Alice", "alice@example.com", nil)
	assert.Empty(t, created.Level())
	assert.Empty(t, created.EmploymentStatus())
	assert.NotNil(t, created.Positions(), "a loaded employee knows its positions")
	assert.Empty(t, created.Positions())

	driver, isNew, err := positions.FindOrCreate(f.Ctx, "Driver")
	require.NoError(t, err)
	require.True(t, isNew)
	again, isNew, err := positions.FindOrCreate(f.Ctx, "Driver")
	require.NoError(t, err)
	require.False(t, isNew)
	require.Equal(t, driver.ID, again.ID)

	reload := func() employee.Employee {
		got, err := repo.GetByID(f.Ctx, created.ID())
		require.NoError(t, err)
		return got
	}
	require.NoError(t, repo.Update(f.Ctx, created.UpdateJobInfo([]*position.Position{driver}, employee.LevelSenior, employee.EmploymentPartTime)))
	got := reload()
	assert.Equal(t, employee.LevelSenior, got.Level())
	assert.Equal(t, employee.EmploymentPartTime, got.EmploymentStatus())
	assert.Equal(t, []string{"Driver"}, positionNames(got))

	require.NoError(t, repo.Update(f.Ctx, got.UpdateJobInfo(nil, got.Level(), got.EmploymentStatus())))
	assert.Equal(t, []string{"Driver"}, positionNames(reload()), "unknown positions keep the stored ones")

	otherTenant, err := itf.CreateTestTenant(f.Ctx, f.Pool)
	require.NoError(t, err)
	otherCtx := composables.WithTenantID(f.Ctx, otherTenant.ID)
	foreign, isNew, err := positions.FindOrCreate(otherCtx, "Driver")
	require.NoError(t, err)
	require.True(t, isNew, "a position belongs to one tenant")

	refused := got.UpdateJobInfo([]*position.Position{driver, foreign}, got.Level(), got.EmploymentStatus())
	err = repo.Update(f.Ctx, refused)
	require.ErrorIs(t, err, employee.ErrInvalidPosition)
	require.Equal(t, "Position", serrors.FieldsOf(err)[0].Field)
	_, err = repo.Create(otherCtx, refused)
	require.ErrorIs(t, err, employee.ErrInvalidPosition)
	assert.Equal(t, []string{"Driver"}, positionNames(reload()))
}

func TestPositionRepository_FindOrCreate_ConcurrentCallsShareOnePosition(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	f.CommitTx(t)
	repo := persistence.NewPositionRepository()
	name := "Position " + uuid.NewString()
	base := composables.WithTenantID(composables.WithPool(context.Background(), f.Pool), f.TenantID())

	first, err := f.Pool.Begin(base)
	require.NoError(t, err)
	created, isNew, err := repo.FindOrCreate(composables.WithTx(base, first), name)
	require.NoError(t, err)
	require.True(t, isNew)

	type result struct {
		p     *position.Position
		isNew bool
		err   error
	}
	done := make(chan result, 1)
	go func() {
		var r result
		r.err = composables.InTx(base, func(ctx context.Context) error {
			var err error
			r.p, r.isNew, err = repo.FindOrCreate(ctx, name)
			return err
		})
		done <- r
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := f.Pool.QueryRow(base, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%INSERT INTO positions%')`).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 20*time.Millisecond)
	require.NoError(t, first.Commit(base))

	r := <-done
	require.NoError(t, r.err)
	require.False(t, r.isNew)
	require.Equal(t, created.ID, r.p.ID)
}
