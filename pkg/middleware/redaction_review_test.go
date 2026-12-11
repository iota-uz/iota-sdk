package middleware

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestLoggerPreservesParsedFormAndReplay(t *testing.T) {
	var output bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&output)
	const body = "title=Submitted&short_title=Sub&password=private-password"
	handler := WithLogger(logger, DefaultLoggerOptions(), &headers.Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Submitted", r.Form.Get("title"))
		assert.Equal(t, "Sub", r.PostForm.Get("short_title"))
		assert.Equal(t, "private-password", r.PostForm.Get("password"))
		assert.Equal(t, "query-value", r.Form.Get("query"))
		replay, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, body, string(replay))
		w.WriteHeader(http.StatusOK)
	}))
	request := httptest.NewRequest(http.MethodPost, "/warehouse/units/1?query=query-value", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	require.NotContains(t, output.String(), "private-password")
}

func TestMiddlewareSpansShareRedactionKeys(t *testing.T) {
	previous := tracer
	defer func() { tracer = previous }()
	for _, outerTrace := range []bool{false, true} {
		recorder := tracetest.NewSpanRecorder()
		provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
		tracer = provider.Tracer("security-test")
		var output bytes.Buffer
		logger := logrus.New()
		logger.SetOutput(&output)
		opts := NewLoggerOptions(false, false, 0)
		opts.RedactKeys = []string{"pin"}
		var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
		if outerTrace {
			handler = TracedMiddleware("outer", opts)(WithLogger(logger, opts, &headers.Config{})(handler))
		} else {
			handler = WithLogger(logger, opts, &headers.Config{})(TracedMiddleware("inner")(handler))
		}
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/test?pin=private-pin&token=private-token&apiKey=private-key", nil))
		spans := recorder.Ended()
		require.Len(t, spans, 2)
		for _, span := range spans {
			found := false
			for _, attr := range span.Attributes() {
				if attr.Key == "http.url" {
					found = true
					require.NotContains(t, attr.Value.AsString(), "private-")
					require.Contains(t, attr.Value.AsString(), "REDACTED")
				}
			}
			require.True(t, found)
		}
		require.NotContains(t, output.String(), "private-")
		require.NoError(t, provider.Shutdown(context.Background()))
	}
}

func TestTransportURLHeadersWithoutBodies(t *testing.T) {
	var output bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&output)
	transport := NewLogTransport(logger, nil, false, false, "test")
	transport.Base = credentialTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://example.com/?start=private-referer", r.Header.Get("Referer"))
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"https://t.me/bot?start=private-location"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	req := httptest.NewRequest(http.MethodGet, "https://example.com/?api_key=private-query", nil)
	req.Header.Set("Referer", "https://example.com/?start=private-referer")
	resp, err := transport.RoundTrip(req)
	require.NoError(t, err)
	defer func() { require.NoError(t, resp.Body.Close()) }()
	require.Equal(t, "https://t.me/bot?start=private-location", resp.Header.Get("Location"))
	require.NotContains(t, output.String(), "private-")
}
