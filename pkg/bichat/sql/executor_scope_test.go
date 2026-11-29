package sql

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// executorsUnderTest are a plain executor and the BiChat defaults: the
// structural checks hold for every SafeQueryExecutor.
func executorsUnderTest() map[string]*SafeQueryExecutor {
	return map[string]*SafeQueryExecutor{
		"plain":    NewSafeQueryExecutor(nil),
		"bichat":   NewSafeQueryExecutor(nil, BIChatDefaults(func(context.Context) (uuid.UUID, error) { return uuid.Nil, nil })...),
		"catalogs": NewSafeQueryExecutor(nil, append(BIChatDefaults(NoTenantResolver), WithSystemCatalogAccess())...),
	}
}

func TestValidateQuery_TenantScopeCannotBeRebound(t *testing.T) {
	const other = "6f1c7c8e-0000-4000-8000-000000000001"
	cases := []string{
		`SELECT "set_config"('app.tenant_id','` + other + `',true)`,
		`SELECT "SET_CONFIG"('app.tenant_id','` + other + `',true)`,
		`SELECT set_config ('app.tenant_id','` + other + `',true)`,
		"SELECT set_config\n('app.tenant_id','" + other + "',true)",
		`SELECT set_config/**/('app.tenant_id','` + other + `',true)`,
		`SELECT set_config -- c` + "\n" + `('app.tenant_id','` + other + `',true)`,
		`SELECT pg_catalog.set_config('app.tenant_id','` + other + `',true)`,
		`SELECT "pg_catalog"."set_config"('app.tenant_id','` + other + `',true)`,
		`SELECT pg_catalog . "set_config" ('app.tenant_id','` + other + `',true)`,
		`SELECT * FROM set_config('app.tenant_id','` + other + `',true)`,
		// A quote inside a comment must not open a literal that hides code.
		"SELECT 1 -- '\n, set_config('app.tenant_id','" + other + "',true) -- '",
		"SELECT 1 /* ' */, set_config('app.tenant_id','" + other + "',true) -- '",
		"SELECT 1 /* /* nested */ ' */, set_config('app.tenant_id','" + other + "',true) -- '",
		// An escape string's \' does not end it.
		`SELECT E'\'', set_config('app.tenant_id','` + other + `',true) -- '`,
		`SELECT e'\\', set_config('app.tenant_id','` + other + `',true)`,
		// A digit cannot start a dollar-quote tag.
		`SELECT $1$, set_config('app.tenant_id','` + other + `',true), $1$`,
		// Unicode-escaped identifiers spell any name.
		`SELECT U&"\0073et_config"('app.tenant_id','` + other + `',true)`,
		`SELECT U&"!0073et_config" UESCAPE '!'('app.tenant_id','` + other + `',true)`,
		// Functions that run SQL text.
		`SELECT query_to_xml('select set_config(''app.tenant_id'',''` + other + `'',true)', true, false, '')`,
		`SELECT query_to_xml_and_xmlschema('select 1', true, false, '')`,
		`SELECT cursor_to_xml('c', 1, true, false, '')`,
		`SELECT * FROM ts_stat('select set_config(''app.tenant_id'',''x'',true)::tsvector')`,
		`SELECT ts_rewrite('a'::tsquery, 'select 1')`,
		`SELECT * FROM dblink('dbname=x', 'select 1') AS t(a int)`,
		`SELECT dblink_exec('select 1')`,
		`SELECT * FROM crosstab('select 1')`,
		`SELECT * FROM connectby('t', 'a', 'b', '1', 0)`,
		`SELECT * FROM xpath_table('k', 'd', 't', '/x', 'true')`,
		// Large objects read and write server files and data.
		`SELECT "lo_export"(16387, '/tmp/x')`,
		`SELECT "lo_import"('/etc/passwd')`,
		`SELECT lo_get(16387)`,
		`SELECT lo_open(16387, 262144)`,
		`SELECT lo_put(16387, 0, 'x')`,
		`SELECT lo_from_bytea(0, 'x')`,
		`SELECT lo_unlink(16387)`,
		`SELECT lo_create(0)`,
		`SELECT lo_creat(-1)`,
		`SELECT loread(0, 10)`,
		`SELECT lowrite(0, 'x')`,
		`SELECT pg_catalog.lo_truncate(0, 1)`,
	}
	for name, e := range executorsUnderTest() {
		for _, query := range cases {
			t.Run(name+"/"+query, func(t *testing.T) {
				err := e.ValidateQuery(context.Background(), query)
				if !errors.Is(err, ErrDangerousPattern) {
					t.Fatalf("want ErrDangerousPattern, got %v", err)
				}
			})
		}
	}
}

func TestValidateQuery_RefusesASecondStatement(t *testing.T) {
	cases := []string{
		"SELECT 1; SET app.tenant_id = 'x'",
		"SELECT 1; SET LOCAL app.tenant_id = 'x'",
		"SELECT 1;RESET app.tenant_id",
		"SELECT 1; RESET ALL",
		"SELECT 1; DO $$ BEGIN PERFORM 1; END $$",
		"SELECT 1 /* ; */ ; SELECT 2",
	}
	for name, e := range executorsUnderTest() {
		for _, query := range cases {
			t.Run(name+"/"+query, func(t *testing.T) {
				err := e.ValidateQuery(context.Background(), query)
				if !errors.Is(err, ErrMultipleStatements) && !errors.Is(err, ErrDangerousPattern) {
					t.Fatalf("want ErrMultipleStatements, got %v", err)
				}
			})
		}
	}
}

func TestValidateQuery_ScopeChecksKeepOrdinaryQueries(t *testing.T) {
	cases := []string{
		`SELECT "set_config" FROM (SELECT 1 AS "set_config") q`,
		`SELECT 'set_config(''app.tenant_id'', ''x'', true)' AS s`,
		`SELECT $$set_config('a','b',true)$$ AS s`,
		`SELECT current_setting('app.tenant_id', true)`,
		`SELECT my_set_config(1) FROM t`,
		`SELECT t.set_config_count FROM t`,
		`SELECT 1 AS lo_count`,
		`SELECT lo FROM t WHERE lo > 1`,
		`SELECT E'it\'s', 'C:\path' AS p`,
		// The executor pins standard_conforming_strings on: a plain
		// literal's backslash does not escape its closing quote.
		`SELECT * FROM t WHERE path LIKE '%\' AND note LIKE '%;%'`,
		`SELECT * FROM t WHERE path = 'C:\' OR x = 'update this'`,
		`SELECT 1;`,
		"SELECT 1; \n -- done\n",
		`SELECT $1::int, $2::text`,
		// The system catalog policy refuses U& strings; the structural
		// checks do not.
		`SELECT U&'d\0061t\+000061' AS s`,
	}
	for name, e := range executorsUnderTest() {
		for _, query := range cases {
			if name == "bichat" && strings.HasPrefix(query, "SELECT U&") {
				continue
			}
			t.Run(name+"/"+query, func(t *testing.T) {
				if err := e.ValidateQuery(context.Background(), query); err != nil {
					t.Fatalf("ordinary query refused: %v", err)
				}
			})
		}
	}
}
