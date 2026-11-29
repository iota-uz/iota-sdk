package sql

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"
)

// ErrSystemCatalogAccess is wrapped by every refusal of NewSystemCatalogPolicy.
var ErrSystemCatalogAccess = errors.New("system catalog access is not allowed")

const (
	systemCatalogMessage = "PostgreSQL system catalogs (information_schema, pg_catalog, pg_* relations and functions, reg* casts) " +
		"are not available to model-written SQL; use the schema list and schema describe tools to discover tables and columns"
	blockCommentMessage   = "block comments (/* */) are not allowed in model-written SQL; use -- line comments"
	multiStatementMessage = "only one SQL statement is allowed per query"
)

// systemCatalogPatterns run on case-folded text in which string literals and
// comments are blanked but identifiers (quoted or not) stay visible. The
// leading boundary treats `$` as an identifier byte, as PostgreSQL does.
var systemCatalogPatterns = []*regexp.Regexp{
	// information_schema and every pg_* relation, view or function, qualified
	// or not: pg_catalog is always on the search path.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?information_schema`),
	regexp.MustCompile(`(^|[^a-z0-9_$])"?pg_`),
	// Object-identifier types (and their _-prefixed array types) resolve a
	// string to a catalog object, and their input/output functions
	// (regclassout(1259), regrolein('x')) do the same without a cast. aclitem
	// reads role names the same way. The text-search regconfig /
	// regdictionary types disclose no relation.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?_?(regclass|regnamespace|regproc|regprocedure|regoper|regoperator|regtype|regrole|regcollation)(in|out|recv|send)?([^a-z0-9_$]|$)`),
	regexp.MustCompile(`(^|[^a-z0-9_$])"?_?aclitem([^a-z0-9_$]|$)`),
	regexp.MustCompile(`(^|[^a-z0-9_$])"?to_reg[a-z]*"?[ \t\n\r\f\v]*\(`),
	// Catalog helpers that live in pg_catalog without the pg_ prefix.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?(obj_description|col_description|shobj_description|format_type|current_schemas|has_[a-z_]+_privilege|oidvectortypes|acldefault|aclexplode|aclinsert|aclremove|aclcontains|aclitemin|aclitemout|makeaclitem)"?[ \t\n\r\f\v]*\(`),
	// Functions that run SQL text or dump a schema/table given by name; a
	// query assembled from string fragments would bypass every name check.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?(query|table|schema|database|cursor)_to_xml[a-z_]*"?[ \t\n\r\f\v]*\(`),
	regexp.MustCompile(`(^|[^a-z0-9_$])"?(ts_stat|ts_rewrite|dblink[a-z_]*|crosstab[0-9]*|connectby|xpath_table)"?[ \t\n\r\f\v]*\(`),
	// Functions that resolve a relation or sequence named in a string (an
	// implicit regclass cast), and ones that disclose the server's network
	// position. version(), current_database(), current_user and
	// session_user stay available.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?(row_security_active|currval|nextval|setval|brin_summarize_range|brin_summarize_new_values|brin_desummarize_range|gin_clean_pending_list|inet_server_addr|inet_server_port|inet_client_addr|inet_client_port)"?[ \t\n\r\f\v]*\(`),
	// search_path named outside a string; current_setting's argument is
	// checked separately.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?search_path`),
	// Field-selection notation: (arg).fn calls fn(arg). In attribute position
	// the functions above are matched by exact name, so columns that merely
	// start with one (t.currval_col) stay available.
	attributeCallPattern(catalogAttributeFunctions()),
}

// catalogAttributeFunctions are the functions the patterns above refuse in
// call position, as PostgreSQL 18 names them, plus current_setting, whose
// argument cannot be checked when it is written before the name.
func catalogAttributeFunctions() []string {
	names := []string{
		"to_regclass", "to_regcollation", "to_regnamespace", "to_regoper", "to_regoperator",
		"to_regproc", "to_regprocedure", "to_regrole", "to_regtype", "to_regtypemod",
		"obj_description", "col_description", "shobj_description", "format_type", "current_schemas",
		"has_any_column_privilege", "has_column_privilege", "has_database_privilege",
		"has_foreign_data_wrapper_privilege", "has_function_privilege", "has_language_privilege",
		"has_largeobject_privilege", "has_parameter_privilege", "has_schema_privilege",
		"has_sequence_privilege", "has_server_privilege", "has_table_privilege",
		"has_tablespace_privilege", "has_type_privilege",
		"oidvectortypes", "acldefault", "aclexplode", "aclinsert", "aclremove", "aclcontains",
		"aclitemin", "aclitemout", "makeaclitem",
		"row_security_active", "currval", "nextval", "setval",
		"brin_summarize_range", "brin_summarize_new_values", "brin_desummarize_range", "gin_clean_pending_list",
		"inet_server_addr", "inet_server_port", "inet_client_addr", "inet_client_port",
		"current_setting",
	}
	for name := range dangerousFunctions {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// attributeCallPattern matches one of names as the whole identifier right
// after a ".", quoted or not, across whitespace (comments are blanked before
// the patterns run): t."currval total" and t.currvalé are other names.
func attributeCallPattern(names []string) *regexp.Regexp {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = regexp.QuoteMeta(name)
	}
	alternatives := `(?:` + strings.Join(quoted, "|") + `)`
	return regexp.MustCompile(`\.[ \t\n\r\f\v]*(?:"` + alternatives + `"|` + alternatives + `(?:[^a-z0-9_$\x{80}-\x{10FFFF}]|$))`)
}

// currentSettingCall finds current_setting calls in masked text.
var currentSettingCall = regexp.MustCompile(`(^|[^a-z0-9_$])"?current_setting"?[ \t\n\r\f\v]*\(`)

// currentSettingArgs is the only argument list current_setting may take: one
// plain literal with no backslash, optionally followed by true or false.
var currentSettingArgs = regexp.MustCompile(`^[ \t\n\r\f\v]*'((?:[^'\\]|'')*)'[ \t\n\r\f\v]*(?:,[ \t\n\r\f\v]*(?:true|false)[ \t\n\r\f\v]*)?\)`)

// pgAlias finds a pg_-prefixed name right after the AS keyword: a column or
// table alias, which reads nothing.
var pgAlias = regexp.MustCompile(`(^|[^a-z0-9_$.])as[ \t\n\r\f\v]+("?pg_[a-z0-9_$]*"?)`)

// rawSystemCatalogPatterns run on the raw case-folded text, literals
// included: U&'...' / U&"..." spell text no other pattern can read.
var rawSystemCatalogPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(^|[^a-z0-9_$])u&["']`),
}

type trustedCatalogQueryKey struct{}

// withTrustedCatalogQuery marks query as SDK-authored catalog SQL. Only this
// package can set the marker, and it covers only the exact query text.
func withTrustedCatalogQuery(ctx context.Context, query string) context.Context {
	return context.WithValue(ctx, trustedCatalogQueryKey{}, query)
}

func isTrustedCatalogQuery(ctx context.Context, query string) bool {
	marked, ok := ctx.Value(trustedCatalogQueryKey{}).(string)
	return ok && marked == query
}

// NewSystemCatalogPolicy refuses SQL that reads PostgreSQL system catalogs or
// hides text from name-based policies:
//
//   - information_schema and any pg_* relation or function (qualified,
//     unqualified, quoted, any case);
//   - reg* object-identifier casts except regconfig / regdictionary, their
//     input/output functions (regclassout, regrolein, ...), aclitem, and
//     to_reg* calls;
//   - catalog helpers (obj_description, col_description, format_type,
//     has_*_privilege, current_schemas, oidvectortypes, the acl* functions,
//     ...);
//   - functions that execute SQL from a string (query_to_xml family,
//     ts_stat, ts_rewrite, dblink, crosstab, connectby, xpath_table);
//   - functions that resolve a relation or sequence named in a string
//     (row_security_active, currval, nextval, setval, brin_summarize_*,
//     brin_desummarize_range, gin_clean_pending_list) and the inet_server_* /
//     inet_client_* functions;
//   - search_path outside a string literal, and current_setting with any
//     argument but a single plain literal that does not name search_path,
//     optionally followed by true or false;
//   - the functions above in field-selection notation, (arg).fn, matched by
//     exact name after a ".";
//   - U& Unicode-escaped identifiers and strings;
//   - block comments outside string literals (they nest, so no pattern can
//     skip them);
//   - a second statement after `;`.
//
// String literals and -- comments are blanked before the catalog-name
// patterns run, so `LIKE '%pg_dump%'` and `LIKE '%/*%'` pass. A pg_* name
// written as an alias (`AS pg_total`) is not a reference; any other pg_*
// identifier is, columns included. From the first plain literal whose end
// depends on backslash escapes ('x\'y') on, nothing is blanked: with
// standard_conforming_strings off PostgreSQL would split it differently; a
// backslash literal that ends at the same quote either way ('C:\path') is
// blanked like any other. Semicolons inside literals, quoted identifiers and
// comments do not count as statement separators, nor does a leading ";".
//
// The SDK schema lister and describer run their own catalog SQL through the
// same executor; they mark it with a context value only this package can set,
// and the policy admits exactly the marked query text.
//
// Refusals wrap ErrSystemCatalogAccess and name the schema tools so the model
// can recover. This is a guard on model-written SQL, not a parser: keep the
// database role's grants as the real boundary.
func NewSystemCatalogPolicy() QueryPolicy {
	return PolicyFunc(func(ctx context.Context, query string) error {
		if isTrustedCatalogQuery(ctx, query) {
			return nil
		}
		// ASCII folding, as PostgreSQL folds unquoted identifiers, keeps
		// offsets in folded and masked aligned.
		folded := asciiLower(query)
		masked := asciiLower(maskSQL(query, maskOptions{literals: true}))
		// maskSQL leaves everything after an ambiguous backslash literal
		// visible, so a real comment cannot hide in what it blanked; quoted
		// identifiers are blanked here, as "a/*b" is a name.
		if strings.Contains(maskSQL(query, maskOptions{literals: true, identifiers: true}), "/*") {
			return refuseCatalog(blockCommentMessage)
		}
		for _, pattern := range rawSystemCatalogPatterns {
			if pattern.MatchString(folded) {
				return refuseCatalog(systemCatalogMessage)
			}
		}
		if !currentSettingArgumentsSafe(asciiLower(maskSQL(query, maskOptions{})), masked) {
			return refuseCatalog(systemCatalogMessage)
		}
		unaliased := blankPGAliases(masked)
		for _, pattern := range systemCatalogPatterns {
			if pattern.MatchString(unaliased) {
				return refuseCatalog(systemCatalogMessage)
			}
		}
		if hasStatementAfterSemicolon(maskSQL(query, maskOptions{literals: true, identifiers: true, standardStrings: true})) {
			return refuseCatalog(multiStatementMessage)
		}
		return nil
	})
}

// currentSettingArgumentsSafe admits current_setting only with a single
// literal setting name that is not search_path: an expression could assemble
// that name from fragments. uncommented is the query with -- comments
// blanked, aligned with masked.
func currentSettingArgumentsSafe(uncommented, masked string) bool {
	for _, loc := range currentSettingCall.FindAllStringIndex(masked, -1) {
		args := currentSettingArgs.FindStringSubmatch(uncommented[loc[1]:])
		if args == nil || strings.Contains(args[1], "search_path") {
			return false
		}
	}
	return true
}

// aliasColumnList matches a table alias's column list: plain or quoted
// names only, which a type modifier or a call argument list is not.
var aliasColumnList = regexp.MustCompile(`^\((?:[ \t\n\r\f\v]*(?:[a-z_][a-z0-9_$]*|"(?:[^"]|"")*")[ \t\n\r\f\v]*,)*[ \t\n\r\f\v]*(?:[a-z_][a-z0-9_$]*|"(?:[^"]|"")*")[ \t\n\r\f\v]*\)`)

// blankPGAliases blanks pg_-prefixed names written as an alias (AS pg_total,
// AS pg_totals(n)), unless a "." or another "(" follows: a qualified name after
// AS is a type, and the pattern keeps refusing it. Only the alias is blanked;
// names in its column list stay visible.
func blankPGAliases(masked string) string {
	out := []byte(masked)
	for _, m := range pgAlias.FindAllStringSubmatchIndex(masked, -1) {
		start, end := m[4], m[5]
		rest := strings.TrimLeft(masked[end:], " \t\n\r\f\v")
		if rest != "" && (rest[0] == '.' || (rest[0] == '(' && !aliasColumnList.MatchString(rest))) {
			continue
		}
		for k := start; k < end; k++ {
			out[k] = ' '
		}
	}
	return string(out)
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

func refuseCatalog(message string) error {
	return &systemCatalogError{message: message}
}

type systemCatalogError struct{ message string }

func (e *systemCatalogError) Error() string { return e.message }

func (e *systemCatalogError) Unwrap() error { return ErrSystemCatalogAccess }

// hasStatementAfterSemicolon reports whether anything other than whitespace
// or further semicolons follows the first semicolon that ends a statement:
// PostgreSQL drops empty statements. query must already have literals,
// identifiers and comments blanked.
func hasStatementAfterSemicolon(query string) bool {
	query = strings.TrimLeft(query, "; \t\n\r\f\v")
	idx := strings.IndexByte(query, ';')
	if idx < 0 {
		return false
	}
	return strings.TrimLeft(query[idx+1:], "; \t\n\r\f\v") != ""
}

// maskOptions selects what maskSQL blanks besides -- comments.
type maskOptions struct {
	// literals blanks '...', E'...' and $tag$...$tag$ literals.
	literals bool
	// identifiers blanks quoted identifiers; otherwise they stay visible.
	identifiers bool
	// standardStrings reads plain literals with standard_conforming_strings
	// on, the PostgreSQL default. Otherwise a plain literal whose end depends
	// on that setting stops the masking, leaving it and everything after it
	// visible.
	standardStrings bool
}

// maskSQL replaces -- comments, and the literals and quoted identifiers opts
// selects, with spaces of the same length, so offsets stay aligned with
// query. Constructs are recognised in PostgreSQL's order of precedence, so a
// quote inside a comment or a "--" inside a literal is not a token.
//
// Without standardStrings, a plain literal that ends at the same quote with
// and without backslash escapes (such as 'C:\path') is masked and the scan
// goes on; one that does not ('x\'y') stops the masking. The statement split
// uses standardStrings: it is a belt, since the extended query protocol
// refuses multiple statements anyway.
//
// Unterminated constructs blank the rest of the query. Block comments are not
// handled: callers refuse them first.
func maskSQL(query string, opts maskOptions) string {
	out := []byte(query)
	blank := func(from, to int) {
		for k := from; k < to && k < len(out); k++ {
			out[k] = ' '
		}
	}
	for i := 0; i < len(query); {
		c := query[i]
		switch {
		case c == '\'':
			escapes := i > 0 && (query[i-1] == 'e' || query[i-1] == 'E') && (i == 1 || !isSQLIdentByte(query[i-2]))
			end := literalEnd(query, i, escapes)
			if !escapes && !opts.standardStrings && literalEnd(query, i, true) != end {
				// Where this literal ends depends on standard_conforming_strings:
				// leave it and the rest of the query visible.
				return string(out)
			}
			if opts.literals {
				blank(i, end)
			}
			i = end
		case c == '"':
			j := i + 1
			for j < len(query) {
				if query[j] == '"' {
					if j+1 < len(query) && query[j+1] == '"' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			if opts.identifiers {
				blank(i, j+1)
			}
			i = j + 1
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			end := lineCommentEnd(query, i)
			blank(i, end)
			i = end
		case c == '$' && (i == 0 || !isSQLIdentByte(query[i-1])):
			j := i + 1
			if j < len(query) && query[j] >= '0' && query[j] <= '9' {
				i = j
				continue
			}
			for j < len(query) && isSQLIdentByte(query[j]) && query[j] != '$' {
				j++
			}
			if j >= len(query) || query[j] != '$' {
				i++
				continue
			}
			tag := query[i : j+1]
			end := strings.Index(query[j+1:], tag)
			next := len(query)
			if end >= 0 {
				next = j + 1 + end + len(tag)
			}
			if opts.literals {
				blank(i, next)
			}
			i = next
		default:
			i++
		}
	}
	return string(out)
}

func isSQLIdentByte(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c >= 0x80
}
