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

Framing is restricted in every mode, independent of the script policy rollout.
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

- `server.WithSecurityHeaders(middleware.CSPOptions{...})` sets the options,
  e.g. to add `ExtraOrigins` for an analytics host. An empty `Mode` keeps
  `HTTP_CSP_MODE` and nil `SkipPrefixes` keep the uploads prefix.
- `server.WithoutSecurityHeaders()` removes it, for applications that mount
  `middleware.CSP` themselves or set these headers at a proxy.

Applications that assemble their own middleware chain instead of calling
`server.New` add `middleware.CSP(...)` themselves, once, before CSRF and
authentication.

`Strict-Transport-Security` is not set: it belongs to the TLS terminator.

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
5. The policy has no `frame-src`, so `default-src 'self'` limits the pages
   may embed in an `<iframe>`. The BiChat artifact preview embeds an
   external office document viewer and absolute artifact URLs; those are
   reported now and would be blocked in enforce mode.
6. htmx executes inline scripts of swapped fragments; such a fragment rendered
   in its own request carries that request's nonce, not the page's. Move
   fragment scripts into external files or Alpine components. The SDK does not
   set htmx `inlineScriptNonce`: it would give the page nonce to every script
   in any swapped response, including one injected into it. SDK fragments
   (the CRM selected chat, for example) carry no inline script.
7. Switch `HTTP_CSP_MODE=enforce` once reports stop.
