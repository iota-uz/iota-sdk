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
	mu        sync.RWMutex
	seq       uint64
	globalGen uint64
	keyGen    map[cacheKey]uint64
	entries   map[cacheKey]cacheEntry
}

func newTTLCache() *ttlCache {
	return &ttlCache{
		keyGen:  make(map[cacheKey]uint64),
		entries: make(map[cacheKey]cacheEntry),
	}
}

func (c *ttlCache) version(tenantID uuid.UUID, key string) uint64 {
	k := cacheKey{tenantID: tenantID, key: key}
	c.mu.RLock()
	gen := c.versionLocked(k)
	c.mu.RUnlock()
	return gen
}

func (c *ttlCache) versionLocked(k cacheKey) uint64 {
	gen := c.globalGen
	if kg, ok := c.keyGen[k]; ok && kg > gen {
		gen = kg
	}
	return gen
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

func (c *ttlCache) setIfVersion(tenantID uuid.UUID, key string, expectedGen uint64, entry cacheEntry) bool {
	k := cacheKey{tenantID: tenantID, key: key}
	c.mu.Lock()
	if c.versionLocked(k) != expectedGen {
		c.mu.Unlock()
		return false
	}
	c.entries[k] = cloneCacheEntry(entry)
	c.mu.Unlock()
	return true
}

func (c *ttlCache) invalidate(tenantID uuid.UUID, key string) {
	k := cacheKey{tenantID: tenantID, key: key}
	c.mu.Lock()
	c.seq++
	c.keyGen[k] = c.seq
	delete(c.entries, k)
	c.mu.Unlock()
}

func (c *ttlCache) invalidateAll() {
	c.mu.Lock()
	c.seq++
	c.globalGen = c.seq
	clear(c.entries)
	clear(c.keyGen)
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
