package application_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func TestEmployeeJobFieldsMigration(t *testing.T) {
	const baselineID = "changes-0001-baseline.sql"
	const jobFieldsID = "changes-1798900000-employee-job-fields.sql"
	files := map[string]string{}
	for _, id := range []string{baselineID, jobFieldsID} {
		body, err := os.ReadFile(filepath.Join(sdkMigrationsDir, id))
		require.NoError(t, err)
		files[id] = string(body)
	}

	ctx := context.Background()
	db := newScratchDatabase(t, itf.LoadDBConfigFromEnv(), "employee_job_fields")
	require.NoError(t, newManager(db.pool, writeMigrations(t, map[string]string{baselineID: files[baselineID]})).Run(ctx))
	_, err := db.pool.Exec(ctx, `
		WITH tenant AS (INSERT INTO tenants (name) VALUES ('Employee job fields') RETURNING id)
		INSERT INTO employees (tenant_id, first_name, last_name, email, salary, hourly_rate, coefficient)
		SELECT id, 'Alice', 'Doe', 'alice@example.com', 1000, 0, 0 FROM tenant`)
	require.NoError(t, err)
	fileNode := func() uint32 {
		var node uint32
		require.NoError(t, db.pool.QueryRow(ctx, `SELECT pg_relation_filenode('employees')`).Scan(&node))
		return node
	}
	before := fileNode()

	// An application copy of the migration has its own ID and runs as well.
	files["changes-1798900001-application-copy.sql"] = files[jobFieldsID]
	require.NoError(t, newManager(db.pool, writeMigrations(t, files)).Run(ctx))
	require.Equal(t, before, fileNode(), "the table is not rewritten")
	var empty bool
	require.NoError(t, db.pool.QueryRow(ctx, `SELECT level IS NULL AND employment_status IS NULL FROM employees`).Scan(&empty))
	require.True(t, empty)
}
