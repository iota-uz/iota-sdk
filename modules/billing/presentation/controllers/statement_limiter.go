package controllers

import (
	"sync"
	"time"
)

// statementAuthBudget bounds how many Payme statement requests a process authenticates per minute.
// Authenticating a statement reads every company's Payme credentials (the request names no merchant), so
// its cost must not grow with the volume of requests whose key is wrong. Payme asks for statements to
// reconcile, a few times a day per cashbox; past the budget a request is answered with a system error and
// Payme asks again later.
const statementAuthBudget = 30

// tokenBucket admits up to capacity events, refilled evenly over period.
type tokenBucket struct {
	mu       sync.Mutex
	capacity float64
	tokens   float64
	rate     float64 // tokens per second
	last     time.Time
	now      func() time.Time
}

func newTokenBucket(capacity int, period time.Duration) *tokenBucket {
	return &tokenBucket{
		capacity: float64(capacity),
		tokens:   float64(capacity),
		rate:     float64(capacity) / period.Seconds(),
		now:      time.Now,
	}
}

// allow takes a token if one is left.
func (b *tokenBucket) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if !b.last.IsZero() {
		b.tokens = min(b.capacity, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// knownKeyTTL is how long a key that authenticated a statement keeps its cheap re-check path.
const knownKeyTTL = 10 * time.Minute

// knownKeysLimit caps the remembered keys; Payme has one key per cashbox.
const knownKeysLimit = 1024

// knownKeys remembers, per key (by its SHA-256, never the key), the connections a statement key
// authenticated against. The next statement with that key is re-verified against those connections only —
// with their current credentials, so a rotated-out key stops working at once — and does not draw on the
// shared budget that unknown keys, invalid ones included, compete for. A valid cashbox therefore keeps
// reconciling while invalid keys exhaust the budget.
type knownKeys struct {
	mu      sync.Mutex
	entries map[[32]byte]knownKey
	now     func() time.Time
}

type knownKey struct {
	probes  []knownProbe
	expires time.Time
}

func newKnownKeys() *knownKeys {
	return &knownKeys{entries: map[[32]byte]knownKey{}, now: time.Now}
}

func (k *knownKeys) get(hash [32]byte) ([]knownProbe, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	entry, ok := k.entries[hash]
	if !ok || k.now().After(entry.expires) {
		delete(k.entries, hash)
		return nil, false
	}
	return entry.probes, true
}

func (k *knownKeys) put(hash [32]byte, probes []knownProbe) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	if len(k.entries) >= knownKeysLimit {
		for h, e := range k.entries {
			if now.After(e.expires) {
				delete(k.entries, h)
			}
		}
		if len(k.entries) >= knownKeysLimit {
			return
		}
	}
	k.entries[hash] = knownKey{probes: probes, expires: now.Add(knownKeyTTL)}
}

func (k *knownKeys) forget(hash [32]byte) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.entries, hash)
}
