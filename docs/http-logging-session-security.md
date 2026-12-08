# HTTP logging and session storage security

`WithLogger` and `LogTransport` redact credentials before passing fields to
Logrus. Redaction is always active, including with zero-value options and with
body logging disabled. Requests and responses sent over the wire are unchanged.

Headers named Authorization, Proxy-Authorization, Cookie, Set-Cookie or X-Api-Key,
and headers containing token, secret, signature, password or key (case
insensitive), as well as Location and Referer, have their entire values replaced by `[REDACTED]`.

URLs redact query values named sig or code and names containing secret, token,
password, key, authorization or signature. URL user information is also redacted.
JSON (including nested objects and arrays) and URL-encoded form bodies redact
values whose keys contain secret, token, password, key, authorization or
signature. Malformed and unsupported bodies are replaced with `[REDACTED]`;
raw-body fallback is deliberately unavailable. Transport errors use a generic
log message because error strings can contain credential-bearing URLs; callers
still receive the original error.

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

## Session migration and rollout

Migration `changes-1796700000.sql` converts every existing `sessions.token` to
lowercase hex SHA-256 and adds a hash-shape constraint. Before hashing, it
preserves the restricted-token classification in `sessions.is_restricted`.
Restricted sessions remain non-renewable through raw credentials and references;
the update service checks persisted classification, independent of caller metadata. It uses PostgreSQL's
built-in `sha256(bytea)` (PostgreSQL 13+), with no extension requirement. Existing
cookies and Authorization headers remain valid: authentication hashes the
presented token before lookup. A stored hash, including a `sha256:` management
reference, cannot authenticate. No token prefixes are logged during sign-in.

Apply the SDK migration while old application instances are stopped, then start
all instances with this SDK version. Do not run old and new session repositories
against the migrated table together: old instances cannot authenticate hashed
rows and their plaintext inserts will fail the constraint. No external backfill,
credential rotation or client cookie change is needed. The downgrade migration
**deletes all sessions**, because the original tokens cannot be recovered; users
must sign in again after a downgrade. Database backups and historical logs from
before this upgrade can still contain old credentials and retain their existing
access and retention requirements.

Repository authentication methods (`GetByToken`, `GetByTokenAnyTenant`, and
`GetByTokenAndAudience`) accept client credentials and return the presented
credential on the resolved session, so cookie renewal and browser switching
continue to work. List methods instead return non-authenticating `sha256:<hash>`
references in `Session.Token()`. Use the new tenant-scoped `GetByReference` for
management lookups. Update, delete, and delete-other-session operations support
these references; never put a list reference into a client cookie. Custom
`session.Repository` implementations must implement `GetByReference` with tenant
isolation and must keep credential lookup separate from reference lookup.

Custom `session.Session` implementations must expose `IsRestricted()`; repository
mappers must preserve that classification independently of the token value.
