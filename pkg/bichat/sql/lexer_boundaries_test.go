package sql_test

import (
	"context"
	"errors"
	"testing"

	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func boundaryExecutors() map[string]*bichatsql.SafeQueryExecutor {
	return map[string]*bichatsql.SafeQueryExecutor{
		"plain":  bichatsql.NewSafeQueryExecutor(nil),
		"bichat": bichatsql.NewSafeQueryExecutor(nil, bichatsql.BIChatDefaults(nil)...),
	}
}

func TestValidateQuery_AllowsTokenBoundariesPostgreSQLAccepts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	queries := []string{
		// PostgreSQL drops empty statements.
		`; SELECT 1`,
		`;; SELECT 1;`,
		// A CTE column list is not a call.
		`WITH lo_summary(n) AS (SELECT 1) SELECT n FROM lo_summary`,
		`WITH a AS (SELECT 1), lo_rows(x, "y") AS NOT MATERIALIZED (VALUES (1, 2)) SELECT * FROM lo_rows`,
		`WITH RECURSIVE set_config(n) AS MATERIALIZED ((SELECT 1)) SELECT n FROM set_config`,
		`WITH lo_summary(n) AS(SELECT 1) SELECT n FROM lo_summary`,
		"WITH lo_summary(n)\vAS\vNOT\vMATERIALIZED\v(\vSELECT 1) SELECT n FROM lo_summary",
		// A table alias with a column list.
		`SELECT * FROM (VALUES (1)) AS pg_totals(n)`,
		`SELECT * FROM (VALUES (1, 2)) AS "pg_totals" (n, "m")`,
		// "/*" inside a quoted identifier is part of the name.
		`SELECT "a/*b" FROM t`,
		// A line comment before the setting name.
		"SELECT current_setting(-- time zone\n'TimeZone')",
		"SELECT current_setting('app.tenant_id' -- scope\n, true)",
		// A backslash literal that ends at the same quote in both string
		// modes does not unmask what follows.
		`SELECT 'C:\path' AS p, 'pg_class' AS label`,
		// Quoted and non-ASCII attributes that only start like a function.
		`SELECT t."currval total", t.currvalé, t."nextval_at" FROM t`,
		// A continued E'' literal keeps its escape mode.
		"SELECT E'first'\n       'it\\'s; fine'",
		"SELECT E'first' -- note\n  -- more\n 'it\\'s; fine' AS v",
		// PostgreSQL's whitespace includes the vertical tab.
		"SELECT current_setting(\v'TimeZone'\v,\vtrue\v)",
		"SELECT 1 AS\vpg_total",
	}
	for name, e := range boundaryExecutors() {
		for _, query := range queries {
			assert.NoError(t, e.ValidateQuery(ctx, query), "%s: %s", name, query)
		}
	}
}

func TestValidateQuery_RefusesSpellingsNextToAcceptedBoundaries(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	refused := func(err error) bool {
		return errors.Is(err, bichatsql.ErrMultipleStatements) || errors.Is(err, bichatsql.ErrDangerousPattern) ||
			errors.Is(err, bichatsql.ErrWriteOperation) || errors.Is(err, bichatsql.ErrSystemCatalogAccess)
	}
	both := []string{
		`; SELECT 1; SELECT 2`,
		`;; SELECT 1 ;; SELECT 2`,
		`; DELETE FROM t`,
		// Calls stay calls, whatever follows them.
		`SELECT * FROM lo_import('/etc/passwd') AS (n int)`,
		`SELECT * FROM lo_get(1) AS t(n)`,
		`SELECT lo_summary(n) FROM t`,
		`WITH lo_summary(n) AS (SELECT 1) SELECT lo_summary(n) FROM lo_summary`,
		`WITH s(n) AS (SELECT lo_get(1)) SELECT n FROM s`,
		`SELECT lo_get(1)aspect(SELECT 1)`,
		`SELECT * FROM lo_get(1) ASNOT MATERIALIZED (SELECT 1)`,
		`WITH s(n) AS (SELECT set_config('app.tenant_id', 'x', true)) SELECT n FROM s`,
		// PostgreSQL reads the continuation as part of the E'' literal, so
		// the call after it is code.
		"SELECT E'a'\n'\\'x' , lo_get(1) --'",
		"SELECT E'a' -- c\n '\\'x' , set_config('app.tenant_id', 'x', true) --'",
	}
	guarded := []string{
		`SELECT * FROM t AS pg_x(n) JOIN pg_class c ON true`,
		`SELECT * FROM t AS pg_x(relname, pg_class)`,
		`SELECT 1 AS pg_read_file('/etc/passwd')`,
		`SELECT CAST(x AS pg_catalog.text)`,
		`SELECT "a" /* pg_class */ FROM t`,
		`SELECT "a/*b" FROM t /* x */`,
		"SELECT current_setting(-- c\n'search_path')",
		"SELECT current_setting(-- c\n'search' || '_path')",
		"SELECT current_setting('x' -- c\n, 'y')",
		`SELECT 'C:\path' AS p, relname FROM pg_class`,
		`SELECT 'x\'y' AS p, relname FROM pg_class -- '`,
		`SELECT t."currval" FROM t`,
		`SELECT (x)."currval" FROM t`,
		`SELECT (x).currval FROM t`,
		"SELECT E'a'\n'\\'x' , relname FROM pg_class --'",
		// A vertical tab before the parenthesis is still a call.
		"SELECT currval\v('sales.orders_id_seq')",
		"SELECT to_regclass\v('pg_catalog.pg_class')",
		"SELECT format_type\v(23, NULL)",
		"SELECT \"has_table_privilege\"\v('a', 'b', 'SELECT')",
		"SELECT query_to_xml\v('select 1', true, true, '')",
		"SELECT * FROM ts_stat\v('select 1')",
		"SELECT current_setting\v('search_path')",
		"SELECT current_setting\v(\v'search' || '_path')",
		"SELECT oidvectortypes\v('23 25')",
	}
	for name, e := range boundaryExecutors() {
		for _, query := range both {
			err := e.ValidateQuery(ctx, query)
			assert.True(t, refused(err), "%s: %s: %v", name, query, err)
		}
	}
	e := boundaryExecutors()["bichat"]
	for _, query := range guarded {
		err := e.ValidateQuery(ctx, query)
		assert.True(t, refused(err), "%s: %v", query, err)
	}
}

func TestSystemCatalogPolicy_RefusesRegistryFunctions(t *testing.T) {
	t.Parallel()

	policy := bichatsql.NewSystemCatalogPolicy()
	types := []string{"regclass", "regcollation", "regnamespace", "regoper", "regoperator", "regproc", "regprocedure", "regrole", "regtype"}
	for _, typ := range types {
		for _, suffix := range []string{"in", "out", "recv", "send"} {
			name := typ + suffix
			for _, query := range []string{
				`SELECT ` + name + `('1259')`,
				`SELECT "` + name + `"('1259')`,
				`SELECT pg_catalog.` + name + `('1259')`,
				`SELECT ('1259'::oid).` + name,
				`SELECT ('1259'::oid)."` + name + `"`,
				`SELECT (x) . ` + name + ` FROM t`,
			} {
				t.Run(query, func(t *testing.T) {
					require.ErrorIs(t, policy.Check(context.Background(), query), bichatsql.ErrSystemCatalogAccess)
				})
			}
		}
	}
	for _, query := range []string{
		`SELECT oidvectortypes('23 25')`,
		`SELECT makeaclitem(10, 10, 'SELECT', false)::text`,
		`SELECT acldefault('r', 10)`,
		`SELECT * FROM aclexplode(acldefault('r', 10))`,
		`SELECT 'postgres=r/postgres'::aclitem`,
		`SELECT ('23 25'::oidvector).oidvectortypes`,
		`SELECT brin_summarize_new_values('sales.orders_brin')`,
		`SELECT gin_clean_pending_list('sales.orders_gin')`,
	} {
		t.Run(query, func(t *testing.T) {
			require.ErrorIs(t, policy.Check(context.Background(), query), bichatsql.ErrSystemCatalogAccess)
		})
	}
	for _, query := range []string{
		`SELECT regtype_name, regclass_out, t.regclassout_note FROM t`,
		`SELECT regexp_replace(name, 'a', 'b'), regr_slope(y, x) FROM t`,
		`SELECT acl_note, aclitem_count FROM t`,
	} {
		assert.NoError(t, policy.Check(context.Background(), query), query)
	}
}
