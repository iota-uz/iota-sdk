// Package sql provides this package.
package sql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// validIdentifier validates SQL identifiers for safe dynamic query construction.
var validIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// quoteIdentifier returns name as a PostgreSQL quoted identifier, every
// embedded double quote doubled, so the name cannot end the identifier early.
// Catalog SQL the policies trust is built from names only through it.
func quoteIdentifier(name string) (string, error) {
	if name == "" || strings.IndexByte(name, 0) >= 0 {
		return "", fmt.Errorf("invalid SQL identifier %q", name)
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`, nil
}

// qualifiedName quotes schema and name as schema.name.
func qualifiedName(schema, name string) (string, error) {
	quotedSchema, err := quoteIdentifier(schema)
	if err != nil {
		return "", err
	}
	quotedName, err := quoteIdentifier(name)
	if err != nil {
		return "", err
	}
	return quotedSchema + "." + quotedName, nil
}

// maxCacheEntries limits the cache map size; stale entries are evicted when exceeded.
const maxCacheEntries = 256

// systemSchemaExclusion is the WHERE predicate used by the all-schemas
// (WithAllSchemas / WithDescribeAllSchemas) mode: every schema except the
// Postgres-internal ones (pg_catalog, pg_toast, pg_temp_*, …) and
// information_schema. It is a constant — never interpolate user input here.
const systemSchemaExclusion = `n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'`

// CacheKeyFunc extracts a cache key (typically tenant ID) from context.
type CacheKeyFunc func(context.Context) (string, error)

// SchemaAllowlistFunc resolves the schemas visible to the caller in ctx. It
// runs on every call, before any query reaches the database. An error fails
// the call; an empty result makes no schema visible.
type SchemaAllowlistFunc func(ctx context.Context) ([]string, error)

// SchemaListerOption configures a QueryExecutorSchemaLister.
type SchemaListerOption func(*QueryExecutorSchemaLister)

// WithCountCacheTTL sets the TTL for cached view row counts.
func WithCountCacheTTL(ttl time.Duration) SchemaListerOption {
	return func(l *QueryExecutorSchemaLister) { l.cacheTTL = ttl }
}

// WithCacheKeyFunc sets the function used to derive a per-tenant cache key.
// When nil, view counts are fetched on every call without caching.
func WithCacheKeyFunc(fn CacheKeyFunc) SchemaListerOption {
	return func(l *QueryExecutorSchemaLister) { l.cacheKeyFunc = fn }
}

// WithSchemaAllowlist restricts which schemas SchemaList scans. Required
// in production wiring — the default is empty, which makes SchemaList
// return no rows (intentional: forces every consumer to declare what
// the LLM may see).
//
// View row-count enrichment (the secondary count(*) query) only runs when
// the allowlist contains exactly one schema — multi-schema enumeration
// would conflate same-named views across schemas in the cache map.
func WithSchemaAllowlist(schemas []string) SchemaListerOption {
	return func(l *QueryExecutorSchemaLister) {
		l.allowlist = append([]string(nil), schemas...)
	}
}

// WithAllSchemas opts SchemaList out of the inclusion allowlist entirely:
// every non-system schema the current role can read becomes visible
// (system schemas pg_* and information_schema are still excluded). This is
// for trusted operator tooling that needs to enumerate the whole database;
// the default (no option / empty allowlist) stays closed so LLM-facing
// consumers are not silently widened. Per-relation has_table_privilege
// filtering still applies, so the role's grants remain the real boundary.
//
// Takes precedence over WithSchemaAllowlist when both are set.
func WithAllSchemas() SchemaListerOption {
	return func(l *QueryExecutorSchemaLister) {
		l.allSchemas = true
	}
}

// WithSchemaAllowlistFunc resolves the allowlist per call, so one lister can
// serve callers that may see different schemas (for example, hiding a schema
// from callers without a permission). It takes precedence over
// WithSchemaAllowlist and WithAllSchemas. Cached view counts are keyed by the
// resolved allowlist as well as the cache key.
func WithSchemaAllowlistFunc(fn SchemaAllowlistFunc) SchemaListerOption {
	return func(l *QueryExecutorSchemaLister) { l.allowlistFunc = fn }
}

type cachedCounts struct {
	counts    map[string]int64
	fetchedAt time.Time
}

// QueryExecutorSchemaLister adapts a QueryExecutor to implement SchemaLister
// by executing SQL queries to list tables.
type QueryExecutorSchemaLister struct {
	executor      QueryExecutor
	cacheTTL      time.Duration
	cacheKeyFunc  CacheKeyFunc
	allowlist     []string
	allowlistFunc SchemaAllowlistFunc
	allSchemas    bool
	mu            sync.Mutex
	cache         map[string]*cachedCounts
}

// NewQueryExecutorSchemaLister creates a schema lister that uses a query executor.
// Pass WithSchemaAllowlist to declare which schemas the LLM may enumerate;
// the default is empty (no schemas visible).
func NewQueryExecutorSchemaLister(executor QueryExecutor, opts ...SchemaListerOption) SchemaLister {
	l := &QueryExecutorSchemaLister{
		executor: executor,
		cacheTTL: 10 * time.Minute,
		cache:    make(map[string]*cachedCounts),
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// maxSchemaListPages bounds the keyset pagination in SchemaList so a
// misbehaving executor cannot loop forever.
const maxSchemaListPages = 1000

// schemaListQuery builds the SchemaList catalog query for a constant WHERE
// predicate (no user input).
func schemaListQuery(predicate string) string {
	return fmt.Sprintf(`
		SELECT
			n.nspname AS schema,
			c.relname AS name,
			GREATEST(c.reltuples, 0)::bigint AS approximate_row_count,
			COALESCE(obj_description(c.oid, 'pg_class'), '') AS description,
			c.relkind::text
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE %s
		  AND c.relkind IN ('v', 'r', 'm')
		  AND has_table_privilege(current_user, c.oid, 'SELECT')
		ORDER BY n.nspname, c.relname
	`, predicate)
}

// SchemaList executes a query to list all tables and views the current
// Postgres role can SELECT from. The allowlist filters by schema; the
// has_table_privilege check filters by per-relation grant so a restricted
// role (e.g. ai_readonly) sees only what it can actually read.
func (l *QueryExecutorSchemaLister) SchemaList(ctx context.Context) ([]TableInfo, error) {
	allowlist, allSchemas, err := resolveSchemaAllowlist(ctx, l.allowlistFunc, l.allowlist, l.allSchemas)
	if err != nil {
		return nil, fmt.Errorf("failed to list schema: %w", err)
	}
	// schemaPredicate / args are the only part that differs between the
	// inclusion-allowlist mode and the all-schemas mode. Both predicates are
	// constant SQL (no user input), so the format below cannot inject.
	schemaPredicate := "n.nspname = ANY($1)"
	args := []any{allowlist}
	if allSchemas {
		schemaPredicate = systemSchemaExclusion
		args = nil
	}

	// The executor caps every result (BIChatDefaults: 200 rows), so the
	// catalog is read in keyset pages: each page after the first resumes
	// after the last (schema, name) seen, until a page comes back complete.
	// Every page is constant SQL, trusted by its exact text.
	firstPage := schemaListQuery(schemaPredicate)
	keyStart := len(args) + 1
	nextPage := schemaListQuery(fmt.Sprintf(
		"%s\n\t\t  AND (n.nspname, c.relname) > ($%d::name, $%d::name)",
		schemaPredicate, keyStart, keyStart+1,
	))

	var rows [][]any
	query, pageArgs := firstPage, args
	for page := 0; ; page++ {
		if page >= maxSchemaListPages {
			return nil, fmt.Errorf("failed to list schema: more than %d pages of relations", maxSchemaListPages)
		}
		result, err := l.executor.ExecuteQuery(withTrustedCatalogQuery(ctx, query), query, pageArgs, 10*time.Second)
		if err != nil {
			return nil, fmt.Errorf("failed to list schema: %w", err)
		}
		rows = append(rows, result.Rows...)
		if !result.Truncated || len(result.Rows) == 0 {
			break
		}
		last := result.Rows[len(result.Rows)-1]
		if len(last) < 2 {
			return nil, fmt.Errorf("failed to list schema: malformed catalog row")
		}
		lastSchema, _ := last[0].(string)
		lastName, _ := last[1].(string)
		query = nextPage
		pageArgs = append(slices.Clone(args), lastSchema, lastName)
	}

	tables := make([]TableInfo, 0, len(rows))
	var viewsNeedingCounts []string

	for _, row := range rows {
		if len(row) < 5 {
			continue
		}

		schema, _ := row[0].(string)
		name, _ := row[1].(string)
		rowCount := parseIntColumn(row[2])
		description, _ := row[3].(string)
		relkind, _ := row[4].(string)

		tables = append(tables, TableInfo{
			Schema:      schema,
			Name:        name,
			RowCount:    rowCount,
			Description: description,
		})

		if relkind == "v" && rowCount == 0 {
			viewsNeedingCounts = append(viewsNeedingCounts, name)
		}
	}

	// View row-count enrichment only when allowlist is single-schema:
	// multi-schema would require qualifying cache keys by schema, and the
	// secondary SQL builder would have to track schema per view too.
	// EAI's only consumer queries one schema at a time, so this path is
	// preserved unchanged for it.
	if len(viewsNeedingCounts) > 0 && !allSchemas && len(allowlist) == 1 {
		counts := l.getViewCounts(ctx, allowlist[0], viewsNeedingCounts)
		if counts != nil {
			for i := range tables {
				if c, ok := counts[tables[i].Name]; ok && c > 0 {
					tables[i].RowCount = c
				}
			}
		}
	}

	return tables, nil
}

// getViewCounts returns estimated row counts for views, using cache when available.
func (l *QueryExecutorSchemaLister) getViewCounts(ctx context.Context, schema string, views []string) map[string]int64 {
	// Compute cache key once to avoid redundant calls and potential inconsistency.
	var cacheKey string
	var cacheEnabled bool
	if l.cacheKeyFunc != nil {
		key, err := l.cacheKeyFunc(ctx)
		if err == nil {
			// The schema is the resolved allowlist: callers in one tenant
			// with different allowlists must not share counts.
			cacheKey = key + "\x00" + schema
			cacheEnabled = true
		}
	}

	// Try cache first
	if cacheEnabled {
		l.mu.Lock()
		cached, ok := l.cache[cacheKey]
		// Evict stale entries while holding the lock.
		if len(l.cache) > maxCacheEntries {
			l.evictStaleLocked()
		}
		l.mu.Unlock()

		if ok && time.Since(cached.fetchedAt) < l.cacheTTL {
			return cached.counts
		}
	}

	counts, complete := l.fetchViewCounts(ctx, schema, views)

	// An incomplete result is not cached: the next listing counts again.
	if cacheEnabled && complete {
		l.mu.Lock()
		l.cache[cacheKey] = &cachedCounts{counts: counts, fetchedAt: time.Now()}
		l.mu.Unlock()
	}

	return counts
}

// evictStaleLocked removes entries older than cacheTTL. Must be called with l.mu held.
func (l *QueryExecutorSchemaLister) evictStaleLocked() {
	for k, v := range l.cache {
		if time.Since(v.fetchedAt) >= l.cacheTTL {
			delete(l.cache, k)
		}
	}
}

// viewCountBatch bounds one count query: a UNION ALL over every view of a large
// schema would not fit the executor's query length limit.
const viewCountBatch = 40

// viewCountTimeout bounds all the count queries of one listing together.
const viewCountTimeout = 30 * time.Second

// fetchViewCounts runs batched count(*) queries for the given views. A batch
// that fails leaves its views without a count, and the result is reported as
// incomplete (false).
func (l *QueryExecutorSchemaLister) fetchViewCounts(ctx context.Context, schema string, views []string) (map[string]int64, bool) {
	const limit = 1_000_001

	if !validIdentifier.MatchString(schema) {
		return nil, false
	}

	parts := make([]string, 0, len(views))
	for _, name := range views {
		if !validIdentifier.MatchString(name) {
			continue
		}
		// Quoting preserves mixed-case names like "SalesByDay"; the
		// literal is safe because name matched validIdentifier.
		relation, err := qualifiedName(schema, name)
		if err != nil {
			continue
		}
		parts = append(parts, fmt.Sprintf(
			`SELECT '%s'::text AS name, count(*)::bigint AS cnt FROM (SELECT 1 FROM %s LIMIT %d) t`,
			name, relation, limit,
		))
	}
	if len(parts) == 0 {
		return nil, false
	}

	ctx, cancel := context.WithTimeout(ctx, viewCountTimeout)
	defer cancel()
	complete := true
	counts := make(map[string]int64, len(parts))
	for batch := range slices.Chunk(parts, viewCountBatch) {
		batchSQL := strings.Join(batch, " UNION ALL ")
		result, err := l.executor.ExecuteQuery(withTrustedCatalogQuery(ctx, batchSQL), batchSQL, nil, viewCountTimeout)
		if err != nil {
			complete = false
			if ctx.Err() != nil {
				break
			}
			continue
		}
		for _, row := range result.Rows {
			if len(row) < 2 {
				continue
			}
			name, _ := row[0].(string)
			counts[name] = parseIntColumn(row[1])
		}
	}
	return counts, complete
}

// resolveSchemaAllowlist applies the precedence allowlist func > all schemas >
// static allowlist.
func resolveSchemaAllowlist(ctx context.Context, fn SchemaAllowlistFunc, static []string, all bool) ([]string, bool, error) {
	if fn == nil {
		return static, all, nil
	}
	schemas, err := fn(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("resolve schema allowlist: %w", err)
	}
	if schemas == nil {
		schemas = []string{}
	}
	return schemas, false, nil
}

// isSystemSchema reports whether name is a Postgres-internal schema that the
// all-schemas mode keeps hidden (mirrors systemSchemaExclusion in Go).
func isSystemSchema(name string) bool {
	return strings.HasPrefix(name, "pg_") || name == "information_schema"
}

// containsString reports whether needle is present in haystack.
func containsString(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}

func parseIntColumn(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case int16:
		return int64(n)
	case int8:
		return int64(n)
	case uint64:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}

// SchemaDescriberOption configures a QueryExecutorSchemaDescriber.
type SchemaDescriberOption func(*QueryExecutorSchemaDescriber)

// WithDescribeSchemaAllowlist restricts the schemas the describer will look
// up tables in. The first match wins. Required in production wiring — the
// default is empty, which makes Describe reject every lookup.
func WithDescribeSchemaAllowlist(schemas []string) SchemaDescriberOption {
	return func(d *QueryExecutorSchemaDescriber) {
		d.allowlist = append([]string(nil), schemas...)
	}
}

// WithDescribeAllSchemas is the describer counterpart to WithAllSchemas: it
// lets the describer resolve a table in any non-system schema the role can
// read, instead of only the allowlisted ones. A schema-qualified reference
// is accepted as long as it is not a system schema; an unqualified name
// resolves deterministically with public preferred, then alphabetical.
//
// Takes precedence over WithDescribeSchemaAllowlist when both are set.
func WithDescribeAllSchemas() SchemaDescriberOption {
	return func(d *QueryExecutorSchemaDescriber) {
		d.allSchemas = true
	}
}

// WithDescribeSchemaAllowlistFunc is the describer counterpart to
// WithSchemaAllowlistFunc: the allowlist is resolved per call and applies to
// qualified and unqualified lookups alike. It takes precedence over
// WithDescribeSchemaAllowlist and WithDescribeAllSchemas.
func WithDescribeSchemaAllowlistFunc(fn SchemaAllowlistFunc) SchemaDescriberOption {
	return func(d *QueryExecutorSchemaDescriber) { d.allowlistFunc = fn }
}

// WithDescribeSampleRows opts the describer into fetching a small
// preview of actual table rows (up to n) via the executor. The rows
// land in TableSchema.SampleRows. Setting n <= 0 disables the feature
// (the default). Sample-row fetch failure is non-fatal: the column
// metadata still returns and SampleRows is simply nil.
//
// Callers should pass a conservative n (the previous EAI default was
// 5) — the feature exists so the LLM can see example values, not to
// dump the table.
func WithDescribeSampleRows(n int) SchemaDescriberOption {
	return func(d *QueryExecutorSchemaDescriber) {
		if n > 0 {
			d.sampleRows = n
		}
	}
}

// QueryExecutorSchemaDescriber adapts a QueryExecutor to implement SchemaDescriber
// by executing SQL queries to describe table schemas.
type QueryExecutorSchemaDescriber struct {
	executor      QueryExecutor
	allowlist     []string
	allowlistFunc SchemaAllowlistFunc
	allSchemas    bool
	sampleRows    int
}

// NewQueryExecutorSchemaDescriber creates a schema describer that uses a query executor.
// Pass WithDescribeSchemaAllowlist to declare which schemas the LLM may
// describe; the default is empty (no schemas visible).
func NewQueryExecutorSchemaDescriber(executor QueryExecutor, opts ...SchemaDescriberOption) SchemaDescriber {
	d := &QueryExecutorSchemaDescriber{
		executor: executor,
	}
	for _, opt := range opts {
		opt(d)
	}
	return d
}

// SchemaDescribe executes queries to get detailed schema information.
//
// Accepts either a bare name ("users") or a schema-qualified reference
// ("public.users"). A qualified reference PINS the lookup to that
// schema — but only when the schema is present in the allowlist.
// Qualifying with a schema outside the allowlist returns an error rather
// than silently widening access. Pinning is the disambiguation path when
// two allow-listed schemas hold a same-named table.
//
// When a bare name matches in multiple allow-listed schemas, the earliest
// position in the allowlist wins (via array_position) so results are
// deterministic across planner choices.
//
// Column metadata is read from pg_attribute + pg_type so we can join
// pg_description on (objoid, objsubid) to surface column-level COMMENT ON
// values. Table-level description comes from the same pg_description join
// at objsubid=0.
func (d *QueryExecutorSchemaDescriber) SchemaDescribe(ctx context.Context, tableName string) (*TableSchema, error) {
	allowlist, allSchemas, err := resolveSchemaAllowlist(ctx, d.allowlistFunc, d.allowlist, d.allSchemas)
	if err != nil {
		return nil, fmt.Errorf("failed to look up table: %w", err)
	}
	schemaFilter := allowlist
	bareName := tableName
	pinned := ""
	if idx := strings.Index(tableName, "."); idx > 0 && idx < len(tableName)-1 {
		pinned = tableName[:idx]
		switch {
		case allSchemas:
			// Any non-system schema is describable; system schemas stay
			// invisible even when qualified explicitly.
			if isSystemSchema(pinned) {
				return nil, fmt.Errorf("schema %q is a system schema and cannot be described", pinned)
			}
		case !containsString(allowlist, pinned):
			// Allowlist mode: a schema outside the allowlist is rejected
			// rather than silently widening access.
			return nil, fmt.Errorf("schema %q is not in the describer allowlist", pinned)
		}
		schemaFilter = []string{pinned}
		bareName = tableName[idx+1:]
	}

	// Table description (one row) — also asserts the table exists in a
	// reachable schema. Done as a separate small query to keep the column
	// query simple. The tiebreak for same-named tables across schemas is
	// deterministic: in allowlist mode the earliest allowlist entry wins
	// (array_position); in all-schemas mode public is preferred, then
	// alphabetical.
	var tableQuery string
	var tableArgs []any
	if allSchemas && pinned == "" {
		tableQuery = `
		SELECT
			n.nspname AS schema,
			COALESCE(obj_description(c.oid, 'pg_class'), '') AS description
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relname = $1
		  AND ` + systemSchemaExclusion + `
		  AND has_table_privilege(current_user, c.oid, 'SELECT')
		ORDER BY (n.nspname <> 'public'), n.nspname
		LIMIT 1
	`
		tableArgs = []any{bareName}
	} else {
		tableQuery = `
		SELECT
			n.nspname AS schema,
			COALESCE(obj_description(c.oid, 'pg_class'), '') AS description
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relname = $1
		  AND n.nspname = ANY($2)
		  AND has_table_privilege(current_user, c.oid, 'SELECT')
		ORDER BY array_position($2::text[], n.nspname), n.nspname
		LIMIT 1
	`
		tableArgs = []any{bareName, schemaFilter}
	}
	tableRes, err := d.executor.ExecuteQuery(withTrustedCatalogQuery(ctx, tableQuery), tableQuery, tableArgs, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("failed to look up table: %w", err)
	}
	if len(tableRes.Rows) == 0 {
		return nil, fmt.Errorf("table %q not found in allowed schemas", tableName)
	}
	resolvedSchema, _ := tableRes.Rows[0][0].(string)
	tableDescription, _ := tableRes.Rows[0][1].(string)

	columnsQuery := `
		SELECT
			a.attname                                       AS column_name,
			format_type(a.atttypid, a.atttypmod)            AS data_type,
			NOT a.attnotnull                                AS is_nullable,
			pg_get_expr(ad.adbin, ad.adrelid)               AS column_default,
			COALESCE(d.description, '')                     AS description
		FROM pg_attribute a
		JOIN pg_class c    ON a.attrelid = c.oid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		LEFT JOIN pg_attrdef ad
		       ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
		LEFT JOIN pg_description d
		       ON d.objoid = c.oid
		      AND d.objsubid = a.attnum
		      AND d.classoid = 'pg_class'::regclass
		WHERE c.relname = $1
		  AND n.nspname = $2
		  AND a.attnum > 0
		  AND NOT a.attisdropped
		ORDER BY a.attnum
	`

	columnsResult, err := d.executor.ExecuteQuery(withTrustedCatalogQuery(ctx, columnsQuery), columnsQuery, []any{bareName, resolvedSchema}, 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("failed to describe columns: %w", err)
	}

	columns := make([]ColumnInfo, 0, len(columnsResult.Rows))
	for _, row := range columnsResult.Rows {
		if len(row) < 5 {
			continue
		}

		colName, _ := row[0].(string)
		dataType, _ := row[1].(string)
		nullable, _ := row[2].(bool)
		colDefault := row[3]
		colDescription, _ := row[4].(string)

		var defaultValue *string
		if colDefault != nil {
			if s, ok := colDefault.(string); ok {
				defaultValue = &s
			}
		}

		columns = append(columns, ColumnInfo{
			Name:         colName,
			Type:         dataType,
			Nullable:     nullable,
			DefaultValue: defaultValue,
			Description:  colDescription,
		})
	}

	ts := &TableSchema{
		Name:        bareName,
		Schema:      resolvedSchema,
		Description: tableDescription,
		Columns:     columns,
	}

	if d.sampleRows > 0 {
		// A selectable table's name can hold any character but NUL, so it
		// is quoted, never pasted. Sample failure is non-fatal: column
		// metadata is the primary payload, preview is a nicety.
		if relation, quoteErr := qualifiedName(resolvedSchema, bareName); quoteErr == nil {
			sampleSQL := fmt.Sprintf(`SELECT * FROM %s LIMIT %d`, relation, d.sampleRows)
			if sampleRes, sampleErr := d.executor.ExecuteQuery(withTrustedCatalogQuery(ctx, sampleSQL), sampleSQL, nil, 10*time.Second); sampleErr == nil && sampleRes != nil {
				ts.SampleRows = sampleRes.AllMaps()
			}
		}
	}

	return ts, nil
}
