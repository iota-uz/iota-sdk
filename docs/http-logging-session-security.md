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

With `HTTP_SESSION_LEGACYTOKENS=true` (`session.Config.LegacyTokens`, wired into
`persistence.WithLegacyTokens`), the SQL session repository also serves legacy
rows that still hold the raw credential. A host can then run old and new
instances side by side, and roll back, without signing out sessions created
before the upgrade. The setting is off by default and is meant only for that
window: with it off, the repository sends PostgreSQL nothing but hashes.

**Who can use it.** The path needs the table to accept both formats, which
`changes-1796700000.sql` does not: it rewrites tokens in place and adds
`sessions_token_hash_check`, after which old instances can neither find sessions
nor insert new ones. Use this path only if both of these hold:

- The host decides which migrations run. It must keep `changes-1796700000.sql`
  from running until the contract step below.
- The SDK migration runner accepts the host's recorded history. The runner refuses
  to start when `gorp_migrations` holds an id that is missing from its migration
  source, for example after migrations were squashed. A host whose history the
  runner refuses must restore into a fresh database instead, and cannot upgrade in
  place this way.

Enable the setting only where the database connection cannot be observed: on a
local or private network, or through an encrypted tunnel. The SDK's own
connection string sets `sslmode=disable`, and with the setting on, every
credential lookup carries the raw credential.

Hosts that issued their own raw credentials shaped like `^[0-9a-f]{64}$` or
starting with `sha256:` cannot use this path either. Such legacy rows are never
matched, because a credential of that shape is only ever looked up by hash.
Credentials issued by the SDK are base64url and never have those shapes. All
these hosts use the stopped-fleet migration above, which hashes every token
before any new instance starts.

**Steps:**

1. **Before you enable the setting**, stop PostgreSQL from logging parameter
   values for the application's role. A superuser runs:

   ```sql
   ALTER ROLE app_role SET log_parameter_max_length = 0;
   ALTER ROLE app_role SET log_parameter_max_length_on_error = 0;
   ```

   Role settings apply when a connection logs in, so connections opened earlier
   keep logging. Restart the instances and reset server connections held by a
   pooler such as PgBouncer before any instance runs with
   `HTTP_SESSION_LEGACYTOKENS=true`.
2. **Expand**, before the first new instance starts:

   ```sql
   ALTER TABLE sessions ADD COLUMN IF NOT EXISTS is_restricted boolean NOT NULL DEFAULT false;
   ```

   Then deploy the new version with `HTTP_SESSION_LEGACYTOKENS=true`. Old
   instances keep reading and writing raw tokens; new instances write hashed
   tokens and read both.
3. **Contract**, once no old instance can start again. Keep the setting on while
   this runs, and run it as one transaction. It drops raw rows whose hash is
   already stored, hashes the rest while keeping the `restricted.` classification,
   adds the constraint, and records the SDK migration it replaces. The token is
   the table's primary key across tenants, so a raw row whose hash any tenant
   already stores cannot be hashed and is dropped; its user signs in again.

   ```sql
   BEGIN;
   DELETE FROM sessions legacy
   WHERE legacy.token !~ '^[0-9a-f]{64}$'
     AND EXISTS (SELECT 1 FROM sessions hashed
                 WHERE hashed.token = encode(sha256(convert_to(legacy.token, 'UTF8')), 'hex'));
   UPDATE sessions
   SET is_restricted = is_restricted OR token LIKE 'restricted.%',
       token = encode(sha256(convert_to(token, 'UTF8')), 'hex')
   WHERE token !~ '^[0-9a-f]{64}$';
   ALTER TABLE sessions ADD CONSTRAINT sessions_token_hash_check CHECK (token ~ '^[0-9a-f]{64}$');
   INSERT INTO gorp_migrations (id, applied_at) VALUES ('changes-1796700000.sql', now())
   ON CONFLICT (id) DO NOTHING;
   COMMIT;
   ```

   If the host withheld `changes-1796700000.sql` from the migration directory,
   restore the file before anything runs the migration runner again. The runner
   refuses a database whose recorded ids its directory lacks.
4. **Turn the setting off**: deploy with `HTTP_SESSION_LEGACYTOKENS=false`, or
   remove the variable. Only then revert the role settings from step 1.

**While the setting is on:**

- `GetByToken`, `GetByTokenAnyTenant`, `GetByTokenAndAudience`, `Update`,
  `Delete`, `DeleteAllExceptToken` and `FindParams.Token` match a credential's
  hashed row or its legacy raw row.
- A legacy row is hashed before it is exposed, so its `Reference()` is `sha256:`
  plus the hash of the credential, the same as for a hashed row. A legacy
  `restricted.` token is restricted even when old instances left
  `is_restricted` false.
- `GetByReference`, `UpdateByReference` and `DeleteByReference` also match legacy
  rows by hashing them in SQL, so administrators can view and revoke them in
  `/settings/sessions`. The update and delete each match the reference in a
  single statement, so they still reach a session whose token the contract step
  rewrites at the same moment. A reference read first tries the primary key;
  updates and deletes by reference scan the tenant's sessions.
- If a tenant holds both a hashed and a raw row for one credential, they count as
  one session:
  - lists and counts (`GetPaginated`, `CountFound`, `Count`, `GetByUserID`,
    `GetAll`) show the hashed row only, and `DeleteAllExceptToken` reports
    revoked sessions rather than rows;
  - credential and reference reads return the hashed row;
  - updates and revocations, by credential or by reference, change both rows.
    A reference operation leaves the legacy row alone when it belongs to another
    user than the hashed row, so authorization for one user never reaches another
    user's session.

  The expand step never creates such pairs; do not add hashed shadow copies of
  legacy rows yourself.
- A credential shaped like a stored hash, starting with `sha256:`, or not valid
  as PostgreSQL text is matched by hash only. A leaked hash or reference
  therefore still does not authenticate.
- Old instances cannot read sessions that new instances create. A user routed to
  an old instance, or a user after a rollback, signs in again for those.
- Matching legacy rows sends the raw credential to PostgreSQL as a query
  parameter, as releases before hashed storage did; see step 1 and the transport
  requirement above.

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
