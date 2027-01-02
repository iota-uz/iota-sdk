package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/server"
)

type savingController struct{}

func (savingController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("test.saving", 0, application.Route("", "/save"))
}

func (savingController) Register(r *mux.Router) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	r.HandleFunc("/save", ok)
	middleware.CSRFExemptRoute(r.HandleFunc("/provider", ok))
}

func TestNew_RefusesCrossOriginChanges(t *testing.T) {
	type request struct {
		method, path, origin, site string
		cookie                     bool
	}
	status := func(t *testing.T, r request, opts ...server.Option) int {
		t.Helper()
		rt := newTestRuntime(t)
		rt.Container().AppendControllers(savingController{})
		srv, err := server.New(rt, opts...)
		require.NoError(t, err)
		if r.method == "" {
			r.method = http.MethodPost
		}
		if r.path == "" {
			r.path = "/save"
		}
		req := httptest.NewRequest(r.method, "http://erp.test"+r.path, nil)
		req.Header.Set("Origin", r.origin)
		req.Header.Set("Sec-Fetch-Site", r.site)
		if r.cookie {
			req.AddCookie(&http.Cookie{Name: "sid", Value: "token"})
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	foreign := request{origin: "https://other.test", site: "cross-site", cookie: true}
	with := func(change func(*request)) request { r := foreign; change(&r); return r }

	assert.Equal(t, http.StatusForbidden, status(t, foreign))
	assert.Equal(t, http.StatusForbidden, status(t, with(func(r *request) { r.origin, r.site = "http://sub.erp.test", "same-site" })))
	assert.Equal(t, http.StatusForbidden, status(t, with(func(r *request) { r.site = "" })), "a browser without fetch metadata")
	assert.Equal(t, http.StatusForbidden, status(t, with(func(r *request) { r.method = http.MethodDelete })))

	assert.Equal(t, http.StatusNoContent, status(t, with(func(r *request) { r.origin, r.site = "http://erp.test", "same-origin" })))
	assert.Equal(t, http.StatusNoContent, status(t, with(func(r *request) { r.method = http.MethodGet })))
	assert.Equal(t, http.StatusNoContent, status(t, with(func(r *request) { r.cookie = false })), "nothing of the browser's is used")
	assert.Equal(t, http.StatusNoContent, status(t, with(func(r *request) { r.path = "/provider" })), "an exempted route")
	assert.Equal(t, http.StatusNoContent, status(t, foreign, server.WithCORS("https://other.test")))
	assert.Equal(t, http.StatusNoContent, status(t, foreign, server.WithCSRF(middleware.CSRFExemptPrefixes("/save"))))
	assert.Equal(t, http.StatusNoContent, status(t, foreign, server.WithoutCSRF()))
}
