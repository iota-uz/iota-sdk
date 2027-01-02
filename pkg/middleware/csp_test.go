package middleware

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// framingOnlyPolicy is written out rather than taken from CSPFramingPolicy:
// a directive added to the constant would block scripts in report-only and
// off modes, and assertions built on the constant itself would still pass.
const framingOnlyPolicy = "frame-ancestors 'self'"

func counterValue(t *testing.T, g prometheus.Gatherer, name, label, value string) float64 {
	t.Helper()
	families, err := g.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, l := range metric.GetLabel() {
				if l.GetName() == label && l.GetValue() == value {
					return metric.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}

func serveCSP(t *testing.T, opts CSPOptions, req *http.Request) (*httptest.ResponseRecorder, string) {
	t.Helper()
	if opts.Registerer == nil {
		opts.Registerer = prometheus.NewRegistry()
	}
	var ctxNonce string
	h := CSP(opts)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctxNonce = templ.GetNonce(r.Context())
		_, _ = io.WriteString(w, "<html></html>")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, ctxNonce
}

func newReportHandler(t *testing.T, opts CSPOptions) (http.Handler, *test.Hook, *prometheus.Registry) {
	t.Helper()
	logger, hook := test.NewNullLogger()
	reg := prometheus.NewRegistry()
	opts.Logger = logger
	opts.Registerer = reg
	h := CSP(opts)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("report must not reach the application")
	}))
	return h, hook, reg
}

func TestCSP_NonceInHeaderMatchesContextAndChangesPerRequest(t *testing.T) {
	t.Parallel()

	rec1, nonce1 := serveCSP(t, CSPOptions{}, httptest.NewRequest(http.MethodGet, "/users", nil))
	rec2, nonce2 := serveCSP(t, CSPOptions{}, httptest.NewRequest(http.MethodGet, "/users", nil))

	require.NotEmpty(t, nonce1)
	assert.NotEqual(t, nonce1, nonce2)
	assert.Contains(t, rec1.Header().Get("Content-Security-Policy-Report-Only"), "'nonce-"+nonce1+"'")
	assert.Contains(t, rec2.Header().Get("Content-Security-Policy-Report-Only"), "'nonce-"+nonce2+"'")
	assert.Equal(t, []string{framingOnlyPolicy}, rec1.Header().Values("Content-Security-Policy"),
		"report-only is the default mode: only framing is enforced")
	assert.Equal(t, `csp="/__csp-report"`, rec1.Header().Get("Reporting-Endpoints"))
	assert.Equal(t, "nosniff", rec1.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "strict-origin-when-cross-origin", rec1.Header().Get("Referrer-Policy"))
}

func TestCSP_ModeSelectsHeader(t *testing.T) {
	t.Parallel()

	enforced, _ := serveCSP(t, CSPOptions{Mode: "enforce"}, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.NotEmpty(t, enforced.Header().Get("Content-Security-Policy"))
	assert.Empty(t, enforced.Header().Get("Content-Security-Policy-Report-Only"))

	off, nonce := serveCSP(t, CSPOptions{Mode: " OFF "}, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, []string{framingOnlyPolicy}, off.Header().Values("Content-Security-Policy"))
	assert.Empty(t, off.Header().Get("Content-Security-Policy-Report-Only"))
	assert.Empty(t, nonce)
	assert.Equal(t, "nosniff", off.Header().Get("X-Content-Type-Options"))

	unknown, _ := serveCSP(t, CSPOptions{Mode: "block"}, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.NotEmpty(t, unknown.Header().Get("Content-Security-Policy-Report-Only"), "unknown modes fall back to report-only")
}

func TestCSP_HandlerSecurityHeadersAreKept(t *testing.T) {
	t.Parallel()

	h := CSP(CSPOptions{Registerer: prometheus.NewRegistry()})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	rec := httptest.NewRecorder()
	rec.Header().Set("Referrer-Policy", "no-referrer")
	rec.Header().Set("X-Content-Type-Options", "custom")
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, "no-referrer", rec.Header().Get("Referrer-Policy"))
	assert.Equal(t, "custom", rec.Header().Get("X-Content-Type-Options"))
}

func TestCSP_ExtraOriginsAreReducedToOrigins(t *testing.T) {
	t.Parallel()

	rec, _ := serveCSP(t, CSPOptions{ExtraOrigins: []string{
		"https://analytics.example.test/ingest",
		"https://x.test; script-src *",
		"javascript:alert(1)",
		"https://analytics.example.test",
	}}, httptest.NewRequest(http.MethodGet, "/", nil))
	policy := rec.Header().Get("Content-Security-Policy-Report-Only")
	assert.Contains(t, policy, "connect-src 'self' ws: wss: https://analytics.example.test;")
	assert.Contains(t, policy, "'unsafe-eval' https://analytics.example.test;")
	assert.NotContains(t, policy, "/ingest")
	assert.NotContains(t, policy, "script-src *")
	assert.NotContains(t, policy, "javascript:")
}

func TestCSPPolicy_DefaultIsCompatible(t *testing.T) {
	t.Parallel()

	const want = "default-src 'self'; script-src 'self' 'nonce-test' 'unsafe-eval'; " +
		"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; font-src 'self' data:; " +
		"connect-src 'self' ws: wss:; frame-ancestors 'self'; object-src 'none'; base-uri 'self'; " +
		"form-action 'self'; report-uri /__csp-report; report-to csp"
	assert.Equal(t, want, CSPPolicy("test", nil))

	rec, _ := serveCSP(t, CSPOptions{
		Mode:              CSPModeEnforce,
		ExtraFrameOrigins: []string{"https://*", "//preview.example.test"},
		nonce:             func() (string, error) { return "test", nil },
	}, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, want, rec.Header().Get("Content-Security-Policy"))
}

func TestCSP_ExtraFrameOriginsOnlyExtendFrameSrc(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		mode   string
		header string
	}{
		{CSPModeReportOnly, "Content-Security-Policy-Report-Only"},
		{CSPModeEnforce, "Content-Security-Policy"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Parallel()
			rec, nonce := serveCSP(t, CSPOptions{
				Mode:         tc.mode,
				ExtraOrigins: []string{"https://analytics.example.test/ingest"},
				ExtraFrameOrigins: []string{
					" HTTPS://PREVIEW.example.test:443/embed?key=value#section ",
					"https://preview.example.test",
					"http://viewer.example.test:8080/embed",
					"http://viewer.example.test:08080",
					"https://*.example.test",
					"https://preview.example.test:*",
					"https://preview.example.test:65536",
					"https://:443",
					"https://x.test; script-src *",
					"data:text/html,preview",
				},
			}, httptest.NewRequest(http.MethodGet, "/", nil))

			const frameDirective = "; frame-src 'self' https://preview.example.test http://viewer.example.test:8080"
			policy := rec.Header().Get(tc.header)
			require.Contains(t, policy, frameDirective+";")
			assert.Equal(t, CSPPolicy(nonce, []string{"https://analytics.example.test"}),
				strings.Replace(policy, frameDirective, "", 1))
			assert.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
			if tc.mode == CSPModeReportOnly {
				assert.Equal(t, framingOnlyPolicy, rec.Header().Get("Content-Security-Policy"))
			}
		})
	}
}

func TestCSP_SkipPrefixes(t *testing.T) {
	t.Parallel()

	rec, nonce := serveCSP(t, CSPOptions{SkipPrefixes: []string{"", "/static/"}}, httptest.NewRequest(http.MethodGet, "/static/a.png", nil))
	assert.Empty(t, rec.Header().Get("Content-Security-Policy-Report-Only"))
	assert.Empty(t, rec.Header().Get("Content-Security-Policy"))
	assert.Empty(t, rec.Header().Get("X-Frame-Options"))
	assert.Empty(t, nonce)
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))

	page, _ := serveCSP(t, CSPOptions{SkipPrefixes: []string{"", "/static/"}}, httptest.NewRequest(http.MethodGet, "/users", nil))
	assert.Equal(t, "SAMEORIGIN", page.Header().Get("X-Frame-Options"), "an empty prefix must not skip every path")
}

// Browsers ignore frame-ancestors inside Content-Security-Policy-Report-Only,
// so the blocking header must carry it in every mode. The exact value is
// asserted: a framing header carrying more than frame-ancestors would
// silently enforce the script policy during its report-only rollout.
func TestCSP_PageFraming(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		mode       string
		reportOnly bool
	}{
		{mode: "", reportOnly: true},
		{mode: CSPModeReportOnly, reportOnly: true},
		{mode: CSPModeOff},
	} {
		rec, _ := serveCSP(t, CSPOptions{Mode: tc.mode}, httptest.NewRequest(http.MethodGet, "/login", nil))
		h := rec.Header()
		assert.Equal(t, "SAMEORIGIN", h.Get("X-Frame-Options"), "mode %q", tc.mode)
		assert.Equal(t, []string{framingOnlyPolicy}, h.Values("Content-Security-Policy"), "mode %q", tc.mode)
		if tc.reportOnly {
			assert.Contains(t, h.Get("Content-Security-Policy-Report-Only"), "frame-ancestors 'self'", "mode %q", tc.mode)
		} else {
			assert.Empty(t, h.Get("Content-Security-Policy-Report-Only"), "mode %q", tc.mode)
		}
	}

	rec, nonce := serveCSP(t, CSPOptions{Mode: CSPModeEnforce}, httptest.NewRequest(http.MethodGet, "/login", nil))
	policies := rec.Header().Values("Content-Security-Policy")
	require.Len(t, policies, 1)
	assert.Equal(t, CSPPolicy(nonce, nil), policies[0])
	assert.Contains(t, policies[0], "frame-ancestors 'self'")
	assert.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
}

func TestCSP_NonceFailureKeepsFramingHeaders(t *testing.T) {
	t.Parallel()

	logger, hook := test.NewNullLogger()
	for _, mode := range []string{CSPModeReportOnly, CSPModeEnforce} {
		rec, nonce := serveCSP(t, CSPOptions{Mode: mode, Logger: logger, nonce: func() (string, error) {
			return "", io.ErrUnexpectedEOF
		}}, httptest.NewRequest(http.MethodGet, "/login", nil))
		h := rec.Header()
		assert.Empty(t, nonce, "mode %q", mode)
		assert.Empty(t, h.Get("Content-Security-Policy-Report-Only"), "mode %q", mode)
		assert.Equal(t, []string{framingOnlyPolicy}, h.Values("Content-Security-Policy"), "mode %q", mode)
		assert.Equal(t, "SAMEORIGIN", h.Get("X-Frame-Options"), "mode %q", mode)
	}
	assert.Len(t, hook.AllEntries(), 2)
}

// A handler's own Content-Security-Policy (e.g. a sandboxed file download)
// replaces the framing-only one; X-Frame-Options still forbids cross-origin
// framing. The exact value catches a middleware writing after the handler.
func TestCSP_HandlerPolicyIsKept(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{CSPModeReportOnly, CSPModeEnforce, CSPModeOff} {
		h := CSP(CSPOptions{Mode: mode, Registerer: prometheus.NewRegistry()})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Security-Policy", "sandbox")
			_, _ = io.WriteString(w, "file")
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/uploads/42", nil))
		assert.Equal(t, []string{"sandbox"}, rec.Header().Values("Content-Security-Policy"), "mode %q", mode)
		assert.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"), "mode %q", mode)
	}
}

// An enforcing policy an outer middleware set before CSP runs is kept, and
// the middleware's policies are added beside it: browsers enforce every
// Content-Security-Policy, so the response is at least as restrictive as
// either. The framing-only policy is not added when one already declares
// frame-ancestors.
func TestCSP_KeepsPolicyAnOuterMiddlewareSet(t *testing.T) {
	t.Parallel()

	const outer = "default-src 'none'"
	const outerFraming = "default-src 'none'; frame-ancestors 'none'"
	serve := func(mode string, preset ...string) http.Header {
		var nonce string
		h := CSP(CSPOptions{Mode: mode, Registerer: prometheus.NewRegistry()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nonce = templ.GetNonce(r.Context())
		}))
		rec := httptest.NewRecorder()
		for _, value := range preset {
			rec.Header().Add("Content-Security-Policy", value)
		}
		rec.Header().Set("X-Frame-Options", "DENY")
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))
		if nonce != "" {
			rec.Header().Set("X-Test-Nonce", nonce)
		}
		return rec.Header()
	}
	for _, mode := range []string{CSPModeReportOnly, CSPModeOff} {
		h := serve(mode, outer)
		assert.Equal(t, []string{outer, framingOnlyPolicy}, h.Values("Content-Security-Policy"), "mode %q", mode)
		assert.Equal(t, "DENY", h.Get("X-Frame-Options"), "mode %q", mode)

		h = serve(mode, outerFraming)
		assert.Equal(t, []string{outerFraming}, h.Values("Content-Security-Policy"), "mode %q", mode)

		h = serve(mode, "script-src 'self', FRAME-ANCESTORS https://a.test")
		assert.Equal(t, []string{"script-src 'self', FRAME-ANCESTORS https://a.test"}, h.Values("Content-Security-Policy"), "mode %q", mode)
	}
	for _, preset := range []string{outer, outerFraming} {
		h := serve(CSPModeEnforce, preset)
		assert.Equal(t, []string{preset, CSPPolicy(h.Get("X-Test-Nonce"), nil)}, h.Values("Content-Security-Policy"))
		assert.Equal(t, "DENY", h.Get("X-Frame-Options"))
	}
}

// Two stacked instances send one page policy, whose nonce is the one
// templates read.
func TestCSP_StackedInstancesSendOnePolicy(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{CSPModeReportOnly, CSPModeEnforce, CSPModeOff} {
		var nonce string
		inner := CSP(CSPOptions{Mode: mode, Registerer: prometheus.NewRegistry()})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			nonce = templ.GetNonce(r.Context())
		}))
		outer := CSP(CSPOptions{Mode: mode, Registerer: prometheus.NewRegistry()})(inner)
		rec := httptest.NewRecorder()
		outer.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))
		h := rec.Header()
		switch mode {
		case CSPModeEnforce:
			assert.Equal(t, []string{CSPPolicy(nonce, nil)}, h.Values("Content-Security-Policy"))
		case CSPModeReportOnly:
			assert.Equal(t, []string{framingOnlyPolicy}, h.Values("Content-Security-Policy"))
			assert.Equal(t, []string{CSPPolicy(nonce, nil)}, h.Values("Content-Security-Policy-Report-Only"))
		default:
			assert.Equal(t, []string{framingOnlyPolicy}, h.Values("Content-Security-Policy"))
		}
		assert.Len(t, h.Values("Reporting-Endpoints"), map[bool]int{true: 0, false: 1}[mode == CSPModeOff], mode)
	}
}

// A nonce placed in the context by other code is not a CSP instance: the
// page still gets its policy and framing headers.
func TestCSP_ForeignNonceDoesNotSkipThePolicy(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{CSPModeReportOnly, CSPModeEnforce} {
		var nonce string
		h := CSP(CSPOptions{Mode: mode, Registerer: prometheus.NewRegistry()})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			nonce = templ.GetNonce(r.Context())
		}))
		req := httptest.NewRequest(http.MethodGet, "/login", nil)
		req = req.WithContext(templ.WithNonce(req.Context(), "foreign"))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assert.NotEqual(t, "foreign", nonce, mode)
		assert.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"), mode)
		assert.NotEmpty(t, rec.Header().Values("Content-Security-Policy"), mode)
	}
}

// Skipped prefixes leave the response to an inner middleware that sets its
// own policy only when none is present. A framing policy leaking in from CSP
// would be kept by that set-if-absent rule and replace the sandbox.
func TestCSP_SkipPrefixLeavesPolicyToInnerSetIfAbsent(t *testing.T) {
	t.Parallel()

	const sandbox = "sandbox; default-src 'none'"
	setIfAbsent := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if w.Header().Get("Content-Security-Policy") == "" {
				w.Header().Set("Content-Security-Policy", sandbox)
			}
			next.ServeHTTP(w, r)
		})
	}
	for _, mode := range []string{CSPModeReportOnly, CSPModeEnforce, CSPModeOff} {
		chain := CSP(CSPOptions{Mode: mode, SkipPrefixes: []string{"/static/"}, Registerer: prometheus.NewRegistry()})(
			setIfAbsent(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "<svg/>")
			})))
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/a.svg", nil))
		h := rec.Header()
		assert.Equal(t, []string{sandbox}, h.Values("Content-Security-Policy"), "mode %q", mode)
		assert.Empty(t, h.Get("X-Frame-Options"), "mode %q", mode)
		assert.Empty(t, h.Get("Content-Security-Policy-Report-Only"), "mode %q", mode)
	}
}

// Both report formats are logged and counted, with query strings stripped.
func TestCSP_ReportEndpointLogsAndCounts(t *testing.T) {
	t.Parallel()

	h, hook, reg := newReportHandler(t, CSPOptions{})

	legacy := `{"csp-report":{"document-uri":"https://app.example.test/users?token=secret","violated-directive":"script-src-elem","effective-directive":"script-src-elem","blocked-uri":"inline","source-file":"https://app.example.test/users?x=1","line-number":12}}`
	req := httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader(legacy))
	req.Header.Set("Content-Type", "application/csp-report")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNoContent, rec.Code)

	modern := `[{"type":"csp-violation","body":{"documentURL":"https://app.example.test/a?b=c","effectiveDirective":"script-src-elem","blockedURL":"https://evil.example.test/x.js?q=1","lineNumber":3}},{"type":"deprecation","body":{}}]`
	req = httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader(modern))
	req.Header.Set("Content-Type", "application/reports+json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNoContent, rec.Code)

	assert.InDelta(t, 2, counterValue(t, reg, "csp_violations_total", "directive", "script-src-elem"), 0)
	entries := hook.AllEntries()
	require.Len(t, entries, 2)
	assert.Equal(t, logrus.WarnLevel, entries[0].Level)
	assert.Equal(t, "csp violation", entries[0].Message)
	assert.Equal(t, "https://app.example.test/users", entries[0].Data["document_uri"])
	assert.Equal(t, "https://app.example.test/users", entries[0].Data["source_file"])
	assert.Equal(t, 12, entries[0].Data["line"])
	assert.Equal(t, "https://evil.example.test/x.js", entries[1].Data["blocked_uri"])
}

func TestCSP_ReportEndpointRejectsBadRequests(t *testing.T) {
	t.Parallel()

	h, hook, _ := newReportHandler(t, CSPOptions{})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, CSPReportPath, nil))
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	assert.Equal(t, http.MethodPost, rec.Header().Get("Allow"))

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader("not json")))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	body := `{"csp-report":{"blocked-uri":"` + strings.Repeat("a", 64<<10) + `"}}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, CSPReportPath, bytes.NewBufferString(body)))
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)

	assert.Empty(t, hook.AllEntries())
}

func TestCSP_ReportEndpointHasNoPageHeaders(t *testing.T) {
	t.Parallel()

	h, _, _ := newReportHandler(t, CSPOptions{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader(`{"csp-report":{"effective-directive":"frame-ancestors"}}`)))
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, rec.Header().Get("Content-Security-Policy"))
	assert.Empty(t, rec.Header().Get("X-Frame-Options"))
}

func TestCSPDirectiveLabelBoundsCardinality(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "script-src", cspDirectiveLabel("script-src 'self'"))
	assert.Equal(t, "frame-ancestors", cspDirectiveLabel(" Frame-Ancestors "))
	assert.Equal(t, "other", cspDirectiveLabel("x\"} 1\nfake_metric"))
	assert.Equal(t, "other", cspDirectiveLabel(""))
	assert.Equal(t, "other", cspDirectiveLabel("aab"))
	assert.Equal(t, "other", cspDirectiveLabel("zzz-src"))
}

// A Reporting API array under 16 KiB can pack hundreds of reports; the
// endpoint caps processed reports per request without rejecting the delivery.
func TestCSP_ReportEndpointCapsReportsPerRequest(t *testing.T) {
	t.Parallel()

	h, hook, reg := newReportHandler(t, CSPOptions{})
	items := make([]string, 25)
	for i := range items {
		items[i] = `{"type":"csp-violation","body":{"effectiveDirective":"script-src","blockedURL":"inline","documentURL":"https://app.example.test/a"}}`
	}
	req := httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader("["+strings.Join(items, ",")+"]"))
	req.Header.Set("Content-Type", "application/reports+json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusNoContent, rec.Code)
	assert.Len(t, hook.AllEntries(), cspReportMaxPerRequest)
	assert.InDelta(t, 15, counterValue(t, reg, "csp_reports_dropped_total", "reason", "batch_limit"), 0)
}

// Untrusted fields are truncated on UTF-8 rune boundaries; multi-byte runes
// prove the cut does not split a rune.
func TestCSP_ReportEndpointTruncatesLongFields(t *testing.T) {
	t.Parallel()

	h, hook, _ := newReportHandler(t, CSPOptions{})
	body := fmt.Sprintf(
		`{"csp-report":{"effective-directive":%q,"blocked-uri":%q,"document-uri":%q,"source-file":%q,"line-number":7}}`,
		strings.Repeat("д", 400),
		"https://evil.example.test/"+strings.Repeat("б", 400)+"?token=secret",
		"https://app.example.test/"+strings.Repeat("a", 400),
		"https://app.example.test/assets/"+strings.Repeat("s", 400),
	)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader(body)))

	require.Equal(t, http.StatusNoContent, rec.Code)
	entries := hook.AllEntries()
	require.Len(t, entries, 1)
	for _, field := range []string{"violated_directive", "blocked_uri", "document_uri", "source_file"} {
		val, ok := entries[0].Data[field].(string)
		require.True(t, ok, field)
		assert.True(t, utf8.ValidString(val), "%s must remain valid UTF-8", field)
		assert.Equal(t, cspReportMaxFieldRunes, utf8.RuneCountInString(val), "%s must be truncated", field)
	}
	assert.NotContains(t, entries[0].Data["blocked_uri"], "token=secret")
}

// Bursts are limited per IP and globally while still answering 204, and
// tokens refill as the injected clock advances.
func TestCSP_ReportEndpointRateLimitsExcessReports(t *testing.T) {
	t.Parallel()

	payload := `{"csp-report":{"effective-directive":"script-src","blocked-uri":"inline","document-uri":"https://app.example.test/"}}`
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	send := func(t *testing.T, h http.Handler, remoteAddr string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader(payload))
		req.RemoteAddr = remoteAddr
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusNoContent, rec.Code)
	}

	t.Run("per-IP burst", func(t *testing.T) {
		t.Parallel()
		now := baseTime
		h, hook, reg := newReportHandler(t, CSPOptions{now: func() time.Time { return now }})
		for range 30 {
			send(t, h, "198.51.100.10:12345")
		}
		assert.Len(t, hook.AllEntries(), cspReportPerIPBurst)
		assert.InDelta(t, 30-cspReportPerIPBurst, counterValue(t, reg, "csp_reports_dropped_total", "reason", "rate_limit"), 0)
	})

	t.Run("global burst across distinct IPs", func(t *testing.T) {
		t.Parallel()
		now := baseTime
		h, hook, reg := newReportHandler(t, CSPOptions{now: func() time.Time { return now }})
		for i := range 80 {
			send(t, h, fmt.Sprintf("198.51.100.%d:12345", i+1))
		}
		assert.Len(t, hook.AllEntries(), cspReportGlobalBurst)
		assert.InDelta(t, 80-cspReportGlobalBurst, counterValue(t, reg, "csp_reports_dropped_total", "reason", "rate_limit"), 0)
	})

	t.Run("per-IP refill", func(t *testing.T) {
		t.Parallel()
		now := baseTime
		h, hook, _ := newReportHandler(t, CSPOptions{now: func() time.Time { return now }})
		for range cspReportPerIPBurst + 2 {
			send(t, h, "198.51.100.20:12345")
		}
		require.Len(t, hook.AllEntries(), cspReportPerIPBurst)

		// 1 second at 5 tokens/sec refills exactly 5 tokens.
		now = now.Add(time.Second)
		for range 7 {
			send(t, h, "198.51.100.20:12345")
		}
		assert.Len(t, hook.AllEntries(), cspReportPerIPBurst+5)
	})

	t.Run("global refill", func(t *testing.T) {
		t.Parallel()
		now := baseTime
		h, hook, _ := newReportHandler(t, CSPOptions{now: func() time.Time { return now }})
		next := 1
		sendDistinct := func() {
			send(t, h, fmt.Sprintf("198.51.101.%d:12345", next))
			next++
		}
		for range cspReportGlobalBurst + 2 {
			sendDistinct()
		}
		require.Len(t, hook.AllEntries(), cspReportGlobalBurst)

		// 250ms at 20 tokens/sec refills exactly 5 global tokens.
		now = now.Add(250 * time.Millisecond)
		for range 7 {
			sendDistinct()
		}
		assert.Len(t, hook.AllEntries(), cspReportGlobalBurst+5)
	})
}

func TestCSPReportLimiterEvictsWhenFull(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newCSPReportLimiter(func() time.Time { return now })
	l.global = newCSPTokenBucket(1e9, 1e9, now)
	for i := range cspReportMaxTrackedIPs + 10 {
		now = now.Add(time.Millisecond)
		require.True(t, l.allow(fmt.Sprintf("ip-%d", i)))
	}
	assert.LessOrEqual(t, len(l.perIP), cspReportMaxTrackedIPs)
}

// Building the middleware twice on one registerer (two apps in one process,
// repeated construction in tests) reuses the counters instead of panicking.
func TestCSP_RepeatedConstructionSharesCounters(t *testing.T) {
	t.Parallel()

	reg := prometheus.NewRegistry()
	report := `{"csp-report":{"effective-directive":"img-src"}}`
	for range 2 {
		var h http.Handler
		require.NotPanics(t, func() {
			logger, _ := test.NewNullLogger()
			h = CSP(CSPOptions{Registerer: reg, Logger: logger})(http.NotFoundHandler())
		})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader(report)))
		require.Equal(t, http.StatusNoContent, rec.Code)
	}
	assert.InDelta(t, 2, counterValue(t, reg, "csp_violations_total", "directive", "img-src"), 0)

	other := prometheus.NewRegistry()
	require.NotPanics(t, func() { CSP(CSPOptions{Registerer: other}) })
	assert.InDelta(t, 0, counterValue(t, other, "csp_violations_total", "directive", "img-src"), 0)
}

func TestCSP_ConflictingRegistrationFallsBackToUnregisteredCounters(t *testing.T) {
	t.Parallel()

	conflicts := map[string]prometheus.Collector{
		"counter":         prometheus.NewCounter(prometheus.CounterOpts{Name: "csp_violations_total", Help: "other"}),
		"different label": prometheus.NewCounterVec(prometheus.CounterOpts{Name: "csp_violations_total", Help: "other"}, []string{"app"}),
	}
	for name, existing := range conflicts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reg := prometheus.NewRegistry()
			reg.MustRegister(existing)
			logger, hook := test.NewNullLogger()
			var h http.Handler
			require.NotPanics(t, func() {
				h = CSP(CSPOptions{Registerer: reg, Logger: logger})(http.NotFoundHandler())
			})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, CSPReportPath, strings.NewReader(`{"csp-report":{"effective-directive":"img-src"}}`)))
			assert.Equal(t, http.StatusNoContent, rec.Code)
			var warned bool
			for _, entry := range hook.AllEntries() {
				if entry.Level == logrus.WarnLevel && strings.Contains(entry.Message, "csp_violations_total") {
					warned = true
				}
			}
			assert.True(t, warned, "the conflict is logged")
		})
	}
}
