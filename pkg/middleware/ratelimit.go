// Package middleware provides this package.
package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/gorilla/mux"
	redisClient "github.com/redis/go-redis/v9"
	"github.com/sirupsen/logrus"
	"github.com/ulule/limiter/v3"
	"github.com/ulule/limiter/v3/drivers/store/memory"
	"github.com/ulule/limiter/v3/drivers/store/redis"

	"github.com/iota-uz/iota-sdk/pkg/clientip"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/iota-uz/iota-sdk/pkg/constants"
)

// RateLimitConfig holds configuration for rate limiting
type RateLimitConfig struct {
	// RequestsPerPeriod defines the number of requests allowed per time period
	RequestsPerPeriod int
	// BurstSize defines the maximum burst size (optional, defaults to RequestsPerPeriod if not set)
	BurstSize int
	// Period defines the time window for rate limiting (optional, defaults to 1 second)
	Period time.Duration
	// KeyFunc defines how to generate keys for rate limiting (e.g., by IP, user, etc.).
	// Defaults to the client IP address as configured for RequestParams or
	// WithLogger; mount the limiter inside one of them.
	KeyFunc func(r *http.Request) string
	// Store defines the storage backend (memory or redis)
	Store limiter.Store
	// OnLimitReached is called when rate limit is exceeded (optional)
	OnLimitReached func(w http.ResponseWriter, r *http.Request)
}

// DefaultKeyFunc returns a key function that resolves the client address for
// rate limiting. The key has no port, a header names the client only when the
// peer is one of cfg's trusted proxies, and IPv6 clients share the key of their
// /64 network.
func DefaultKeyFunc(cfg *headers.Config) func(r *http.Request) string {
	resolver := clientIPResolver(cfg)
	return func(r *http.Request) string {
		return clientip.RateLimitKey(resolver.Resolve(r))
	}
}

// requestIPKey keys by the address RequestParams or WithLogger resolved with the
// configured proxies. Outside of both the configuration is unknown and the
// default trusted proxies apply.
func requestIPKey() func(r *http.Request) string {
	fallback := DefaultKeyFunc(&headers.Config{RealIP: "X-Real-IP"})
	return func(r *http.Request) string {
		if ip, ok := composables.UseIP(r.Context()); ok && ip != "" {
			return clientip.RateLimitKey(ip)
		}
		if ip, ok := r.Context().Value(clientIPKey{}).(string); ok {
			return clientip.RateLimitKey(ip)
		}
		return fallback(r)
	}
}

// UserKeyFunc returns a key function based on user ID if authenticated, falls back to IP.
func UserKeyFunc(cfg *headers.Config) func(r *http.Request) string {
	ipKeyFunc := DefaultKeyFunc(cfg)
	return func(r *http.Request) string {
		ctx := r.Context()
		sess, err := composables.UseSession(ctx)
		if err != nil {
			return ipKeyFunc(r)
		}
		return fmt.Sprintf("user:%d", sess.UserID())
	}
}

// EndpointKeyFunc returns a key function based on endpoint and IP.
func EndpointKeyFunc(cfg *headers.Config, endpoint string) func(r *http.Request) string {
	ipKeyFunc := DefaultKeyFunc(cfg)
	return func(r *http.Request) string {
		return fmt.Sprintf("%s:%s", endpoint, ipKeyFunc(r))
	}
}

// DefaultOnLimitReached writes a standard rate limit exceeded response
func DefaultOnLimitReached(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"error":"Rate limit exceeded","message":"Too many requests"}`))
}

// NewMemoryStore creates a new in-memory store for rate limiting
func NewMemoryStore() limiter.Store {
	return memory.NewStore()
}

// NewRedisStore creates a new Redis store for rate limiting
func NewRedisStore(redisURL string) (limiter.Store, error) {
	if redisURL == "" {
		return nil, fmt.Errorf("redis URL cannot be empty")
	}

	// Every limited request waits for this answer, so an unreachable Redis must
	// fail fast and leave the count to RateLimit's fallback.
	client := redisClient.NewClient(&redisClient.Options{
		Addr:         redisURL,
		DialTimeout:  time.Second,
		ReadTimeout:  500 * time.Millisecond,
		WriteTimeout: 500 * time.Millisecond,
		PoolTimeout:  time.Second,
		MaxRetries:   1,
	})

	return redis.NewStoreWithOptions(client, limiter.StoreOptions{
		Prefix: "rate_limit",
	})
}

const (
	// storeOutageLogInterval keeps an outage from writing a log line per request.
	storeOutageLogInterval = time.Minute
	// storeRetryInterval is how long a failed store is left alone, so that only
	// one request per interval waits for its timeouts.
	storeRetryInterval = 5 * time.Second
)

// sharedLimiter counts requests in the configured store, and in the memory of
// this process while that store fails.
type sharedLimiter struct {
	shared   *limiter.Limiter
	local    *limiter.Limiter
	retry    time.Duration
	retryAt  atomic.Int64 // unix nanoseconds; zero while the store answers
	reported atomic.Int64 // unix nanoseconds of the last log line
}

func (l *sharedLimiter) Get(ctx context.Context, key string) (limiter.Context, error) {
	retryAt, now := l.retryAt.Load(), time.Now()
	// The first request after the interval tries the store for all others.
	if retryAt == 0 || now.UnixNano() >= retryAt && l.retryAt.CompareAndSwap(retryAt, now.Add(l.retry).UnixNano()) {
		quota, err := l.shared.Get(ctx, key)
		if err == nil {
			if retryAt != 0 {
				l.retryAt.Store(0)
			}
			return quota, nil
		}
		if !errors.Is(err, context.Canceled) { // the client went away, the store did not fail
			l.retryAt.Store(time.Now().Add(l.retry).UnixNano())
			l.report(ctx, err)
		}
	}
	return l.local.Get(ctx, key)
}

func (l *sharedLimiter) report(ctx context.Context, err error) {
	now, last := time.Now().UnixNano(), l.reported.Load()
	if now-last < int64(storeOutageLogInterval) || !l.reported.CompareAndSwap(last, now) {
		return
	}
	logger, ok := ctx.Value(constants.LoggerKey).(*logrus.Entry)
	if !ok { // the limiter may be mounted outside of WithLogger
		logger = logrus.NewEntry(logrus.StandardLogger())
	}
	logger.WithError(err).Warn("rate limit store unavailable: this process counts requests in its own memory")
}

// RateLimit creates a rate limiting middleware with custom configuration. While
// a configured store fails, each process applies the same limits on its own.
func RateLimit(config RateLimitConfig) mux.MiddlewareFunc {
	return rateLimit(config, storeRetryInterval)
}

func rateLimit(config RateLimitConfig, storeRetry time.Duration) mux.MiddlewareFunc {
	// Set defaults
	if config.BurstSize == 0 {
		config.BurstSize = config.RequestsPerPeriod
	}
	if config.Period == 0 {
		config.Period = time.Second
	}
	if config.KeyFunc == nil {
		config.KeyFunc = requestIPKey()
	}
	if config.OnLimitReached == nil {
		config.OnLimitReached = DefaultOnLimitReached
	}

	// Create rate limit with configurable period
	rate := limiter.Rate{
		Period: config.Period,
		Limit:  int64(config.RequestsPerPeriod),
	}

	local := limiter.New(NewMemoryStore(), rate)
	count := local.Get
	if config.Store != nil {
		count = (&sharedLimiter{shared: limiter.New(config.Store, rate), local: local, retry: storeRetry}).Get
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Get the rate limit context
			quota, err := count(r.Context(), config.KeyFunc(r))
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}

			// Set rate limit headers
			w.Header().Set("X-Ratelimit-Limit", strconv.FormatInt(quota.Limit, 10))
			w.Header().Set("X-Ratelimit-Remaining", strconv.FormatInt(quota.Remaining, 10))
			w.Header().Set("X-Ratelimit-Reset", strconv.FormatInt(quota.Reset, 10))

			// Check if rate limit is exceeded
			if quota.Reached {
				config.OnLimitReached(w, r)
				return
			}

			// Continue to next handler
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimitPeriod creates a rate limiting middleware with custom time period
func RateLimitPeriod(requests int, period time.Duration, keyFunc func(r *http.Request) string) mux.MiddlewareFunc {
	return RateLimit(RateLimitConfig{
		RequestsPerPeriod: requests,
		Period:            period,
		KeyFunc:           keyFunc,
	})
}

// GlobalRateLimitPeriod creates a global rate limiting middleware with custom time period
func GlobalRateLimitPeriod(requests int, period time.Duration) mux.MiddlewareFunc {
	return RateLimitPeriod(requests, period, func(r *http.Request) string {
		return "global"
	})
}

// IPRateLimitPeriod creates an IP-based rate limiting middleware with custom time period
func IPRateLimitPeriod(requests int, period time.Duration, cfg *headers.Config) mux.MiddlewareFunc {
	return RateLimitPeriod(requests, period, DefaultKeyFunc(cfg))
}

// UserRateLimitPeriod creates a user-based rate limiting middleware with custom time period
func UserRateLimitPeriod(requests int, period time.Duration, cfg *headers.Config) mux.MiddlewareFunc {
	return RateLimitPeriod(requests, period, UserKeyFunc(cfg))
}
