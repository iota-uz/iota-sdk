package middleware

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/headers"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestWithLogger_PassesThroughDuplicatedContentType(t *testing.T) {
	for _, values := range [][]string{{"application/json, application/json"}, {`application/json; profile="a,b", application/json; profile="a,b"`}, {"application/json", "application/json"}} {
		t.Run(strings.Join(values, "|"), func(t *testing.T) {
			var output bytes.Buffer
			logger := logrus.New()
			logger.SetOutput(&output)
			const body = `{"password":"raw-secret-body"}`
			var got string
			var gotCT []string
			handler := WithLogger(logger, DefaultLoggerOptions(), &headers.Config{RequestID: "X-Request-ID"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				got, gotCT = string(b), r.Header.Values("Content-Type")
				w.WriteHeader(http.StatusNoContent)
			}))
			r := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(body))
			for _, v := range values {
				r.Header.Add("Content-Type", v)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			require.Equal(t, http.StatusNoContent, w.Code)
			require.True(t, bytes.Equal([]byte(body), []byte(got)), "body must reach the handler byte for byte")
			require.Len(t, gotCT, 1)
			require.NotContains(t, gotCT[0], ", ")
			require.True(t, strings.HasPrefix(gotCT[0], "application/json"))
			require.NotContains(t, output.String(), "raw-secret-body")
		})
	}
}

func TestWithLogger_KeepsDifferingContentTypeValues(t *testing.T) {
	h := http.Header{}
	h.Add("Content-Type", "multipart/form-data; boundary=A")
	h.Add("Content-Type", "multipart/form-data; boundary=a")
	normalizeDuplicatedContentType(h)
	require.Equal(t, []string{"multipart/form-data; boundary=A", "multipart/form-data; boundary=a"}, h.Values("Content-Type"))
}

func TestWithLogger_PassesThroughUnparsableContentType(t *testing.T) {
	var output bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&output)
	const body = `{"password":"raw-secret-body"}`
	var got string
	handler := WithLogger(logger, DefaultLoggerOptions(), &headers.Config{RequestID: "X-Request-ID"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.WriteHeader(http.StatusNoContent)
	}))
	r := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json, text/plain")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	require.Equal(t, http.StatusNoContent, w.Code)
	require.True(t, bytes.Equal([]byte(body), []byte(got)), "body must reach the handler byte for byte")
	require.NotContains(t, output.String(), "raw-secret-body")
}
