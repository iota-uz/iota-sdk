# GraphQL security defaults

`pkg/graphql.Handler` denies by default. Every executor it serves (the root
schema, `AddExecutor`, and app schemas registered through `GraphSchemas()`)
gets the same guards.

## Auth directives

Every root field of `Query`, `Mutation` and `Subscription` must carry exactly
one of:

| Directive | Meaning |
| --- | --- |
| `@public` | reachable without a session |
| `@authenticated` | needs `Authorizer.Authenticated` to pass |
| `@can(permissions: ["A", "B"])` | needs an authenticated caller holding every permission |

Nested fields may carry the same directives; a nested field without one
inherits its parent's decision.

Declare the directives in the schema (copy `graphql.AuthDirectivesSDL`) and let
the handler enforce them instead of generated code:

```yaml
# gqlgen.yml
directives:
  public: { skip_runtime: true }
  authenticated: { skip_runtime: true }
  can: { skip_runtime: true }
```

A schema with a root field without a directive does not start: `NewHandler` /
`AddExecutor` panic with the list of fields. Catch it in CI earlier:

```go
func TestSchemaHasAuthDirectives(t *testing.T) {
	require.NoError(t, graphql.ValidateAuthDirectives(NewExecutableSchema(Config{}).Schema()))
}
```

For a migration window use `graphql.WithAuthDirectivesMode(graphql.AuthDirectivesWarn)`:
missing directives are logged once at startup and those fields stay reachable;
annotated fields are already enforced.

## Authorizers

- `graphql.WithAuthorizer(a)` backs `@authenticated` / `@can`. Without one every
  guarded field is denied. The core GraphQL controller installs
  `authorizers.SessionDirectiveAuthorizer`, which uses the session user and its
  effective permission names.
- `graphql.WithObjectAuthorizer(o)` is the ownership hook. It runs after a
  protected field (non-`@public` root field, or a nested field with
  `@authenticated` / `@can`) resolved to a non-nil value and can deny that
  object, e.g. a policy that belongs to another customer.

## Signing in with the `authenticate` mutation

The core mutation `authenticate(email, password)` follows the web login: the
same `AuthFlowService` (two-factor enrollment and policy, onboarding), the
`LoginAccessCheck` of `core.ModuleOptions.LoginControllerOptions` and the same
attempt limit. `POST /login` and the mutation share one budget, 10 attempts per
minute per [client address](client-ip.md) unless
`LoginControllerOptions.PasswordAttemptLimit` replaces it.
Every attempt counts, also several in one operation or on one WebSocket
connection.

The session has no audience, so `Authorize()` accepts it on every SDK route. The
mutation does not sign in for an
[audience](http-logging-session-security.md#session-audiences-and-expiry).

A complete sign-in returns `Session` and sets the session cookie. Anything else
returns an error without a token:

| `extensions.code` | Meaning |
| --- | --- |
| `TWO_FACTOR_REQUIRED` | the cookie holds a pending session; continue at `extensions.redirectUrl` |
| `ONBOARDING_REQUIRED` | the temporary password is correct; the cookie opens only `extensions.redirectUrl` |
| `SIGN_IN_REFUSED` | the access check refused (the message is the one it returned), or the account is blocked |
| `INVALID_CREDENTIALS` | unknown email or wrong password; the two are not distinguished |
| `TEMPORARY_PASSWORD_EXPIRED` | the temporary password is correct but no longer valid |
| `RATE_LIMITED` | the attempt limit is used up |
| `SIGN_IN_UNAVAILABLE` | the resolver has no sign-in rules |

Over a WebSocket the mutation sets no cookie and leaves the sessions the browser
already has as they are; a complete sign-in returns its token. A client that has
to continue at `redirectUrl` must sign in over HTTP.

The pending session and the session that replaces it exist only in the cookie,
and `redirectUrl` is a path on the host of the SDK. A client that keeps the
returned token instead of cookies, such as a mobile app, has to put the cookie of
the response into a web view, open that page there and read the new cookie from
it; a system browser cannot receive the cookie. A separate frontend server must
pass `Set-Cookie` on to the browser. When it runs on another host than the SDK,
it also needs `HTTP_COOKIES_DOMAIN` to cover both hosts, or must serve the pages
of the SDK under its own host. Without this, users with a second
factor, a required second factor or a temporary password cannot sign in there.

Nothing has to be wired when the application uses the core component: the
resolver takes the rules (`*graph.SignIn`) from the composition container. An
application that

- replaces the core login controller must still put its access check into
  `ModuleOptions.LoginControllerOptions`, or pass its own rules with
  `controllers.WithResolverOptions(graph.WithSignIn(...))`;
- changes the limit in `CustomizePostMiddlewares` must set
  `PasswordAttemptLimit` for the mutation to follow;
- adds other middleware there, such as a captcha or an allow list, must know that
  it does not run for the mutation. Put a rule about the user into
  `LoginAccessCheck` and a rule about the request into `PasswordAttemptLimit`,
  which refuses an attempt by not calling the next handler;
- signs its users in from a frontend server presents one address for all of them,
  so they share 10 attempts per minute. Make that server a
  [trusted proxy](client-ip.md#trusted-proxies) that writes the client address to
  the configured header, or set a `PasswordAttemptLimit` with another key. For
  the mutation the limit cannot see the email or the password: the body of the
  request is already read;
- builds `graph.NewResolver` without the core component must pass
  `graph.WithSignIn`, otherwise the mutation refuses every sign-in.

`AuthService.Authenticate*`, `CookieAuthenticate*`, `AuthenticateGoogle*` and
`CreateSession` create a full session and apply none of these rules. Use
`AuthFlowService` in a custom sign-in endpoint, also after
`AuthenticateWithAudience`.

## Operation limits

| Option | Default | Effect |
| --- | --- | --- |
| `WithDepthLimit(n)` | 15 | rejects deeper selections (introspection subtrees not counted), code `DEPTH_LIMIT_EXCEEDED` |
| `WithComplexityLimit(n)` | 1000 | gqlgen complexity, code `COMPLEXITY_LIMIT_EXCEEDED` |
| `WithMaxBodyBytes(n)` | 1 MiB | JSON body cap, HTTP 413; multipart keeps `uploadsconfig` limits |
| `WithGETTransport()` | off | enables queries over GET |

Limits are checked while the operation context is created, before any resolver
runs; the response is HTTP 422. Zero or a negative value disables a limit.

`SameOriginValidator` still accepts requests without an `Origin` header (API
clients) but rejects them when `Sec-Fetch-Site` says the browser sent them
cross-site.

## Wiring in an application

```go
bootstrap.InstallCoreControllers(
	controllers.WithGraphQLHandlerOptions(
		graphql.WithObjectAuthorizer(graphql.ObjectAuthorizerFunc(ownsObject)),
		graphql.WithComplexityLimit(2000),
	),
)
```

The options apply to `/graphql/core/query` and to every per-schema endpoint and
run after the defaults, so they can replace the authorizer too.
