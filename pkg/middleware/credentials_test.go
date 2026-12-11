package middleware

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithLoggerCredentials(t *testing.T) {
	for _, opts := range []LoggerOptions{DefaultLoggerOptions(), NewLoggerOptions(true, true, 0), NewLoggerOptions(false, false, 0), NewLoggerOptions(true, false, 1), NewLoggerOptions(false, true, 1), {}} {
		for _, scheme := range []string{"Session", "Bearer"} {
			for _, contentType := range []string{"application/json", "application/x-www-form-urlencoded"} {
				t.Run(fmt.Sprintf("%v/%s/%s", opts, scheme, contentType), func(t *testing.T) {
					var output bytes.Buffer
					logger := logrus.New()
					logger.SetOutput(&output)
					logger.SetFormatter(&logrus.JSONFormatter{})
					body := `{"octo_secret":"fake-octo","nested":[{"client_secret":"fake-client","password":"fake-password","api_key":"fake-key","authorization":"fake-auth-body","signature":"fake-sign-body"}],"safe":"visible"}`
					if contentType != "application/json" {
						body = "octo_secret=fake-octo&client_secret=fake-client&password=fake-password&api_key=fake-key&authorization=fake-auth-body&signature=fake-sign-body&safe=visible"
					}
					req := httptest.NewRequest(http.MethodPost, "/test?sig=fake-sig&token=fake-query&safe=visible", strings.NewReader(body))
					req.Header.Set("Content-Type", contentType)
					req.Header.Set("Referer", "https://example.com/?start=fake-referer")
					for key, value := range map[string]string{"Authorization": scheme + " fake-auth", "Proxy-Authorization": "fake-proxy", "Cookie": "sid=fake-cookie", "X-Telegram-Bot-Api-Secret-Token": "fake-telegram", "X-Api-Key": "fake-api", "X-Password": "fake-header-pass", "X-Signature": "fake-header-sign"} {
						req.Header.Set(key, value)
					}
					handler := WithLogger(logger, opts, &headers.Config{RequestID: "X-Request-ID", RealIP: "X-Real-IP"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						got, err := io.ReadAll(r.Body)
						assert.NoError(t, err)
						assert.Equal(t, body, string(got))
						assert.Equal(t, scheme+" fake-auth", r.Header.Get("Authorization"))
						assert.Equal(t, "fake-query", r.URL.Query().Get("token"))
						w.Header().Set("Set-Cookie", "sid=fake-response-cookie")
						w.Header().Set("Location", "https://t.me/bot?start=fake-location")
						w.Header().Set("Content-Type", contentType)
						_, _ = io.WriteString(w, body)
					}))
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, req)
					require.Equal(t, http.StatusOK, w.Code)
					require.Equal(t, body, w.Body.String())
					require.NotContains(t, output.String(), "fake-")
					require.Contains(t, output.String(), "visible")
					require.Contains(t, output.String(), redactedValue)
				})
			}
		}
	}
}

type credentialTransport func(*http.Request) (*http.Response, error)

func (f credentialTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLogTransportCredentials(t *testing.T) {
	for _, contentType := range []string{"application/json", "application/x-www-form-urlencoded", "application/json; charset=utf-8"} {
		t.Run(contentType, func(t *testing.T) {
			var output bytes.Buffer
			logger := logrus.New()
			logger.SetOutput(&output)
			transport := NewLogTransport(logger, nil, true, true, "test")
			body := `{"octo_secret":"fake-octo","client_secret":"fake-client","password":"fake-password","nested":[{"key":"fake-key"}],"safe":"visible"}`
			if contentType == "application/x-www-form-urlencoded" {
				body = "octo_secret=fake-octo&client_secret=fake-client&password=fake-password&key=fake-key&safe=visible"
			}
			transport.Base = credentialTransport(func(r *http.Request) (*http.Response, error) {
				got, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, body, string(got))
				require.Equal(t, "Bearer fake-auth", r.Header.Get("Authorization"))
				return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Set-Cookie": {"sid=fake-cookie"}, "Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			req := httptest.NewRequest(http.MethodPost, "https://example.com/send?sig=fake-sig&token=fake-token", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer fake-auth")
			req.Header.Set("Content-Type", contentType)
			resp, err := transport.RoundTrip(req)
			require.NoError(t, err)
			defer func() { require.NoError(t, resp.Body.Close()) }()
			got, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Equal(t, body, string(got))
			require.NotContains(t, output.String(), "fake-")
			require.Contains(t, output.String(), "visible")
		})
	}
}

func TestRedactionExtensionsAndMalformedBodies(t *testing.T) {
	require.Equal(t, redactedValue, formatHeaders(http.Header{"X-Custom": {"private"}, "Authorization": {"private"}}, "custom")["X-Custom"])
	require.Equal(t, redactedValue, parseBody(`{"pin":"private","token":"private"}`, "application/json", "pin").(map[string]interface{})["pin"])
	for contentType, raw := range map[string]string{"application/json": `{"password":"private"`, "application/x-www-form-urlencoded": "password=%zzprivate"} {
		require.NotContains(t, fmt.Sprint(parseBody(raw, contentType)), "private")
	}
	require.NotContains(t, redactURL("/test?code=private&custom=private", "custom"), "private")
}

func TestSensitiveNames(t *testing.T) {
	for _, name := range []string{"sig", "SIGNATURE", "token", "code", "key", "password", "client_secret", "access_token", "api_key", "apiKey", "user_password", "x_signature"} {
		require.NotContains(t, redactURL("/test?"+name+"=private-value&safe=visible"), "private-value", name)
	}
	for _, name := range []string{"octo_secret", "ACCESS_TOKEN", "password", "apiKey", "authorization", "signature"} {
		require.Equal(t, redactedValue, parseBody(fmt.Sprintf(`{%q:"private-value"}`, name), "application/json").(map[string]interface{})[name])
		require.Equal(t, redactedValue, parseBody(name+"=private-value", "application/x-www-form-urlencoded").(map[string]string)[name])
	}
}

func TestLogTransportErrorDoesNotLeakURL(t *testing.T) {
	var output bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&output)
	transport := NewLogTransport(logger, nil, false, false, "test")
	original := fmt.Errorf("request https://example.com/?token=private-credential failed")
	transport.Base = credentialTransport(func(*http.Request) (*http.Response, error) { return nil, original })
	resp, err := transport.RoundTrip(httptest.NewRequest(http.MethodGet, "https://example.com/?token=private-credential", nil))
	if resp != nil {
		require.NoError(t, resp.Body.Close())
	}
	require.ErrorIs(t, err, original)
	require.NotContains(t, output.String(), "private-credential")
}

func TestWithLoggerMalformedBody(t *testing.T) {
	for contentType, body := range map[string]string{
		"application/json":                  `{"token":"private-credential"`,
		"application/x-www-form-urlencoded": "token=%zzprivate-credential",
		"application/xml":                   "<token>private-credential",
	} {
		t.Run(contentType, func(t *testing.T) {
			var output bytes.Buffer
			logger := logrus.New()
			logger.SetOutput(&output)
			handler := WithLogger(logger, DefaultLoggerOptions(), &headers.Config{RequestID: "X-Request-ID", RealIP: "X-Real-IP"})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("malformed body reached handler") }))
			req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(body))
			req.Header.Set("Content-Type", contentType)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			require.Equal(t, http.StatusBadRequest, response.Code)
			require.NotContains(t, output.String(), "private-credential")
		})
	}
}
