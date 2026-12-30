package services

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRetryOnDeadlock(t *testing.T) {
	t.Parallel()

	deadlock := fmt.Errorf("failed to truncate tables: %w", &pgconn.PgError{Code: pgDeadlockCode})

	t.Run("retries deadlocks until success", func(t *testing.T) {
		t.Parallel()
		attempts := 0
		err := retryOnDeadlock(context.Background(), 5, time.Millisecond, func(context.Context) error {
			attempts++
			if attempts < 3 {
				return deadlock
			}
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, 3, attempts)
	})

	t.Run("does not retry non-deadlock errors", func(t *testing.T) {
		t.Parallel()
		other := errors.New("permission denied")
		attempts := 0
		err := retryOnDeadlock(context.Background(), 5, time.Millisecond, func(context.Context) error {
			attempts++
			return other
		})
		require.ErrorIs(t, err, other)
		assert.Equal(t, 1, attempts)
	})

	t.Run("stops after max attempts", func(t *testing.T) {
		t.Parallel()
		attempts := 0
		err := retryOnDeadlock(context.Background(), 3, time.Millisecond, func(context.Context) error {
			attempts++
			return deadlock
		})
		require.ErrorIs(t, err, deadlock)
		assert.Equal(t, 3, attempts)
	})
}
