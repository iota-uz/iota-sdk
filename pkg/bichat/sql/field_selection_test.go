package sql_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/stretchr/testify/require"
)

// functionSpellings writes a one-argument call of fn in every notation
// PostgreSQL accepts for it. %s is replaced by the function name.
var functionSpellings = []string{
	`SELECT ('x'::text).%s`,
	`SELECT (('x'::text).%s).word`,
	`SELECT ('x'::text).%s.word`,
	`SELECT (('x'::text).%s).*`,
	`SELECT ('x'::text)."%s"`,
	`SELECT ('x'::text) . %s`,
	"SELECT ('x'::text). -- c\n %s",
	"SELECT ('x'::text)\n.\t%s",
	`SELECT (t.v).%s FROM t`,
	`SELECT t.%s FROM t`,
	`SELECT %s('x')`,
	`SELECT "%s"('x')`,
	`SELECT pg_catalog.%s('x')`,
	`SELECT "pg_catalog"."%s"('x')`,
	"SELECT %s -- c\n ('x')",
	`SELECT %s(VARIADIC ARRAY['x'])`,
	`SELECT %s(query => 'x')`,
	`SELECT * FROM %s('x') AS r`,
	`SELECT * FROM ROWS FROM (%s('x')) AS r`,
	`SELECT count(*) FILTER (WHERE true) FROM %s('x')`,
}

// blockCommentSpellings are refused by the catalog guard for their comment;
// the plain executor reads past it.
var blockCommentSpellings = []string{
	`SELECT ('x'::text)./* c */%s`,
	`SELECT ('x'::text) /* c */ . /* d */ "%s"`,
	`SELECT %s /* c */ ('x')`,
}

// executorFunctions are refused by every executor.
var executorFunctions = []string{
	"set_config", "ts_stat", "ts_rewrite", "crosstab", "crosstab2", "dblink", "dblink_exec", "dblink_connect_u",
	"lo_get", "lo_import", "lo_export", "lo_unlink", "lo_from_bytea", "loread",
	"query_to_xml", "query_to_xmlschema", "cursor_to_xml", "table_to_xml", "table_to_xml_and_xmlschema",
	"schema_to_xml", "database_to_xml", "database_to_xmlschema", "connectby", "xpath_table",
	"pg_read_file", "pg_read_binary_file", "pg_ls_dir", "pg_ls_waldir", "pg_stat_file", "pg_current_logfile",
}

// catalogFunctions are refused where the system-catalog guard is installed.
var catalogFunctions = []string{
	"to_regclass", "to_regtypemod", "to_regnamespace", "current_schemas", "row_security_active",
	"currval", "nextval", "setval", "obj_description", "format_type", "has_table_privilege",
	"has_largeobject_privilege",
}

func spell(spelling, name string) string {
	return strings.ReplaceAll(spelling, "%s", name)
}

func TestValidateQuery_RefusesFunctionsInEveryNotation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	plain := bichatsql.NewSafeQueryExecutor(nil)
	guarded := bichatsql.NewSafeQueryExecutor(nil, bichatsql.BIChatDefaults(nil)...)
	upper := func(s string) string { return strings.ToUpper(s) }
	for _, name := range executorFunctions {
		for _, spelling := range append(append([]string{}, functionSpellings...), blockCommentSpellings...) {
			for _, n := range []string{name, upper(name)} {
				query := spell(spelling, n)
				require.ErrorIs(t, plain.ValidateQuery(ctx, query), bichatsql.ErrDangerousPattern, query)
				err := guarded.ValidateQuery(ctx, query)
				require.True(t, errors.Is(err, bichatsql.ErrDangerousPattern) || errors.Is(err, bichatsql.ErrSystemCatalogAccess), "%s: %v", query, err)
			}
		}
	}
	for _, name := range catalogFunctions {
		for _, spelling := range append(append([]string{}, functionSpellings...), blockCommentSpellings...) {
			query := spell(spelling, name)
			require.ErrorIs(t, guarded.ValidateQuery(ctx, query), bichatsql.ErrSystemCatalogAccess, query)
		}
	}
	// current_setting is admitted with a literal argument only, which the
	// field-selection notation cannot have.
	for _, query := range []string{
		`SELECT ('search_path'::text).current_setting`,
		`SELECT ('search_' || 'path').current_setting`,
		`SELECT ('x'::text)."current_setting"`,
	} {
		require.ErrorIs(t, guarded.ValidateQuery(ctx, query), bichatsql.ErrSystemCatalogAccess, query)
	}
}

func TestValidateQuery_KeepsColumnsThatStartLikeAFunction(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	queries := []string{
		`SELECT t.lo_amount, t.currval_col, x.set_config_id FROM t JOIN x ON x.id = t.id`,
		`SELECT t."lo_amount", t.dblink_id, t.crosstab_total, t.ts_stats, t.to_regclass_name FROM t`,
		`SELECT o.row_security_active_flag, o.current_schemas_list, o.nextval_at, o.query_to_xml_note FROM o`,
		`SELECT t.lower, t.logged_at, t.lo FROM t`,
		`SELECT lo_amount, set_config_id, currval_col FROM t`,
		`SELECT 1.5, t.id FROM t`,
	}
	executors := map[string]*bichatsql.SafeQueryExecutor{
		"plain":  bichatsql.NewSafeQueryExecutor(nil),
		"bichat": bichatsql.NewSafeQueryExecutor(nil, bichatsql.BIChatDefaults(nil)...),
	}
	for name, e := range executors {
		for _, query := range queries {
			require.NoError(t, e.ValidateQuery(ctx, query), "%s: %s", name, query)
		}
	}
}
