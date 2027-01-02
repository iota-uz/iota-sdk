// Package records connects result tables to the host application's records: a
// column that names a record becomes a link to its page. The host decides which
// kinds of records exist, where they open and who may open them; the model only
// says which column holds the identifier.
package records

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"
)

// MaxRefs bounds one Resolve call. Rows beyond it stay plain text.
const MaxRefs = 10000

// Metadata keys of a table artifact.
const (
	// MetadataLinks holds the []Column declared for the table.
	MetadataLinks = "record_links"
	// MetadataURLs holds the links of one reader: column name to one URL or
	// null per row. It is added when the artifact is read and never stored.
	MetadataURLs = "record_urls"
)

// ErrColumns reports a declaration that does not fit the result or the kinds.
var ErrColumns = errors.New("invalid record_links")

// Ref names one record of the host application.
type Ref struct {
	Kind string
	ID   string
}

// Kind describes one kind of record to the model.
type Kind struct {
	Name        string
	Description string
}

// Column says that the cells of one result column name the records whose
// identifiers are in another column.
type Column struct {
	Column   string `json:"column"`
	IDColumn string `json:"id_column"`
	Kind     string `json:"kind"`
}

// Resolver is implemented by the host application.
type Resolver interface {
	Kinds() []Kind
	// Resolve returns the URL of every record that exists in the tenant of ctx
	// and that the user of ctx may open. Every other reference is left out
	// without saying why, so a table never tells a reader that a record they
	// may not see exists. It must not run a query per reference.
	Resolve(ctx context.Context, refs []Ref) (map[Ref]string, error)
}

// Validate checks a declaration against the columns of a result.
func Validate(columns []string, links []Column, kinds []Kind) error {
	present := make(map[string]bool, len(columns))
	for _, column := range columns {
		present[column] = true
	}
	known := make(map[string]bool, len(kinds))
	names := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		known[kind.Name] = true
		names = append(names, kind.Name)
	}
	labels, ids := map[string]bool{}, map[string]bool{}
	for _, link := range links {
		switch {
		case !present[link.Column]:
			return fmt.Errorf("%w: the result has no column %q", ErrColumns, link.Column)
		case !present[link.IDColumn]:
			return fmt.Errorf("%w: the result has no id_column %q; select the record id as a separate column", ErrColumns, link.IDColumn)
		case !known[link.Kind]:
			return fmt.Errorf("%w: unknown kind %q; use one of %s", ErrColumns, link.Kind, strings.Join(names, ", "))
		case labels[link.Column]:
			return fmt.Errorf("%w: column %q is linked twice", ErrColumns, link.Column)
		}
		labels[link.Column], ids[link.IDColumn] = true, true
	}
	for label := range labels {
		if ids[label] {
			return fmt.Errorf("%w: id_column %q is hidden from the table, so it cannot be the visible column; select a number or a name to show", ErrColumns, label)
		}
	}
	return nil
}

// IDColumns returns the columns that only carry identifiers. They are not shown.
func IDColumns(links []Column) map[string]bool {
	out := make(map[string]bool, len(links))
	for _, link := range links {
		out[link.IDColumn] = true
	}
	return out
}

// Table is a result whose cells name records.
type Table struct {
	Columns []string
	Rows    [][]any
	Links   []Column
}

// URLs maps a linked column to one URL per row; an empty string means that the
// cell stays plain text.
type URLs map[string][]string

// Resolve finds the links of several tables with one call to the resolver.
func Resolve(ctx context.Context, resolver Resolver, tables ...Table) ([]URLs, error) {
	refs := []Ref{}
	seen := map[Ref]bool{}
	each := func(table Table, visit func(link Column, row int, ref Ref)) {
		for _, link := range table.Links {
			index := indexOf(table.Columns, link.IDColumn)
			if index < 0 {
				continue
			}
			for i, row := range table.Rows {
				if index >= len(row) {
					continue
				}
				if id := identifier(row[index]); id != "" {
					visit(link, i, Ref{Kind: link.Kind, ID: id})
				}
			}
		}
	}
	for _, table := range tables {
		each(table, func(_ Column, _ int, ref Ref) {
			if !seen[ref] && len(refs) < MaxRefs {
				seen[ref] = true
				refs = append(refs, ref)
			}
		})
	}
	out := make([]URLs, len(tables))
	if len(refs) == 0 {
		return out, nil
	}
	found, err := resolver.Resolve(ctx, refs)
	if err != nil {
		return nil, fmt.Errorf("resolve record links: %w", err)
	}
	for i, table := range tables {
		urls := URLs{}
		for _, link := range table.Links {
			urls[link.Column] = make([]string, len(table.Rows))
		}
		each(table, func(link Column, row int, ref Ref) {
			urls[link.Column][row] = found[ref]
		})
		out[i] = urls
	}
	return out, nil
}

// WithURLs adds the reader's links to the metadata of table artifacts. The
// given maps are not changed: links belong to one reader and are not stored.
// Metadata without a declaration is returned as it is.
func WithURLs(ctx context.Context, resolver Resolver, metadata []map[string]any) ([]map[string]any, error) {
	out := append([]map[string]any(nil), metadata...)
	tables, positions := []Table{}, []int{}
	for i, item := range metadata {
		if item[MetadataLinks] == nil {
			continue
		}
		var table struct {
			Columns []string `json:"columns"`
			Rows    [][]any  `json:"rows"`
			Links   []Column `json:"record_links"`
		}
		encoded, err := json.Marshal(map[string]any{"columns": item["columns"], "rows": item["rows"], MetadataLinks: item[MetadataLinks]})
		if err != nil {
			return nil, fmt.Errorf("read table metadata: %w", err)
		}
		if err := json.Unmarshal(encoded, &table); err != nil {
			continue // An answer saved in another shape stays plain text.
		}
		tables = append(tables, Table(table))
		positions = append(positions, i)
	}
	if len(tables) == 0 {
		return out, nil
	}
	resolved, err := Resolve(ctx, resolver, tables...)
	if err != nil {
		return nil, err
	}
	for i, position := range positions {
		enriched := maps.Clone(metadata[position])
		enriched[MetadataURLs] = resolved[i]
		out[position] = enriched
	}
	return out, nil
}

func identifier(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case float64:
		// A stored table keeps numbers as JSON does, which rounds larger ones: the
		// link would open another record.
		if math.Abs(v) >= 1<<53 {
			return ""
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func indexOf(columns []string, name string) int {
	for i, column := range columns {
		if column == name {
			return i
		}
	}
	return -1
}
