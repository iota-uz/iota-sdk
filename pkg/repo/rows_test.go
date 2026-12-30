package repo_test

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/config"
	envprov "github.com/iota-uz/iota-sdk/pkg/config/providers/env"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/dbconfig"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

func TestScanRows(t *testing.T) {
	if testing.Short() || os.Getenv("DB_HOST") == "" {
		t.Skip("set DB_HOST to run the PostgreSQL row scan tests without -short")
	}
	source, err := config.Build(envprov.New())
	require.NoError(t, err)
	db, err := config.Register[dbconfig.Config](config.NewRegistry(source))
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, db.ConnectionString())
	require.NoError(t, err)
	defer func() { require.NoError(t, conn.Close(context.Background())) }()

	type row struct {
		UserID int
		Note   sql.NullString
		Name   string `db:"Display_Name"`
		Extra  string `db:"-"`
	}
	const query = `SELECT label AS "Display_Name", note, id AS "USER_ID"
		FROM (VALUES (1, 'first', NULL::text), (2, 'second', 'present')) AS fixture(id, label, note)
		WHERE id >= $1 ORDER BY id DESC`
	expected := []row{
		{UserID: 2, Name: "second", Note: sql.NullString{String: "present", Valid: true}},
		{UserID: 1, Name: "first"},
	}

	t.Run("named structs", func(t *testing.T) {
		rows, err := repo.All[row](ctx, conn, query, 1)
		require.NoError(t, err)
		require.Equal(t, expected, rows)
	})

	t.Run("distinct pointers", func(t *testing.T) {
		tx, err := conn.Begin(ctx)
		require.NoError(t, err)
		defer func() { require.NoError(t, tx.Rollback(context.Background())) }()
		var q repo.Tx = tx

		rows, err := repo.AllPtr[row](ctx, q, query, 1)
		require.NoError(t, err)
		require.Equal(t, []*row{&expected[0], &expected[1]}, rows)
		require.NotSame(t, rows[0], rows[1])
	})

	t.Run("first row", func(t *testing.T) {
		first, err := repo.One[row](ctx, conn, query, 1)
		require.NoError(t, err)
		require.Equal(t, expected[0], first)
	})

	t.Run("empty results", func(t *testing.T) {
		rows, err := repo.All[row](ctx, conn, query, 3)
		require.NoError(t, err)
		require.Equal(t, []row{}, rows)

		ptrs, err := repo.AllPtr[row](ctx, conn, query, 3)
		require.NoError(t, err)
		require.Equal(t, []*row{}, ptrs)

		first, err := repo.One[row](ctx, conn, query, 3)
		require.Equal(t, pgx.ErrNoRows, err)
		require.Equal(t, serrors.NotFound, serrors.CodeOf(serrors.FromDB("scan", err)))
		require.Zero(t, first)

		values, err := repo.ScanColumn[int](ctx, conn, `SELECT 1 WHERE false`)
		require.NoError(t, err)
		require.Equal(t, []int{}, values)
	})

	for _, tt := range []struct {
		name  string
		query string
	}{
		{"missing column", `SELECT 1 AS user_id, NULL::text AS note`},
		{"extra column", `SELECT 1 AS user_id, NULL::text AS note, 'first' AS "Display_Name", 1 AS extra`},
		{"tag requires exact case", `SELECT 1 AS user_id, NULL::text AS note, 'first' AS display_name`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := repo.All[row](ctx, conn, tt.query)
			require.Error(t, err)
			_, err = repo.AllPtr[row](ctx, conn, tt.query)
			require.Error(t, err)
			_, err = repo.One[row](ctx, conn, tt.query)
			require.Error(t, err)
		})
	}

	t.Run("single column", func(t *testing.T) {
		values, err := repo.ScanColumn[sql.NullString](ctx, conn,
			`SELECT note FROM (VALUES (1, NULL::text), (2, $1::text)) AS fixture(id, note) ORDER BY id`, "present")
		require.NoError(t, err)
		require.Equal(t, []sql.NullString{{}, {String: "present", Valid: true}}, values)

		_, err = repo.ScanColumn[int](ctx, conn, `SELECT 1, 2`)
		require.Error(t, err)
	})

	t.Run("unwrapped query error", func(t *testing.T) {
		_, err := repo.One[row](ctx, conn, `SELECT missing_column`)
		require.IsType(t, &pgconn.PgError{}, err)
	})
}
