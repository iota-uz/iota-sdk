package periodics

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/composables"
)

func TestTaskRunsWithSystemAccess(t *testing.T) {
	task := &controlledRunTask{
		config:  TaskConfig{Timeout: time.Second, MaxRetries: IntPtr(1)},
		execute: func(ctx context.Context) error { return composables.CanUserAll(ctx) },
	}
	m := newRunManager(t, task)
	receipt, err := m.RunTaskWithReceipt(task.Name())
	require.NoError(t, err)
	result, err := m.WaitRun(t.Context(), receipt.ID)
	require.NoError(t, err)
	require.Equal(t, "succeeded", result.Status)
}
