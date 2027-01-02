// Package middleware provides this package.
package middleware

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorlog"
)

type LoggerOptions struct {
	LogRequestBody  bool
	LogResponseBody bool
	MaxBodyLength   int
	RedactHeaders   []string
	RedactKeys      []string
}

func NewLoggerOptions(logRequestBody bool, logResponseBody bool, maxBodyLength int) LoggerOptions {
	return LoggerOptions{
		LogRequestBody:  logRequestBody,
		LogResponseBody: logResponseBody,
		MaxBodyLength:   maxBodyLength,
	}
}

func DefaultLoggerOptions() LoggerOptions {
	return NewLoggerOptions(true, true, 512)
}

type responseCaptureWriter struct {
	*statusCaptureWriter
	body *bytes.Buffer
}

func (w *responseCaptureWriter) Write(b []byte) (int, error) {
	w.markStatus(http.StatusOK)
	w.body.Write(b)
	return w.ResponseWriter.Write(b)
}

func wrapResponseWriter(w http.ResponseWriter) *responseCaptureWriter {
	return &responseCaptureWriter{
		statusCaptureWriter: wrapStatusCaptureWriter(w),
		body:                &bytes.Buffer{},
	}
}

func getRequestID(r *http.Request, cfg *headers.Config) string {
	if len(r.Header.Get(cfg.RequestID)) > 0 {
		return r.Header.Get(cfg.RequestID)
	}
	return uuid.New().String()
}

var tracer = otel.Tracer("iota-sdk-middleware")

type redactionKeysContextKey struct{}

func requestWithRedactionKeys(r *http.Request, extra []string) (*http.Request, []string) {
	inherited, _ := r.Context().Value(redactionKeysContextKey{}).([]string)
	keys := append(append([]string(nil), inherited...), extra...)
	return r.WithContext(context.WithValue(r.Context(), redactionKeysContextKey{}, keys)), keys
}

// TracedMiddleware inherits WithLogger's policy. Pass options when tracing wraps WithLogger.
func TracedMiddleware(name string, options ...LoggerOptions) mux.MiddlewareFunc {
	var extra []string
	for _, opts := range options {
		extra = append(extra, opts.RedactKeys...)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r, keys := requestWithRedactionKeys(r, extra)
			propagator := propagation.TraceContext{}
			ctx := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))

			ctx, span := tracer.Start(
				ctx,
				"middleware."+name,
				trace.WithAttributes(
					attribute.String("middleware.name", name),
					attribute.String("http.method", r.Method),
					attribute.String("http.url", redactURL(r.URL.String(), keys...)),
					attribute.String("http.host", r.Host),
				),
			)
			defer span.End()

			propagator.Inject(ctx, propagation.HeaderCarrier(r.Header))

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// splitHeaderList splits a header value on commas that are outside quoted strings.
func splitHeaderList(v string) []string {
	var parts []string
	var cur strings.Builder
	inQuote, escaped := false, false
	for _, c := range v {
		switch {
		case escaped:
			escaped = false
		case inQuote && c == '\\':
			escaped = true
		case c == '"':
			inQuote = !inQuote
		case c == ',' && !inQuote:
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteRune(c)
	}
	return append(parts, strings.TrimSpace(cur.String()))
}

// normalizeDuplicatedContentType collapses a Content-Type that repeats one byte-identical value
// ("application/json, application/json", or several header lines) into a single value, so a
// duplicated header is not mistaken for an unparsable one. Parameter values are case-sensitive
// (e.g. multipart boundaries), so any differing values are left untouched.
func normalizeDuplicatedContentType(h http.Header) string {
	values := h.Values("Content-Type")
	if len(values) == 0 {
		return ""
	}
	var unique string
	for _, v := range values {
		for _, part := range splitHeaderList(v) {
			if part == "" {
				continue
			}
			if unique != "" && unique != part {
				return h.Get("Content-Type")
			}
			unique = part
		}
	}
	if unique == "" {
		return h.Get("Content-Type")
	}
	h.Set("Content-Type", unique)
	return unique
}

func shouldLogBody(contentType string) bool {
	contentType = strings.ToLower(contentType)
	return strings.Contains(contentType, "application/json") ||
		strings.Contains(contentType, "application/x-www-form-urlencoded") ||
		strings.Contains(contentType, "application/xml") ||
		strings.Contains(contentType, "text/xml")
}

func WithLogger(logger *logrus.Logger, opts LoggerOptions, cfg *headers.Config) mux.MiddlewareFunc {
	resolver := clientIPResolver(cfg)
	var warnForwarded sync.Once
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				r, redactKeys := requestWithRedactionKeys(r, opts.RedactKeys)
				start := time.Now()
				requestID := getRequestID(r, cfg)
				clientIP := resolver.Resolve(r)
				if forwardedAddressUnused(r, cfg, clientIP) {
					warnForwarded.Do(func() {
						logger.WithField("peer", clientIP).Warn(
							"a forwarded client address was not used: check HTTP_TRUSTED_PROXIES and HTTP_HEADERS_REALIP if this peer is your proxy; logged once",
						)
					})
				}

				fieldsLogger := logger.WithFields(logrus.Fields{
					"request-id": requestID,
					"path":       redactURL(r.RequestURI, redactKeys...),
					"method":     r.Method,
				})

				fieldsLogger.WithFields(logrus.Fields{
					"timestamp":       start.UnixNano(),
					"host":            r.Host,
					"ip":              clientIP,
					"user-agent":      r.UserAgent(),
					"request-headers": formatHeaders(r.Header, opts.RedactHeaders...),
				}).Info("request started")

				reqContentType := normalizeDuplicatedContentType(r.Header)
				logReqBody := opts.LogRequestBody && shouldLogBody(reqContentType)
				isMutatingMethod := r.Method == http.MethodPost ||
					r.Method == http.MethodPut ||
					r.Method == http.MethodPatch ||
					r.Method == http.MethodDelete

				if isMutatingMethod && logReqBody && r.Body != nil {
					bodyBuf := new(bytes.Buffer)
					if _, err := io.Copy(bodyBuf, r.Body); err != nil {
						fieldsLogger.WithError(err).Error("failed to read request-body")
						http.Error(w, "failed to read request-body", http.StatusInternalServerError)
						return
					}
					r.Body = io.NopCloser(bytes.NewBuffer(bodyBuf.Bytes()))
					var requestBody interface{} = redactedValue
					if _, _, ctErr := mime.ParseMediaType(reqContentType); ctErr == nil {
						parsedBody, err := parseBodyForLog(bodyBuf.String(), reqContentType, redactKeys...)
						if err != nil {
							fieldsLogger.Error("failed to parse request-body")
							http.Error(w, "failed to parse request-body", http.StatusBadRequest)
							return
						}
						requestBody = parsedBody
					} else {
						// An unparsable content type must not refuse the request: log it redacted and pass through.
						fieldsLogger.WithError(ctErr).Warn("unparsable request content-type; request-body not parsed")
					}
					if mediaType, _, _ := mime.ParseMediaType(reqContentType); mediaType == "application/x-www-form-urlencoded" {
						err := r.ParseForm()
						r.Body = io.NopCloser(bytes.NewReader(bodyBuf.Bytes()))
						if err != nil {
							fieldsLogger.Error("failed to parse request form")
							http.Error(w, "failed to parse request form", http.StatusBadRequest)
							return
						}
					}
					fieldsLogger.WithField("request-body", requestBody).Info("request-body parsed")
				}

				propagator := propagation.TraceContext{}
				ctx := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))

				ctx, span := tracer.Start(
					ctx,
					"http.request",
					trace.WithAttributes(
						attribute.String("http.method", r.Method),
						attribute.String("http.url", redactURL(r.URL.String(), redactKeys...)),
						attribute.String("http.route", r.URL.Path),
						attribute.String("http.user_agent", r.UserAgent()),
						attribute.String("http.request_id", requestID),
						attribute.String("net.host.name", r.Host),
						attribute.String("net.peer.ip", clientIP),
					),
				)
				defer span.End()

				ctx = context.WithValue(ctx, constants.LoggerKey, fieldsLogger)
				ctx = context.WithValue(ctx, constants.RequestStart, start)

				propagator.Inject(ctx, propagation.HeaderCarrier(w.Header()))

				if spanContext := span.SpanContext(); spanContext.HasTraceID() {
					traceID := spanContext.TraceID().String()
					spanID := spanContext.SpanID().String()

					w.Header().Set("X-Trace-Id", traceID)
					w.Header().Set("X-Span-Id", spanID)

					fieldsLogger = fieldsLogger.WithFields(logrus.Fields{
						"trace-id": traceID,
						"span-id":  spanID,
					})
				}

				w.Header().Set("X-Request-Id", requestID)

				wrappedWriter := wrapResponseWriter(w)

				// Recover from panics, log them with full context, and return 500 error
				defer func() {
					if recovered := recover(); recovered != nil {
						// http.ErrAbortHandler is a sentinel panic used to cleanly
						// abort a request (e.g. reverse proxy client disconnect).
						// Not a real error — stop processing silently.
						if recovered == http.ErrAbortHandler {
							return
						}

						err := serrors.NewInternal("request handler panic").WithOp("middleware.Recover")
						panicFields := logrus.Fields{"status": http.StatusInternalServerError, "duration": time.Since(start), "panic": fmt.Sprint(recovered), "stack": string(debug.Stack()), "path": r.URL.Path, "method": r.Method}
						for _, attr := range serrorlog.Attributes(err, requestID) {
							panicFields[attr.Key] = attr.Value.Any()
						}
						logger.WithFields(panicFields).Error("panic recovered in request handler")

						// Set 500 status code so client receives proper HTTP response
						// Don't re-panic - instead write a proper error response
						if !wrappedWriter.statusWritten {
							http.Error(wrappedWriter, "Internal Server Error", http.StatusInternalServerError)
						}
					}
				}()

				next.ServeHTTP(wrappedWriter, r.WithContext(ctx))

				// Log the status code
				statusCode := wrappedWriter.Status()
				duration := time.Since(start)
				fieldsLogger.WithFields(logrus.Fields{
					"duration":         duration,
					"completed":        true,
					"status-code":      statusCode,
					"status-class":     statusCode / 100,
					"response-headers": formatHeaders(wrappedWriter.Header(), opts.RedactHeaders...),
				}).Info("request completed")

				span.SetAttributes(
					attribute.Int64("http.request_duration_ms", duration.Milliseconds()),
					attribute.Int("http.status_code", statusCode),
				)

				respContentType := wrappedWriter.Header().Get("Content-Type")
				if opts.LogResponseBody && shouldLogBody(respContentType) {
					fieldsLogger.WithField("response-body", parseBody(wrappedWriter.body.String(), respContentType, redactKeys...)).Info("response-body parsed")
				}
			},
		)
	}
}
