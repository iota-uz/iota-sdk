package sql

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Defaults applied when an option is omitted or set to a non-positive value.
const (
	DefaultMaxQueryLength = 50_000
	DefaultQueryTimeout   = 30 * time.Second
	DefaultMaxResultRows  = 50_000
)

// Sentinel errors. Callers can errors.Is against them to map to HTTP / RPC
// status codes without parsing strings.
var (
	ErrEmptyQuery       = errors.New("query is required")
	ErrQueryTooLong     = errors.New("query exceeds maximum length")
	ErrWriteOperation   = errors.New("write operations are not allowed")
	ErrDangerousPattern = errors.New("query contains disallowed patterns")
	ErrNotReadOnly      = errors.New("query must start with SELECT, WITH, or VALUES")
	// ErrMultipleStatements: something other than whitespace or comments
	// follows the first semicolon.
	ErrMultipleStatements = errors.New("only one SQL statement is allowed per query")
	// ErrTenantScopeChanged: app.tenant_id differed after the statement from
	// the value the executor bound; the result is discarded.
	ErrTenantScopeChanged = errors.New("the query changed the tenant scope")
)

// SafeQueryExecutor is the canonical pgx-backed QueryExecutor. It enforces
// read-only semantics, applies result/length caps, scopes execution to the
// caller's tenant via SetTenantContext, and lets consumers attach a
// pluggable QueryPolicy for domain-specific authorization.
//
// Construction: NewSafeQueryExecutor(pool, opts...). Defaults match the
// previous EAI QueryExecutorService values so the lift is behavior-preserving.
type SafeQueryExecutor struct {
	pool *pgxpool.Pool

	maxQueryLength int
	queryTimeout   time.Duration
	maxResultRows  int
	policy         QueryPolicy
	catalogPolicy  QueryPolicy // nil unless BIChatDefaults installed it
	tenantResolver TenantResolver
	statementCapMS int64 // SET LOCAL statement_timeout. 0 disables.
}

// ExecutorOption configures a SafeQueryExecutor at construction.
type ExecutorOption func(*SafeQueryExecutor)

// WithMaxQueryLength caps the raw SQL byte length before any execution.
// Non-positive values are ignored.
func WithMaxQueryLength(n int) ExecutorOption {
	return func(e *SafeQueryExecutor) {
		if n > 0 {
			e.maxQueryLength = n
		}
	}
}

// WithQueryTimeout sets the default per-query timeout. Callers may pass a
// non-zero timeout to ExecuteQuery to override on a per-call basis.
func WithQueryTimeout(d time.Duration) ExecutorOption {
	return func(e *SafeQueryExecutor) {
		if d > 0 {
			e.queryTimeout = d
		}
	}
}

// WithMaxResultRows caps the number of rows returned. Excess rows are
// dropped and QueryResult.Truncated is set to true.
func WithMaxResultRows(n int) ExecutorOption {
	return func(e *SafeQueryExecutor) {
		if n > 0 {
			e.maxResultRows = n
		}
	}
}

// WithQueryPolicy installs a permission/authorization hook. Default is
// AllowAllPolicy.
func WithQueryPolicy(p QueryPolicy) ExecutorOption {
	return func(e *SafeQueryExecutor) {
		if p != nil {
			e.policy = p
		}
	}
}

// withSystemCatalogGuard installs NewSystemCatalogPolicy in its own slot, so
// WithQueryPolicy does not replace it. BIChatDefaults applies it.
func withSystemCatalogGuard() ExecutorOption {
	return func(e *SafeQueryExecutor) {
		e.catalogPolicy = NewSystemCatalogPolicy()
	}
}

// WithSystemCatalogAccess removes the system-catalog guard that
// BIChatDefaults installs, so SQL run through this executor may read
// information_schema, pg_* relations and the other constructs
// NewSystemCatalogPolicy refuses. Apply it after BIChatDefaults. Use it only
// for executors whose SQL is not written by a model; the SDK schema tools
// work with the guard in place.
func WithSystemCatalogAccess() ExecutorOption {
	return func(e *SafeQueryExecutor) {
		e.catalogPolicy = nil
	}
}

// WithTenantResolver supplies the tenant-id resolver used to bind
// app.tenant_id inside each transaction. Default is NoTenantResolver
// (skips set_config). Wire composables.UseTenantID to inherit the SDK's
// context-based tenant routing.
func WithTenantResolver(r TenantResolver) ExecutorOption {
	return func(e *SafeQueryExecutor) {
		if r != nil {
			e.tenantResolver = r
		}
	}
}

// WithStatementTimeoutCap mirrors the per-query timeout into a Postgres
// SET LOCAL statement_timeout so a runaway query is killed by the server
// even if the client context is leaked. Default is to mirror queryTimeout.
// Set 0 to disable the SET LOCAL entirely.
func WithStatementTimeoutCap(d time.Duration) ExecutorOption {
	return func(e *SafeQueryExecutor) {
		if d < 0 {
			return
		}
		e.statementCapMS = d.Milliseconds()
	}
}

// NewSafeQueryExecutor constructs an executor bound to pool. Pool is
// required in production; passing nil does not fail at construction but
// the first ExecuteQuery / ExplainQuery call returns a "pool is nil"
// error. The deferred failure lets test contexts construct an executor
// before wiring the pool — production callers should still pass a
// live pool.
func NewSafeQueryExecutor(pool *pgxpool.Pool, opts ...ExecutorOption) *SafeQueryExecutor {
	e := &SafeQueryExecutor{
		pool:           pool,
		maxQueryLength: DefaultMaxQueryLength,
		queryTimeout:   DefaultQueryTimeout,
		maxResultRows:  DefaultMaxResultRows,
		policy:         AllowAllPolicy{},
		tenantResolver: NoTenantResolver,
	}
	e.statementCapMS = e.queryTimeout.Milliseconds()
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// Compile-time check: SafeQueryExecutor satisfies QueryExecutor.
var _ QueryExecutor = (*SafeQueryExecutor)(nil)

// ValidateQuery applies structural and policy checks without executing
// the query. Used by ExecuteQuery / ExplainQuery internally; exported so
// callers (e.g. a UI dry-run) can validate without spinning a tx.
func (e *SafeQueryExecutor) ValidateQuery(ctx context.Context, query string) error {
	if query == "" {
		return fmt.Errorf("sql.SafeQueryExecutor.ValidateQuery: %w", ErrEmptyQuery)
	}
	if len(query) > e.maxQueryLength {
		return fmt.Errorf("sql.SafeQueryExecutor.ValidateQuery: %w (limit %d, got %d)", ErrQueryTooLong, e.maxQueryLength, len(query))
	}

	// The executor runs every statement with standard_conforming_strings on
	// (see withTenantTx), so a plain literal's backslash is an ordinary
	// character, as the scan reads it.
	if err := checkStructure(scanSQL(query, true)); err != nil {
		return fmt.Errorf("sql.SafeQueryExecutor.ValidateQuery: %w", err)
	}
	if e.catalogPolicy != nil {
		if err := e.catalogPolicy.Check(ctx, query); err != nil {
			return fmt.Errorf("sql.SafeQueryExecutor.ValidateQuery: policy: %w", err)
		}
	}
	if err := e.policy.Check(ctx, query); err != nil {
		return fmt.Errorf("sql.SafeQueryExecutor.ValidateQuery: policy: %w", err)
	}
	return nil
}

// ExecuteQuery satisfies the QueryExecutor interface. timeout > 0 overrides
// the executor's configured queryTimeout for this call only; pass 0 to use
// the default. Rows are scanned via FormatValue; the result is truncated
// (with Truncated=true) once maxResultRows is reached.
func (e *SafeQueryExecutor) ExecuteQuery(ctx context.Context, query string, params []any, timeout time.Duration) (*QueryResult, error) {
	if err := e.ValidateQuery(ctx, query); err != nil {
		return nil, err
	}

	effective := e.resolveTimeout(timeout)
	queryCtx, cancel := context.WithTimeout(ctx, effective)
	defer cancel()

	var result *QueryResult
	err := e.withTenantTx(queryCtx, effective, func(tx pgx.Tx) error {
		start := time.Now()

		rows, err := tx.Query(queryCtx, query, params...)
		if err != nil {
			return fmt.Errorf("query execution failed: %w", err)
		}
		defer rows.Close()

		fds := rows.FieldDescriptions()
		columnNames := make([]string, len(fds))
		columnTypes := make([]string, len(fds))
		for i, fd := range fds {
			columnNames[i] = fd.Name
			columnTypes[i] = PgOIDToColumnType(fd.DataTypeOID)
		}

		out := make([][]any, 0, 64)
		truncated := false

		for rows.Next() {
			if len(out) >= e.maxResultRows {
				truncated = true
				break
			}
			values, err := rows.Values()
			if err != nil {
				return fmt.Errorf("scan row: %w", err)
			}
			row := make([]any, len(values))
			for i, val := range values {
				row[i] = FormatValue(val)
			}
			out = append(out, row)
		}

		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate rows: %w", err)
		}

		result = &QueryResult{
			Columns:     columnNames,
			ColumnTypes: columnTypes,
			Rows:        out,
			RowCount:    len(out),
			Truncated:   truncated,
			Duration:    time.Since(start),
			SQL:         query,
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("sql.SafeQueryExecutor.ExecuteQuery: %w", err)
	}
	return result, nil
}

// ExplainQuery returns the JSON execution plan for a query. The query is
// validated and tenant-scoped exactly like ExecuteQuery; the EXPLAIN itself
// is wrapped server-side as `EXPLAIN (FORMAT JSON, ANALYZE) ...`.
//
// Note: ANALYZE means the query actually runs, so caps (timeout, tenant
// scope) apply. Use this on dev / staging or with row-bounded queries.
func (e *SafeQueryExecutor) ExplainQuery(ctx context.Context, query string) (string, error) {
	if err := e.ValidateQuery(ctx, query); err != nil {
		return "", err
	}

	effective := e.resolveTimeout(0)
	queryCtx, cancel := context.WithTimeout(ctx, effective)
	defer cancel()

	wrapped := "EXPLAIN (FORMAT JSON, ANALYZE) " + query

	var planLines []string
	err := e.withTenantTx(queryCtx, effective, func(tx pgx.Tx) error {
		rows, err := tx.Query(queryCtx, wrapped)
		if err != nil {
			return fmt.Errorf("explain query failed: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return fmt.Errorf("scan plan line: %w", err)
			}
			planLines = append(planLines, line)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate plan rows: %w", err)
		}
		if len(planLines) == 0 {
			return errors.New("no execution plan returned")
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("sql.SafeQueryExecutor.ExplainQuery: %w", err)
	}
	return strings.Join(planLines, "\n"), nil
}

// resolveTimeout picks the per-call timeout when supplied (>0), else the
// executor's configured queryTimeout.
func (e *SafeQueryExecutor) resolveTimeout(perCall time.Duration) time.Duration {
	if perCall > 0 {
		return perCall
	}
	return e.queryTimeout
}

// withTenantTx opens a read-only transaction, applies SetTenantContext,
// optionally sets a SQL-level statement_timeout, runs fn, and rolls back.
// Read-only tx never commits, even on success — there's nothing to persist.
//
// After fn, app.tenant_id must still hold the value bound before it; if the
// statement changed it, fn's result is discarded with ErrTenantScopeChanged.
// This catches a scope change the structural checks missed, not one the
// statement reverts before it ends: the checks remain the first line.
func (e *SafeQueryExecutor) withTenantTx(ctx context.Context, timeout time.Duration, fn func(tx pgx.Tx) error) error {
	if e.pool == nil {
		return fmt.Errorf("sql.SafeQueryExecutor: pool is nil (executor misconfigured)")
	}
	tx, err := e.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	// Use a cancel-free context for rollback so a client timeout/deadline
	// still lets us return the connection to the pool cleanly. The server
	// would auto-rollback on close anyway, but explicit is cheaper.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	tenantID, err := e.tenantResolver(ctx)
	if err != nil {
		return fmt.Errorf("resolve tenant: %w", err)
	}
	if err := SetTenantContext(ctx, tx, tenantID); err != nil {
		return err
	}
	// ValidateQuery reads literals the standard way; the server must too,
	// whatever the role or database default.
	var standardStrings string
	if err := tx.QueryRow(ctx, `SELECT set_config('standard_conforming_strings', 'on', true)`).Scan(&standardStrings); err != nil {
		return fmt.Errorf("set standard_conforming_strings: %w", err)
	}
	if standardStrings != "on" {
		return fmt.Errorf("set standard_conforming_strings: server reports %q", standardStrings)
	}

	if e.statementCapMS > 0 {
		// Cap to the smaller of the configured statement cap and the
		// resolved per-call timeout. set_config takes a string; the unit
		// "ms" makes statement_timeout interpretation explicit.
		ms := e.statementCapMS
		if perCallMS := timeout.Milliseconds(); perCallMS > 0 && perCallMS < ms {
			ms = perCallMS
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", ms)); err != nil {
			return fmt.Errorf("set statement_timeout: %w", err)
		}
	}

	bound, err := readTenantSetting(ctx, tx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	after, err := readTenantSetting(ctx, tx)
	if err != nil {
		return err
	}
	if after != bound {
		return ErrTenantScopeChanged
	}
	return nil
}

const readTenantSettingSQL = `SELECT coalesce(current_setting('app.tenant_id', true), '')`

func readTenantSetting(ctx context.Context, tx pgx.Tx) (string, error) {
	var value string
	if err := tx.QueryRow(ctx, readTenantSettingSQL).Scan(&value); err != nil {
		return "", fmt.Errorf("read tenant scope: %w", err)
	}
	return value, nil
}

// checkStructure applies the structural checks to one reading of a query.
// Specific scans run first so callers get the most informative error:
// DROP, INSERT, etc. report ErrWriteOperation rather than the broader
// ErrNotReadOnly.
func checkStructure(scan sqlScan) error {
	normalized := normalizeMasked(scan.masked)
	if isWriteOperation(normalized) {
		return ErrWriteOperation
	}
	if containsDangerousPatterns(normalized) || callsDangerousFunction(scan) || scan.unicodeIdentifier {
		return ErrDangerousPattern
	}
	if scan.statementAfterSemicolon {
		return ErrMultipleStatements
	}
	// Positive allowlist: the first real keyword must be SELECT, WITH,
	// VALUES or EXPLAIN. Rejects SHOW, SET, DO, RESET, etc. — read-only
	// from the server's perspective but outside the executor's read-data
	// contract.
	if !isReadOnlyStatement(normalized) {
		return ErrNotReadOnly
	}
	return nil
}

// normalizeQuery blanks literals, comments and quoted identifiers (see
// scanSQL), uppercases and collapses whitespace so naive Contains scans
// against the write/dangerous lists don't trip on formatting.
func normalizeQuery(query string) string {
	return normalizeMasked(scanSQL(query, true).masked)
}

func normalizeMasked(masked string) string {
	return strings.Join(strings.Fields(strings.ToUpper(masked)), " ")
}

// readOnlyStatementPrefixes are the allow-listed first keywords for
// ValidateQuery. EXPLAIN is included because tools wrap user queries
// with it (e.g. `EXPLAIN (FORMAT TEXT) SELECT ...`); the inner write
// keywords are still caught by the blocklist that runs before this
// allowlist.
var readOnlyStatementPrefixes = []string{
	"SELECT ",
	"WITH ",
	"VALUES ",
	"EXPLAIN ",
	// Single-statement edge cases — parenthesised CTEs and VALUES.
	"(",
}

// isReadOnlyStatement checks that the first real keyword is one of the
// allow-listed read-only statement starters. `normalized` is already
// uppercase and has comments + literals stripped.
func isReadOnlyStatement(normalized string) bool {
	trimmed := strings.TrimLeft(normalized, " \t\n\r;")
	for _, p := range readOnlyStatementPrefixes {
		if strings.HasPrefix(trimmed, p) {
			return true
		}
	}
	// Bare single-token queries like "SELECT" (no trailing space) also
	// need to be permitted for ValidateQuery to behave like a strict
	// parser — but they're caught later by the write-op scan which
	// looks for keyword prefixes followed by space. Treat an exact
	// token match (no trailing content) as read-only.
	switch trimmed {
	case "SELECT", "WITH", "VALUES", "EXPLAIN":
		return true
	}
	return false
}

// writeOperationPrefixes intentionally include a trailing space so we don't
// false-match identifiers like "DELETED" (column name) or "DROPDOWN".
var writeOperationPrefixes = []string{
	"INSERT ",
	"UPDATE ",
	"DELETE ",
	"DROP ",
	"CREATE ",
	"ALTER ",
	"TRUNCATE ",
	"GRANT ",
	"REVOKE ",
	"CALL ",
}

func isWriteOperation(normalized string) bool {
	for _, p := range writeOperationPrefixes {
		if strings.Contains(normalized, p) {
			return true
		}
	}
	return false
}

var dangerousPatterns = []string{
	"EXEC ",
	"EXECUTE ",
	"LOAD DATA",
	"INTO OUTFILE",
	"INTO DUMPFILE",
	"PRAGMA",
	"ATTACHDATABASE",
	// COPY reads/writes the client protocol. Even under a read-only tx,
	// `COPY (SELECT ...) TO PROGRAM '...'` on a privileged role can exfil
	// or shell out. Rely on role grants as primary defence; this is belt.
	"COPY ",
	// SET ROLE / SET SESSION AUTHORIZATION switch the effective role
	// and would also bypass role-scoped RLS policies. SET LOCAL is
	// similarly blocked because read-only tx permits it.
	"SET ROLE ",
	"SET LOCAL ROLE ",
	"SET SESSION AUTHORIZATION",
}

// serverFileFunctionRE matches the whole PostgreSQL server-side file and
// directory reader family by name. Enumerating only pg_read_server_files and
// pg_read_binary_file left the sibling readers reachable though they expose
// the same filesystem-read privilege: pg_read_file, pg_stat_file, the pg_ls_*
// directory listers and pg_current_logfile. All are usable inside a bare
// SELECT, so they pass the read-only allowlist unless the blocklist covers
// them.
var serverFileFunctionRE = regexp.MustCompile(
	`^pg_(?:read_file|read_binary_file|read_server_files|stat_file|` +
		`ls_dir|ls_logdir|ls_waldir|ls_tmpdir|ls_archive_statusdir|ls_logicalsnapdir|ls_logicalmapdir|ls_replslotdir|ls_summariesdir|current_logfile)$`,
)

// dangerousFunctions are refused by exact name in call position and in
// attribute position, whatever the quoting, case, schema qualification or
// spacing:
//
//   - set_config rewrites app.tenant_id, the setting the executor binds the
//     tenant scope to and the RLS policies read, mid-transaction;
//   - functions that run SQL given as text, or dump a table, schema or
//     database given by name, could call it, or anything else, out of sight
//     of every name check;
//   - large-object functions read and write server files and data.
//
// The names are the members of these families in PostgreSQL 18 and its
// dblink, tablefunc and xml2 extensions.
var dangerousFunctions = setOf(
	"set_config",
	"query_to_xml", "query_to_xmlschema", "query_to_xml_and_xmlschema",
	"cursor_to_xml", "cursor_to_xmlschema",
	"table_to_xml", "table_to_xmlschema", "table_to_xml_and_xmlschema",
	"schema_to_xml", "schema_to_xmlschema", "schema_to_xml_and_xmlschema",
	"database_to_xml", "database_to_xmlschema", "database_to_xml_and_xmlschema",
	"ts_stat", "ts_rewrite",
	"connectby", "xpath_table",
	"crosstab", "crosstab2", "crosstab3", "crosstab4",
	"dblink", "dblink_build_sql_delete", "dblink_build_sql_insert", "dblink_build_sql_update",
	"dblink_cancel_query", "dblink_close", "dblink_connect", "dblink_connect_u",
	"dblink_current_query", "dblink_disconnect", "dblink_error_message", "dblink_exec",
	"dblink_fdw_validator", "dblink_fetch", "dblink_get_connections", "dblink_get_notify",
	"dblink_get_pkey", "dblink_get_result", "dblink_is_busy", "dblink_open", "dblink_send_query",
	"lo_close", "lo_creat", "lo_create", "lo_export", "lo_from_bytea", "lo_get", "lo_import",
	"lo_lseek", "lo_lseek64", "lo_open", "lo_put", "lo_tell", "lo_tell64",
	"lo_truncate", "lo_truncate64", "lo_unlink", "loread", "lowrite",
)

// dangerousFunctionPrefixes refuse, in call position only, family members a
// later release or extension may add. In attribute position a name is matched
// exactly, so columns such as t.lo_amount stay available.
var dangerousFunctionPrefixes = []string{"lo_", "dblink", "crosstab"}

func setOf(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}

func isDangerousFunction(name string) bool {
	return dangerousFunctions[name] || serverFileFunctionRE.MatchString(name)
}

func callsDangerousFunction(scan sqlScan) bool {
	for _, name := range scan.calls {
		if isDangerousFunction(name) {
			return true
		}
		for _, prefix := range dangerousFunctionPrefixes {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
	}
	for _, name := range scan.attributes {
		if isDangerousFunction(name) {
			return true
		}
	}
	return false
}

func containsDangerousPatterns(normalized string) bool {
	for _, p := range dangerousPatterns {
		if strings.Contains(normalized, p) {
			return true
		}
	}
	return false
}
