package runtimesettings

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTTLCache_InvalidationPreventsStaleInFlightPopulate(t *testing.T) {
	t.Parallel()

	cache := newTTLCache()
	tenantID := uuid.New()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	// 1. Key invalidation between version capture and setIfVersion drops stale write.
	gen := cache.version(tenantID, "insurance.brv")
	cache.invalidate(tenantID, "insurance.brv")
	installed := cache.setIfVersion(tenantID, "insurance.brv", gen, cacheEntry{
		overridden: true,
		value:      int64(375000),
		revision:   1,
		expiresAt:  now.Add(time.Minute),
	})
	assert.False(t, installed)
	_, ok := cache.get(tenantID, "insurance.brv", now)
	assert.False(t, ok, "stale in-flight read must not repopulate invalidated key")

	// 2. Fresh read with updated version installs cleanly.
	freshGen := cache.version(tenantID, "insurance.brv")
	installed = cache.setIfVersion(tenantID, "insurance.brv", freshGen, cacheEntry{
		overridden: true,
		value:      int64(412000),
		revision:   2,
		expiresAt:  now.Add(time.Minute),
	})
	require.True(t, installed)
	got, ok := cache.get(tenantID, "insurance.brv", now)
	require.True(t, ok)
	assert.Equal(t, int64(412000), got.value)

	// 3. Full-cache invalidation also advances generation and rejects stale installs.
	beforeAllGen := cache.version(tenantID, "insurance.brv")
	cache.invalidateAll()
	installed = cache.setIfVersion(tenantID, "insurance.brv", beforeAllGen, cacheEntry{
		overridden: true,
		value:      int64(412000),
		revision:   2,
		expiresAt:  now.Add(time.Minute),
	})
	assert.False(t, installed)
	_, ok = cache.get(tenantID, "insurance.brv", now)
	assert.False(t, ok, "stale in-flight read must not survive invalidateAll")
}
