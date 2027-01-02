package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/ulule/limiter/v3"
)

// unsteadyStore is a shared store that can become unavailable.
type unsteadyStore struct {
	limiter.Store
	down atomic.Bool
}

func (s *unsteadyStore) Get(ctx context.Context, key string, rate limiter.Rate) (limiter.Context, error) {
	if s.down.Load() {
		return limiter.Context{}, errors.New("connection refused")
	}
	return s.Store.Get(ctx, key, rate)
}

func TestRateLimit_StoreOutage(t *testing.T) {
	t.Parallel()
	store := &unsteadyStore{Store: NewMemoryStore()}
	store.down.Store(true)
	handler := RateLimit(RateLimitConfig{
		RequestsPerPeriod: 2, Period: time.Hour, Store: store,
		KeyFunc: func(r *http.Request) string { return r.URL.Path },
	})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	status := func(key string) int {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, key, nil))
		return w.Code
	}

	assert.Equal(t, http.StatusNoContent, status("/one"))
	assert.Equal(t, http.StatusNoContent, status("/one"))
	assert.Equal(t, http.StatusTooManyRequests, status("/one"), "the limit holds during the outage")
	assert.Equal(t, http.StatusNoContent, status("/two"), "others are not affected")

	store.down.Store(false)
	assert.Equal(t, http.StatusNoContent, status("/one"), "the shared count applies again")
}
