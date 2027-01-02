# Access requests

SDK screens can show an operation the user cannot perform and offer
**Request access**. The SDK owns the presentation; the host application owns
the policy: who may ask for what, where requests live, who decides them and
how access is granted. Without a host `Handler` nothing changes: locked
operations stay hidden and the 403 screen shows no request button.

## Contract (`pkg/accessrequest`)

```go
type Target struct {
	Action string // stable, safe id, e.g. a permission name "User.Create"
	Scope  string // optional area id, e.g. "edo"; never a record id
}

type State struct {
	Requestable bool   // the user may submit a request now
	Status      Status // "", "pending", "approved", "rejected"
	Note        string // optional localized text: decision reason or next step
	Revision    string // optional opaque token of the latest request and decision
}

type Handler interface {
	State(ctx context.Context, target Target) (State, error)
	Request(ctx context.Context, target Target) (State, error)
}

// Optional, used by the sidebar for many Targets in one call.
type BatchHandler interface {
	Handler
	States(ctx context.Context, targets []Target) ([]State, error)
}
```

- Identifiers use letters, digits and `. _ : -` (1–128 characters). The SDK
  rejects anything else with 400, so URLs, query strings and record content
  never travel as a Target.
- By default the SDK names the permission the operation needs:
  `Target{Action: perm.Name()}`. The host maps it to the minimal right and
  scope it grants.
- Both methods act for `composables.UseUser(ctx)`. Targets come from the
  browser: the host must check on the server that this user may ask for this
  Target, and grant only what was requested.
- The SDK calls `Request` only when `State` reports `Requestable` and no
  pending or approved request, so a second click, a second tab or a replayed
  form returns the current state. The form also names the user it was
  rendered for: after the browser switches to another account, a submission
  from an old tab shows the new account's own state instead of filing a
  request for it. It also carries `State.Seen()` of the state it was
  rendered for (status plus `Revision`), and the SDK submits only while the
  current State has the same one: an old form that arrives after a decision
  (say a rejection that allows another request) shows the decision and
  **Request again** instead of filing a request the user did not confirm.
  Set `Revision` (for example the latest request ID and its decision time)
  so that a second decision with the same status also invalidates forms of
  the first; without it the status alone is compared. It is rendered into
  the page, so it must not contain anything the user may not see.
  `Request` must still be idempotent (two requests can race): while a
  request is pending it returns that request. A decision can still land
  between the SDK's check and `Request`; implement the optional
  `SeenRequester` (`RequestSeen(ctx, target, seen)`) to close that window:
  the SDK then calls it instead of `Request`, and the host creates the request
  only while the user's current `State.Seen()` equals `seen`, in the same
  transaction, returning the current State otherwise.
- Report `approved` while the grant is fresh or in effect; once the user holds
  the access, the SDK screens no longer ask for the State.
- What the SDK shows for a State:

  | State | Locked action / 403 |
  | --- | --- |
  | `Requestable`, no status | label + **Request access** |
  | `pending` | disabled **Request sent**; refreshes every 30 s |
  | `approved` | **Access granted** + **Reload** (no new request, even if `Requestable`) |
  | `rejected` | **Request declined** (+ `Note`), **Request again** if `Requestable` |
  | not `Requestable`, no status | action hidden (as `auth.Guard`); 403 shows `Note` or "contact your administrator", no button |
  | Handler error | action hidden, and the failed Targets read as hidden for the rest of the request (an `Any` action, sidebar item or 403 keeps an alternative the request already holds as shown); after a submission: **Could not send the request**, with **Try again** only if the last known State allowed a submission; while refreshing, the control on the page stays as it was |

## Asking why

A host that implements the optional `ReasonRequester`
(`RequestWithReason(ctx, target, seen, reason)`) gets a reason with every
request. The request page then shows a required field, inline controls become
links to that page, and a submission without a reason (or over
`MaxReasonLength`) never reaches the host. It replaces `RequestSeen` and
`Request` and must check `seen` the same way.

## Granting after an approval

`UserService.Update` grants only what the current user holds and may administer.
A host whose approvers decide requests without administering accounts uses
`UserService.GrantApprovedPermissions(ctx, userID, perms)` in the transaction
that records the decision. It adds direct permissions with the same locks,
history and events, and checks neither `User.Update` nor the grant ceiling:
who may decide, and that no account-administering permission is granted this
way, is the host's to check first.

## Connecting a host

Provide the Handler in the composition container; the core component installs
it on every request:

```go
composition.ProvideFunc(builder, func(svc *services.AccessRequestService) accessrequest.Handler {
	return accessrequestadapter.New(svc)
})
```

Hosts that do not use the container install the middleware themselves:
`server.WithBeforeMiddleware(accessrequest.Middleware(handler))`.

A minimal adapter (Granite keeps its own storage, approval and policy):

```go
type Adapter struct{ svc *services.AccessRequestService }

func (a Adapter) State(ctx context.Context, t accessrequest.Target) (accessrequest.State, error) {
	req, err := a.svc.Latest(ctx, t.Action, t.Scope) // the current user's latest request
	if err != nil {
		return accessrequest.State{}, err
	}
	return accessrequest.State{
		Requestable: a.svc.CanRequest(ctx, t.Action, t.Scope) && !req.Pending(),
		Status:      toStatus(req),
		Note:        req.DecisionNote(),
	}, nil
}

func (a Adapter) Request(ctx context.Context, t accessrequest.Target) (accessrequest.State, error) {
	if _, err := a.svc.Submit(ctx, t.Action, t.Scope); err != nil { // returns the pending one if any
		return accessrequest.State{}, err
	}
	return a.State(ctx, t)
}
```

`pkg/accessrequest/accessrequesttest` has an in-memory Handler for tests.

## UI (`components/accessrequest`)

Guard an action; the children render only when the user holds the permission:

```templ
@accessrequest.Action(accessrequest.ActionProps{
	Permissions: []permission.Permission{permissions.PolicyCreate},
	Label:       pageCtx.T("Policies.List.New"), // safe name, no record content
}) {
	@button.Primary(button.Props{Href: "/policies/new"}) { { pageCtx.T("Policies.List.New") } }
}
```

- `Any: true` accepts one of several permissions; when the user holds none,
  the locked action offers the first alternative the host shows to this user
  (`pkgaccess.Choose` over `pkgaccess.Candidates`, one batch call), the same
  rule as the sidebar item and the route 403 of that permission set, so all
  three show the same request. `Target` overrides the derived Target (to add
  a Scope); `Compact: true` renders one button that opens the
  request page (returning to the page the user sees once approved; for a
  drawer or region fragment that is the browser's page, `HX-Current-URL`), for footers
  and rows with little room. Both variants may stand inside a `<form>`: the
  inline one sends its request with htmx and has no form of its own.
- In Go code that used to skip the action (`if CanUser(...) == nil { add }`),
  add it also when `accessrequest.Enabled(ctx)` and let `Action` decide.
- `accessrequest.Shown(ctx, props)` reports whether `Action(props)` renders
  anything (the operation, or its locked form with a request): use it to skip
  a wrapper that would stay empty or to keep a previous denial text when no
  request is offered. The state is cached per request, so the `Action`
  rendered after it does not call the Handler again.
- `table.DetailAction` (actions of the scaffold `DetailsDrawer`) takes
  `Permissions`/`Any` and wraps itself in a compact `Action`. The CRUD
  controller guards its standard actions with the same permissions in the
  list and in the drawer: Create (create permission) in the toolbar, Edit and
  Delete (update and delete permissions) in each row and in the drawer. A user
  who may only read gets the locked control, or nothing without a host, and no
  URL of the operation. Custom header and row actions are rendered as given;
  guard them with their own `Action` when they need a permission.
- Screens that mix a readable record with operations render the form, the
  handler and the confirmation dialog of an operation only for a user who may
  perform it. The core role and user editors show a read-only view (no save
  form) without `Role.Update`/`User.Update`, and leave out the delete form and
  dialog without `Role.Delete`/`User.Delete` and the unblock dialog without
  `User.UpdateBlockStatus`. Each confirmation lives in the editor fragment
  that validation, block and unblock responses swap in (`#role-editor`,
  `#edit-content`), so a permitted button always arrives with its
  confirmation. These checks are strict: a render without a user in the
  context (`composables.CanUserStrict`) gets the read-only view.
- Check what the record allows before choosing between the operation and
  `Action`. When the record itself refuses an operation (a system role, user
  or group, or one the user may not manage: `CanUpdate`/`CanDelete` false),
  granting the permission would not make it possible, so render neither the
  operation nor a request for it, only the read-only view and its notice.
  The core role, user, group, position and department editors and the users
  list do so. A locked control is labelled with the operation its button
  would perform (for example **Unblock User** for a blocked user).
- Realtime rows render the same controls as the HTTP page when the code that
  broadcasts them installs the Handler on each recipient's context
  (`accessrequest.WithHandler`, one state cache per recipient); the core
  users list does so for a Handler provided in the container. Build the row
  for each recipient too, with the rule the HTTP page applies to that user:
  the core users list checks `PrivilegeGrantPolicy.CanManageUser` per
  recipient, so a recipient's own record, or a user holding more than the
  recipient, offers neither Edit nor a request for it.
- `auth.Guard` is unchanged and still hides protected content entirely; use it
  for data, `Action` for operations.
- `accessrequest.Control(ControlProps{Target, State, Variant})` is the request
  block itself, shared by actions and the 403 screen.

## 403 screen

- `controllers.RenderForbiddenFor(w, r, perm)` or
  `error_pages.WriteForbidden(w, r, target)` answers 403 with the screen that
  fits the request: the page (inside the authenticated layout when the sidebar
  is available) or, for an HTMX region request, `ForbiddenFragment`. The
  response carries `X-Iota-Access-Denied: page|fragment`. The browser swaps it
  into the page instead of showing an error toast when it answers an HTMX
  `GET` (boosted navigation or a region); a denied mutation (`hx-post`,
  `hx-delete`, boosted forms, ...) keeps the page and the toast. A request
  without a layout head in its context (a bare handler, as in a unit test)
  gets the screen without the layout instead of a panic.
- The page shares its layout with the 404 page: an illustration, the reason, and
  **Go back** beside the main button. The main button is **Request access** when
  the host offers a request, otherwise **Home**.
- `controllers.RenderForbidden(w, r)` and `error_pages.Forbidden()` keep working;
  `accessrequest.WithDenied(ctx, target)` names the denied operation for them.
- Route-level permission checks (`AuthPolicy`) name the missing route
  permission automatically: the first one for `RequireAll`, and for
  `RequireAny` the first alternative the host shows to the user (the rule of
  `Action` with `Any` and of the sidebar), on the page and in the fragment.

## Navigation

With a Handler, sidebar leaves the user cannot open but may request are shown
with a lock (hourglass while pending) and link to
`/access-requests?action=<Action>&next=<path>`, the 403 screen for that
Target. `next` is the item's own path (query dropped, same origin only); once
the request is approved, **Reload** on that screen lands on it. The request
form carries `next`, so it survives a submission without JavaScript. An item
that needs any one of several permissions links to the first alternative the
host shows to the user, the same one its route 403 and a locked `Action` with
`Any` offer. Folders the
user cannot open and users without any permission are unaffected. Quick links,
spotlight and the shell context still list only items the user can open.

## Endpoints

Like the other SDK pages, a request without a session is redirected to the
login page first (`RedirectNotAuthenticated`), whether a Handler is installed
or not. With a session, they answer 404 without a Handler and 401 when no user
is resolved, so the host is only ever asked for the user of the request; the
403 screen and the locked controls likewise never ask it without a user. They
sit behind the session cookie (`SameSite=Lax`), like the other SDK form
endpoints. Every element that shows a personal request state carries
`hx-history="false"`, so HTMX keeps such pages out of its history cache
(`localStorage`) and refetches them instead; when that refetch answers the SDK
403, the browser loads the URL in full so the 403 screen replaces the previous
page.

| Route | Purpose |
| --- | --- |
| `GET /access-requests?action=&scope=&next=` | request page (403 screen for the Target); 303 to `next` once approved |
| `POST /access-requests` (`action`, `scope`, `variant`, `subject`, `seen`, `next`) | submit; HTMX gets the updated control and `HX-Trigger-After-Settle: {"iota:access-request-changed": {"key": ...}}`, which refreshes the other controls of the same Target; other clients a 303 to the request page, or the 403 page with the failed state |
| `GET /access-requests/state?action=&scope=&variant=&next=` | current control; 204 when the host cannot answer, so the control stays |
