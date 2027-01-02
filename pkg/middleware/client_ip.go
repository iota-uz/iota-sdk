package middleware

import (
	"net/http"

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
