# HTTP logging and session storage security

`WithLogger` and `LogTransport` redact credentials before passing fields to
Logrus. Redaction is always active, including with zero-value options and with
body logging disabled. Redaction changes logged copies, preserving forwarded
request and response contents. `WithLogger` can reject requests during body
parsing as described below.

Headers named Authorization, Proxy-Authorization, Cookie, Set-Cookie or X-Api-Key,
and headers containing token, secret, signature, password or key (case
insensitive), as well as Location and Referer, have their entire values replaced by `[REDACTED]`.

URLs redact query values named sig or code and names containing secret, token,
password, key, authorization or signature. URL user information is also redacted.
JSON (including nested objects and arrays) and URL-encoded form bodies redact
values whose keys contain secret, token, password, key, authorization or
signature. XML and unsupported body formats are represented as `[REDACTED]`
when logged; raw-body fallback is deliberately unavailable.

With default options, `WithLogger` parses JSON, URL-encoded form, and XML request
bodies on POST, PUT, PATCH, and DELETE requests before invoking the handler.
Malformed bodies receive HTTP 400 without invoking the handler. The middleware
logs a generic parse-error message and omits the request body, rather than
logging it as `[REDACTED]`. Disabling request-body logging skips this parsing.
Response-body logging and `LogTransport` instead represent malformed bodies as
`[REDACTED]` without rejecting or changing the response or outgoing request.
Transport errors use a generic log message because error strings can contain
credential-bearing URLs; callers still receive the original error.

Consumers may add case-insensitive name fragments using `LoggerOptions.RedactHeaders`
and `LoggerOptions.RedactKeys`, or the corresponding fields on `LogTransport`.
`RedactKeys` extends body and URL redaction. These fields only add protections;
empty or nil lists retain all defaults. `TracedMiddleware` inherits keys from an
outer `WithLogger`; when tracing wraps the logger or runs alone, pass the same
options as `TracedMiddleware("name", opts)`. For example:

```go
opts := middleware.DefaultLoggerOptions()
opts.RedactHeaders = []string{"x-internal-credential"}
opts.RedactKeys = []string{"pin", "credential"}
```

## Session audiences and expiry

A session may be issued for an audience (`AuthenticateWithAudience`,
`session.WithAudience`), for example for a customer site that shares the user
table. Such a session opens nothing unless an endpoint names its audience:

| API | Accepts |
| --- | --- |
| `middleware.Authorize()`, `middleware.AuthorizeAnySession()`, `AuthService.Authorize` | sessions without an audience |
| `middleware.AuthorizeAudiences(a...)`, `middleware.AuthorizeAnySessionAudiences(a...)`, `AuthService.AuthorizeAudiences` | the same and the named audiences |
| `AuthService.AuthorizeWithAudience` | the named audience only |

Every SDK route uses the first row: pages, `/ws`, `/query`, BiChat and uploads.
The browser-session cookie never holds a session with an audience, so the named
ones are accepted only from the `Authorization` header. Local agent sign-in and
restricted browser sessions keep their own rules.

`AuthenticateWithAudience` only checks the password. To apply the
[rules of the web login](graphql-security.md#signing-in-with-the-authenticate-mutation)
except the attempt limit, pass its user and session to
`AuthFlowService.FinalizeAuthentication` with `AccessCheck` and `WithoutCookie`,
before the token leaves the server:

- a required second factor makes it a pending session of the same audience;
- after an error, end the session with `AuthService.Logout`.

The attempt limit is up to the endpoint. A user with a temporary password gets
`ErrOnboardingRequired` and finishes onboarding through the SDK login first.

All of them refuse a session after `expires_at`, whatever its status. A
WebSocket is checked at the upgrade; a request with a refused session continues
as an anonymous one and the route decides.

An application that used sessions with an audience behind these APIs has to
name the audience:

- On its own routes, replace `Authorize()` with
  `AuthorizeAudiences("customer-site")`, and `AuthorizeAnySession()` with
  `AuthorizeAnySessionAudiences("customer-site")`.
- Code that calls `AuthService.Authorize` and then checks the audience itself
  now gets `ErrAudienceMismatch`. Call `AuthorizeWithAudience` when only that
  audience is allowed, or `AuthorizeAudiences` when staff sessions are too.
- For a route the SDK mounts, install `AuthorizeAudiences("customer-site")` in an
  outer middleware limited to that path: the session it attaches stays in the
  request context. Do not use `AuthorizeAnySessionAudiences` there. It also
  attaches a session that still waits for the second factor or onboarding, and
  the route's own `Authorize()` does not take away what an outer middleware
  attached, so the route would treat the unfinished sign-in as a signed-in user.
- The sign-in steps of the SDK serve only sessions without an audience: with
  another one in the header `/login/2fa/*` answers 401 and `/onboarding`
  redirects to `/login`. Confirm the second factor of such a session on a route of
  the application, behind `AuthorizeAnySessionAudiences`.

## Session migration and rollout

Migration `changes-1796700000.sql` converts every existing `sessions.token` to
lowercase hex SHA-256 and adds a hash-shape constraint. Before hashing, it
preserves the restricted-token classification in `sessions.is_restricted`.
The migration uses PostgreSQL's built-in `sha256(bytea)` (PostgreSQL 13+), with no
extension requirement. Existing cookies and Authorization headers remain valid: authentication hashes the
presented token before lookup. A stored hash or management reference is not an
alternative credential for the session it identifies; authentication never falls
back to reference lookup. No token prefixes are logged during sign-in.

Apply the SDK migration while old application instances are stopped, then start
all instances with this SDK version. Do not run old and new session repositories
against the migrated table together: old instances cannot authenticate hashed
rows and their plaintext inserts will fail the constraint. No external backfill,
credential rotation or client cookie change is needed. The downgrade migration
**deletes all sessions**, because the original tokens cannot be recovered; users
must sign in again after a downgrade. Database backups and historical logs from
before this upgrade can still contain old credentials and retain their existing
access and retention requirements.

### Upgrading hosts that used the legacy dual-read

v0.71 through v0.73 could serve unhashed rows of v0.68.1 and earlier during a
rolling upgrade (`HTTP_SESSION_LEGACYTOKENS`). That path is removed. A host that
withheld `changes-1796700000.sql` must finish its contract step on one of those
releases, as described in that release's copy of this document, before upgrading:
`sessions_token_hash_check` must exist and `changes-1796700000.sql` must be
recorded as applied. The variable has no effect afterwards and can be deleted.

`iota-uz/erp` (v0.72.1) must hash its stored tokens and complete the contract
step on v0.73 before it upgrades to the release that removes the dual-read.

Repository authentication methods (`GetByToken`, `GetByTokenAnyTenant`, and
`GetByTokenAndAudience`) always hash the entire client credential, including
credentials starting with `sha256:`. The resolved session retains that credential
for cookies and browser switching. `StoredToken` and `TokenReference` always take
credentials; `ReferenceHash` only validates and decodes management references.

Every session exposes its canonical `Reference()` and whether it has a client
credential through `HasCredential()`. List and management reads explicitly return
management-only sessions (`WithReference`), retaining their reference in `Token()`
for compatibility. Never use that value as a cookie. Representation is not inferred
from the string prefix.

Use credential operations `Update`, `Delete`, `TerminateSession`, and
`TerminateUserSession` for client credentials. Use tenant-scoped `GetByReference`,
`UpdateByReference`, `DeleteByReference`, and `TerminateUserSessionByReference` for
management identifiers. The two operation families never fall back to each other.
`DeleteAllExceptToken` always takes a client credential.

`SessionService.Update` and `SessionService.UpdateByReference` enforce the stored
restricted-session classification independently of caller-supplied metadata.
The repository methods `session.Repository.Update` and
`session.Repository.UpdateByReference` perform persistence without this policy
check; direct repository calls can extend restricted sessions. Use the service
methods whenever the restricted-session update restriction must apply.

Custom `session.Repository` implementations must implement the reference operations
with tenant isolation. Custom `session.Session` implementations must expose
`IsRestricted()`, `Reference()`, and `HasCredential()` and preserve their meaning
independently of the text of the token.
