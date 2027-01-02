# Security headers

`pkg/middleware.CSP` sets the browser security headers of HTML responses and
serves the Content-Security-Policy violation report endpoint.

## What every response gets

| Header | Value | Notes |
| --- | --- | --- |
| `X-Content-Type-Options` | `nosniff` | kept if the handler or an outer middleware already set it |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | kept if already set |
| `X-Frame-Options` | `SAMEORIGIN` | not on `SkipPrefixes` |
| `Content-Security-Policy` | `frame-ancestors 'self'` | report-only and off modes; not on `SkipPrefixes` |

Other origins are blocked from embedding the app in every mode, independent
of the script policy rollout.
Browsers ignore `frame-ancestors` inside `Content-Security-Policy-Report-Only`,
so report-only mode sends an enforcing framing-only policy beside the
report-only page policy. In enforce mode the full page policy carries
`frame-ancestors 'self'` and only one `Content-Security-Policy` header is sent.

Headers an outer middleware set before `CSP` runs are kept: `X-Frame-Options`
stays as it is, and the middleware's `Content-Security-Policy` is added as a
further header value beside an existing one (browsers enforce every policy, so
the result is at least as strict as each). The framing-only policy is not
added when an existing policy already declares `frame-ancestors`. A request
that already went through another `CSP` instance (which marks its context with
a key only the middleware sets) is passed through, so stacked instances send
one page policy; a nonce placed in the context by other code does not count.

Headers are set before the handler runs. A handler that sets its own
`Content-Security-Policy` (sandboxed file downloads, for example) replaces the
middleware's value.

## Modes

`HTTP_CSP_MODE` (`csp.Config`, prefix `http.csp`) selects the page policy:

| Mode | Page policy header |
| --- | --- |
| `report-only` (default) | `Content-Security-Policy-Report-Only` |
| `enforce` | `Content-Security-Policy` |
| `off` | none; the framing headers above are still sent |

An unknown value fails config registration at startup. `middleware.CSP` itself
treats an empty or unknown `CSPOptions.Mode` as report-only.

The page policy (`middleware.CSPPolicy`) allows scripts from `'self'`, from the
per-request nonce and from `CSPOptions.ExtraOrigins`; it keeps `'unsafe-eval'`
for Alpine and `style-src 'unsafe-inline'` for Tailwind, Alpine and htmx.
`ExtraOrigins` entries are reduced to `scheme://host[:port]`.

`CSPOptions.ExtraFrameOrigins` adds HTTP(S) origins to `frame-src 'self'` in
the enforce and report-only page policies. Entries are reduced to
`scheme://host[:port]` and deduplicated. Use explicit hostnames, with
Punycode for internationalized names. Wildcards are ignored. With no valid
entries, frames are governed by `default-src 'self'`. The frame allowlist
affects child iframes only. Script and connection sources still come from
`ExtraOrigins`, and parent frames are still governed by `frame-ancestors 'self'`.

## Nonce

Each response gets a fresh nonce, put on the request context with
`templ.WithNonce`. Inline scripts in templates take it with:

```templ
<script nonce={ templ.GetNonce(ctx) }>
	// ...
</script>
```

templ `script` components pick the nonce up automatically. External scripts
served from the application origin need no nonce.

## Violation reports

The middleware answers `POST /__csp-report` (`middleware.CSPReportPath`) itself,
before routing and authentication. It accepts both the legacy `report-uri`
body and the Reporting API array, caps bodies at 16 KiB and processes at most
ten reports per request. An in-process token bucket limits reports per client
IP and globally. Accepted reports are logged at warning level with query
strings and fragments removed and fields truncated, and counted in:

- `csp_violations_total{directive}`: the directive label is limited to known
  CSP directive names, anything else is `other`;
- `csp_reports_dropped_total{reason}`: `batch_limit` or `rate_limit`.

Counters register on `CSPOptions.Registerer` (default
`prometheus.DefaultRegisterer`). When `middleware.NewMetrics` serves a private
registry, pass that registry so the counters are scraped. Building the
middleware more than once on one registerer reuses the counters. If the
application already registered a metric of the same name with another type or
other labels, the middleware keeps its counters unregistered (they are not
scraped) and logs a warning instead of failing at startup.

A CSRF middleware mounted before CSP must exempt `CSPReportPath`, because
browsers send reports without a token.

## Mounting

`server.New` mounts the middleware by default, right after the
`WithBeforeMiddleware` entries, in the mode from `HTTP_CSP_MODE` and with the
public uploads prefix (`/` + `UPLOADS_PATH` + `/`) in `SkipPrefixes`. The
upload controller sends its own headers there, `X-Frame-Options: SAMEORIGIN`
and `frame-ancestors 'self'` included, and answers `405` to methods other than
`GET` and `HEAD` (see [upload-policy.md](upload-policy.md#serving-headers)).

- `server.WithSecurityHeaders(middleware.CSPOptions{...})` sets the options.
  An empty `Mode` keeps `HTTP_CSP_MODE` and nil `SkipPrefixes` keeps the uploads prefix.
- `server.WithoutSecurityHeaders()` removes it, for applications that mount
  `middleware.CSP` themselves or set these headers at a proxy.

Applications that assemble their own middleware chain instead of calling
`server.New` add `middleware.CSP(...)` themselves, once, before CSRF and
authentication.

`Strict-Transport-Security` is not set: it belongs to the TLS terminator.

## Cross-origin requests

`server.New` also mounts `middleware.CSRF`. A state-changing request (any
method except `GET`, `HEAD` and `OPTIONS`) that carries a cookie gets `403`
when the browser reports another origin: `Sec-Fetch-Site` is `same-site` or
`cross-site`, or, in browsers without that header and on plain HTTP, `Origin`
differs from `Host`. No token is involved, and forms need no change.

- Requests without cookies are not checked: webhooks, server-to-server payment
  callbacks and API clients authenticate each request themselves.
- The server's own origin (`HTTP_ORIGIN`, or `HTTP_DOMAIN`) and
  `HTTP_ALLOWEDORIGINS` are trusted, and so are the origins of
  `server.WithCORS` that are named in full; a pattern such as
  `https://*.example.com` is not. List an interface served from another origin,
  a sibling subdomain included.
- The realtime websocket, whose handshake is a `GET`, accepts the host of the
  request, the server's own origin and `HTTP_ALLOWEDORIGINS`. It does not know
  the origins of `server.WithCORS`: put them into `HTTP_ALLOWEDORIGINS` as well.
- `EXTRUNTIME_TRUSTEDORIGINS` and the `TrustedOrigins` options of the modules
  are checked after this check, so their origins belong in
  `HTTP_ALLOWEDORIGINS` too.
- `middleware.CSRFExemptRoute` exempts a route that never acts on the cookies of
  a browser, or that checks the origin itself. The OpenID Connect provider and
  the endpoints of extension packages are exempt this way. Exempt a page that
  another site opens with a form `POST`, such as the return from a payment page,
  only if it verifies the sender's signature or just redirects, and never acts
  on the session.
- `server.WithCSRF(...)` adds options and `server.WithoutCSRF()` removes the
  check, for applications that mount `middleware.CSRF` themselves.

A refusal is logged as `cross-origin request refused` with the origin and the
host. Behind a proxy that changes the `Host` header, set `HTTP_ORIGIN` to the
address users open, with its scheme and port: on plain HTTP forms depend on it,
and the websocket depends on it on HTTPS as well.

Applications that assemble their own middleware chain add
`middleware.CSRFFromConfig(httpCfg, appCfg)` themselves.

## Moving to enforce mode

1. Run in report-only mode and watch `csp_violations_total` and the
   `csp violation` log entries.
2. Add `nonce={ templ.GetNonce(ctx) }` to every inline `<script>`.
3. Replace inline event handler attributes (`onclick=`, `onchange=`, and templ
   script components used as handlers) with Alpine or htmx bindings or
   listeners attached from a nonce'd or external script. A nonce does not
   cover handler attributes.
4. Add every external origin pages load scripts from or connect to to
   `ExtraOrigins`.
5. Add external iframe origins the app uses to `ExtraFrameOrigins`. For
   example, an app using BiChat's Office preview can configure
   `https://view.officeapps.live.com` and any external origins it uses for
   artifact iframes.
6. Move code needed by swapped components into same-origin assets or the
   SDK's Alpine runtime. Keep nonce-bearing inline scripts in document
   responses. See [HTMX swaps](#htmx-swaps).
7. Switch `HTTP_CSP_MODE=enforce` once reports stop.

### HTMX swaps

The browser keeps enforcing the document's policy across swaps. An HTMX
response still gets a fresh nonce, so its inline scripts cannot run in the
existing document. The SDK leaves HTMX's `inlineScriptNonce` unset. Setting it
to the document nonce would authorize every inline script in a swapped
response.

Components that can arrive through swaps, including UploadInput, multilingual
fields and the finance transfer drawer, use same-origin initializers and
scoped event listeners. Upload consumers can keep rendering
`components.UploadHelpersScript()` to load the existing `window.__upload`
helpers. Serve the SDK core assets so the component script URLs resolve.
`layouts.Base` loads the shared navigation and recovery-code listeners.
Custom document layouts can load `/assets/js/ui-controls.js` directly.

### Charts

`charts.Chart` renders charts in documents and HTMX fragments using the
same-origin SDK runtime. Built-in formatters such as `charts.Count`,
`charts.LabeledCount`, and `charts.ConditionalCurrency` work in either
response. Chart options and callback arguments travel as JSON.

Register custom formatters and chart event callbacks in an application
JavaScript asset. This factory handles drilldown for a report.

```js
window.iotaCharts.registerCallback('reports.drilldown', reportID => (_event, chart, options) => {
    openReportDetail(reportID, options.seriesIndex, options.dataPointIndex);
});
```

Reference the factory from the option field that takes the event callback.

```go
DataPointSelection: charts.Callback("reports.drilldown", reportID),
```

Load the application asset after the chart runtime and before the chart
mounts. `layouts.DefaultHead()` includes the runtime. Custom layouts that
register callbacks can render `charts.RuntimeScript()` before their
registration asset and should continue loading ApexCharts. Use a factory
that accepts data and returns the callback ApexCharts will invoke.

Trusted raw `templ.JSExpression` callbacks, including the arbitrary
condition passed to `charts.Conditional`, still work in full documents.
In enforcing documents, HTMX swaps omit those callbacks when the browser
blocks their fragment script. Migrate them to registered factories before
enforcing CSP on the page.

### Scaffold actions

`actions.ActionProps.OnClick` and `actions.WithOnClick` remain available for
consumers that permit native inline handlers. Migrate these callers before
enforcing CSP. Set `Href` for navigation or use `actions.WithAttrs` to supply
HTMX request and swap attributes.

```go
actions.CustomAction("Load attachment form", nil, actions.WithAttrs(templ.Attributes{
    "type":      "button",
    "hx-get":    "/attachments/form",
    "hx-target": "#attachment-form",
}))
```

For application-specific behavior, give the action a `data-*` marker and use a
delegated listener in your own same-origin asset. This also handles actions
added by a swap. Keep callback code in that asset and pass values through
attributes as data.

### Browser regression

Run the CSP component spec from the repository root after installing the E2E
npm dependencies and Playwright Chromium. It starts a local Go fixture using
the real CSP middleware and SDK components. Chromium checks same-origin and
configured child frames, and verifies that CSP blocks unconfigured child
frames and cross-origin parents.

```sh
pnpm --dir e2e exec playwright test --config playwright.components.config.ts nonce-csp
```
