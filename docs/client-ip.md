# Client IP address

The request log, the trace attribute `net.peer.ip`, `composables.UseIP`
(sessions, authentication log, two-factor policy) and every address-based rate
limit use one client address, resolved by `pkg/clientip`. It is always a bare IP
address: no port, no zone, and IPv4 in its IPv4 form.

## Trusted proxies

The TCP peer is the client unless it is a trusted proxy. Only a trusted proxy's
client-IP header is read.

| Variable | Default | Meaning |
| --- | --- | --- |
| `HTTP_HEADERS_REALIP` | `X-Real-IP` | header the proxy writes the client address to |
| `HTTP_TRUSTED_PROXIES` | empty | comma-separated CIDRs or addresses of the proxies |

`HTTP_TRUSTED_PROXIES` accepts:

- empty: loopback, private (RFC 1918 and IPv6 ULA), link-local and
  `100.64.0.0/10` peers are trusted. A public internet client cannot connect from
  these networks;
- a list such as `10.20.0.0/24,2001:db8:5::7`: only these peers are trusted, and
  the list replaces the default;
- `none`: no peer is trusted and the header is never read.

An entry that is not a CIDR or an address stops the application at startup, and
so does `none` combined with other entries.

**Name the ingress network in production.** A private address does not prove that
the peer is a proxy: any other service on the same network can send the header
too. Set `HTTP_TRUSTED_PROXIES` to the network only the ingress uses. Use `none`
when clients connect to the application directly from a private network.

The proxy must overwrite the configured header with the address it accepted the
connection from. A missing, repeated or invalid header falls back to the peer
address.

With `HTTP_HEADERS_REALIP=X-Forwarded-For` the value is read as a list, from the
right: the client is the first address that is not itself a trusted proxy. When
every address is trusted, it is the left-most one. Every proxy in front of the
application must be in `HTTP_TRUSTED_PROXIES`.

The request logger warns once per process when a request names a client address
that was not used. If the logged peer is your proxy, correct the two variables.

In Go, a middleware built from `headers.Config` follows the same settings:
`middleware.RequestParams`, `middleware.WithLogger`, `middleware.DefaultKeyFunc`
and the other rate-limit helpers. `headers.Config.ClientIPResolver` returns the
resolver for other code.

## Rate limits

`middleware.RateLimit` without a `KeyFunc` and the global limit of `server.New`
count per client address. `RATELIMIT_GLOBALRPS` (default 1000) is the number of
requests per second one address may make. Users behind one office NAT share an
address. A page load takes some tens of requests, static files included, so the
default leaves room for dozens of uncached page loads per second from one office.
Keep this in mind before lowering the value, which earlier versions applied to
each connection separately.

## Binding sessions to an address

`HTTP_SESSION_IPBINDING` compares the client address of a request with the
address the session was created from:

| Mode | Effect of a different address |
| --- | --- |
| `disabled` (default) | none |
| `warn` | logged, the request continues |
| `strict` | the session is not accepted and the user has to sign in again |

Any other value stops the application at startup. Sessions stored by earlier
versions with a port in the address still match.

Keep `disabled` for applications used from phones or laptops: their address
changes when they switch between mobile and Wi-Fi networks. Use `strict` only
where users have fixed addresses, such as an office network or a VPN, and run
`warn` first to see how many sessions it would end. Both modes need correct
trusted-proxy settings. Changing those settings changes the address of existing
sessions, which `strict` then rejects.

`core.ModuleOptions.AuthServiceOptions` with `services.WithIPBindingMode`
overrides the variable.

## Upgrading

- Proxy on a private, loopback, link-local or `100.64.0.0/10` address that sends
  `X-Real-IP`: nothing to change. Naming the ingress network is recommended.
- Proxy that connects from a public address: set `HTTP_TRUSTED_PROXIES` before
  upgrading. Otherwise all users share the proxy's address and its rate limits,
  including 10 sign-in attempts per minute.
- Proxy that sends only `X-Forwarded-For`: set
  `HTTP_HEADERS_REALIP=X-Forwarded-For`, for the same reason.
- `composables.UseIP` and the keys of `middleware.DefaultKeyFunc` no longer carry
  a port when there is no proxy.
- Tests that set the client-IP header need a trusted peer.
  `httptest.NewRequest` uses the public peer `192.0.2.1`.
