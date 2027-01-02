package clientip_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/clientip"
)

func TestResolver_Resolve(t *testing.T) {
	t.Parallel()

	const realIP, forwarded = "X-Real-IP", "X-Forwarded-For"
	listed := []string{"203.0.113.0/24", " 198.51.100.7 ", "2001:db8:1::/48"}
	none := []string{"none"}

	for _, tc := range []struct {
		name    string
		header  string
		trusted []string
		peer    string
		values  []string
		want    string
	}{
		{"port is stripped", realIP, nil, "198.51.100.1:4431", nil, "198.51.100.1"},
		{"IPv6 port is stripped", realIP, nil, "[2001:db8::1]:4431", nil, "2001:db8::1"},
		{"IPv4-mapped peer is unmapped", realIP, nil, "[::ffff:198.51.100.1]:4431", nil, "198.51.100.1"},
		{"zone is stripped", realIP, none, "[fe80::1%eth0]:4431", nil, "fe80::1"},
		{"remote address that is not an address", realIP, nil, "@", []string{"203.0.113.9"}, "@"},
		{"no configured header", "", nil, "10.0.0.1:80", []string{"203.0.113.9"}, "10.0.0.1"},

		{"default ignores a public peer", realIP, nil, "198.51.100.1:1", []string{"203.0.113.9"}, "198.51.100.1"},
		{"default ignores a public IPv6 peer", realIP, nil, "[2001:db8::1]:1", []string{"203.0.113.9"}, "2001:db8::1"},
		{"default trusts loopback", realIP, nil, "127.0.0.1:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default trusts IPv6 loopback", realIP, nil, "[::1]:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default trusts 10/8", realIP, nil, "10.1.2.3:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default trusts 172.16/12", realIP, nil, "172.31.2.3:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default ignores 172.32/12", realIP, nil, "172.32.2.3:1", []string{"203.0.113.9"}, "172.32.2.3"},
		{"default trusts 192.168/16", realIP, nil, "192.168.2.3:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default trusts 100.64/10", realIP, nil, "100.64.0.9:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default ignores 100.128/10", realIP, nil, "100.128.0.9:1", []string{"203.0.113.9"}, "100.128.0.9"},
		{"default trusts link-local", realIP, nil, "169.254.1.1:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default trusts zoned link-local", realIP, nil, "[fe80::1%eth0]:1", []string{"203.0.113.9"}, "203.0.113.9"},
		{"default trusts ULA", realIP, nil, "[fd12::1]:1", []string{"2001:db8::9"}, "2001:db8::9"},
		{"default trusts mapped private peer", realIP, nil, "[::ffff:10.0.0.1]:1", []string{"203.0.113.9"}, "203.0.113.9"},

		{"listed network", realIP, listed, "203.0.113.4:1", []string{"192.0.2.9"}, "192.0.2.9"},
		{"listed address", realIP, listed, "198.51.100.7:1", []string{"192.0.2.9"}, "192.0.2.9"},
		{"listed IPv6 network", realIP, listed, "[2001:db8:1::5]:1", []string{"192.0.2.9"}, "192.0.2.9"},
		{"a list replaces the default", realIP, listed, "10.0.0.1:1", []string{"192.0.2.9"}, "10.0.0.1"},
		{"none trusts nobody", realIP, none, "127.0.0.1:1", []string{"192.0.2.9"}, "127.0.0.1"},

		{"header is normalised", realIP, nil, "10.0.0.1:1", []string{" [::ffff:203.0.113.9]:55 "}, "203.0.113.9"},
		{"invalid header", realIP, nil, "10.0.0.1:1", []string{"unknown"}, "10.0.0.1"},
		{"empty header", realIP, nil, "10.0.0.1:1", []string{""}, "10.0.0.1"},
		{"list in a single-address header", realIP, nil, "10.0.0.1:1", []string{"203.0.113.9, 203.0.113.10"}, "10.0.0.1"},
		{"repeated single-address header", realIP, nil, "10.0.0.1:1", []string{"203.0.113.9", "203.0.113.10"}, "10.0.0.1"},

		{"chain ends at the right-most untrusted hop", "x-forwarded-for", nil, "10.0.0.1:1", []string{"192.0.2.66, 203.0.113.9, 10.0.0.2"}, "203.0.113.9"},
		{"chain across header lines", forwarded, nil, "10.0.0.1:1", []string{"192.0.2.66", "203.0.113.9, 10.0.0.2"}, "203.0.113.9"},
		{"chain from an untrusted peer", forwarded, nil, "198.51.100.1:1", []string{"203.0.113.9"}, "198.51.100.1"},
		{"chain of trusted hops ends at the furthest", forwarded, nil, "10.0.0.1:1", []string{"192.168.1.5, 10.0.0.2"}, "192.168.1.5"},
		{"chain stops before an invalid hop", forwarded, nil, "10.0.0.1:1", []string{"203.0.113.9, unknown, 10.0.0.2"}, "10.0.0.2"},
		{"chain with an invalid last hop", forwarded, nil, "10.0.0.1:1", []string{"203.0.113.9, unknown"}, "10.0.0.1"},
		{"chain hop with a port", forwarded, nil, "10.0.0.1:1", []string{"[2001:db8::9]:443"}, "2001:db8::9"},
		{"missing chain", forwarded, nil, "10.0.0.1:1", nil, "10.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolver, err := clientip.New(tc.header, tc.trusted)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.peer
			name := tc.header
			if name == "" {
				name = realIP
			}
			for _, value := range tc.values {
				req.Header.Add(name, value)
			}
			assert.Equal(t, tc.want, resolver.Resolve(req))
		})
	}
}

func TestParseTrustedProxies(t *testing.T) {
	t.Parallel()

	for _, entries := range [][]string{
		{"10.0.0.0/33"}, {"proxy.internal"}, {"10.0.0.1:80"}, {"10.0.0.0/8", "bad"}, {"::ffff:10.0.0.0/64"},
		{"none", "10.0.0.0/8"}, {""}, {" ", ""},
	} {
		_, err := clientip.ParseTrustedProxies(entries)
		require.Error(t, err, "%q", entries)
	}

	prefixes, err := clientip.ParseTrustedProxies([]string{"10.1.2.3/8, ::1,", "", "::ffff:192.0.2.0/120", "0.0.0.0/0"})
	require.NoError(t, err)
	got := make([]string, 0, len(prefixes))
	for _, prefix := range prefixes {
		got = append(got, prefix.String())
	}
	assert.Equal(t, []string{"10.0.0.0/8", "::1/128", "192.0.2.0/24", "0.0.0.0/0"}, got)

	prefixes, err = clientip.ParseTrustedProxies([]string{"None"})
	require.NoError(t, err)
	assert.Empty(t, prefixes)
}

func TestNormalize(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]string{
		"203.0.113.9:4431": "203.0.113.9", "[2001:DB8::9]:1": "2001:db8::9", "::ffff:203.0.113.9": "203.0.113.9",
		"203.0.113.9": "203.0.113.9", "": "", "@": "@",
	} {
		assert.Equal(t, want, clientip.Normalize(value))
	}
}

func TestRateLimitKey(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]string{
		"203.0.113.9": "203.0.113.9", "203.0.113.9:4431": "203.0.113.9", "::ffff:203.0.113.9": "203.0.113.9",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "[2001:db8:1:2::9]:443": "2001:db8:1:2::/64", "2001:db8:1:3::9": "2001:db8:1:3::/64",
		"@": "@", "": "",
	} {
		assert.Equal(t, want, clientip.RateLimitKey(value))
	}
}

func TestResolver_Contradicts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, header, peer, realIP, forwarded string
		want                                  bool
	}{
		{"proxy passes the header through", "X-Real-IP", "10.0.0.1:1", "192.0.2.66", "203.0.113.9", true},
		{"proxy passes both through and appends", "X-Real-IP", "10.0.0.1:1", "192.0.2.66", "192.0.2.66, 203.0.113.9", true},
		{"same address", "X-Real-IP", "10.0.0.1:1", "203.0.113.9", "192.0.2.66, 203.0.113.9", false},
		{"same address behind a second proxy", "X-Real-IP", "10.0.0.1:1", "203.0.113.9", "203.0.113.9, 10.0.0.2", false},
		{"no chain", "X-Real-IP", "10.0.0.1:1", "203.0.113.9", "", false},
		{"no header", "X-Real-IP", "10.0.0.1:1", "", "203.0.113.9", false},
		{"untrusted peer", "X-Real-IP", "198.51.100.1:1", "192.0.2.66", "203.0.113.9", false},
		{"chain is the configured header", "X-Forwarded-For", "10.0.0.1:1", "192.0.2.66", "203.0.113.9", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolver, err := clientip.New(tc.header, nil)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.peer
			if tc.realIP != "" {
				req.Header.Set("X-Real-IP", tc.realIP)
			}
			if tc.forwarded != "" {
				req.Header.Set("X-Forwarded-For", tc.forwarded)
			}
			assert.Equal(t, tc.want, resolver.Contradicts(req))
		})
	}
}
