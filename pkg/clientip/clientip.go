// Package clientip resolves the address of the client behind an HTTP request.
//
// The TCP peer is the only address a client cannot choose. A forwarding header
// is therefore read only when the peer is a trusted proxy.
package clientip

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
)

// TrustNone is the trusted-proxy list that trusts no peer.
const TrustNone = "none"

const forwardedFor = "X-Forwarded-For"

// defaultTrusted holds the networks a public internet client cannot connect
// from. A peer there is a proxy or a neighbour on a private network.
var defaultTrusted = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// ParseTrustedProxies parses CIDRs and single addresses. An entry may itself be
// a comma-separated list, and blank entries are skipped. No entries mean loopback, private, link-local and shared
// (100.64.0.0/10) networks. TrustNone as the only entry trusts no peer.
func ParseTrustedProxies(entries []string) ([]netip.Prefix, error) {
	if len(entries) == 0 {
		return append([]netip.Prefix(nil), defaultTrusted...), nil
	}
	entries = strings.Split(strings.Join(entries, ","), ",")
	prefixes := make([]netip.Prefix, 0, len(entries))
	none := false
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.EqualFold(entry, TrustNone) {
			none = true
			continue
		}
		prefix, err := parsePrefix(entry)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, prefix)
	}
	switch {
	case none && len(prefixes) > 0:
		return nil, fmt.Errorf("clientip: %q cannot be combined with trusted proxies", TrustNone)
	case !none && len(prefixes) == 0:
		return nil, fmt.Errorf("clientip: trusted proxies name no network; use %q to trust no peer", TrustNone)
	}
	return prefixes, nil
}

func parsePrefix(entry string) (netip.Prefix, error) {
	if !strings.Contains(entry, "/") {
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return netip.Prefix{}, fmt.Errorf("clientip: invalid trusted proxy address: %w", err)
		}
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}
	prefix, err := netip.ParsePrefix(entry)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("clientip: invalid trusted proxy network: %w", err)
	}
	// Peers are matched unmapped, so an IPv4-mapped network needs its IPv4 form.
	if prefix.Addr().Is4In6() {
		if prefix.Bits() < 96 {
			return netip.Prefix{}, fmt.Errorf("clientip: IPv4-mapped trusted proxy network %q is shorter than /96", entry)
		}
		prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
	}
	return prefix.Masked(), nil
}

// Resolver resolves client addresses. It is safe for concurrent use.
type Resolver struct {
	header  string
	trusted []netip.Prefix
}

// New returns a Resolver that reads header from the trusted proxies, in the
// syntax of ParseTrustedProxies. X-Forwarded-For is read as a list of hops, any
// other header as one address. An empty header always resolves to the peer.
func New(header string, trustedProxies []string) (*Resolver, error) {
	trusted, err := ParseTrustedProxies(trustedProxies)
	if err != nil {
		return nil, err
	}
	return &Resolver{header: http.CanonicalHeaderKey(strings.TrimSpace(header)), trusted: trusted}, nil
}

// Resolve returns the client address without a port, zone or IPv4-in-IPv6
// mapping. It is the peer address when the peer is not a trusted proxy or sent
// no valid header. A RemoteAddr that is not an address is returned unchanged.
func (r *Resolver) Resolve(req *http.Request) string {
	peer, ok := parseAddr(req.RemoteAddr)
	if !ok {
		return req.RemoteAddr
	}
	if r.header == "" || !r.trusts(peer) {
		return peer.String()
	}
	values := req.Header.Values(r.header)
	if r.header == forwardedFor {
		return r.lastUntrustedHop(peer, values).String()
	}
	if len(values) == 1 {
		if client, ok := parseAddr(values[0]); ok {
			return client.String()
		}
	}
	return peer.String()
}

// lastUntrustedHop walks from the peer towards the client. Each hop vouches
// only for the one before it, so the walk ends at the first address that is
// not a trusted proxy, or before an entry that is not an address.
func (r *Resolver) lastUntrustedHop(peer netip.Addr, values []string) netip.Addr {
	hops := strings.Split(strings.Join(values, ","), ",")
	client := peer
	for i := len(hops) - 1; i >= 0 && r.trusts(client); i-- {
		hop, ok := parseAddr(hops[i])
		if !ok {
			break
		}
		client = hop
	}
	return client
}

// Contradicts reports that a trusted proxy sent a client address that differs
// from the one its X-Forwarded-For chain ends with. Such a proxy may pass the
// client's own header through instead of overwriting it.
func (r *Resolver) Contradicts(req *http.Request) bool {
	peer, ok := parseAddr(req.RemoteAddr)
	if !ok || r.header == "" || r.header == forwardedFor || !r.trusts(peer) {
		return false
	}
	values, chain := req.Header.Values(r.header), req.Header.Values(forwardedFor)
	if len(values) != 1 || len(chain) == 0 {
		return false
	}
	client, ok := parseAddr(values[0])
	return ok && client != r.lastUntrustedHop(peer, chain)
}

func (r *Resolver) trusts(addr netip.Addr) bool {
	for _, prefix := range r.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// Normalize returns the canonical form of an address that may carry a port, a
// zone or an IPv4-in-IPv6 mapping. Anything else is returned unchanged.
func Normalize(value string) string {
	if addr, ok := parseAddr(value); ok {
		return addr.String()
	}
	return value
}

// RateLimitKey returns the unit an address is limited by: the address itself
// for IPv4 and its /64 network for IPv6, where one client owns the whole
// network. Anything else is returned unchanged.
func RateLimitKey(value string) string {
	addr, ok := parseAddr(value)
	if !ok {
		return value
	}
	if addr.Is6() {
		return netip.PrefixFrom(addr, 64).Masked().String()
	}
	return addr.String()
}

func parseAddr(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(value)
	addr, err := netip.ParseAddr(value)
	if err != nil {
		addrPort, portErr := netip.ParseAddrPort(value)
		if portErr != nil {
			return netip.Addr{}, false
		}
		addr = addrPort.Addr()
	}
	return addr.Unmap().WithZone(""), true
}
