package sql_test

import (
	"context"
	"testing"

	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/stretchr/testify/require"
)

func TestSystemCatalogPolicy_RefusesCatalogDiscovery(t *testing.T) {
	t.Parallel()

	queries := []string{
		`SELECT table_name, column_name FROM information_schema.columns WHERE table_schema = 'finance'`,
		`SELECT c.relname, a.attname FROM pg_catalog.pg_class c JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid`,
		`SELECT * FROM pg_catalog.pg_tables WHERE schemaname IN ('finance','reporting')`,
		`SELECT relname FROM pg_class`,
		`SELECT * FROM PG_TABLES`,
		`SELECT * FROM "pg_catalog"."pg_class"`,
		`SELECT * FROM "information_schema".tables`,
		`SELECT * FROM "INFORMATION_SCHEMA".TABLES`,
		`SELECT rolname FROM pg_roles`,
		`SELECT query FROM pg_stat_activity`,
		`SELECT pg_get_viewdef('sales.orders_v')`,
		`SELECT pg_get_functiondef(1)`,
		`SELECT 'finance.journal'::regclass`,
		`SELECT 'finance.journal'::REGCLASS::oid`,
		`SELECT CAST('finance' AS regnamespace)`,
		`SELECT regclass 'finance.journal'`,
		`SELECT 'int4'::regtype`,
		`SELECT '{finance.journal}'::_regclass`,
		`SELECT '{x}'::"_regnamespace"`,
		`SELECT CAST('{a}' AS _regtype)`,
		`SELECT to_regclass('finance.journal')`,
		`SELECT "to_regclass"('finance.journal')`,
		`SELECT obj_description(1259)`,
		`SELECT col_description(1259, 1)`,
		`SELECT format_type(23, NULL)`,
		`SELECT has_table_privilege('reader', 'sales.orders', 'SELECT')`,
		`SELECT has_schema_privilege('finance', 'USAGE')`,
		`SELECT current_schemas(true)`,
		`SELECT query_to_xml('select * from pg_cl' || 'ass', true, true, '')`,
		`SELECT query_to_xml_and_xmlschema('select 1', true, true, '')`,
		`SELECT schema_to_xml('finance', true, true, '')`,
		`SELECT table_to_xml('finance.journal', true, true, '')`,
		`SELECT * FROM ts_stat('select to_tsvector(relname) from pg_class')`,
		`SELECT ts_rewrite('a'::tsquery, 'select 1')`,
		`SELECT * FROM dblink('dbname=x', 'select 1') AS t(a int)`,
		`SELECT * FROM crosstab('select 1, 2, 3') AS t(a int, b int)`,
		`SELECT * FROM U&"\0070g_class"`,
		`SELECT * FROM u&"\0061ccounting".journal`,
		`SELECT U&'\0070g_class'`,
		`SELECT current_setting('search_path')`,
		`SELECT current_setting('SEARCH_PATH')`,
		`SELECT current_setting('search_path', true)`,
		`SELECT "current_setting"('search_path')`,
		`SELECT current_setting('search' || '_path')`,
		`SELECT current_setting(concat('search', '_path'))`,
		`SELECT current_setting(E'search\137path')`,
		"SELECT current_setting('search_'\n'path')",
		`SELECT current_setting(lower('SEARCH_PATH'))`,
		`SELECT current_setting($1)`,
		// Functions that resolve a name given as text to a relation or a
		// sequence, or disclose the server's network position.
		`SELECT row_security_active('sales.orders')`,
		`SELECT "row_security_active"('sales.orders')`,
		`SELECT currval('sales.orders_id_seq')`,
		`SELECT nextval('sales.orders_id_seq')`,
		`SELECT setval('sales.orders_id_seq', 1)`,
		`SELECT inet_server_addr()`,
		`SELECT inet_server_port()`,
		`SELECT inet_client_addr()`,
		`SELECT inet_client_port()`,
		// An alias does not exempt a real reference.
		`SELECT 1 AS pg_total FROM pg_class`,
		`SELECT relname AS pg_x FROM pg_catalog.pg_class`,
		`SELECT CAST('x' AS pg_catalog.text)`,
		`SELECT x.as pg_class FROM t x`,
		// With standard_conforming_strings off PostgreSQL reads '\'' as one
		// literal, leaving pg_class outside any string.
		`SELECT '\'' , relname FROM pg_class -- '`,
		// A literal must not hide a reference that follows it.
		`SELECT 'x', relname FROM pg_class`,
		`SELECT $$x$$, relname FROM pg_class`,
	}
	policy := bichatsql.NewSystemCatalogPolicy()
	for _, query := range queries {
		err := policy.Check(context.Background(), query)
		require.ErrorIs(t, err, bichatsql.ErrSystemCatalogAccess, query)
	}
}

func TestSystemCatalogPolicy_RefusesHiddenStatements(t *testing.T) {
	t.Parallel()

	queries := []string{
		`SELECT 1; SELECT relname FROM orders`,
		`SELECT 1; SET LOCAL statement_timeout = 0`,
		`SELECT 'x;'; SELECT 2`,
		`SELECT "odd;name" FROM t; SELECT 2`,
		"SELECT 1 -- note\n; SELECT 2",
		`SELECT * FROM finance/**/.journal`,
		`SELECT * FROM "finance"/* /* */ */."journal"`,
		`SELECT 1 /* pg_class */`,
		// With standard_conforming_strings off the comment is real.
		`SELECT 'a\'' /* x */, 1`,
	}
	policy := bichatsql.NewSystemCatalogPolicy()
	for _, query := range queries {
		err := policy.Check(context.Background(), query)
		require.ErrorIs(t, err, bichatsql.ErrSystemCatalogAccess, query)
	}
}

func TestSystemCatalogPolicy_AllowsReportingSQL(t *testing.T) {
	t.Parallel()

	queries := []string{
		`SELECT * FROM sales.orders`,
		"-- totals by month\nSELECT date_trunc('month', created_at) AS month, sum(amount) FROM sales.orders GROUP BY 1;",
		`SELECT product_description, region, registration_number, page_count FROM crm.clients LIMIT 10;  `,
		`WITH t AS (SELECT id FROM support.tickets) SELECT count(*) FROM t; -- done`,
		`SELECT * FROM sales.orders WHERE number ILIKE '%abc%'`,
		`SELECT finance_note FROM public.payments`,
		`SELECT * FROM crm.clients WHERE to_tsvector('english'::regconfig, name) @@ plainto_tsquery('x')`,
		`SELECT 'simple'::regdictionary`,
		`SELECT regtype_name, my_regclass_col FROM crm.mappings`,
		`SELECT string_agg(name, '; ') FROM crm.clients`,
		`SELECT E'it\'s; fine', $$a;b$$, "odd;name" FROM crm.clients;`,
		"-- step 1; group by month\nSELECT count(*) FROM sales.orders",
		// Literals and comments that merely mention a catalog name.
		`SELECT * FROM ops.jobs WHERE command LIKE '%pg_dump%'`,
		`SELECT * FROM ops.jobs WHERE note = 'see information_schema docs'`,
		`SELECT $tag$pg_class$tag$ AS label`,
		`SELECT E'pg_\'class' AS label`,
		"-- pg_class is not read here\nSELECT 1",
		"SELECT 1 -- pg_class\n",
		`SELECT $1::text, $2 FROM sales.orders`,
		// A backslash literal does not turn a later '; ' into a statement.
		`SELECT regexp_replace(x, '\s+', ' '), string_agg(y, '; ') FROM t`,
		"SELECT * FROM t WHERE code ~ '^\\d+$' -- step 1; next\nAND x = 1",
		// Aliases and literals that only look like catalog references.
		`SELECT 1 AS pg_total`,
		`SELECT count(*) AS pg_count, sum(amount) AS "pg_sum" FROM sales.orders`,
		`SELECT o.id AS pg_ref FROM sales.orders AS o`,
		`SELECT * FROM ops.settings WHERE name = 'search_path'`,
		`SELECT 'search_path is a setting' AS note`,
		`SELECT * FROM ops.jobs WHERE note LIKE '%/*%'`,
		`SELECT $$ /* not a comment */ $$ AS s`,
		`SELECT current_setting('app.tenant_id', true)`,
		`SELECT current_setting('TimeZone')`,
		`SELECT version(), current_database(), current_user, session_user`,
	}
	policy := bichatsql.NewSystemCatalogPolicy()
	for _, query := range queries {
		require.NoError(t, policy.Check(context.Background(), query), query)
	}
}

func TestSystemCatalogPolicy_RefusalNamesSchemaTools(t *testing.T) {
	t.Parallel()

	err := bichatsql.NewSystemCatalogPolicy().Check(context.Background(), `SELECT relname FROM pg_class`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "schema list")
	require.Contains(t, err.Error(), "schema describe")
}

func TestBIChatDefaults_InstallsSystemCatalogGuard(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	query := `SELECT relname FROM pg_class`

	defaults := bichatsql.NewSafeQueryExecutor(nil, bichatsql.BIChatDefaults(nil)...)
	require.ErrorIs(t, defaults.ValidateQuery(ctx, query), bichatsql.ErrSystemCatalogAccess)

	// A consumer policy must not replace the guard.
	called := false
	withPolicy := bichatsql.NewSafeQueryExecutor(nil, append(bichatsql.BIChatDefaults(nil),
		bichatsql.WithQueryPolicy(bichatsql.PolicyFunc(func(context.Context, string) error {
			called = true
			return nil
		})),
	)...)
	require.ErrorIs(t, withPolicy.ValidateQuery(ctx, query), bichatsql.ErrSystemCatalogAccess)
	require.False(t, called, "the guard runs before the consumer policy")
	require.NoError(t, withPolicy.ValidateQuery(ctx, `SELECT id FROM sales.orders`))
	require.True(t, called)

	optOut := bichatsql.NewSafeQueryExecutor(nil, append(bichatsql.BIChatDefaults(nil),
		bichatsql.WithSystemCatalogAccess(),
	)...)
	require.NoError(t, optOut.ValidateQuery(ctx, query))

	// Executors built without the preset keep their previous behaviour.
	plain := bichatsql.NewSafeQueryExecutor(nil)
	require.NoError(t, plain.ValidateQuery(ctx, query))
}
