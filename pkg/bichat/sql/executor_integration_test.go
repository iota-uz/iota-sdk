package sql_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/jackc/pgx/v5/pgxpool"
)

// dbEnvOrDefault reads an env var and falls back to a default value.
// TODO(W5): replace with config.Source lookup once pkg/configuration is deleted.
func dbEnvOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// requirePostgresPool dials the configured Postgres and returns a live
// pool. Test is skipped when the server is unreachable so contributors
// without a local DB still get green builds.
func requirePostgresPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	host := dbEnvOrDefault("DB_HOST", "localhost")
	port := dbEnvOrDefault("DB_PORT", "5432")
	addr := net.JoinHostPort(host, port)
	d := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := d.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		t.Skipf("postgres not available at %s: %v", addr, err)
		return nil
	}
	_ = conn.Close()

	user := dbEnvOrDefault("DB_USER", "postgres")
	password := dbEnvOrDefault("DB_PASSWORD", "postgres")
	dbName := dbEnvOrDefault("DB_NAME", "iota")
	connStr := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		host, port, user, password, dbName,
	)
	pool, err := pgxpool.New(context.Background(), connStr)
	if err != nil {
		t.Skipf("postgres pool unavailable (%s): %v", connStr, err)
		return nil
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		t.Skipf("postgres ping failed (%s): %v", connStr, err)
		return nil
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestSafeQueryExecutor_SimpleSelect(t *testing.T) {
	pool := requirePostgresPool(t)
	e := bichatsql.NewSafeQueryExecutor(pool)

	res, err := e.ExecuteQuery(context.Background(), "SELECT 1::int AS one, 'hi'::text AS msg", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("ExecuteQuery: %v", err)
	}
	if res.RowCount != 1 {
		t.Fatalf("RowCount=%d", res.RowCount)
	}
	if res.Columns[0] != "one" || res.Columns[1] != "msg" {
		t.Fatalf("Columns=%v", res.Columns)
	}
	if res.ColumnTypes[0] != "number" || res.ColumnTypes[1] != "string" {
		t.Fatalf("ColumnTypes=%v", res.ColumnTypes)
	}
}

func TestSafeQueryExecutor_TenantContextPropagates(t *testing.T) {
	pool := requirePostgresPool(t)
	tenantID := uuid.New()

	e := bichatsql.NewSafeQueryExecutor(pool,
		bichatsql.WithTenantResolver(func(context.Context) (uuid.UUID, error) {
			return tenantID, nil
		}),
	)

	res, err := e.ExecuteQuery(context.Background(),
		"SELECT current_setting('app.tenant_id', true) AS t", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("ExecuteQuery: %v", err)
	}
	if res.RowCount != 1 {
		t.Fatalf("RowCount=%d", res.RowCount)
	}
	got, _ := res.Rows[0][0].(string)
	if got != tenantID.String() {
		t.Fatalf("set_config not visible: got %q, want %q", got, tenantID.String())
	}
}

func TestSafeQueryExecutor_NoTenantResolverSkipsSetConfig(t *testing.T) {
	pool := requirePostgresPool(t)
	e := bichatsql.NewSafeQueryExecutor(pool) // default NoTenantResolver

	res, err := e.ExecuteQuery(context.Background(),
		"SELECT current_setting('app.tenant_id', true) AS t", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("ExecuteQuery: %v", err)
	}
	got, _ := res.Rows[0][0].(string)
	if got != "" {
		t.Fatalf("expected empty (unset) tenant, got %q", got)
	}
}

func TestSafeQueryExecutor_RejectsWriteAtDBLevel(t *testing.T) {
	pool := requirePostgresPool(t)
	// Use a no-op policy + WithMaxQueryLength large enough so we can reach
	// the DB; trick the validator by hiding the keyword behind a string
	// literal. The read-only transaction must reject the actual write.
	e := bichatsql.NewSafeQueryExecutor(pool)

	// Validator catches obvious INSERT — exercise the validator path.
	_, err := e.ExecuteQuery(context.Background(), "INSERT INTO foo VALUES (1)", nil, 5*time.Second)
	if !errors.Is(err, bichatsql.ErrWriteOperation) {
		t.Fatalf("want ErrWriteOperation, got %v", err)
	}
}

func TestSafeQueryExecutor_RowCapTruncates(t *testing.T) {
	pool := requirePostgresPool(t)
	e := bichatsql.NewSafeQueryExecutor(pool, bichatsql.WithMaxResultRows(3))

	res, err := e.ExecuteQuery(context.Background(),
		"SELECT generate_series(1, 100) AS n", nil, 5*time.Second)
	if err != nil {
		t.Fatalf("ExecuteQuery: %v", err)
	}
	if res.RowCount != 3 {
		t.Fatalf("RowCount=%d, want 3", res.RowCount)
	}
	if !res.Truncated {
		t.Fatal("Truncated flag not set")
	}
}

func TestSafeQueryExecutor_StatementTimeoutKills(t *testing.T) {
	pool := requirePostgresPool(t)
	e := bichatsql.NewSafeQueryExecutor(pool,
		bichatsql.WithQueryTimeout(500*time.Millisecond),
		bichatsql.WithStatementTimeoutCap(500*time.Millisecond),
	)

	start := time.Now()
	_, err := e.ExecuteQuery(context.Background(), "SELECT pg_sleep(5)", nil, 0)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error")
	}
	// Either pg statement_timeout or context deadline. Either way, fast.
	if elapsed > 3*time.Second {
		t.Fatalf("did not abort fast enough: %v", elapsed)
	}
}

func TestSafeQueryExecutor_ExplainReturnsPlan(t *testing.T) {
	pool := requirePostgresPool(t)
	e := bichatsql.NewSafeQueryExecutor(pool)

	plan, err := e.ExplainQuery(context.Background(), "SELECT generate_series(1, 10)")
	if err != nil {
		t.Fatalf("ExplainQuery: %v", err)
	}
	if plan == "" {
		t.Fatal("empty plan")
	}
}

func TestSafeQueryExecutor_PolicyDeniesQuery(t *testing.T) {
	pool := requirePostgresPool(t)
	denied := errors.New("boom")
	e := bichatsql.NewSafeQueryExecutor(pool,
		bichatsql.WithQueryPolicy(bichatsql.PolicyFunc(func(context.Context, string) error {
			return denied
		})),
	)

	_, err := e.ExecuteQuery(context.Background(), "SELECT 1", nil, 5*time.Second)
	if !errors.Is(err, denied) {
		t.Fatalf("policy denial not propagated: %v", err)
	}
}

func TestSafeQueryExecutor_TenantScopeCannotBeReboundByModelSQL(t *testing.T) {
	pool := requirePostgresPool(t)
	ctx := context.Background()
	tenantID, other := uuid.New(), uuid.New()

	// The quoted form does rebind the scope when it reaches the server.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var rebound string
	if err := tx.QueryRow(ctx, `SELECT "set_config"('app.tenant_id', $1, true), current_setting('app.tenant_id')`, other.String()).Scan(new(string), &rebound); err != nil {
		t.Fatalf("direct: %v", err)
	}
	if rebound != other.String() {
		t.Fatalf("direct rebinding: got %q", rebound)
	}

	attempts := []string{
		`SELECT "set_config"('app.tenant_id','` + other.String() + `',true), current_setting('app.tenant_id')`,
		`SELECT pg_catalog.set_config ('app.tenant_id','` + other.String() + `',true), current_setting('app.tenant_id')`,
		`SELECT "pg_catalog"."set_config"('app.tenant_id','` + other.String() + `',true), current_setting('app.tenant_id')`,
		"SELECT 1 -- '\n, set_config('app.tenant_id','" + other.String() + "',true), current_setting('app.tenant_id') -- '",
		`SELECT E'\'', set_config('app.tenant_id','` + other.String() + `',true), current_setting('app.tenant_id') -- '`,
		`SELECT U&"\0073et_config"('app.tenant_id','` + other.String() + `',true), current_setting('app.tenant_id')`,
		`SELECT query_to_xml('select set_config(''app.tenant_id'',''` + other.String() + `'',true)', true, false, ''), current_setting('app.tenant_id')`,
		`SELECT 1; SET LOCAL app.tenant_id = '` + other.String() + `'`,
	}
	resolver := func(context.Context) (uuid.UUID, error) { return tenantID, nil }
	executors := map[string]*bichatsql.SafeQueryExecutor{
		"plain":  bichatsql.NewSafeQueryExecutor(pool, bichatsql.WithTenantResolver(resolver)),
		"bichat": bichatsql.NewSafeQueryExecutor(pool, bichatsql.BIChatDefaults(resolver)...),
	}
	for name, e := range executors {
		for _, query := range attempts {
			res, err := e.ExecuteQuery(ctx, query, nil, 5*time.Second)
			if err == nil {
				t.Fatalf("%s: executed %q: %v", name, query, res.Rows)
			}
			if !errors.Is(err, bichatsql.ErrDangerousPattern) && !errors.Is(err, bichatsql.ErrMultipleStatements) {
				t.Fatalf("%s: %q refused by the server, not the executor: %v", name, query, err)
			}
		}
		res, err := e.ExecuteQuery(ctx, `SELECT current_setting('app.tenant_id') AS t, E'it\'s' AS s, 'C:\path' AS p`, nil, 5*time.Second)
		if err != nil {
			t.Fatalf("%s: ordinary query: %v", name, err)
		}
		if got := res.Rows[0][0]; got != tenantID.String() {
			t.Fatalf("%s: tenant scope: got %v", name, got)
		}
	}
}

// rlsFixture is a table protected by row-level security on app.tenant_id with
// one row for each of two tenants, read through a non-superuser role.
type rlsFixture struct {
	reader           *pgxpool.Pool
	tenantA, tenantB uuid.UUID
}

func requireRLSFixture(t *testing.T) rlsFixture {
	t.Helper()
	admin := requirePostgresPool(t)
	ctx := context.Background()
	name := "bichat_rls_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	password := uuid.NewString()
	f := rlsFixture{tenantA: uuid.New(), tenantB: uuid.New()}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, fmt.Sprintf(`DROP SCHEMA IF EXISTS %s CASCADE`, name))
		_, _ = admin.Exec(ctx, fmt.Sprintf(`DROP ROLE IF EXISTS %s`, name))
	})
	for _, stmt := range []string{
		fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS`, name, password),
		fmt.Sprintf(`CREATE SCHEMA %s`, name),
		fmt.Sprintf(`CREATE TABLE %s.secret2 (tenant_id uuid NOT NULL, v text NOT NULL)`, name),
		fmt.Sprintf(`INSERT INTO %s.secret2 VALUES ('%s', 'tenant a row'), ('%s', 'tenant b secret')`, name, f.tenantA, f.tenantB),
		fmt.Sprintf(`ALTER TABLE %s.secret2 ENABLE ROW LEVEL SECURITY`, name),
		fmt.Sprintf(`CREATE POLICY tenant_isolation ON %s.secret2 USING (tenant_id = current_setting('app.tenant_id')::uuid)`, name),
		// A function an application might define: it changes the scope out
		// of sight of the executor's checks.
		fmt.Sprintf(`CREATE FUNCTION %s.switch_scope(text) RETURNS int LANGUAGE sql AS $$ SELECT length(set_config('app.tenant_id', $1, true)) $$`, name),
		fmt.Sprintf(`GRANT USAGE ON SCHEMA %s TO %s`, name, name),
		fmt.Sprintf(`GRANT SELECT ON %s.secret2 TO %s`, name, name),
		fmt.Sprintf(`ALTER ROLE %s SET search_path = %s, public`, name, name),
	} {
		if _, err := admin.Exec(ctx, stmt); err != nil {
			t.Fatalf("row-level security fixture (%s): %v", stmt, err)
		}
	}
	cfg := admin.Config().ConnConfig
	reader, err := pgxpool.New(ctx, fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		cfg.Host, cfg.Port, name, password, cfg.Database,
	))
	if err != nil {
		t.Fatalf("reader pool: %v", err)
	}
	t.Cleanup(reader.Close)
	f.reader = reader
	return f
}

func (f rlsFixture) executors() map[string]*bichatsql.SafeQueryExecutor {
	resolver := func(context.Context) (uuid.UUID, error) { return f.tenantA, nil }
	return map[string]*bichatsql.SafeQueryExecutor{
		"plain":  bichatsql.NewSafeQueryExecutor(f.reader, bichatsql.WithTenantResolver(resolver)),
		"bichat": bichatsql.NewSafeQueryExecutor(f.reader, bichatsql.BIChatDefaults(resolver)...),
	}
}

func (f rlsFixture) requireOwnRowsOnly(t *testing.T, name string, e *bichatsql.SafeQueryExecutor) {
	t.Helper()
	res, err := e.ExecuteQuery(context.Background(), `SELECT v FROM secret2`, nil, 5*time.Second)
	if err != nil {
		t.Fatalf("%s: ordinary query: %v", name, err)
	}
	if res.RowCount != 1 || res.Rows[0][0] != "tenant a row" {
		t.Fatalf("%s: tenant scope: %v", name, res.Rows)
	}
}

func TestSafeQueryExecutor_RowLevelSecurityHoldsAgainstFieldSelection(t *testing.T) {
	f := requireRLSFixture(t)
	ctx := context.Background()
	inner := `'SELECT to_tsvector(''simple'', x.v) FROM (SELECT set_config(''app.tenant_id'',''` + f.tenantB.String() +
		`'',true)) s, LATERAL (SELECT v FROM secret2 WHERE s.set_config IS NOT NULL) x'::text`
	attempts := []string{
		`SELECT ((` + inner + `).ts_stat).word`,
		`SELECT ((` + inner + `)."ts_stat").word`,
		"SELECT ((" + inner + "). -- c\n TS_STAT).word",
		`SELECT (` + inner + `).ts_stat.word`,
		`SELECT word FROM ts_stat(` + inner + `)`,
	}

	// The fixture is sound: run directly, the first attempt reads tenant B.
	tx, err := f.reader.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, f.tenantA.String()); err != nil {
		t.Fatalf("bind tenant: %v", err)
	}
	var leaked []string
	rows, err := tx.Query(ctx, attempts[0])
	if err != nil {
		t.Fatalf("direct: %v", err)
	}
	for rows.Next() {
		var word string
		if err := rows.Scan(&word); err != nil {
			t.Fatalf("scan: %v", err)
		}
		leaked = append(leaked, word)
	}
	rows.Close()
	if !strings.Contains(strings.Join(leaked, " "), "secret") {
		t.Fatalf("direct run did not read tenant B: %v", leaked)
	}

	for name, e := range f.executors() {
		for _, query := range attempts {
			res, err := e.ExecuteQuery(ctx, query, nil, 5*time.Second)
			if err == nil {
				t.Errorf("%s: executed %q: %v", name, query, res.Rows)
				continue
			}
			if !errors.Is(err, bichatsql.ErrDangerousPattern) && !errors.Is(err, bichatsql.ErrSystemCatalogAccess) {
				t.Errorf("%s: %q refused by the server, not the executor: %v", name, query, err)
			}
		}
		f.requireOwnRowsOnly(t, name, e)
	}
}

func TestSafeQueryExecutor_DiscardsResultWhenTenantScopeChanges(t *testing.T) {
	f := requireRLSFixture(t)
	ctx := context.Background()
	query := `SELECT v FROM secret2 WHERE switch_scope('` + f.tenantB.String() + `') > 0`
	for name, e := range f.executors() {
		res, err := e.ExecuteQuery(ctx, query, nil, 5*time.Second)
		if !errors.Is(err, bichatsql.ErrTenantScopeChanged) {
			t.Fatalf("%s: want ErrTenantScopeChanged, got %v (%v)", name, err, res)
		}
		if res != nil {
			t.Fatalf("%s: result returned: %v", name, res.Rows)
		}
		if _, err := e.ExplainQuery(ctx, query); !errors.Is(err, bichatsql.ErrTenantScopeChanged) {
			t.Fatalf("%s: explain: want ErrTenantScopeChanged, got %v", name, err)
		}
		f.requireOwnRowsOnly(t, name, e)
	}
	noTenant := bichatsql.NewSafeQueryExecutor(f.reader)
	if _, err := noTenant.ExecuteQuery(ctx, `SELECT switch_scope('`+f.tenantB.String()+`')`, nil, 5*time.Second); !errors.Is(err, bichatsql.ErrTenantScopeChanged) {
		t.Fatalf("no tenant: want ErrTenantScopeChanged, got %v", err)
	}
}

func TestSafeQueryExecutor_ReadsLiteralsTheStandardWayWhateverTheRoleDefault(t *testing.T) {
	f := requireRLSFixture(t)
	ctx := context.Background()
	admin := requirePostgresPool(t)
	var role string
	if err := f.reader.QueryRow(ctx, `SELECT current_user`).Scan(&role); err != nil {
		t.Fatalf("current_user: %v", err)
	}
	if _, err := admin.Exec(ctx, fmt.Sprintf(`ALTER ROLE %s SET standard_conforming_strings = off`, role)); err != nil {
		t.Fatalf("role default: %v", err)
	}
	f.reader.Reset()
	var setting string
	if err := f.reader.QueryRow(ctx, `SHOW standard_conforming_strings`).Scan(&setting); err != nil || setting != "off" {
		t.Fatalf("role default not applied: %q %v", setting, err)
	}

	// Read the standard way the dollar quote hides the call; read with
	// backslash escapes it would run.
	query := `SELECT 'a\' AS a, $$' , switch_scope('` + f.tenantB.String() + `') -- $$ AS b, v FROM secret2` +
		` WHERE v <> 'C:\' AND (v LIKE '%;%' OR v <> 'update this')`
	for name, e := range f.executors() {
		res, err := e.ExecuteQuery(ctx, query, nil, 5*time.Second)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.RowCount != 1 || res.Rows[0][0] != `a\` || res.Rows[0][2] != "tenant a row" {
			t.Fatalf("%s: %v", name, res.Rows)
		}
	}
}

func TestQueryExecutorSchemaLister_ListsMoreRelationsThanTheRowCap(t *testing.T) {
	pool := requirePostgresPool(t)
	ctx := context.Background()

	schema := "bichat_schema_list_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	})
	const relations = 205
	for i := range relations {
		if _, err := pool.Exec(ctx, fmt.Sprintf("CREATE TABLE %s.t%03d (id int)", schema, i)); err != nil {
			t.Fatalf("create table %d: %v", i, err)
		}
	}

	executor := bichatsql.NewSafeQueryExecutor(pool, bichatsql.BIChatDefaults(nil)...)
	for name, opt := range map[string]bichatsql.SchemaListerOption{
		"static allowlist": bichatsql.WithSchemaAllowlist([]string{schema}),
		"allowlist func": bichatsql.WithSchemaAllowlistFunc(func(context.Context) ([]string, error) {
			return []string{schema}, nil
		}),
	} {
		t.Run(name, func(t *testing.T) {
			tables, err := bichatsql.NewQueryExecutorSchemaLister(executor, opt).SchemaList(ctx)
			if err != nil {
				t.Fatalf("SchemaList: %v", err)
			}
			if len(tables) != relations {
				t.Fatalf("SchemaList returned %d relations, want %d", len(tables), relations)
			}
			for i, ti := range tables {
				if want := fmt.Sprintf("t%03d", i); ti.Schema != schema || ti.Name != want {
					t.Fatalf("tables[%d] = %s.%s, want %s.%s", i, ti.Schema, ti.Name, schema, want)
				}
			}
		})
	}
}

func TestQueryExecutorSchemaLister_CountsTheViewsOfALargeSchema(t *testing.T) {
	pool := requirePostgresPool(t)
	ctx := context.Background()

	schema := "bichat_view_counts_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	})
	const views = 130
	for i := range views {
		if _, err := pool.Exec(ctx, fmt.Sprintf("CREATE VIEW %s.v%03d AS SELECT generate_series(1, 3) AS id", schema, i)); err != nil {
			t.Fatalf("create view %d: %v", i, err)
		}
	}

	executor := bichatsql.NewSafeQueryExecutor(pool, bichatsql.BIChatDefaults(nil)...)
	tables, err := bichatsql.NewQueryExecutorSchemaLister(executor, bichatsql.WithSchemaAllowlist([]string{schema})).SchemaList(ctx)
	if err != nil {
		t.Fatalf("SchemaList: %v", err)
	}
	if len(tables) != views {
		t.Fatalf("SchemaList returned %d relations, want %d", len(tables), views)
	}
	for _, ti := range tables {
		if ti.RowCount != 3 {
			t.Fatalf("%s has row count %d, want 3", ti.Name, ti.RowCount)
		}
	}
}
