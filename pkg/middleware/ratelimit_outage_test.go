package middleware

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/ulule/limiter/v3"
)

// unsteadyStore is a shared store that can become unavailable.
type unsteadyStore struct {
	limiter.Store
	down  atomic.Bool
	calls atomic.Int32
}

func (s *unsteadyStore) Get(ctx context.Context, key string, rate limiter.Rate) (limiter.Context, error) {
	s.calls.Add(1)
	if s.down.Load() {
		return limiter.Context{}, errors.New("connection refused")
	}
	return s.Store.Get(ctx, key, rate)
}

// limitTwo allows two requests an hour for each path and returns the status a
// request to a path gets.
func limitTwo(store limiter.Store, retry time.Duration) func(path string) int {
	handler := rateLimit(RateLimitConfig{
		RequestsPerPeriod: 2, Period: time.Hour, Store: store,
		KeyFunc: func(r *http.Request) string { return r.URL.Path },
	}, retry)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	return func(path string) int {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		return w.Code
	}
}

func TestRateLimit_StoreOutage(t *testing.T) {
	t.Parallel()
	store := &unsteadyStore{Store: NewMemoryStore()}
	store.down.Store(true)
	status := limitTwo(store, time.Hour)

	assert.Equal(t, http.StatusNoContent, status("/one"))
	assert.Equal(t, http.StatusNoContent, status("/one"))
	assert.Equal(t, http.StatusTooManyRequests, status("/one"), "the limit holds during the outage")
	assert.Equal(t, http.StatusNoContent, status("/two"), "others are not affected")
	assert.EqualValues(t, 1, store.calls.Load(), "a failed store is left alone until the retry")
}

func TestRateLimit_StoreRecovery(t *testing.T) {
	t.Parallel()
	store := &unsteadyStore{Store: NewMemoryStore()}
	store.down.Store(true)
	status := limitTwo(store, time.Millisecond)
	for range 3 {
		status("/one")
	}
	store.down.Store(false)
	time.Sleep(5 * time.Millisecond)

	assert.Equal(t, http.StatusNoContent, status("/one"), "the shared count applies again")
	calls := store.calls.Load()
	assert.Equal(t, http.StatusNoContent, status("/one"))
	assert.Equal(t, http.StatusTooManyRequests, status("/one"))
	assert.Equal(t, calls+2, store.calls.Load(), "every request asks the store again")
}

func TestRateLimit_RedisOutage(t *testing.T) {
	t.Parallel()
	redis := miniredis.RunT(t)
	store, err := NewRedisStore(redis.Addr())
	require.NoError(t, err)
	status := limitTwo(store, time.Hour)
	require.Equal(t, http.StatusNoContent, status("/one"))

	// The address accepts connections and never answers.
	addr := redis.Addr()
	redis.Close()
	silent, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = silent.Close() })

	start := time.Now()
	assert.Equal(t, http.StatusNoContent, status("/one"))
	assert.Equal(t, http.StatusNoContent, status("/one"))
	assert.Equal(t, http.StatusTooManyRequests, status("/one"), "the limit holds while Redis is silent")
	assert.Less(t, time.Since(start), 5*time.Second, "requests do not wait for Redis one by one")
}
