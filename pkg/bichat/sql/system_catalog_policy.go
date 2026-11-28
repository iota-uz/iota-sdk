package sql

import (
	"context"
	"errors"
	"regexp"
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
	// string to a catalog object. The text-search regconfig / regdictionary
	// types disclose no relation.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?_?(regclass|regnamespace|regproc|regprocedure|regoper|regoperator|regtype|regrole|regcollation)([^a-z0-9_$]|$)`),
	regexp.MustCompile(`(^|[^a-z0-9_$])"?to_reg[a-z]*"?\s*\(`),
	// Catalog helpers that live in pg_catalog without the pg_ prefix.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?(obj_description|col_description|shobj_description|format_type|current_schemas|has_[a-z_]+_privilege)"?\s*\(`),
	// Functions that run SQL text or dump a schema/table given by name; a
	// query assembled from string fragments would bypass every name check.
	regexp.MustCompile(`(^|[^a-z0-9_$])"?(query|table|schema|database|cursor)_to_xml[a-z_]*"?\s*\(`),
	regexp.MustCompile(`(^|[^a-z0-9_$])"?(ts_stat|ts_rewrite|dblink[a-z_]*|crosstab[0-9]*|connectby|xpath_table)"?\s*\(`),
}

// rawSystemCatalogPatterns run on the raw case-folded text, literals
// included: current_setting('search_path') names the setting in a string,
// and U&'...' / U&"..." spell text no other pattern can read.
var rawSystemCatalogPatterns = []*regexp.Regexp{
	regexp.MustCompile(`search_path`),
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
//   - reg* object-identifier casts except regconfig / regdictionary, and
//     to_reg* calls;
//   - catalog helpers (obj_description, col_description, format_type,
//     has_*_privilege, current_schemas, ...);
//   - functions that execute SQL from a string (query_to_xml family,
//     ts_stat, ts_rewrite, dblink, crosstab, connectby, xpath_table);
//   - any mention of search_path;
//   - U& Unicode-escaped identifiers and strings;
//   - block comments, anywhere (they nest, so no pattern can skip them);
//   - a second statement after `;`.
//
// String literals and -- comments are blanked before the catalog-name
// patterns run, so `LIKE '%pg_dump%'` passes. From the first plain literal
// that contains a backslash on, nothing is blanked: with
// standard_conforming_strings off PostgreSQL would split it differently. Semicolons inside literals, quoted identifiers
// and comments do not count as statement separators.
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
		if strings.Contains(query, "/*") {
			return refuseCatalog(blockCommentMessage)
		}
		folded := strings.ToLower(query)
		for _, pattern := range rawSystemCatalogPatterns {
			if pattern.MatchString(folded) {
				return refuseCatalog(systemCatalogMessage)
			}
		}
		masked := strings.ToLower(maskSQL(query, false))
		for _, pattern := range systemCatalogPatterns {
			if pattern.MatchString(masked) {
				return refuseCatalog(systemCatalogMessage)
			}
		}
		if hasStatementAfterSemicolon(maskSQL(query, true)) {
			return refuseCatalog(multiStatementMessage)
		}
		return nil
	})
}

func refuseCatalog(message string) error {
	return &systemCatalogError{message: message}
}

type systemCatalogError struct{ message string }

func (e *systemCatalogError) Error() string { return e.message }

func (e *systemCatalogError) Unwrap() error { return ErrSystemCatalogAccess }

// hasStatementAfterSemicolon reports whether anything other than whitespace
// or further semicolons follows the first semicolon. query must already have
// literals, identifiers and comments blanked.
func hasStatementAfterSemicolon(query string) bool {
	idx := strings.IndexByte(query, ';')
	if idx < 0 {
		return false
	}
	return strings.TrimLeft(query[idx+1:], "; \t\n\r\f\v") != ""
}

// maskSQL replaces string literals ('...', E'...', $tag$...$tag$) and --
// comments with spaces. Quoted identifiers are skipped as units.
//
// For the catalog-name checks (statementSplit false) quoted identifiers stay
// visible and masking stops at a plain '...' literal that contains a
// backslash, leaving it and everything after it visible. For the statement
// split (statementSplit true) identifiers are blanked too and such literals
// are read with standard_conforming_strings on, the PostgreSQL default; the
// split check is a belt, since the extended query protocol refuses multiple
// statements anyway.
//
// Unterminated constructs blank the rest of the query. Block comments are not
// handled: callers refuse them first.
func maskSQL(query string, statementSplit bool) string {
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
			j := i + 1
			hasBackslash := false
			for j < len(query) {
				if query[j] == '\\' {
					hasBackslash = true
					if escapes {
						j += 2
						continue
					}
				}
				if query[j] == '\'' {
					if j+1 < len(query) && query[j+1] == '\'' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			if !escapes && hasBackslash && !statementSplit {
				// Where this literal ends depends on standard_conforming_strings:
				// leave it and the rest of the query visible.
				return string(out)
			}
			blank(i, j+1)
			i = j + 1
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
			if statementSplit {
				blank(i, j+1)
			}
			i = j + 1
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			end := strings.IndexAny(query[i:], "\n\r")
			if end < 0 {
				end = len(query) - i
			}
			blank(i, i+end)
			i += end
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
			if end < 0 {
				blank(i, len(query))
				i = len(query)
				continue
			}
			blank(i, j+1+end+len(tag))
			i = j + 1 + end + len(tag)
		default:
			i++
		}
	}
	return string(out)
}

func isSQLIdentByte(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c >= 0x80
}
