# Back-office notifications

Core provides persistent notifications, the navbar bell with the latest ten
messages, cursor-paginated history at `/notifications`, and administrator controls
for channels and the delivery queue at `/settings/notifications/channels`. Which
events notify whom is configured by notification graphs in **Automations →
Notifications** (`/automations/notifications`, see
[Notification graphs](#notification-graphs)); `/settings/notifications` redirects
there. This completes the notification feature following
#216. PostgreSQL is authoritative; WebSocket events refresh the badge, dropdown,
and open history and show the SDK toast matching the notification level.
Reconnect and reload rebuild the UI from persistence.

## Rollout

1. Apply SDK migrations before deploying using the target database configuration:
   `go run cmd/command/main.go migrate up`. The notification migrations create
   inboxes, rules, their level/audit fields, and durable dispatch jobs.
2. Grant `NotificationRules.Read` and `NotificationRules.Manage` to pilot
   administrators through the application's permission provisioning. Custom
   permission schemas must include these permissions. Read-only administrators
   may inspect rules and queue status; only managers may save rules or retry jobs.
3. For multiple replicas configure the same `REDIS_URL` on every instance.
   Without it realtime supports one instance. A configured Redis that cannot
   connect or subscribe prevents startup; see [realtime fanout](notifications-realtime.md).
4. In **Automations → Notifications** press **Send test** on an event: it sends
   the test notice to the people the event's graphs (or, for an event without a
   native event, its rule) name, and reports how many it reached. Delivery is asynchronous; the queue shows processed/delivered counts and
   scheduled retries. Verify the recipient's badge, toast, dropdown and history
   in another tab or replica, then mark messages read.
5. **Configure** **User created** for recipients with `User.Read`, including
   supported event participants if desired. Create a user normally and verify its
   localized notification and internal link. Disable the graph and verify new
   events stop.

Rules union explicit users, direct group members, effective roles (including
roles inherited through groups), and the semantic participants registered by the
event. Missing references stay visible until removed. Only active, unblocked,
ordinary users in the current tenant receive messages. Event permissions and
optional object guards are checked at delivery. Settings validate tenant-owned
references and reject unsupported semantic keys.

## Application event contract

Register definitions through `core.ModuleOptions.NotificationEvents`. Definitions
have stable versioned keys, localized module metadata, default levels, documented
payload fields, and supported semantic recipient resolvers. Optional extensions
include safe default semantic recipients, payload validation, an internal action
URL builder, a renderer and an object-level recipient guard. Duplicate definitions
fail composition; unknown events, version mismatches, missing required fields and
invalid payloads fail publication. Applications own object-specific permissions
and payload policy.

Resolve `*services.NotificationDispatchService` and call `Enqueue(ctx, event)`
with database pool and matching tenant in context. The envelope contains `Key`,
`Version`, stable `ID`, `TenantID`, optional `ActorUserID`, `OccurredAt`, `Subject`,
`DedupeKey` and validated `Data`. For compatibility, omitted version/time are
normalized to the registered version/current UTC time. Enqueue can share a
business transaction: commit exposes the job to workers and rollback removes it.
A stable event identity deduplicates jobs and per-recipient inbox rows; when
present, `DedupeKey` takes precedence over `ID` within the event key and tenant.

The synchronous `NotificationRoutingService.Publish` remains available for small
trusted producers and accepts an injected `NotificationDelivery` implementation.
Use the durable dispatch service for large audiences. The trusted
`NotificationService.Deliver` supports explicit recipients. When using a
caller-owned transaction with direct delivery, call `NotifyCommitted` only after
commit; the dispatch worker handles this automatically. Recipient-facing APIs
always derive the recipient from authenticated context.

## Durable dispatch and failure semantics

Enqueue freezes the event payload, saved rule and expanded recipient IDs. Later
membership/rule changes affect new events. Workers recheck current eligibility
and authorization, then render in each recipient's current language; persisted
text does not change afterward. Explicitly disabled rules suppress new jobs;
events with safe default participants may run before an administrator configures
them. An explicitly saved rule takes precedence over defaults.

Core starts a worker on API/worker compositions unless
`core.ModuleOptions.DisableNotificationWorker` is set. Each tick processes one
batch of up to 100 candidates per active tenant. Replicas claim jobs with
`FOR UPDATE SKIP LOCKED`. Notification writes and the checkpoint commit in one
transaction, so a crash resumes at the last committed checkpoint. A failed batch
rolls back, records a generic diagnostic, and retries with exponential backoff
capped at five minutes. Managers can request an immediate retry in settings.
Completed jobs and inboxes have no automatic retention policy.

Realtime publication happens after commit. Redis failures are logged and leave
persisted notifications intact; Pub/Sub has no replay. The UI recovers on
reconnect or reload. Existing broad realtime handlers also check tenant and read
permissions before sending authenticated fragments.

Notifications of business events are delivered from the transactional outbox.
`core.user.created.v1` is published in the transaction that creates the user;
the outbox consumer `notifications` (`services.NewNotificationOutboxBridge`)
enqueues the notification in the transaction of the event's delivery, with the
delivery receipt. A rolled back creation leaves neither the user nor the
notification, a crash right after the commit only delays it, and a redelivery
of the same outbox row (the notification ID is the outbox row ID) queues no
second notice. The initiator of the event is historical attribution: an
initiator deleted before the delivery is left out of the `actor` recipient and
the rule's other recipients are still notified.

The outbox dispatcher belongs to the component that declares it serves the
outbox (`events.DispatcherOwner`): `pkg/extruntime/wiring`, or the extension
runtime composed directly, with its own settings. A composition without either
(`modules.Components()` alone) gets core's private fallback dispatcher, started
with the API or worker capability unless `DisableNotificationWorker` or
`DisableOutboxDispatcher` is set; a process always runs one dispatcher.

Upgrading from the eventbus handler: the bridge enqueues user-created
notifications under the handler's identity `user-created:<user ID>`
(`notifications.WithDedupeKey`), so a retained outbox row the handler already
notified is a no-op, a creation it missed is notified, and a replica still
running the handler during a rolling upgrade adds nothing, whichever enqueues
first. Jobs the handler queued (Data without payload) still deliver when
processed (`notifications.WithLegacyEvents`); a new Data-only submission is
refused.

Monitor failed and dead `notifications` receipts in `extruntime.subscription_receipts`,
`notification delivery batch failed; durable retry scheduled`, and realtime
publication/subscription logs. Settings show a single delivery status line:
everything is being delivered, or how many jobs are retrying with a retry action
for managers. Event payloads are not displayed in diagnostics.

## Delivery channels

Rules select channels (`Rule.Channels`: `in_app`, `email`, `sms`, `push` and every
channel a component registers, such as `telegram`); an empty selection keeps the
previous in-app-only behaviour. The settings page shows the
picker once an adapter is installed. Install providers in the application:

```go
core.NewComponent(&core.ModuleOptions{
    NotificationChannels:        []notifications.ChannelAdapter{emailAdapter, smsAdapter, pushAdapter},
    NotificationAddressResolver: addresses, // email, phone or device token per user
})
```

The SDK ships the contract and one optional provider, [Web Push](#web-push) for
browsers. Applications wire their own email, SMS and native push senders
and decide where addresses and device tokens live. `ChannelAdapter.Send` must
not assume a transaction and should wrap `notifications.ErrPermanent` for errors
that cannot succeed on retry; `AddressResolver` returns `notifications.ErrNoAddress`
when a recipient is unreachable.

Each notice, recipient, channel and target is one row in
`core.notification_deliveries` (see [Recipients, targets and attempts](#recipients-targets-and-attempts)).
In-app delivery records `sent` next to its inbox row and links to it;
read/unread stays on the inbox row. Delivery rows for external channels are
written as intents in the same worker transaction as the in-app write and
checkpoint. Workers then resolve targets, render and call providers with no
transaction open. Failed attempts back off exponentially up to five attempts per
retry budget, then become `failed`. Provider error text and credentials are never
stored: only a short error code. `NotificationChannelService.Retry` reopens one
`failed`, `ambiguous` or `no_address` row without touching other rows. Delivery
is at-least-once: a crash between a provider accepting a message and its outcome
being stored repeats that one message after the two-minute lease expires, and the
interrupted attempt is recorded as `ambiguous`.

A producer that names recipients itself calls
`NotificationDispatchService.EnqueueExplicit` (or `EnqueueAddressed` for the
recipient count, or `EnqueueAddressedTx` with its own `pgx.Tx`). It uses the same
durable queue and per-recipient eligibility checks but ignores the administrator's
rule for the event, so a disabled rule does not suppress it and settings cannot
change its audience or channels. Other deliveries of the same event are unaffected when
one recipient or channel fails. Addressed jobs use their own identity namespace
(`addressed:<id>`), so a rule-based job for the same event ID does not absorb them.
External deliveries run in their own worker loop, so slow providers never delay
in-app dispatch. Eligibility is checked when content is rendered; a recipient who
loses access afterwards can still receive the already rendered message until it
is sent.

### Channel registry

The set of channels is open. `notifications.ChannelRegistry` holds the built-in
channels and every channel a component contributes with
`notifications.ContributeChannel(builder, spec, adapter)` (or
`ContributeChannels` for an adapter built from the container); a channel
registered twice fails the start. `ChannelSpec` names the channel (a name matching
`^[a-z][a-z0-9_]{1,31}$`, which is also the database CHECK), its labels per
language, its order in pickers, where the user's address comes from
(`AddressSource`: email, phone, push devices, a linked account, none), whether it
is opt-in, the connector kind whose connection it sends through, and what the
delivery's title and body columns keep. `Channel.Valid` is a format check; the
application refuses an unregistered channel before anything is written.

A connector-backed channel (`ConnectorKind` set) has one adapter per application.
On every send the adapter picks the tenant's connection: the one chosen on
`/settings/notifications/channels` (`core.notification_channel_connections`: a connection
UUID or `platform:<kind>`), else the platform credential enabled for the tenant.
A tenant with neither does not see the channel in rules, in the notify node or
in the profile, and a delivery queued before is `skipped` with
`channel_not_configured`. Changing the connection of a linked channel removes the
users' links: an address of one bot means nothing to another.

An opt-in channel (`ChannelSpec.OptIn`) is off for a person until they turn it on.
In `core.notification_channel_preferences` a row of an ordinary channel means
"off" and a row of an opt-in channel means "on";
`PreferenceRepository.Disabled` returns the effective off channels either way.

### Telegram

`modules/core/notifications/telegramchannel` is the Telegram channel
(`Address = linked`, `ConnectorKind = telegram_bot`). A person links their chat
in the profile («Notifications» → «Connect Telegram»): the application issues a
one-use token (15 minutes, bound to the tenant, the person and the connection;
only its SHA-256 is stored) and opens `https://t.me/<bot>?start=u_<token>`. The
bot's `/start u_<token>` reaches `telegramchannel.NewTelegramStartHandler`, which
completes the link only in a private chat and only through the connection the
token names; a used, expired or foreign token is answered «The link has expired»
in the person's language and changes nothing. A chat linked by another person of
the tenant moves to the new one. Messages are a bold title, the body and an
«Open» button with the notice's link, in HTML parse mode, cut to 4096
characters. A 429 is retried after `retry_after`, a 5xx or a connection never
made is retried, a timeout after the request is `ambiguous`, and a blocked bot
or a missing chat fails the delivery for good and ends the link (the profile
says the bot is blocked).

The automations module contributes the channel and registers the start handler
whenever the Telegram connector is in its directory: the SDK's own connector,
which the module registers by default (the platform bot is `APP_TELEGRAMBOTTOKEN`),
or an application's connector of the same kind. `automations.WithoutTelegram()`
leaves out both the connector and the channel.

### Personal channel choices

Under **Channels per person** (`/settings/notifications/users`) a manager turns a
channel on or off for one person. A channel switched off is skipped for that
person in every event, rule-based or addressed; their other channels and other
recipients are unaffected, and a person with every channel off gets nothing.
Choices are stored in `core.notification_channel_preferences` (tenant-scoped; see
opt-in channels above), so people without a row keep every ordinary channel the
rule selects, and a choice for a channel the tenant cannot use now is kept. The
list shows the state of each person's linked accounts in words. People switch
their own channels, link Telegram and send themselves a test notification in the
profile (`/account/notifications`, the «Notifications» section of `/account`). The page needs
`NotificationRules.Read`; saving needs `NotificationRules.Manage`.

## Validation

```sh
go vet ./...
go test ./modules/core/domain/aggregates/notification ./modules/core/notifications
go test ./modules/core/infrastructure/persistence ./modules/core/services \
  ./modules/core/presentation/controllers ./modules/core \
  -run 'TestNotification|TestComponent' -count=1
go test -race ./pkg/realtime/... ./pkg/application ./pkg/bootstrap ./pkg/ws
```

Browser acceptance is `e2e/tests/core/notifications.spec.ts`. Run against an
isolated seeded SDK server using `BASE_URL`; set `SECONDARY_BASE_URL` to another
SDK replica with the same PostgreSQL and Redis to check cross-instance delivery.
It covers saved settings, overlapping/group/role audiences, severity toast,
realtime dropdown/history, read persistence, membership removal and disabling.

Telegram, administrator-authored expressions/templates,
quiet hours, per-user preferences, retention jobs and durable domain-event replay
remain outside these notification tasks.

## Event-backed definitions

A business event is declared once, as a `native.Event` with its key, localized
`Label` and `Descriptions`, subject, `ReadPermission` and `Sensitive` payload
fields. The notification definition is its projection for delivery, built with
`notifications.FromEvent`:

```go
notifications.FromEvent(services.UserCreatedEvent,
    notifications.WithModule("core"),
    notifications.WithRequiredPermission(permissions.UserRead),
    notifications.WithLevel(notification.LevelSuccess),
    notifications.WithData(userCreatedData), // payload → Data for renderers and rules
    notifications.WithRecipients(actor, createdUser),
    notifications.WithRender(render),
)
```

The event supplies `Key` (a different `Key` is a registration error), `Name`,
`Description` (overridable with `WithName` / `WithDescription`), the payload
fields and the check of `Event.Payload` against the event contract. Without
`WithData` the payload is projected flat into `Data`: top-level camelCase keys
become snake_case, values strings, nested values JSON. `WithDefaultRecipients`
names the semantic recipients used while the tenant has no rule for the event;
any saved rule, disabled included, replaces that default. Event-backed
definitions are delivered by the outbox bridge; explicit notices (`tx.notify`,
audience sends) stay a separate kind.

## Runtime definition sources

Definitions that do not come from native composition (for example a TypeScript
extension activated from an immutable snapshot) implement
`notifications.DefinitionSource` and are added with `Catalog.RegisterSource`.

- Every definition carries `Source` (the source name) and a non-empty
  `SnapshotRef`. Registration is atomic: one invalid or duplicate definition
  rejects the whole source.
- Keys stay versioned (`...v1`) and stay reserved after deactivation: a changed
  meaning (module, default level, payload fields, recipient keys) is published as
  a new version (`...v2`), never as a silent overwrite, and another source can
  never take the key. The same source may register a new snapshot of an
  unchanged meaning — a new package version with new templates, or the
  re-activation of a known version.
- Events produced from a runtime definition set `Event.SnapshotRef`. It is part
  of the queued dispatch job's event JSON, so no schema change is needed, and
  `Catalog.For(event)` resolves exactly that snapshot.
- `Catalog.Deactivate(source)` removes the source's definitions from the active
  catalog and the settings list. Pending deliveries keep rendering through their
  snapshot. The catalog is in memory: after a restart the source re-supplies
  the snapshots that still have pending deliveries.
- Definitions are metadata plus simple localized templates; recipients are
  resolved by Go from descriptors. Computing text, payload or explicit recipients
  stays in the author's code before enqueue.

## Recipients, targets and attempts

A notice has four separate identities that the delivery model never mixes:

| Identity | What it is | Where it lives |
|---|---|---|
| Notice | event key/version, snapshot ref, event ID, producer, mode `rule` or `explicit` | `core.notification_notices` |
| Subject | the business object the notice is about (`Event.Subject`, entity + key) | on the notice |
| Recipient | `user`, `record` (entity + key) or `address` (channel → address) | `recipient_*` columns of a delivery |
| Target | the concrete email, phone or push device the recipient is reached on | `target_address`, `target_device_id` |

A customer without an ERP account is a normal recipient: no user row is created
for a contact. In-app delivery exists only for `user` recipients; for `record`
and `address` recipients the in-app channel is ignored, and a send that has such
recipients must select at least one external channel.

### Explicit send

```go
receipt, err := dispatch.EnqueueAddressedTx(ctx, tx, services.AddressedRequest{
    Event: notifications.Event{
        Key: "acme.insurance.renewal.v1", TenantID: tenant,
        SnapshotRef: "pkg-1.4.0",                     // pins the definition and templates
        Subject:     notifications.SubjectReference{Type: "acme.policy", ID: "P-1"},
        Payload:     json.RawMessage(`{"due":"2026-12-01"}`),
    },
    Recipients: []notifications.Addressee{
        notifications.UserAddressee(userID),
        notifications.RecordAddressee("acme.customer", "c-1"),
        notifications.AddressAddressee(map[notifications.Channel]string{notifications.ChannelSMS: "+998901234567"}),
    },
    Channels: []notifications.Channel{notifications.ChannelSMS, notifications.ChannelEmail},
    Producer: notifications.Producer{InstanceID: wf, Occurrence: "remind#2"},
})
```

The notice, its recipients and the dispatch job are written in `tx`, so commit
exposes them to workers and rollback removes them. The context must carry the
tenant. Unknown notices, invalid recipients, a record entity without a registered
`ContactResolver` and unavailable channels fail here, before commit. When the event
has no `DedupeKey`, one is derived from the producer (`InstanceID#Occurrence`, else
`InvocationID`, else `EventID`) plus the subject, recipients, channels and payload,
so a replayed producer step returns the same `NoticeID` while a different intent from
the same producer is its own notice. Rule-mode events (`Enqueue`) keep the
USER/GROUP/ROLE/EVENT_RECIPIENT semantics and are never retargeted by, nor
retarget, an explicit send.

### Audience send

External senders (a graph notify node, a workflow, a module) depend on
`notifications.AudienceSender`, which the core module provides from
`NotificationDispatchService`. One call sends to users, groups, roles, event
participants, records and addresses; `EnqueueAddressedTx` is the special case of an
audience of users, records and addresses.

```go
receipt, err := sender.SendTx(ctx, tx, notifications.AudienceRequest{
    Event: notifications.Event{Key: "acme.policy.reminder.v1", TenantID: tenant,
        Subject: notifications.SubjectReference{Type: "acme.policy", ID: "P-1"}},
    Audience: notifications.Audience{
        Groups:       []uuid.UUID{underwriters},
        Roles:        []uint{managerRole},
        Participants: []string{"created_user"}, // RecipientDefinition keys of Source
        Records:      []notifications.ObjectRef{{Entity: "acme.customer", Key: "c-1"}},
    },
    Source:   &policyCreated, // the domain event whose definition resolves Participants
    Channels: []notifications.Channel{notifications.ChannelInApp, notifications.ChannelEmail},
    Producer: notifications.Producer{InstanceID: run, Occurrence: "notify#1"},
})
```

The audience is expanded by `notifications.AudienceResolver`, the same resolver that
expands an event rule's groups, roles and event recipients. Groups and roles are
resolved only in the context's tenant, and their membership is fixed at the call.
Blocked or inactive users, `RequiredPermission`, `RecipientGuard` and
`SubjectAccess` are still checked per user by the dispatch worker, so a user who
loses access before delivery gets a `skipped` delivery with `subject_access_denied`.
The limit of `MaxExplicitRecipients` (5000) counts unique recipients after
resolution, and a larger audience rejects the whole send. `Resolve` runs the same
resolution without writing and lists dropped members in `Skipped` (`not_found` for a
missing or foreign user, group or role, `inactive` for a blocked or inactive user,
`no_contact_resolver`, `unknown_participant`; `Kind` is `user`, `group`, `role`,
`participant` or `record`); the receipt of `SendTx` carries the same list (`AudienceReceipt.Skipped`).
With `AudienceRequest.CheckContacts` a record is kept only when its resolver finds an address on one of the
request's channels; the others are skipped with `no_address`. A `TxSafeContactResolver` is asked in the context of
the call (inside `SendTx` that is the caller's transaction); a `ContactChecker` through `CheckContact`, which
writes nothing and may take its own connection (bounded by a deadline); any other resolver, or one that answers
`ErrContactUnverifiable`, keeps its record unchecked for the worker. Participant callbacks may name anyone, so their users
are filtered to the tenant like named users. A `Source` must be registered and
belong to the context's tenant even without participants. `SendTx` drops `not_found` and
`inactive` members and returns `Invalid` for the other two, for participants without
`Source`, for a `Source` of another tenant, for an unknown notice, for a malformed
recipient and for records or addresses without an external channel. It returns
`FailedPrecondition` when the platform is not configured or a channel has no
adapter. With a producer and no `DedupeKey`, the key is derived from the requested
audience (not its members), so a replay returns the first `NoticeID` and job even
after membership changed: the stored job is looked up before the audience is
resolved again, so a group that emptied or grew past the limit, or a participant
that no longer resolves, does not change the receipt. The lookup uses the optional
`notifications.DispatchFinder` extension of `DispatchRepository`, which the core
repository implements. `SendTx` returns `FailedPrecondition` on a repository
without it; `EnqueueExplicit` and `EnqueueAddressedTx` keep working there and
deduplicate through `Enqueue`. Identities starting with `addressed:` belong to
explicit and audience sends: new rule-mode events with such a `DedupeKey` are
rejected as `Invalid` (rule jobs accepted earlier are still delivered), and a send
whose identity is held by an older rule job returns `Conflict` instead of that
job's receipt. The send neither reads nor changes the administrator's
rules and is deduplicated apart from rule-mode jobs.

### What happens after commit

1. The dispatch worker writes, per recipient and channel, an `unresolved` intent
   row. For users it also applies eligibility, the personal channel opt-outs and
   `SubjectAccess` (a denial is a `skipped` row with code `subject_access_denied`
   per channel, with no inbox row), and writes the inbox row and its `sent`
   in-app delivery.
2. The channel worker claims intents in a short transaction, then with no
   transaction open expands each into targets:
   - `user`: email/SMS through `AddressResolver`; push through the device
     registry (`core.notification_push_devices`, one delivery per active device),
     falling back to a legacy single token from `AddressResolver` when the user has
     no registered device;
   - `record`: the contact returned by the `ContactResolver` registered for the
     entity, filtered by channel; its language is used for content;
   - `address`: the address itself.
3. Record and address targets pass `DeliveryPolicy` (default allow; deny → `skipped`
   with `policy_denied[:reason]`). The SDK defines no consent schema: the owning
   domain package implements the interface. The platform policy is a
   `*notifications.DeliveryPolicies` composition, see
   [Delivery policy composition](#delivery-policy-composition).
4. The content is rendered once per intent by `ContentRenderers` using the pinned
   `(event key, snapshot ref)`: a renderer registered with `ContentRenderers.Register`
   (the plug-in point for runtime/TypeScript templates), else the catalog definition
   resolved by snapshot, which keeps working after the definition source is
   deactivated or replaced. `ChannelContent` carries title/body/action URL (in-app,
   push), `Data` (push payload), subject/HTML/text (email) and text (SMS). The
   rendered content is persisted with each delivery.
5. Each target is attempted independently by the provider adapter; one target failing
   never changes a sibling's row.

No resolver, policy, renderer or provider is called inside the producer's
transaction. The in-app inbox text is rendered in the dispatch worker's own
transaction (it is written atomically with the checkpoint), so renderers for
in-app content must be fast and local. User eligibility is evaluated when the
intent is written; a recipient who loses access before the provider call still
receives the already queued external message.

### Outcomes

| Delivery status | Meaning |
|---|---|
| `unresolved` | waiting for targets, policy and content (also retrying a resolver outage) |
| `pending` | target known, waiting for an attempt or a scheduled retry |
| `sent` | accepted by the provider (or stored, for in-app) |
| `failed` | permanent provider rejection, or attempts exhausted |
| `ambiguous` | the provider may have accepted it (`ErrAmbiguous`, timeout, lease expiry); never retried automatically |
| `no_address` | no address or device for this recipient and channel (`contact_not_found` for an unknown record) |
| `skipped` | access or business policy stopped it; the error code says which |

`core.notification_delivery_attempts` records every provider call: attempt number,
start and finish, outcome `sent|failed|permanent|ambiguous`, the provider receipt and
an error code. `Message.IdempotencyKey` is the delivery ID and is the same on every
attempt of a delivery. Adapters return `notifications.ErrPermanent` for a rejection
and `notifications.ErrAmbiguous` when the outcome is unknown. A target or
`no_address` row reopened with `Retry` gets a fresh attempt budget; rows with
no target go back through resolution.

### Wiring

```go
core.NewComponent(&core.ModuleOptions{
    NotificationChannels:         []notifications.ChannelAdapter{email, sms, push},
    NotificationAddressResolver:  userAddresses,                      // users' email and phone
    NotificationContactResolvers: map[string]notifications.ContactResolver{"acme.customer": customers},
    NotificationSubjectAccess:    subjectAccess,                      // may user U see subject ref?
    NotificationDeliveryPolicy:   consentPolicy,                      // business consent, default allow
    NotificationWebPush:          webPushOptions,                     // optional, off by default; see "Web Push"
})
```

Push devices of users are managed with `NotificationChannelService.RegisterDevice` and
`RevokeDevice` (a token that another registration of the tenant holds moves to the
newest). External recipients bring their devices through their `ContactResolver`. The
extension runtime can register more resolvers at runtime on the
`*notifications.ContactResolvers` registry and renderers on
`*notifications.ContentRenderers`, both resolvable from the container.

Synthetic providers for tests live in `modules/core/notifications/notificationstest`
(recording email/SMS/push adapters with per-address failure, ambiguous and permanent
outcomes, a map-backed contact resolver, recording access and policy hooks). They are
never registered by the core component.

### Delivery policy composition

The notification platform consults one `DeliveryPolicy`: the `*notifications.DeliveryPolicies`
registry (resolvable from the container). Its members are evaluated in a fixed order:
the policy configured in Go (`ModuleOptions.NotificationDeliveryPolicy`) first, then the
named policies registered with `DeliveryPolicies.Set(name, policy)` in lexical order of
their names. **Any denial wins**: the first denial in that order ends the walk and its
reason is the one stored. A member that returns an error fails the whole evaluation, so
the delivery stays `unresolved` and is retried rather than sent without the verdict.
`Set` replaces a policy of the same name and a nil policy removes it.

The extension runtime installs one member, `extruntime`
(`pkg/extruntime/notify.PolicyName`). For a record recipient it runs the
`deliveryPolicy` implementations of the **active** package versions bound to the
recipient's entity (ordered by policy ID, then package), each as the trigger owner of
the policy, outside any transaction and after the producer committed. Unbound or
deactivated policies are not consulted. The wire request and answer are documented in the
authoring guide (*Delivery policies*) and are a public contract.

## Web Push

`modules/core/notifications/webpush` is a `ChannelAdapter` for the push channel that
sends to browsers over the Web Push protocol itself: RFC 8291 message encryption
(aes128gcm) and RFC 8292 VAPID, with the Go standard library plus the JWT library the
SDK already depends on. It was written rather than taken from a library because the
protocol is small, the cryptography is standard-library primitives, a new dependency
would be one more thing to audit for a path that handles user subscriptions, and the
encryption is pinned byte-for-byte to the RFC 8291 test vector in the tests.

It is **off by default**. Enable it with options built from secrets:

```go
opts, enabled, err := webpush.FromEnv(os.LookupEnv) // enabled is false when no key variable is set
if err != nil { /* a half-configured deployment: fail startup */ }
modOpts := &core.ModuleOptions{}
if enabled {
    modOpts.NotificationWebPush = &opts
}
core.NewComponent(modOpts)
```

| Variable | |
|---|---|
| `WEB_PUSH_VAPID_PUBLIC_KEY`, `WEB_PUSH_VAPID_PRIVATE_KEY` | base64url key pair; create it once with `webpush.GenerateKeys()` and keep the private key in the secret store |
| `WEB_PUSH_SUBJECT` | `mailto:` or `https:` contact for the push service |
| `WEB_PUSH_ALLOWED_HOSTS` | optional comma-separated host patterns; default is the major browsers' push services |
| `WEB_PUSH_TTL` | optional duration, default `24h` |

Setting only some of the key variables fails startup. When enabled the component installs the
adapter and the signed-in user's registration API:

| Route | |
|---|---|
| `GET /notifications/push/config` | `{"vapidPublicKey": "..."}` for `pushManager.subscribe({applicationServerKey})` |
| `PUT /notifications/push/devices` | `{"subscription": <PushSubscription.toJSON()>}` → `{"deviceId": "web:…"}`; calls `RegisterDevice` |
| `DELETE /notifications/push/devices/{deviceId}` | `RevokeDevice`; 204 |

The recipient is always the authenticated user. The device ID derives from the endpoint, so
registering the same subscription again refreshes one device; the device token is the
subscription JSON. Endpoints are only accepted on allowed push-service hosts and over
https (users choose the endpoint, so this is what stops the server being used to call
arbitrary hosts), and redirects are never followed.

Outcomes: `201/202` → `sent`; `404/410` → `failed` and the device is revoked
(`notifications.ErrTargetGone`); other `4xx` → `failed`; `408/429/5xx` and transport
errors → retried; a timeout after sending → `ambiguous`. The delivery ID becomes the
`Topic` header so a retried message on an offline device is shown once. Native iOS/Android
tokens are not covered; install an adapter for them in `NotificationChannels`.

## Notification graphs

Since #1351 the events built from a native event (`notifications.FromEvent`) are
delivered by automation graphs instead of the rules form. A notification graph is
an ordinary graph whose event triggers lead to `notifications.deliver_rule` nodes;
one graph serves any number of events (each run starts on one of them).

- **`notifications.deliver_rule`** (effect, outcomes `sent`, `no_recipients`,
  `failed`) queues the notice of the event that started the run, the way the
  outbox bridge queues a rule: the definition's `Render` per recipient language,
  `RecipientGuard`, `RequiredPermission`, `DefaultLevel`, under the event's key and
  identity, in the step's transaction (`NotificationDispatchService.EnqueueRule`).
  Params: `recipients` (`users`, `groups`, `roles`, `recipient_keys`), `channels`
  (empty: in-app), `level` (absent: the event's default). A recipient key must be
  declared by every trigger event that reaches the node; otherwise the graph is
  refused with an error that names the event and a fix that moves the event to its
  own delivery node.
- **Identity.** Each node queues its own dispatch job, keyed by
  `(tenant, event key, event identity, source = automation:<id>:<node>)`, so a
  repeated step queues nothing new. The notice is the event's, shared by every
  graph, and a delivery is unique per notice, recipient and channel: a person
  two graphs name gets one notification per channel.
- **Who edits.** `NotificationRules.Manage` creates, edits and enables graphs that
  hold only event triggers, `branch`, `notifications.deliver_rule` and `end`
  (`notify.IsNotificationGraph`, the engine's `AuthorScope` named
  `notifications`); any other node needs `Automations.Author` and
  `Automations.Enable`. `NotificationRules.Read` reads the section.
- **Cutover.** A process that runs the engine's background work migrates every
  tenant without a cutover (`automations.WithoutNotificationRuleMigration` turns
  it off): per module of the definitions one graph «Notifications: <module>»;
  rules with equal recipients, channels and level share a delivery node; a
  disabled rule is a trigger that leads to the end node only. The graphs that
  deliver are enabled together, running as the active user with
  `NotificationRules.Manage` with the lowest id, and in the same transaction the
  tenant's outbox position is stored in `core.notification_cutovers`, with every
  graph-routed event (`notifications.GraphRoutedEvents`: events a graph can start
  on) handed over at it in `core.notification_cutover_events`: the outbox bridge
  delivers a handed-over event's rows up to its position by the rules and leaves
  later ones to the graphs, whose triggers start after it. A module's events fit
  one graph whatever their number and audiences: the notification scope allows
  `graph.HardLimits` (1000 triggers, 1001 nodes, 4000 edges: a delivery node per
  event and its outcomes), past an ordinary graph's `graph.DefaultLimits`. A
  notification graph runs as its owner: another manager's enable keeps that
  owner while the owner may still run it (else it is refused), and only taking
  it over («Take over») makes the manager the owner (`AuthorScope.KeepsOwner`).
  The cutover hands over the events the migration was planned for
  (`automation.notification_migrations.events`). An event that becomes
  graph-routed later (a later deployment adds it to the automation catalog, also
  while a migration waits for an owner) stays on its rule, shown as **Prior
  setup** next to its graphs, until a person turns on a trigger delivering it:
  that enable hands it over at the position the trigger starts after, in the
  same transaction. A graph's delivery step queues nothing for a row the rules
  deliver (`services.NewHandedOverRuleSender`), so a trigger kept from before the
  hand-over never repeats one. When they cannot all be
  enabled (nobody may own them) the migration stays **pending**
  (`automation.notification_migrations`): nothing is enabled, no cutover is
  written, the rules keep delivering, and the graphs wait under **Needs
  attention**. A person enabling one of them enables them all and writes the
  cutover. Events without a native event, and events no graph can start, stay on
  rule routing and show as **Prior setup**.
- **Rollback.** `automations.NotificationGraphs.Service.Rollback(ctx, tenant)`
  deletes the tenant's cutover and disables the migrated graphs in one
  transaction. Rows after the cutover the graphs have not routed yet are
  delivered by the rules in that transaction; runs already started finish. The
  rules were never changed. A rolled back tenant is not migrated again unless
  `Migrate` is called with `Force`.
