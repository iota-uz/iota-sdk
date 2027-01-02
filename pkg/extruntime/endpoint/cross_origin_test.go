package endpoint_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/extruntime/endpoint"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
)

// A request of another site reaches the handler past the server's CSRF
// middleware: the handler answers 404 for an endpoint nobody declared.
func TestController_LeavesTheOriginCheckToTheHandler(t *testing.T) {
	h, err := endpoint.NewHandler(endpoint.Config{Source: &fakeSource{}, Runner: struct{ endpoint.Runner }{}})
	require.NoError(t, err)
	router := mux.NewRouter()
	router.Use(middleware.CSRF(nil))
	endpoint.NewController(h).Register(router)

	r := httptest.NewRequest(http.MethodPost, "http://erp.test"+base+"/hook", nil)
	r.Header.Set("Origin", "https://other.test")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
}
