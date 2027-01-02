// Package services provides this package.
package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	pgDeadlockCode       = "40P01"
	maxTruncateAttempts  = 5
	truncateRetryBackoff = 100 * time.Millisecond
)

type ResetService struct {
	db *pgxpool.Pool
}

func NewResetService(db *pgxpool.Pool) *ResetService {
	return &ResetService{
		db: db,
	}
}

func (s *ResetService) TruncateAllTables(ctx context.Context) error {
	logger := composables.UseLogger(ctx)
	db := s.db

	// Get all table names except migration-related tables in a deterministic order
	// so concurrent operations do not hit lock-order inversions.
	query := `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public'
		AND table_type = 'BASE TABLE'
		AND table_name NOT LIKE '%migration%'
		AND table_name NOT LIKE 'schema_%'
		ORDER BY table_name
	`

	rows, err := db.Query(ctx, query)
	if err != nil {
		return fmt.Errorf("failed to query tables: %w", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var tableName string
		if err := rows.Scan(&tableName); err != nil {
			return fmt.Errorf("failed to scan table name: %w", err)
		}
		tables = append(tables, tableName)
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("error iterating table rows: %w", err)
	}

	if len(tables) == 0 {
		logger.Info("No tables found to truncate")
		return nil
	}

	quoted := make([]string, len(tables))
	for i, table := range tables {
		quoted[i] = pgx.Identifier{table}.Sanitize()
	}
	truncateSQL := fmt.Sprintf("TRUNCATE TABLE %s RESTART IDENTITY CASCADE;", strings.Join(quoted, ", "))

	err = retryOnDeadlock(ctx, maxTruncateAttempts, truncateRetryBackoff, func(ctx context.Context) error {
		return s.execTruncate(ctx, truncateSQL)
	})
	if err != nil {
		logger.WithError(err).Error("Failed to truncate tables")
		return err
	}

	logger.WithField("tableCount", len(tables)).Info("Successfully truncated all tables")
	logger.WithField("tables", strings.Join(tables, ", ")).Debug("Truncated tables")

	return nil
}

func (s *ResetService) execTruncate(ctx context.Context, truncateSQL string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Disable foreign key checks temporarily
	if _, err := tx.Exec(ctx, "SET session_replication_role = replica;"); err != nil {
		return fmt.Errorf("failed to disable foreign key checks: %w", err)
	}

	if _, err := tx.Exec(ctx, truncateSQL); err != nil {
		return fmt.Errorf("failed to truncate tables: %w", err)
	}

	// Re-enable foreign key checks
	if _, err := tx.Exec(ctx, "SET session_replication_role = DEFAULT;"); err != nil {
		return fmt.Errorf("failed to re-enable foreign key checks: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit truncate transaction: %w", err)
	}

	return nil
}

func isDeadlockError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgDeadlockCode
}

func retryOnDeadlock(ctx context.Context, maxAttempts int, baseDelay time.Duration, fn func(context.Context) error) error {
	var err error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err = fn(ctx)
		if err == nil || !isDeadlockError(err) || attempt == maxAttempts {
			return err
		}
		delay := baseDelay * time.Duration(attempt)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}

func (s *ResetService) CleanUploads(ctx context.Context) error {
	logger := composables.UseLogger(ctx)
	// TODO: Implement file cleanup for test uploads
	// This should clean up files in the uploads directory that were created during tests
	logger.Debug("Upload cleanup not yet implemented")
	return nil
}
