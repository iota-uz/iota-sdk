package eskiz

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServiceDoesNotLogBearerToken(t *testing.T) {
	const token = "fake-eskiz-bearer-credential"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/auth/login" {
			_, _ = fmt.Fprintf(w, `{"data":{"token":%q},"message":"ok","token_type":"bearer"}`, token)
			return
		}
		assert.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
		_, _ = fmt.Fprint(w, `{"data":{"balance":100}}`)
	}))
	defer server.Close()
	var output bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&output)
	svc := NewService(NewConfig(server.URL, "test@example.com", "fake-login-password"), logger, nil)
	_, err := svc.GetBalance(context.Background())
	require.NoError(t, err)
	require.Contains(t, output.String(), "HTTP client request started")
	require.NotContains(t, output.String(), token)
	require.NotContains(t, output.String(), "fake-login-password")
}
