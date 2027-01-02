package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
)

func requestFrom(peer, realIP string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = peer
	if realIP != "" {
		req.Header.Set("X-Real-IP", realIP)
	}
	return req
}

func TestClientIP_SameForLogParamsAndRateLimitKeys(t *testing.T) {
	listed := testHTTPConfig()
	listed.TrustedProxies = []string{"198.51.100.7"}

	for _, tc := range []struct {
		name, peer, realIP, want string
		cfg                      *headers.Config
	}{
		{"header from a public peer", "198.51.100.1:4431", "203.0.113.9", "198.51.100.1", testHTTPConfig()},
		{"header from a private proxy", "10.0.0.1:4431", "203.0.113.9", "203.0.113.9", testHTTPConfig()},
		{"header from a listed proxy", "198.51.100.7:4431", "203.0.113.9", "203.0.113.9", listed},
		{"header from an unlisted private peer", "10.0.0.1:4431", "203.0.113.9", "10.0.0.1", listed},
		{"invalid header from a proxy", "10.0.0.1:4431", "not-an-ip", "10.0.0.1", testHTTPConfig()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			logger := logrus.New()
			logger.SetOutput(&out)
			logger.SetFormatter(&logrus.JSONFormatter{})

			var params string
			handler := WithLogger(logger, NewLoggerOptions(false, false, 0), tc.cfg)(
				RequestParams(tc.cfg)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					params, _ = composables.UseIP(r.Context())
				})))
			handler.ServeHTTP(httptest.NewRecorder(), requestFrom(tc.peer, tc.realIP))

			var logged string
			for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
				var entry map[string]any
				require.NoError(t, json.Unmarshal(line, &entry))
				if ip, ok := entry["ip"].(string); ok {
					logged = ip
				}
			}

			assert.Equal(t, tc.want, params)
			assert.Equal(t, tc.want, logged)
			assert.Equal(t, tc.want, DefaultKeyFunc(tc.cfg)(requestFrom(tc.peer, tc.realIP)))
			assert.Equal(t, tc.want, UserKeyFunc(tc.cfg)(requestFrom(tc.peer, tc.realIP)))
			assert.Equal(t, "login:"+tc.want, EndpointKeyFunc(tc.cfg, "login")(requestFrom(tc.peer, tc.realIP)))
		})
	}
}

func TestWithLogger_WarnsOnceAboutUnusedForwardedAddress(t *testing.T) {
	const message = "a forwarded client address was not used"
	cfg := testHTTPConfig()
	serve := func(requests ...*http.Request) string {
		var out bytes.Buffer
		logger := logrus.New()
		logger.SetOutput(&out)
		handler := WithLogger(logger, NewLoggerOptions(false, false, 0), cfg)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		for _, req := range requests {
			handler.ServeHTTP(httptest.NewRecorder(), req)
		}
		return out.String()
	}

	out := serve(requestFrom("198.51.100.1:1", "203.0.113.9"), requestFrom("198.51.100.1:2", "203.0.113.9"))
	assert.Equal(t, 1, strings.Count(out, message))

	onlyForwardedFor := requestFrom("10.0.0.1:1", "")
	onlyForwardedFor.Header.Set("X-Forwarded-For", "203.0.113.9")
	assert.Contains(t, serve(onlyForwardedFor), message)

	used := requestFrom("10.0.0.1:1", "203.0.113.9")
	used.Header.Set("X-Forwarded-For", "203.0.113.9")
	assert.NotContains(t, serve(used, requestFrom("198.51.100.1:1", ""), requestFrom("198.51.100.1:1", "198.51.100.1")), message)
}

func TestRateLimit_RotatingPortOrHeaderKeepsTheBucket(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for name, handler := range map[string]http.Handler{
		"by IP":                IPRateLimitPeriod(3, time.Minute, testHTTPConfig())(ok),
		"default key":          RateLimitPeriod(3, time.Minute, nil)(ok),
		"default key in chain": RequestParams(testHTTPConfig())(RateLimitPeriod(3, time.Minute, nil)(ok)),
	} {
		t.Run(name, func(t *testing.T) {
			codes := make([]int, 0, 4)
			for i := range 4 {
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, requestFrom(fmt.Sprintf("198.51.100.1:%d", 1000+i), fmt.Sprintf("203.0.113.%d", i)))
				codes = append(codes, rec.Code)
			}
			assert.Equal(t, []int{200, 200, 200, 429}, codes)
		})
	}
}

func TestRateLimit_ClientsBehindProxyHaveSeparateBuckets(t *testing.T) {
	handler := IPRateLimitPeriod(1, time.Minute, testHTTPConfig())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for i := range 5 {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, requestFrom("100.64.0.3:4431", fmt.Sprintf("203.0.113.%d", i)))
		assert.Equal(t, http.StatusOK, rec.Code)
	}
}

func TestRateLimit_DefaultKeyFollowsConfiguredProxies(t *testing.T) {
	cfg := testHTTPConfig()
	cfg.TrustedProxies = []string{"none"}
	handler := RequestParams(cfg)(RateLimitPeriod(1, time.Minute, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, requestFrom("10.0.0.1:1", fmt.Sprintf("203.0.113.%d", i)))
		assert.Equal(t, want, rec.Code)
	}
}

func TestRateLimit_DefaultKeyBeforeRequestParamsFollowsConfiguredProxies(t *testing.T) {
	cfg := testHTTPConfig()
	cfg.TrustedProxies = []string{"none"}
	logger := logrus.New()
	logger.SetOutput(&bytes.Buffer{})
	handler := WithLogger(logger, NewLoggerOptions(false, false, 0), cfg)(
		RateLimitPeriod(1, time.Minute, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, requestFrom("10.0.0.1:1", fmt.Sprintf("203.0.113.%d", i)))
		assert.Equal(t, want, rec.Code)
	}
}

func TestRateLimit_IPv6ClientsShareTheirNetworkKey(t *testing.T) {
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	for name, handler := range map[string]http.Handler{
		"by IP":                IPRateLimitPeriod(1, time.Minute, testHTTPConfig())(ok),
		"default key":          RateLimitPeriod(1, time.Minute, nil)(ok),
		"default key in chain": RequestParams(testHTTPConfig())(RateLimitPeriod(1, time.Minute, nil)(ok)),
	} {
		t.Run(name, func(t *testing.T) {
			for _, step := range []struct {
				peer string
				want int
			}{
				{"[2001:db8:1:2::1]:1", http.StatusOK},
				{"[2001:db8:1:2:aaaa::1]:1", http.StatusTooManyRequests},
				{"[2001:db8:1:3::1]:1", http.StatusOK},
			} {
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, requestFrom(step.peer, ""))
				assert.Equal(t, step.want, rec.Code, step.peer)
			}
		})
	}

	var ip string
	RequestParams(testHTTPConfig())(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ip, _ = composables.UseIP(r.Context())
	})).ServeHTTP(httptest.NewRecorder(), requestFrom("[2001:db8:1:2::1]:1", ""))
	assert.Equal(t, "2001:db8:1:2::1", ip)
}

func TestWithLogger_WarnsOnceAboutPassedThroughHeader(t *testing.T) {
	var out bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&out)
	handler := WithLogger(logger, NewLoggerOptions(false, false, 0), testHTTPConfig())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	serve := func(realIP string) {
		req := requestFrom("10.0.0.1:1", realIP)
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	const message = "the proxy sent different client addresses"
	serve("203.0.113.9")
	assert.NotContains(t, out.String(), message)
	serve("192.0.2.66")
	serve("192.0.2.67")
	assert.Equal(t, 1, strings.Count(out.String(), message))
}

func TestClientIPResolver_PanicsOnInvalidHandBuiltConfig(t *testing.T) {
	assert.Panics(t, func() { RequestParams(&headers.Config{TrustedProxies: []string{"bad"}}) })
}
