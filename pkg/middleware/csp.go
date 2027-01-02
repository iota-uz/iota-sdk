package middleware

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
)

// CSPReportPath receives browser CSP violation reports. The CSP middleware
// answers it itself, so it responds before authentication. A CSRF middleware
// mounted ahead of CSP must exempt it: browsers send reports without a token.
const CSPReportPath = "/__csp-report"

// CSP delivery modes.
const (
	CSPModeReportOnly = "report-only"
	CSPModeEnforce    = "enforce"
	CSPModeOff        = "off"
)

// CSPFramingPolicy is the enforcing Content-Security-Policy sent in
// report-only and off modes. Browsers ignore frame-ancestors inside
// Content-Security-Policy-Report-Only, so framing needs a blocking header of
// its own; it carries nothing else, so the script policy stays report-only.
const CSPFramingPolicy = "frame-ancestors 'self'"

// cspReportMaxBytes bounds one report body. A browser report is well under
// 2 KiB; the endpoint is unauthenticated, so anything larger is refused.
const cspReportMaxBytes = 16 << 10

// Bounds on unauthenticated report ingestion, so reports cannot flood logs.
const (
	cspReportMaxPerRequest = 10
	cspReportMaxFieldRunes = 256
	cspReportPerIPRate     = 5.0
	cspReportPerIPBurst    = 20
	cspReportGlobalRate    = 20.0
	cspReportGlobalBurst   = 60
	cspReportMaxTrackedIPs = 1024
	cspReportIPIdleTTL     = 5 * time.Minute
)

// CSPOptions configures the CSP middleware.
type CSPOptions struct {
	// Mode is CSPModeReportOnly (default when empty or unknown),
	// CSPModeEnforce or CSPModeOff.
	Mode string
	// ExtraOrigins are external origins pages load scripts from and connect
	// to. Only scheme://host[:port] of each entry is kept.
	ExtraOrigins []string
	// ExtraFrameOrigins adds explicit HTTP(S) origins to frame-src alongside
	// 'self'. Only scheme://host[:port] of each entry is kept. Wildcards
	// are ignored.
	ExtraFrameOrigins []string
	// SkipPrefixes are path prefixes whose responses get no page policy and
	// no framing headers, e.g. raw uploaded files that carry their own
	// sandbox policy.
	SkipPrefixes []string
	// Logger receives violation reports; defaults to the logrus standard logger.
	Logger *logrus.Logger
	// Registerer receives the violation counters; defaults to
	// prometheus.DefaultRegisterer. Registering on the same registerer more
	// than once reuses the counters already there.
	Registerer prometheus.Registerer

	nonce func() (string, error)
	now   func() time.Time
}

// CSP issues a per-request script nonce (readable in templates through
// templ.GetNonce), sends the page Content-Security-Policy in the configured
// mode, adds nosniff and Referrer-Policy defaults, and serves CSPReportPath.
//
// Framing is restricted to the page's own origin in every mode, independent
// of the script policy rollout: X-Frame-Options: SAMEORIGIN plus an enforcing
// Content-Security-Policy: frame-ancestors 'self' (in enforce mode the full
// policy carries the directive instead). Headers an outer middleware already
// set are kept: X-Frame-Options stays as it is, and the middleware's policies
// are added beside an existing Content-Security-Policy, the framing-only one
// only when no existing policy declares frame-ancestors. A request another
// CSP instance already handled (it marks the context with a key only this
// package sets, beside the nonce) is left as it is; a nonce set by other
// code does not count. Headers are set
// before the handler runs, so a handler that sets its own
// Content-Security-Policy replaces them.
//
// If a conflicting metric already holds a counter's name on opts.Registerer,
// the counter stays unregistered and a warning is logged.
func CSP(opts CSPOptions) mux.MiddlewareFunc {
	mode := normalizeCSPMode(opts.Mode)
	logger := opts.Logger
	if logger == nil {
		logger = logrus.StandardLogger()
	}
	registerer := opts.Registerer
	if registerer == nil {
		registerer = prometheus.DefaultRegisterer
	}
	metrics := newCSPMetrics(registerer, logger)
	origins := cspOrigins(opts.ExtraOrigins, func(u *url.URL) string { return u.Host })
	frameOrigins := cspOrigins(opts.ExtraFrameOrigins, cspFrameHost)
	skip := append([]string(nil), opts.SkipPrefixes...)
	nonceFunc := opts.nonce
	if nonceFunc == nil {
		nonceFunc = newCSPNonce
	}
	reports := &cspReportHandler{logger: logger, metrics: metrics, limiter: newCSPReportLimiter(opts.now)}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == CSPReportPath {
				reports.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			if h.Get("X-Content-Type-Options") == "" {
				h.Set("X-Content-Type-Options", "nosniff")
			}
			if h.Get("Referrer-Policy") == "" {
				h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			}
			// A CSP mounted further out already sent its policy and nonce;
			// a second policy with another nonce would block every script.
			if cspHasAnyPrefix(r.URL.Path, skip) || r.Context().Value(cspHandledKey{}) != nil {
				next.ServeHTTP(w, r)
				return
			}
			if h.Get("X-Frame-Options") == "" {
				h.Set("X-Frame-Options", "SAMEORIGIN")
			}
			// An enforcing policy an outer middleware already set is kept:
			// every enforcing policy applies, so adding one only restricts.
			addFraming := func() {
				if !cspDeclares(h.Values("Content-Security-Policy"), "frame-ancestors") {
					h.Add("Content-Security-Policy", CSPFramingPolicy)
				}
			}
			if mode == CSPModeOff {
				addFraming()
				next.ServeHTTP(w, r)
				return
			}
			nonce, err := nonceFunc()
			if err != nil {
				// A script policy without a nonce would block every inline
				// script in enforce mode; framing protection stays.
				logger.WithError(err).Error("csp nonce generation failed")
				addFraming()
				next.ServeHTTP(w, r)
				return
			}
			if mode == CSPModeEnforce {
				h.Add("Content-Security-Policy", cspPolicy(nonce, origins, frameOrigins))
			} else {
				addFraming()
				h.Add("Content-Security-Policy-Report-Only", cspPolicy(nonce, origins, frameOrigins))
			}
			h.Add("Reporting-Endpoints", `csp="`+CSPReportPath+`"`)
			next.ServeHTTP(w, r.WithContext(context.WithValue(templ.WithNonce(r.Context(), nonce), cspHandledKey{}, true)))
		})
	}
}

// CSPPolicy renders the page policy for one nonce. Alpine's standard build
// evaluates attribute expressions with new Function, hence 'unsafe-eval';
// Tailwind, Alpine and htmx write inline styles, hence style-src
// 'unsafe-inline'. extraOrigins are inserted verbatim; CSP reduces
// CSPOptions.ExtraOrigins to bare origins when rendering its own policy.
func CSPPolicy(nonce string, extraOrigins []string) string {
	return cspPolicy(nonce, extraOrigins, nil)
}

func cspPolicy(nonce string, extraOrigins, frameOrigins []string) string {
	extra := ""
	if len(extraOrigins) > 0 {
		extra = " " + strings.Join(extraOrigins, " ")
	}
	directives := []string{
		"default-src 'self'",
		"script-src 'self' 'nonce-" + nonce + "' 'unsafe-eval'" + extra,
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob: https:",
		"font-src 'self' data:",
		"connect-src 'self' ws: wss:" + extra,
	}
	if len(frameOrigins) > 0 {
		directives = append(directives, "frame-src 'self' "+strings.Join(frameOrigins, " "))
	}
	directives = append(directives,
		"frame-ancestors 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"report-uri "+CSPReportPath,
		"report-to csp",
	)
	return strings.Join(directives, "; ")
}

// cspDeclares reports whether any of policies, each one header value that may
// hold several comma-separated policies, declares directive.
func cspDeclares(policies []string, directive string) bool {
	for _, value := range policies {
		for _, policy := range strings.Split(value, ",") {
			for _, d := range strings.Split(policy, ";") {
				fields := strings.Fields(d)
				if len(fields) > 0 && strings.EqualFold(fields[0], directive) {
					return true
				}
			}
		}
	}
	return false
}

// cspHandledKey marks a request context a CSP instance has sent its page
// policy for.
type cspHandledKey struct{}

func normalizeCSPMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case CSPModeEnforce:
		return CSPModeEnforce
	case CSPModeOff:
		return CSPModeOff
	default:
		return CSPModeReportOnly
	}
}

// cspOrigins keeps only scheme://host[:port] of each configured URL, so a
// configured path or a stray quote cannot alter the policy grammar.
func cspOrigins(raw []string, normalizeHost func(*url.URL) string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		u, err := url.Parse(strings.TrimSpace(value))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			continue
		}
		if strings.ContainsAny(u.Host, " ;'\",") {
			continue
		}
		host := normalizeHost(u)
		if host == "" {
			continue
		}
		origin := u.Scheme + "://" + host
		if !seen[origin] {
			seen[origin] = true
			out = append(out, origin)
		}
	}
	return out
}

var cspFrameHostPattern = regexp.MustCompile(`^[a-z0-9.-]+$`)

func cspFrameHost(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if strings.HasPrefix(u.Host, "[") || !cspFrameHostPattern.MatchString(host) {
		return ""
	}
	if port := u.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return ""
		}
		if (u.Scheme == "http" && number == 80) || (u.Scheme == "https" && number == 443) {
			return host
		}
		return host + ":" + strconv.FormatUint(number, 10)
	}
	return host
}

func newCSPNonce() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func cspHasAnyPrefix(p string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if prefix != "" && strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

type cspMetrics struct {
	violations *prometheus.CounterVec
	dropped    *prometheus.CounterVec
}

func newCSPMetrics(reg prometheus.Registerer, logger *logrus.Logger) cspMetrics {
	return cspMetrics{
		violations: registerCounterVec(reg, logger, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "csp_violations_total",
			Help: "Content-Security-Policy violations reported by browsers, by effective directive.",
		}, []string{"directive"})),
		dropped: registerCounterVec(reg, logger, prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "csp_reports_dropped_total",
			Help: "Content-Security-Policy violation reports dropped before logging, by reason.",
		}, []string{"reason"})),
	}
}

// registerCounterVec registers c, or reuses the identical counter already
// registered. A conflicting metric of the same name (another type or other
// labels, registered by the application) leaves c unregistered: the
// middleware still works, its counts are not exported, and the conflict is
// logged.
func registerCounterVec(reg prometheus.Registerer, logger *logrus.Logger, c *prometheus.CounterVec) *prometheus.CounterVec {
	err := reg.Register(c)
	if err == nil {
		return c
	}
	var already prometheus.AlreadyRegisteredError
	if errors.As(err, &already) {
		if existing, ok := already.ExistingCollector.(*prometheus.CounterVec); ok {
			return existing
		}
	}
	logger.WithError(err).Warn("csp metrics not exported: a conflicting metric is registered (csp_violations_total, csp_reports_dropped_total)")
	return c
}

// cspViolation is the common subset of the legacy report-uri body
// ({"csp-report":{...}}, kebab-case) and the Reporting API body
// ([{"type":"csp-violation","body":{...}}], camelCase).
type cspViolation struct {
	Directive  string
	BlockedURI string
	Document   string
	SourceFile string
	Line       int
}

type legacyCSPReport struct {
	Report struct {
		EffectiveDirective string `json:"effective-directive"`
		ViolatedDirective  string `json:"violated-directive"`
		BlockedURI         string `json:"blocked-uri"`
		DocumentURI        string `json:"document-uri"`
		SourceFile         string `json:"source-file"`
		LineNumber         int    `json:"line-number"`
	} `json:"csp-report"`
}

type reportingAPIReport struct {
	Type string `json:"type"`
	Body struct {
		EffectiveDirective string `json:"effectiveDirective"`
		BlockedURL         string `json:"blockedURL"`
		DocumentURL        string `json:"documentURL"`
		SourceFile         string `json:"sourceFile"`
		LineNumber         int    `json:"lineNumber"`
	} `json:"body"`
}

type cspReportHandler struct {
	logger  *logrus.Logger
	metrics cspMetrics
	limiter *cspReportLimiter
}

func (h *cspReportHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, cspReportMaxBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, http.StatusText(http.StatusRequestEntityTooLarge), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	violations, ok := parseCSPReports(body)
	if !ok {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	if len(violations) > cspReportMaxPerRequest {
		h.metrics.dropped.WithLabelValues("batch_limit").Add(float64(len(violations) - cspReportMaxPerRequest))
		violations = violations[:cspReportMaxPerRequest]
	}
	clientIP := cspClientIP(r)
	for _, v := range violations {
		if !h.limiter.allow(clientIP) {
			h.metrics.dropped.WithLabelValues("rate_limit").Inc()
			continue
		}
		h.metrics.violations.WithLabelValues(cspDirectiveLabel(v.Directive)).Inc()
		h.logger.WithFields(logrus.Fields{
			"violated_directive": cspTruncateRunes(v.Directive, cspReportMaxFieldRunes),
			"blocked_uri":        cspTruncateRunes(cspStripQuery(v.BlockedURI), cspReportMaxFieldRunes),
			"document_uri":       cspTruncateRunes(cspStripQuery(v.Document), cspReportMaxFieldRunes),
			"source_file":        cspTruncateRunes(cspStripQuery(v.SourceFile), cspReportMaxFieldRunes),
			"line":               v.Line,
		}).Warn("csp violation")
	}
	w.WriteHeader(http.StatusNoContent)
}

type cspTokenBucket struct {
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newCSPTokenBucket(rate float64, burst int, now time.Time) cspTokenBucket {
	return cspTokenBucket{rate: rate, burst: float64(burst), tokens: float64(burst), last: now}
}

func (b *cspTokenBucket) refill(now time.Time) {
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens += elapsed * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
		b.last = now
	}
}

// cspReportLimiter is an in-process token bucket per client IP plus a global
// one. It bounds log volume per instance; it is not a distributed limit.
type cspReportLimiter struct {
	mu     sync.Mutex
	now    func() time.Time
	global cspTokenBucket
	perIP  map[string]*cspTokenBucket
}

func newCSPReportLimiter(now func() time.Time) *cspReportLimiter {
	if now == nil {
		now = time.Now
	}
	return &cspReportLimiter{
		now:    now,
		global: newCSPTokenBucket(cspReportGlobalRate, cspReportGlobalBurst, now()),
		perIP:  make(map[string]*cspTokenBucket),
	}
}

func (l *cspReportLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	bucket, ok := l.perIP[ip]
	if !ok {
		if len(l.perIP) >= cspReportMaxTrackedIPs {
			l.evictLocked(now)
		}
		b := newCSPTokenBucket(cspReportPerIPRate, cspReportPerIPBurst, now)
		bucket = &b
		l.perIP[ip] = bucket
	}
	bucket.refill(now)
	l.global.refill(now)
	if bucket.tokens < 1 || l.global.tokens < 1 {
		return false
	}
	bucket.tokens--
	l.global.tokens--
	return true
}

func (l *cspReportLimiter) evictLocked(now time.Time) {
	for k, b := range l.perIP {
		if now.Sub(b.last) >= cspReportIPIdleTTL {
			delete(l.perIP, k)
		}
	}
	if len(l.perIP) < cspReportMaxTrackedIPs {
		return
	}
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, b := range l.perIP {
		if first || b.last.Before(oldestTime) {
			oldestKey = k
			oldestTime = b.last
			first = false
		}
	}
	if !first {
		delete(l.perIP, oldestKey)
	}
}

// cspClientIP keys the limiter on the connection peer, not on forwarded
// headers an unauthenticated client controls.
func cspClientIP(r *http.Request) string {
	addr := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(addr); err == nil && host != "" {
		return host
	}
	return addr
}

func cspTruncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || len(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}

func parseCSPReports(body []byte) ([]cspViolation, bool) {
	trimmed := strings.TrimSpace(string(body))
	if strings.HasPrefix(trimmed, "[") {
		var reports []reportingAPIReport
		if err := json.Unmarshal(body, &reports); err != nil {
			return nil, false
		}
		out := make([]cspViolation, 0, len(reports))
		for _, rep := range reports {
			if rep.Type != "csp-violation" {
				continue
			}
			out = append(out, cspViolation{
				Directive:  rep.Body.EffectiveDirective,
				BlockedURI: rep.Body.BlockedURL,
				Document:   rep.Body.DocumentURL,
				SourceFile: rep.Body.SourceFile,
				Line:       rep.Body.LineNumber,
			})
		}
		return out, true
	}
	var legacy legacyCSPReport
	if err := json.Unmarshal(body, &legacy); err != nil {
		return nil, false
	}
	directive := legacy.Report.EffectiveDirective
	if directive == "" {
		directive = legacy.Report.ViolatedDirective
	}
	return []cspViolation{{
		Directive:  directive,
		BlockedURI: legacy.Report.BlockedURI,
		Document:   legacy.Report.DocumentURI,
		SourceFile: legacy.Report.SourceFile,
		Line:       legacy.Report.LineNumber,
	}}, true
}

// cspDirectiveNames are the only metric labels: the directive comes from an
// unauthenticated body, so anything outside this fixed set becomes "other"
// and the label cardinality stays bounded.
var cspDirectiveNames = map[string]bool{
	"default-src": true, "script-src": true, "script-src-elem": true, "script-src-attr": true,
	"style-src": true, "style-src-elem": true, "style-src-attr": true, "img-src": true,
	"font-src": true, "connect-src": true, "media-src": true, "object-src": true,
	"frame-src": true, "child-src": true, "worker-src": true, "manifest-src": true,
	"frame-ancestors": true, "base-uri": true, "form-action": true, "trusted-types": true,
	"require-trusted-types-for": true, "sandbox": true,
}

func cspDirectiveLabel(directive string) string {
	name := strings.ToLower(strings.TrimSpace(directive))
	if i := strings.IndexByte(name, ' '); i >= 0 {
		name = name[:i]
	}
	if !cspDirectiveNames[name] {
		return "other"
	}
	return name
}

// cspStripQuery drops query and fragment: report URLs can carry tokens or
// personal data in their query strings.
func cspStripQuery(raw string) string {
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		return raw[:i]
	}
	return raw
}
