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
	for _, values := range [][]string{{"application/json, application/json"}, {"application/json", "application/json"}} {
		t.Run(strings.Join(values, "|"), func(t *testing.T) {
			var output bytes.Buffer
			logger := logrus.New()
			logger.SetOutput(&output)
			const body = `{"password":"raw-secret-body"}`
			var got, gotCT string
			handler := WithLogger(logger, DefaultLoggerOptions(), &headers.Config{RequestID: "X-Request-ID"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				got, gotCT = string(b), r.Header.Get("Content-Type")
				w.WriteHeader(http.StatusNoContent)
			}))
			r := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(body))
			for _, v := range values {
				r.Header.Add("Content-Type", v)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			require.Equal(t, http.StatusNoContent, w.Code)
			require.Equal(t, body, got)
			require.Equal(t, "application/json", gotCT)
			require.NotContains(t, output.String(), "raw-secret-body")
		})
	}
}
