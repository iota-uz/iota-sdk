package sql_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// A table may be named anything but NUL. The describer's sample query must
// read that table, not SQL spelled in its name.
func TestSchemaDescriber_SampleRowsQuoteTheTableName(t *testing.T) {
	t.Parallel()
	pool := requirePostgresPool(t)
	ctx := context.Background()

	schema := "sample_quote_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	hostile := `orders" CROSS JOIN pg_roles --`
	relation := pgx.Identifier{schema, hostile}.Sanitize()
	for _, stmt := range []string{
		`CREATE SCHEMA ` + pgx.Identifier{schema}.Sanitize(),
		`CREATE TABLE ` + pgx.Identifier{schema, "orders"}.Sanitize() + ` (id int)`,
		`INSERT INTO ` + pgx.Identifier{schema, "orders"}.Sanitize() + ` VALUES (1), (2)`,
		`CREATE TABLE ` + relation + ` (id int)`,
		`INSERT INTO ` + relation + ` VALUES (7)`,
	} {
		_, err := pool.Exec(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP SCHEMA `+pgx.Identifier{schema}.Sanitize()+` CASCADE`)
	})

	executor := bichatsql.NewSafeQueryExecutor(pool, bichatsql.BIChatDefaults(nil)...)
	describer := bichatsql.NewQueryExecutorSchemaDescriber(executor,
		bichatsql.WithDescribeSchemaAllowlist([]string{schema}),
		bichatsql.WithDescribeSampleRows(2),
	)
	desc, err := describer.SchemaDescribe(ctx, hostile)
	require.NoError(t, err)
	require.Equal(t, hostile, desc.Name)
	require.Len(t, desc.SampleRows, 1, "%v", desc.SampleRows)
	require.Len(t, desc.SampleRows[0], 1, "%v", desc.SampleRows[0])
	require.Equal(t, "7", fmt.Sprint(desc.SampleRows[0]["id"]))

	desc, err = describer.SchemaDescribe(ctx, schema+"."+hostile)
	require.NoError(t, err)
	require.Len(t, desc.SampleRows, 1, "%v", desc.SampleRows)
}

// The newly accepted spellings are ones PostgreSQL runs as one statement.
func TestSafeQueryExecutor_RunsTokenBoundariesPostgreSQLAccepts(t *testing.T) {
	t.Parallel()
	pool := requirePostgresPool(t)
	executor := bichatsql.NewSafeQueryExecutor(pool, bichatsql.BIChatDefaults(nil)...)
	for _, query := range []string{
		`; SELECT 1`,
		`;; SELECT 1;`,
		`WITH lo_summary(n) AS (SELECT 1) SELECT n FROM lo_summary`,
		`WITH lo_summary(n) AS(SELECT 1) SELECT n FROM lo_summary`,
		"WITH lo_summary(n)\vAS\vNOT\vMATERIALIZED\v(\vSELECT 1) SELECT n FROM lo_summary",
		`WITH a AS (SELECT 1), lo_rows(x, "y") AS NOT MATERIALIZED (VALUES (1, 2)) SELECT * FROM lo_rows`,
		`SELECT * FROM (VALUES (1)) AS pg_totals(n)`,
		`SELECT "a/*b" FROM (VALUES (1)) AS t("a/*b")`,
		"SELECT current_setting(-- time zone\n'TimeZone')",
		`SELECT 'C:\path' AS p, 'pg_class' AS label`,
		`SELECT t."currval total" FROM (VALUES (1)) AS t("currval total")`,
		"SELECT E'first'\n       'it\\'s; fine' AS v",
	} {
		res, err := executor.ExecuteQuery(context.Background(), query, nil, 0)
		require.NoError(t, err, query)
		require.Equal(t, 1, res.RowCount, query)
	}
	res, err := executor.ExecuteQuery(context.Background(), "SELECT E'first'\n       'it\\'s; fine' AS v", nil, 0)
	require.NoError(t, err)
	require.Equal(t, "firstit's; fine", fmt.Sprint(res.Rows[0][0]))
}
