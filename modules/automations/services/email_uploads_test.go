package services_test

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/automations/presentation/attachments"
	"github.com/iota-uz/iota-sdk/modules/automations/services"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/email"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

// The adapter runs over the real upload service, repository and storage, from a context that carries
// neither a pool nor a tenant — what a poll has. The attachment lands in the private namespace: no
// anonymous URL names it, and the route that serves it checks the tenant, the permission and sends it as a
// download.
func TestEmailUploadsArePrivateAndServedToTheirTenantOnly(t *testing.T) {
	e := newEnv(t)
	cfg := &uploadsconfig.Config{Path: t.TempDir()}
	storage, err := persistence.NewFSStorage(cfg)
	require.NoError(t, err)
	core := coreservices.NewConfiguredUploadService(persistence.NewUploadRepository(), storage, eventbus.NewEventPublisher(logrus.New()), cfg)
	up := services.NewEmailUploads(core, e.db, cfg.PrivatePath())

	saved, err := up.Save(context.Background(), e.tenant, email.UploadFile{Name: "cat.png", Mime: "image/png", Data: []byte("\x89PNG\r\n\x1a\n image bytes")})
	require.NoError(t, err, "an attachment is stored with no scope in the context")
	assert.NotEmpty(t, saved.ID)
	assert.Equal(t, "/automations/attachments/"+saved.ID, saved.URL, "the URL is the authorized route, never a static file")

	// The same image already uploaded in public by the tenant does not stand in the way of the attachment.
	pubCtx := composables.WithPool(composables.WithTenantID(context.Background(), e.tenant), e.db)
	same := []byte("\x89PNG\r\n\x1a\n the same image")
	_, err = core.Create(pubCtx, &upload.CreateDTO{File: bytesReader(string(same)), Name: "public.png", Size: len(same)})
	require.NoError(t, err)
	again, err := up.Save(context.Background(), e.tenant, email.UploadFile{Name: "cat.png", Mime: "image/png", Data: same})
	require.NoError(t, err, "an image the tenant uploaded in public does not make the attachment fail")
	again2, err := up.Save(context.Background(), e.tenant, email.UploadFile{Name: "cat.png", Mime: "image/png", Data: same})
	require.NoError(t, err)
	assert.Equal(t, again.ID, again2.ID, "an attachment received twice is one upload")
	other, err := up.Save(context.Background(), e.tenant, email.UploadFile{Name: "cat2.png", Mime: "image/png", Data: []byte("\x89PNG\r\n\x1a\n a private one")})
	require.NoError(t, err)
	oneMore, err := up.Save(context.Background(), e.tenant, email.UploadFile{Name: "cat2.png", Mime: "image/png", Data: []byte("\x89PNG\r\n\x1a\n a private one")})
	require.NoError(t, err)
	assert.Equal(t, other.ID, oneMore.ID, "and a private one received twice is one upload")

	// A page of HTML in the mail must not run in the application's origin.
	html, err := up.Save(context.Background(), e.tenant, email.UploadFile{Name: "x.html", Mime: "text/html", Data: []byte("<script>alert(1)</script>")})
	require.NoError(t, err)

	var who struct {
		tenant uuid.UUID
		read   bool
	}
	who.tenant, who.read = e.tenant, true
	h := attachments.NewControllerWithAccess(core, func(context.Context) (uuid.UUID, bool) { return who.tenant, who.read })
	serve := func(id string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/automations/attachments/"+id, nil), map[string]string{"id": id})
		r = r.WithContext(composables.WithPool(r.Context(), e.db))
		h.Download(w, r)
		return w
	}

	w := serve(saved.ID)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "\x89PNG\r\n\x1a\n image bytes", w.Body.String())
	assert.Contains(t, w.Header().Get("Content-Disposition"), "attachment")
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, w.Header().Get("Content-Security-Policy"), "sandbox")
	assert.Equal(t, "image/png", w.Header().Get("Content-Type"))

	w = serve(html.ID)
	assert.Equal(t, "application/octet-stream", w.Header().Get("Content-Type"), "active content is never served as itself")

	who.tenant = e.newTenant()
	assert.Equal(t, http.StatusNotFound, serve(saved.ID).Code, "another tenant's attachment is not there")
	who.tenant, who.read = e.tenant, false
	assert.Equal(t, http.StatusForbidden, serve(saved.ID).Code, "reading automations is required")
	who.read = true

	// A public upload of the tenant is already readable at its own address: the route serves it as a
	// download too. Another feature's private file is never served by it.
	pub, err := core.Create(composables.WithPool(composables.WithTenantID(context.Background(), e.tenant), e.db), &upload.CreateDTO{File: bytesReader("public"), Name: "p.txt", Size: 6})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, serve(strconv.FormatUint(uint64(pub.ID()), 10)).Code)
	elsewhere := filepath.Join(cfg.PrivatePath(), "other-feature")
	require.NoError(t, os.MkdirAll(elsewhere, 0o700))
	priv, err := core.CreatePrivate(composables.WithPool(composables.WithTenantID(context.Background(), e.tenant), e.db), &upload.CreateDTO{File: bytesReader("secret"), Name: "s.txt", Size: 6, Slug: "otherfeaturesecret"}, elsewhere)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, serve(strconv.FormatUint(uint64(priv.ID()), 10)).Code)

	// An attachment whose content is already in another feature's private namespace is not stored with a URL
	// the route would answer 404 to: the save fails, and the event says storage_failed.
	_, err = up.Save(context.Background(), e.tenant, email.UploadFile{Name: "s.txt", Mime: "text/plain", Data: []byte("secret")})
	require.Error(t, err)
	assert.False(t, services.EmailAttachmentServable(priv.Path()))
	assert.True(t, services.EmailAttachmentServable(pub.Path()))
}

// The route serves the feature's own namespace under the first private directory of a path, and files outside
// every private directory; nothing else, whatever a path nests below another feature's private files.
func TestEmailAttachmentServableIsAnchoredToThePrivateRoot(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"/srv/uploads/.private/automations-email/t/a.pdf":              true,
		"/srv/uploads/a.pdf":                                           true,
		"/srv/uploads/.private/other/a.pdf":                            false,
		"/srv/uploads/.private/other/.private/automations-email/a.pdf": false,
		"/srv/uploads/.private/automations-email-x/a.pdf":              false,
		"/srv/uploads/.private/../.private/other/a.pdf":                false,
		"/srv/uploads/.private/other/../automations-email/a.pdf":       true,
	}
	for stored, want := range cases {
		assert.Equal(t, want, services.EmailAttachmentServable(stored), stored)
	}
}

func TestDidoxUploadReferenceSupportsBigintAndLegacyIDs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "16ce9e79-de67-82bb-8c1d-e3c90000002a", services.DidoxUploadID(42).String())
	for _, id := range []uint64{1, math.MaxUint32, math.MaxUint32 + 1, math.MaxInt64} {
		got, ok := services.ParseDidoxUploadID(services.DidoxUploadID(id).String())
		assert.Equal(t, id <= uint64(^uint(0)), ok)
		if ok {
			assert.Equal(t, id, uint64(got))
		}
	}
}

func TestDidoxPDFRequiresItsPrivateNamespace(t *testing.T) {
	e := newEnv(t)
	cfg := &uploadsconfig.Config{Path: t.TempDir()}
	storage, err := persistence.NewFSStorage(cfg)
	require.NoError(t, err)
	core := coreservices.NewConfiguredUploadService(persistence.NewUploadRepository(), storage, eventbus.NewEventPublisher(logrus.New()), cfg)
	up := services.NewPrivateAttachments(core, e.db, cfg.PrivatePath(), services.DidoxDocumentsNamespace, "didoxdocument")
	ctx := up.Scope(t.Context(), e.tenant)
	public := "%PDF-1.4\npublic bytes"
	_, err = core.Create(ctx, &upload.CreateDTO{File: bytesReader(public), Name: "public.pdf", Size: len(public)})
	require.NoError(t, err)
	_, err = up.Save(ctx, e.tenant, "didox.pdf", []byte(public))
	require.ErrorIs(t, err, services.ErrPrivateAttachmentConflict)

	private := []byte("%PDF-1.4\nprivate bytes")
	first, err := up.Save(ctx, e.tenant, "didox.pdf", private)
	require.NoError(t, err)
	again, err := up.Save(ctx, e.tenant, "same.pdf", private)
	require.NoError(t, err)
	assert.Equal(t, first, again)
}
