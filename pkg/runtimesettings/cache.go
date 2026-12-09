package runtimesettings

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

type cacheKey struct {
	tenantID uuid.UUID
	key      string
}

type cacheEntry struct {
	overridden    bool
	value         any
	revision      int64
	updatedBy     *int64
	updatedByName string
	updatedAt     *time.Time
	expiresAt     time.Time
}

type ttlCache struct {
	mu      sync.RWMutex
	entries map[cacheKey]cacheEntry
}

func newTTLCache() *ttlCache {
	return &ttlCache{
		entries: make(map[cacheKey]cacheEntry),
	}
}

func (c *ttlCache) get(tenantID uuid.UUID, key string, now time.Time) (cacheEntry, bool) {
	c.mu.RLock()
	entry, ok := c.entries[cacheKey{tenantID: tenantID, key: key}]
	c.mu.RUnlock()
	if !ok || !now.Before(entry.expiresAt) {
		return cacheEntry{}, false
	}
	return cloneCacheEntry(entry), true
}

func (c *ttlCache) set(tenantID uuid.UUID, key string, entry cacheEntry) {
	c.mu.Lock()
	c.entries[cacheKey{tenantID: tenantID, key: key}] = cloneCacheEntry(entry)
	c.mu.Unlock()
}

func (c *ttlCache) invalidate(tenantID uuid.UUID, key string) {
	c.mu.Lock()
	delete(c.entries, cacheKey{tenantID: tenantID, key: key})
	c.mu.Unlock()
}

func (c *ttlCache) invalidateAll() {
	c.mu.Lock()
	clear(c.entries)
	c.mu.Unlock()
}

func cloneCacheEntry(e cacheEntry) cacheEntry {
	if e.updatedBy != nil {
		v := *e.updatedBy
		e.updatedBy = &v
	}
	if e.updatedAt != nil {
		t := *e.updatedAt
		e.updatedAt = &t
	}
	return e
}
