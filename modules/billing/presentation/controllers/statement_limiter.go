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
