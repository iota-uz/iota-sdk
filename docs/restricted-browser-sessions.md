# Restricted browser sessions

Restricted browser sessions allow a trusted application flow to open read-only
pages as an existing user. They work in ordinary SDK builds and use the user's
current tenant, roles, and permissions. Interactive 2FA, account status,
and local agent sign-in policies continue to apply to their respective flows.

## Configure and issue

Resolve the application's existing `*services.BrowserSessionService`, then call
`services.NewRestrictedBrowserSessions` with one `services.RestrictedBrowserPolicy`
per audience:

```go
sessions, err := services.NewRestrictedBrowserSessions(browserSessions,
    services.RestrictedBrowserPolicy{
        Audience:   "verification-readonly",
        Lifetime:   15 * time.Minute,
        Generation: currentGeneration,
        AllowRead: func(r *http.Request) bool {
            return r.URL.Path == "/dashboard" && r.URL.RawQuery == ""
        },
    },
)
```

Pass `server.WithRestrictedBrowserSessions(sessions)` to `server.New`. The SDK
installs the guard outside the router and supplies database access. When enabled,
the server rate limit runs before the guard and keys requests by the
[client IP](client-ip.md). It also runs before the application's own middleware:
if that middleware strips or rewrites the client-IP header, set
`HTTP_TRUSTED_PROXIES` or clean the header outside the server handler. On a custom
server, wrap the entire handler in `sessions.Middleware(handler)` and provide
database access in an outer context middleware. The guard must run before route
matching, authentication, dispatch to public or private handlers, and any
method or URL rewriting. Preserve the request context through downstream
middleware. Apply the same guard on every ingress that accepts this browser
cookie. Mount the SDK POST `/logout` handler at that path.

At trusted redemption, set the selected tenant on the context and pass the
generation that authorized the redemption:

```go
ctx := composables.WithTenantID(r.Context(), tenantID)
cookie, err := sessions.Create(ctx, "verification-readonly", userID, redeemedGeneration)
if err != nil {
    // Handle rejection before writing the cookie.
    return
}
http.SetCookie(w, cookie)
```

The application owns credential verification, one-time link expiry and
consumption, auditing, origin and tenant validation, and redirect policy.
`Create` looks up the user in the tenant and refuses blocked or onboarding
accounts. It creates an active session for this audience without changing the
user's 2FA enrollment or any ordinary sessions. Use a dedicated browser context
for verification since the returned cookie replaces the browser's current SID.

## Request policy and invalidation

Review the entire GET or HEAD request in `AllowRead`, including the host, path,
query and headers where they affect routing or behavior. Treat the request passed
to the policy as read-only. Allow only destinations
whose matched handlers and downstream middleware are safe for read-only use.
Leave writes, authentication callbacks and other side-effecting GET paths out
of the allowlist, including paths reachable through rewrites. Keep normal
authentication and authorization on protected reads.

The guard rejects unsafe methods, upgrades, method overrides, and core login,
onboarding and GraphQL paths. Its sole write-method exception is a bodyless POST
to the SDK's `/logout`. Ordinary session revocation also deletes restricted
sessions. The cookie carries one opaque session token and cannot participate in
account switching or session updates. A missing, inactive, unregistered, or
generation-mismatched restricted session returns 401 and expires the SID cookie
so a subsequent redemption can proceed. Duplicate SID cookies involving a
restricted token, or an encoded restricted cookie, return 403. Clear the
conflicting cookies before retrying.

`Generation(ctx, tenantID)` must return the same current non-secret version
across replicas. Return an empty value to disable issuance and resolution.
Issue a fresh version on rotation and before reenabling access to prevent
previously issued cookies from becoming usable again. Pass the version captured
at credential verification, including through any one-time redemption state.
Use an independent public version identifier and keep the bearer credential out
of this API. The SDK stores only a generation binding in the session token.
Session expiration is fixed at issuance and reads never extend it.
