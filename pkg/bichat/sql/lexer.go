package sql

import (
	"regexp"
	"strings"
)

// sqlScan is what the structural checks of ValidateQuery read from a query.
type sqlScan struct {
	// masked is the query with string literals, comments and quoted
	// identifiers replaced by one space each, so keyword scans see only
	// real tokens.
	masked string
	// calls are the lower-cased names of the identifiers in call position
	// (followed by "(", across whitespace and comments). A quoted
	// identifier is unquoted; a qualified name contributes its last part.
	calls []string
	// attributes are the lower-cased names in attribute position (after a
	// ".", across whitespace and comments), quoted ones unquoted. PostgreSQL
	// reads (arg).fn as fn(arg) when fn takes one argument, so each of them
	// may be a call.
	attributes []string
	// unicodeIdentifier reports a U&"..." identifier, which can spell any
	// name in escapes.
	unicodeIdentifier bool
	// statementAfterSemicolon reports a token after the first ";".
	statementAfterSemicolon bool
}

// scanSQL tokenizes query the way PostgreSQL's lexer does, in one pass and in
// its order of precedence: -- and nested /* */ comments, '...' literals
// (E'...' with backslash escapes, and plain ones too when
// standardConformingStrings is false), $tag$ literals and "..." identifiers.
// A construct left open runs to the end of the query, as PostgreSQL would
// refuse it. It is a lexer for the checks, not a parser.
func scanSQL(query string, standardConformingStrings bool) sqlScan {
	var (
		scan      sqlScan
		masked    strings.Builder
		lastIdent string // the identifier the next "(" would call
		haveIdent bool
		semicolon bool
		afterDot  bool // the last token was "."
		pending   []pendingCall
	)
	masked.Grow(len(query))
	// inStatement reports a token since the last ";": PostgreSQL drops
	// empty statements, so a leading or repeated ";" separates nothing.
	inStatement := false
	token := func() {
		if semicolon {
			scan.statementAfterSemicolon = true
		}
		inStatement = true
	}
	identifier := func(name string) {
		if afterDot {
			scan.attributes = append(scan.attributes, name)
		}
		lastIdent, haveIdent, afterDot = name, true, false
	}
	for i := 0; i < len(query); {
		c := query[i]
		switch {
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			end := strings.IndexAny(query[i:], "\n\r")
			if end < 0 {
				end = len(query) - i
			}
			masked.WriteByte(' ')
			i += end
		case c == '/' && i+1 < len(query) && query[i+1] == '*':
			depth := 0
			j := i
			for j < len(query) {
				if query[j] == '/' && j+1 < len(query) && query[j+1] == '*' {
					depth++
					j += 2
					continue
				}
				if query[j] == '*' && j+1 < len(query) && query[j+1] == '/' {
					depth--
					j += 2
					if depth == 0 {
						break
					}
					continue
				}
				j++
			}
			masked.WriteByte(' ')
			i = j
		case c == '\'':
			token()
			escapes := !standardConformingStrings || (haveIdent && isEscapeStringPrefix(query, i, lastIdent))
			masked.WriteByte(' ')
			haveIdent, afterDot = false, false
			i = literalEnd(query, i, escapes)
		case c == '"':
			token()
			var name strings.Builder
			j := i + 1
			for j < len(query) {
				if query[j] == '"' {
					if j+1 < len(query) && query[j+1] == '"' {
						name.WriteByte('"')
						j += 2
						continue
					}
					j++
					break
				}
				name.WriteByte(query[j])
				j++
			}
			if i >= 2 && query[i-1] == '&' && (query[i-2] == 'u' || query[i-2] == 'U') && (i == 2 || !isSQLIdentByte(query[i-3])) {
				scan.unicodeIdentifier = true
			}
			masked.WriteByte(' ')
			identifier(strings.ToLower(name.String()))
			i = j
		case c == '$' && i+1 < len(query) && query[i+1] >= '0' && query[i+1] <= '9':
			// A positional parameter: $1, $2, ...
			token()
			j := i + 1
			for j < len(query) && query[j] >= '0' && query[j] <= '9' {
				j++
			}
			masked.WriteString(query[i:j])
			haveIdent, afterDot = false, false
			i = j
		case c == '$':
			token()
			j := i + 1
			for j < len(query) && isSQLIdentByte(query[j]) && query[j] != '$' {
				j++
			}
			if j < len(query) && query[j] == '$' {
				tag := query[i : j+1]
				end := strings.Index(query[j+1:], tag)
				next := len(query)
				if end >= 0 {
					next = j + 1 + end + len(tag)
				}
				masked.WriteByte(' ')
				haveIdent, afterDot = false, false
				i = next
				continue
			}
			masked.WriteByte(c)
			haveIdent, afterDot = false, false
			i++
		case isSQLIdentStart(c):
			token()
			j := i + 1
			for j < len(query) && isSQLIdentByte(query[j]) {
				j++
			}
			masked.WriteString(query[i:j])
			identifier(strings.ToLower(query[i:j]))
			i = j
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			masked.WriteByte(c)
			i++
		case c == '(':
			token()
			if haveIdent {
				pending = append(pending, pendingCall{name: lastIdent, paren: masked.Len()})
			}
			masked.WriteByte(c)
			haveIdent, afterDot = false, false
			i++
		case c == '.':
			// The name after the dot is a qualified name's last part, a
			// column, or a function in field-selection notation.
			token()
			masked.WriteByte(c)
			haveIdent, afterDot = false, true
			i++
		case c == ';':
			if inStatement {
				semicolon = true
			}
			masked.WriteByte(c)
			haveIdent, afterDot = false, false
			i++
		default:
			token()
			masked.WriteByte(c)
			haveIdent, afterDot = false, false
			i++
		}
	}
	scan.masked = masked.String()
	for _, call := range pending {
		if !declaresCTEColumns(scan.masked, call.paren) {
			scan.calls = append(scan.calls, call.name)
		}
	}
	return scan
}

type pendingCall struct {
	name  string
	paren int // offset of the "(" in the masked text
}

// cteBody matches what follows a CTE's column list: AS, optionally
// [NOT] MATERIALIZED, and a parenthesised query. A function call cannot be
// followed by this: an alias cannot start with "(", and a column definition
// list cannot start with a reserved word, a "(" or "VALUES (".
var cteBody = regexp.MustCompile(`(?i)^[ \t\n\r\f\v]*as(?:[ \t\n\r\f\v]+not)?(?:[ \t\n\r\f\v]+materialized)?[ \t\n\r\f\v]*\([ \t\n\r\f\v]*(?:(?:select|with|table)(?:[^a-z0-9_$\x{80}-\x{10FFFF}]|$)|values[ \t\n\r\f\v]*\(|\()`)

// declaresCTEColumns reports that the "(" at paren in masked opens a CTE
// column list, as in WITH name(a, b) AS (SELECT ...), rather than a call.
func declaresCTEColumns(masked string, paren int) bool {
	depth := 0
	for k := paren; k < len(masked); k++ {
		switch masked[k] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return cteBody.MatchString(masked[k+1:])
			}
		}
	}
	return false
}

// literalEnd returns the offset just past the '...' literal that opens at
// open, or len(query) when it is not closed. escapes reads backslash escapes,
// as in E'...'. A literal continued on a later line ('a'<newline>'b') is one
// literal and keeps the escape mode of its first part, as in PostgreSQL.
func literalEnd(query string, open int, escapes bool) int {
	j := open + 1
	for j < len(query) {
		switch {
		case escapes && query[j] == '\\':
			j += 2
		case query[j] == '\'' && j+1 < len(query) && query[j+1] == '\'':
			j += 2
		case query[j] == '\'':
			next := quoteContinuation(query, j+1)
			if next < 0 {
				return j + 1
			}
			j = next + 1
		default:
			j++
		}
	}
	return len(query)
}

// quoteContinuation returns the offset of the quote that continues a literal
// ending just before from, or -1. It follows PostgreSQL's quotecontinue rule:
// horizontal whitespace or -- comments, a newline, then whitespace or --
// comments each ended by a newline, then the quote.
func quoteContinuation(query string, from int) int {
	k := from
	for k < len(query) {
		switch {
		case query[k] == ' ' || query[k] == '\t' || query[k] == '\f':
			k++
			continue
		case query[k] == '-' && k+1 < len(query) && query[k+1] == '-':
			k = lineCommentEnd(query, k)
			continue
		}
		break
	}
	if k >= len(query) || (query[k] != '\n' && query[k] != '\r') {
		return -1
	}
	for k < len(query) {
		switch {
		case isSQLSpace(query[k]):
			k++
			continue
		case query[k] == '-' && k+1 < len(query) && query[k+1] == '-':
			k = lineCommentEnd(query, k)
			if k >= len(query) {
				return -1
			}
			k++
			continue
		}
		break
	}
	if k < len(query) && query[k] == '\'' {
		return k
	}
	return -1
}

// lineCommentEnd returns the offset of the newline that ends the -- comment
// at k, or len(query).
func lineCommentEnd(query string, k int) int {
	end := strings.IndexAny(query[k:], "\n\r")
	if end < 0 {
		return len(query)
	}
	return k + end
}

func isSQLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// isEscapeStringPrefix reports an E'...' literal: the quote directly follows
// an identifier token "e" that it is adjacent to.
func isEscapeStringPrefix(query string, quote int, lastIdent string) bool {
	return lastIdent == "e" && quote >= 1 && (query[quote-1] == 'e' || query[quote-1] == 'E') &&
		(quote == 1 || !isSQLIdentByte(query[quote-2]))
}

func isSQLIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}
