# Client IP address

The request log, the trace attribute `net.peer.ip`, `composables.UseIP`
(sessions, authentication log, two-factor policy), the global rate limit and the
rate limits built with `middleware.DefaultKeyFunc`, `IPRateLimitPeriod` or no
`KeyFunc` use one client address, resolved by `pkg/clientip`. It is always a bare
IP address: no port, no zone, and IPv4 in its IPv4 form. The limiter of
Content-Security-Policy reports is an exception: it counts per TCP peer.

## Trusted proxies

The TCP peer is the client unless it is a trusted proxy. Only a trusted proxy's
client-IP header is read.

| Variable | Default | Meaning |
| --- | --- | --- |
| `HTTP_HEADERS_REALIP` | `X-Real-IP` | header the proxy writes the client address to |
| `HTTP_TRUSTED_PROXIES` | empty | comma-separated CIDRs or addresses of the proxies |

`HTTP_TRUSTED_PROXIES` accepts:

- not set, or an empty variable: loopback, private (RFC 1918 and IPv6 ULA),
  link-local and `100.64.0.0/10` peers are trusted. A public internet client
  cannot connect from these networks;
- a list such as `10.20.0.0/24,2001:db8:5::7`: only these peers are trusted, and
  the list replaces the default;
- `none`: no peer is trusted and the header is never read.

These stop the application at startup:

- an entry that is not a CIDR or an address;
- `none` combined with other entries;
- an empty list in a configuration file (`proxies: []`), because it reads like
  "trust nobody": write `none`. A blank string and a key without a value mean
  not set;
- a mapping in a configuration file (`proxies: {none: true}`), or a variable that
  starts with `HTTP_TRUSTED_PROXIES_`;
- the misspelled `HTTP_HEADERS_TRUSTEDPROXIES`, `HTTP_HEADERS_TRUSTED_PROXIES`
  and `HTTP_TRUSTEDPROXIES`.

An application that builds `headers.Config` itself, instead of registering it
from a configuration source, sets `TrustedProxies` there. The variable does not
reach such a value.

**Name the ingress network in production.** A private address does not prove that
the peer is a proxy: any other service on the same network can send the header
too. Set `HTTP_TRUSTED_PROXIES` to the network only the ingress uses. Use `none`
when clients connect to the application directly from a private network.

**The proxy must overwrite the configured header** with the address it accepted
the connection from. A trusted proxy vouches for the whole header, so if it
passes a client's `X-Real-IP` through unchanged, the client chooses its own
address. A proxy that only appends to `X-Forwarded-For` needs
`HTTP_HEADERS_REALIP=X-Forwarded-For`. A header with a single address, such as
`X-Real-IP`, falls back to the peer address when it is missing, repeated or
invalid.

With `HTTP_HEADERS_REALIP=X-Forwarded-For` the value is read as a list, from the
right: the client is the first address that is not itself a trusted proxy. When
every address is trusted, it is the left-most one. Repeated headers are joined in
their order. An entry that is not an address ends the search, and the client is
the last address accepted before it: a trusted proxy, or the peer when the
right-most entry is invalid or the header is missing. Every proxy in front of the
application must be in `HTTP_TRUSTED_PROXIES`.

The request logger warns about a suspicious setup, each case once per process:

- a request names a client address that was not used. If the logged peer is your
  proxy, correct the two variables;
- a trusted proxy sent an address that differs from the one its
  `X-Forwarded-For` chain ends with. Make the proxy overwrite the header, or
  switch to `X-Forwarded-For`. This is expected, and harmless, when the proxy
  takes the address from a CDN header while the CDN is not in
  `HTTP_TRUSTED_PROXIES`, or when the application itself sets the header after
  authenticating the sender.

In Go, a middleware built from `headers.Config` follows the same settings:
`middleware.RequestParams`, `middleware.WithLogger`, `middleware.DefaultKeyFunc`
and the other rate-limit helpers. `headers.Config.ClientIPResolver` returns the
resolver for other code.

### Middleware that rewrites the header

A consumer middleware passed to `server.New` runs inside the router. With
`server.WithRestrictedBrowserSessions` the global rate limit runs before the
router, so it sees the header as the peer sent it. Such an application must set
`HTTP_TRUSTED_PROXIES`, or clean the header before the server handler: at the
proxy, or around `HTTPServer.Handler()` when the application runs its own
`http.Server`. Without restricted sessions, `server.WithBeforeMiddleware` runs
before the limiter.

## Rate limits

`middleware.RateLimit` without a `KeyFunc` and the global limit of `server.New`
count per client address. Mount a limiter without a `KeyFunc` inside
`middleware.RequestParams` or `middleware.WithLogger`: outside of both it does
not know the configuration and assumes the default trusted proxies.

IPv6 clients are limited per /64 network, because one client usually owns a whole
/64. Only the keys are shortened; logs and sessions keep the full address.

`RATELIMIT_GLOBALRPS` (default 1000) is the number of requests per second one
address may make. Users behind one office NAT share an
address. A page load takes some tens of requests, static files included, so the
default leaves room for dozens of uncached page loads per second from one office.
Keep this in mind before lowering the value.

## Binding sessions to an address

`HTTP_SESSION_IPBINDING` compares the client address of a request with the
address the session was created from:

| Mode | Effect of a different address |
| --- | --- |
| `disabled` (default) | none |
| `warn` | logged, the request continues |
| `strict` | the session is not accepted; the user returns to the original address or signs in again |

Any other value stops the application at startup. The check covers every use of a
browser session: signed-in requests, the accounts offered on the sign-in page,
switching accounts and OpenID Connect authorization. The browser keeps a session
that `strict` refuses, and it works again from its own address. Another signed-in
account does not take its place until the user chooses it. From any address,
signing out ends the active session; signing out of all accounts, or signing in
again to the same account, also ends a refused one. Sessions stored by earlier
versions with a port in the address still match.

Keep `disabled` unless every user has one stable address. An address changes when
a phone or laptop moves between mobile and Wi-Fi networks. It also changes
without moving: a dual-stack browser can switch between IPv4 and IPv6 from one
connection to the next, and IPv6 privacy addresses are replaced regularly, often
daily. `strict` fits users who reach the application over IPv4 only, through a
fixed office or VPN address. Run `warn` first to see whose sessions it would
refuse; the log names the user and the tenant, and one request can be logged more
than once. Both modes need correct trusted-proxy settings. Changing those
settings changes the address of existing sessions, which `strict` then rejects.

`core.ModuleOptions.AuthServiceOptions` with `services.WithIPBindingMode`
overrides the variable.

## Upgrading

Find your setup. "Shared address" below means that all users get the proxy's
address and share its limits, including 10 sign-in attempts per minute.

- **Proxy on a private, loopback, link-local or `100.64.0.0/10` address that
  overwrites `X-Real-IP`:** nothing to change. Naming the ingress network is
  recommended.
- **Private proxy that appends to `X-Forwarded-For` and passes a client's
  `X-Real-IP` through:** the default settings believe that header, so a client can
  choose its address. Make the proxy overwrite `X-Real-IP`, or set
  `HTTP_HEADERS_REALIP=X-Forwarded-For`.
- **Proxy that sends only `X-Forwarded-For`:** set
  `HTTP_HEADERS_REALIP=X-Forwarded-For` before upgrading. Otherwise: shared
  address.
- **Proxy that sends no client address at all:** shared address. Configure the
  proxy to send the header before upgrading.
- **Proxy that connects from a public address:** set `HTTP_TRUSTED_PROXIES`
  before upgrading. Otherwise: shared address.
- **Application with its own list of public proxies, for example a middleware
  that verifies the header:** set `HTTP_TRUSTED_PROXIES` to the same list. The SDK
  does not read the application's list.
- **No proxy:** limits count per client address. Check how many users share one
  address: users behind one office NAT share 10 sign-in attempts per minute. Set
  `HTTP_TRUSTED_PROXIES=none`.
- **`server.WithRestrictedBrowserSessions` together with a middleware that strips
  or rewrites the header:** see
  [Middleware that rewrites the header](#middleware-that-rewrites-the-header).
- **Lowered `RATELIMIT_GLOBALRPS`:** the limit counts per client address. Check
  that the value fits all users behind one office NAT.

In code:

- `composables.UseIP` returns a bare address, with or without a proxy. The keys of
  `middleware.DefaultKeyFunc` are bare addresses too, or a `/64` network for IPv6.
- Tests that set the client-IP header need a trusted peer.
  `httptest.NewRequest` uses the public peer `192.0.2.1`.
- An application that calls `services.NewBrowserSessionService` itself and uses
  `strict` passes its `AuthService` to `SetSessionAddressValidator`.
