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

### Rolling upgrades from v0.68.1 and earlier

The SQL session repository also reads legacy rows that still hold the raw
credential, so a host can upgrade with overlapping old and new instances, and roll
back, without signing out the sessions created before the upgrade. This works
only while the table accepts both formats. `changes-1796700000.sql` does not: it
rewrites tokens in place and adds `sessions_token_hash_check`, after which old
instances can neither find sessions nor insert new ones. A host on this path keeps
that migration from running during the overlap and replaces it with two steps of
its own, which together leave the schema `changes-1796700000.sql` produces:

1. **Expand**, before the first new instance starts. Old instances keep reading
   and writing raw tokens; new instances write hashed tokens.

   ```sql
   ALTER TABLE sessions ADD COLUMN IF NOT EXISTS is_restricted boolean NOT NULL DEFAULT false;
   ```

2. **Contract**, once no old instance can start again. It drops raw rows whose
   hash is already stored, hashes the rest, keeping the `restricted.`
   classification, and adds the constraint.

   ```sql
   DELETE FROM sessions legacy
   WHERE legacy.token !~ '^[0-9a-f]{64}$'
     AND EXISTS (SELECT 1 FROM sessions hashed
                 WHERE hashed.token = encode(sha256(convert_to(legacy.token, 'UTF8')), 'hex'));
   UPDATE sessions
   SET is_restricted = is_restricted OR token LIKE 'restricted.%',
       token = encode(sha256(convert_to(token, 'UTF8')), 'hex')
   WHERE token !~ '^[0-9a-f]{64}$';
   ALTER TABLE sessions ADD CONSTRAINT sessions_token_hash_check CHECK (token ~ '^[0-9a-f]{64}$');
   ```

Between the two steps:

- `GetByToken`, `GetByTokenAnyTenant`, `GetByTokenAndAudience`, `Update`,
  `Delete`, `DeleteAllExceptToken` and `FindParams.Token` match a credential's
  hashed row or its legacy raw row. Each session has one row, so lists and counts
  hold it once. Do not add hashed shadow copies of legacy rows: unfiltered lists
  (`GetPaginated`, `CountFound`, `GetByUserID`) would show both. If a tenant holds
  both rows of a credential anyway, credential lookups read the hashed row, and
  `Update` and `Delete` act on both, so a revoked session stays revoked on old
  instances.
- A credential shaped like a stored hash (`^[0-9a-f]{64}$`) or starting with
  `sha256:` never matches a legacy row, so a leaked hash or reference still does
  not authenticate. A host that issued 64-hex credentials itself cannot use this
  path: such legacy rows are neither found nor told apart from hashes. SDK-issued
  credentials are base64url and never have that shape.
- List and management reads hash a legacy token before exposing it, so its
  `Reference()` is `sha256:` plus the hash of the credential, the same as for a
  hashed row. A legacy `restricted.` token is restricted even when old instances
  left `is_restricted` false.
- `GetByReference`, `UpdateByReference` and `DeleteByReference` look a reference up
  through the primary key and, on a miss, among the tenant's unhashed rows, so
  administrators can view and revoke legacy sessions in `/settings/sessions`.
- Old instances cannot read sessions that new instances create, so a user routed
  to an old instance, or a user after a rollback, signs in again for those.
- Legacy matching sends the raw credential to PostgreSQL as a query parameter,
  as releases before hashed storage did. Settings that log parameters of slow
  statements (`log_min_duration_statement` with `log_parameter_max_length` not
  `0`) can write it to the database log.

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
