package sql

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
	"github.com/stretchr/testify/require"
)

// guardedExecutor validates with a BIChatDefaults executor using the
// caller's context, then answers with canned catalog rows.
type guardedExecutor struct {
	validator *bichatsql.SafeQueryExecutor
	seen      []recordedQuery
}

type recordedQuery struct {
	sql  string
	args []any
}

func (e *guardedExecutor) ExecuteQuery(ctx context.Context, query string, args []any, _ time.Duration) (*bichatsql.QueryResult, error) {
	if err := e.validator.ValidateQuery(ctx, query); err != nil {
		return nil, err
	}
	e.seen = append(e.seen, recordedQuery{sql: query, args: args})
	switch {
	case strings.Contains(query, "approximate_row_count"):
		return &bichatsql.QueryResult{Rows: [][]any{{"sales", "orders", int64(1), "", "r"}}}, nil
	case strings.Contains(query, "column_name"):
		return &bichatsql.QueryResult{Rows: [][]any{{"id", "integer", false, nil, ""}}}, nil
	default:
		return &bichatsql.QueryResult{Rows: [][]any{{"sales", ""}}}, nil
	}
}

func TestSQLExecuteTool_RefusesSchemaToolCatalogSQL(t *testing.T) {
	t.Parallel()

	exec := &guardedExecutor{validator: bichatsql.NewSafeQueryExecutor(nil, bichatsql.BIChatDefaults(nil)...)}
	ctx := context.Background()

	_, err := bichatsql.NewQueryExecutorSchemaLister(exec, bichatsql.WithSchemaAllowlist([]string{"sales"})).SchemaList(ctx)
	require.NoError(t, err)
	_, err = bichatsql.NewQueryExecutorSchemaDescriber(exec, bichatsql.WithDescribeSchemaAllowlist([]string{"sales"})).SchemaDescribe(ctx, "orders")
	require.NoError(t, err)
	require.Len(t, exec.seen, 3)

	tool := NewSQLExecuteTool(exec)
	for _, q := range exec.seen {
		input, err := json.Marshal(map[string]any{"query": q.sql, "params": q.args})
		require.NoError(t, err)
		before := len(exec.seen)
		result, err := tool.CallStructured(ctx, string(input))
		require.NoError(t, err)
		require.Equal(t, types.CodecSQLDiagnosis, result.CodecID, q.sql)
		payload, ok := result.Payload.(types.SQLDiagnosisPayload)
		require.True(t, ok)
		require.Contains(t, payload.Message, "system catalogs", q.sql)
		require.Len(t, exec.seen, before, "refused SQL must not reach the database")
	}
}
