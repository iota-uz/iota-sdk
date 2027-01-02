package middleware

import (
	"net/http"
	"sync"

	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/pkg/clientip"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
)

// clientIPResolver panics on an invalid trusted-proxy list. A registered config
// has already been validated, so only a hand-built one can reach that.
func clientIPResolver(cfg *headers.Config) *clientip.Resolver {
	if cfg == nil {
		cfg = &headers.Config{}
	}
	resolver, err := cfg.ClientIPResolver()
	if err != nil {
		panic(err)
	}
	return resolver
}

// forwardedAddressUnused reports that the request names a client address other
// than the peer, but resolved to the peer.
func forwardedAddressUnused(r *http.Request, cfg *headers.Config, resolved string) bool {
	if resolved != clientip.Normalize(r.RemoteAddr) {
		return false
	}
	for _, name := range []string{cfg.RealIP, "X-Forwarded-For"} {
		if value := r.Header.Get(name); value != "" && clientip.Normalize(value) != resolved {
			return true
		}
	}
	return false
}

type clientIPKey struct{}

// forwardedWarnings logs each suspicious proxy setup once.
type forwardedWarnings struct {
	logger         *logrus.Logger
	cfg            *headers.Config
	resolver       *clientip.Resolver
	unused, passed sync.Once
}

func (w *forwardedWarnings) check(r *http.Request, resolved string) {
	if forwardedAddressUnused(r, w.cfg, resolved) {
		w.unused.Do(func() {
			w.logger.WithField("peer", resolved).Warn(
				"a forwarded client address was not used: check HTTP_TRUSTED_PROXIES and HTTP_HEADERS_REALIP if this peer is your proxy; logged once",
			)
		})
	}
	if w.resolver.Contradicts(r) {
		w.passed.Do(func() {
			w.logger.WithField("peer", clientip.Normalize(r.RemoteAddr)).Warnf(
				"the proxy sent different client addresses in %s and X-Forwarded-For: make it overwrite %s, or set HTTP_HEADERS_REALIP=X-Forwarded-For; logged once",
				w.cfg.RealIP, w.cfg.RealIP,
			)
		})
	}
}
