package core_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

const (
	testPublicBucket  = "uploads-public"
	testPublicBaseURL = "https://cdn.example.test/files"
)

// memoryUploads is an in-memory upload repository keyed by id.
type memoryUploads struct {
	upload.Repository
	byID map[uint]upload.Upload
}

func newMemoryUploads(entities ...upload.Upload) *memoryUploads {
	repo := &memoryUploads{byID: map[uint]upload.Upload{}}
	for _, entity := range entities {
		repo.byID[entity.ID()] = entity
	}
	return repo
}

func (r *memoryUploads) GetByID(_ context.Context, id uint) (upload.Upload, error) {
	if entity, ok := r.byID[id]; ok {
		return entity, nil
	}
	return nil, persistence.ErrUploadNotFound
}

func (r *memoryUploads) find(match func(upload.Upload) bool) (upload.Upload, error) {
	for _, entity := range r.byID {
		if match(entity) {
			return entity, nil
		}
	}
	return nil, persistence.ErrUploadNotFound
}

func (r *memoryUploads) GetBySlug(_ context.Context, slug string) (upload.Upload, error) {
	return r.find(func(u upload.Upload) bool { return u.Slug() == slug })
}

func (r *memoryUploads) GetByHash(_ context.Context, hash string) (upload.Upload, error) {
	return r.find(func(u upload.Upload) bool { return u.Hash() == hash })
}

func (r *memoryUploads) GetByLayoutPath(_ context.Context, layoutPath string) (upload.Upload, error) {
	return r.find(func(u upload.Upload) bool { return upload.LayoutPath(u.Path()) == layoutPath })
}

func (r *memoryUploads) Update(_ context.Context, entity upload.Upload) error {
	r.byID[entity.ID()] = entity
	return nil
}

func (r *memoryUploads) Create(_ context.Context, entity upload.Upload) (upload.Upload, error) {
	entity.SetID(uint(len(r.byID) + 100))
	r.byID[entity.ID()] = entity
	return entity, nil
}

// newPublishingFixture is the dual storage fixture whose S3 side also serves
// the public bucket.
func newPublishingFixture(t *testing.T) *dualStorageFixture {
	t.Helper()
	f := newDualStorageFixture(t, false)
	upload.RegisterPublicBucket(testPublicBucket, testPublicBaseURL)
	fsStorage, err := persistence.NewFSStorage(f.cfg)
	require.NoError(t, err)
	s3Storage := persistence.NewS3StorageWithClient(testBucket, f.s3, f.s3).WithPublicBucket(testPublicBucket)
	f.storage, err = persistence.NewRoutedStorage(fsStorage, s3Storage, false)
	require.NoError(t, err)
	return f
}

func (m *memoryS3) objectIn(bucket, key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.objects[bucket+"/"+key]
	return data, ok
}

func tenantContext() context.Context {
	return composables.WithTenantID(context.Background(), testTenantID)
}

func withVisibility(entity upload.Upload, v upload.Visibility, uploader uint) upload.Upload {
	rebuilt := upload.NewWithID(entity.ID(), entity.TenantID(), entity.Hash(), entity.Path(), entity.Name(), entity.Slug(), entity.Size().Bytes(), entity.Mimetype(), entity.Type(), time.Now(), time.Now(), upload.WithVisibility(v))
	if uploader != 0 {
		rebuilt.SetUploadedBy(uploader)
	}
	return rebuilt
}

type policyFunc func(user.User, upload.Upload) upload.AccessDecision

func (p policyFunc) CanRead(_ context.Context, u user.User, up upload.Upload) (upload.AccessDecision, error) {
	return p(u, up), nil
}

func TestUploadController_DownloadAsksOwningPolicies(t *testing.T) {
	// Falsely green if every request were refused: the uploader, an allowing
	// policy and Upload.ReadAll each get the file, the same user without them does not.
	f := newDualStorageFixture(t, true)
	content := []byte("%PDF-1.7\nclaim document")
	entities := map[uint]upload.Upload{}
	for id := uint(1); id <= 6; id++ {
		key := f.root + "/doc" + string(rune('0'+id)) + ".pdf"
		f.s3.put(key, content, "application/pdf")
		entities[id] = newUploadEntity(t, id, upload.S3Path(testBucket, key), content)
	}
	const viewerID, otherID = 7, 8
	entities[1] = withVisibility(entities[1], upload.VisibilityPrivate, viewerID)
	entities[2] = withVisibility(entities[2], upload.VisibilityPrivate, otherID)
	entities[6] = withVisibility(entities[6], upload.VisibilityPublic, otherID)
	repo := &uploadsByID{uploads: entities}

	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)
	service.RegisterAccessPolicy(policyFunc(func(_ user.User, up upload.Upload) upload.AccessDecision {
		switch up.ID() {
		case 3, 4:
			return upload.AccessAllow
		default:
			return upload.AccessAbstain
		}
	}))
	service.RegisterAccessPolicy(policyFunc(func(_ user.User, up upload.Upload) upload.AccessDecision {
		if up.ID() == 4 || up.ID() == 1 {
			return upload.AccessDeny
		}
		return upload.AccessAbstain
	}))
	router := mux.NewRouter()
	controllers.NewUploadController(service, f.cfg).Register(router)

	email, err := internet.NewEmail("viewer@example.com")
	require.NoError(t, err)
	viewer := user.New("View", "Er", email, user.UILanguageEN, user.WithID(viewerID))
	auditor := user.New("Aud", "Itor", email, user.UILanguageEN, user.WithID(9), user.WithPermissions([]permission.Permission{permissions.UploadReadAll}))
	status := func(u user.User, id string) int {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/uploads/"+id, nil)
		request = request.WithContext(composables.WithTenantID(composables.WithUser(request.Context(), u), testTenantID))
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder.Code
	}

	cases := []struct {
		name string
		u    user.User
		id   string
		want int
	}{
		{"own upload denied by a policy", viewer, "1", http.StatusNotFound},
		{"another user's upload", viewer, "2", http.StatusNotFound},
		{"allowed by a policy", viewer, "3", http.StatusOK},
		{"deny wins over allow", viewer, "4", http.StatusNotFound},
		{"no uploader and no policy", viewer, "5", http.StatusNotFound},
		{"public upload", viewer, "6", http.StatusOK},
		{"Upload.ReadAll reads another user's upload", auditor, "2", http.StatusOK},
		{"Upload.ReadAll does not beat a deny", auditor, "4", http.StatusNotFound},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, status(tc.u, tc.id), tc.name)
	}

	// Without policies the uploader reads their own upload.
	plain := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)
	allowed, err := plain.CanRead(context.Background(), viewer, entities[1])
	require.NoError(t, err)
	require.True(t, allowed)
}

func TestUploadService_SetVisibilityMovesObjectBetweenBuckets(t *testing.T) {
	// Falsely green if the object were copied but never removed: the private
	// URL is checked to stop serving the object once it is private again.
	f := newPublishingFixture(t)
	content := []byte("%PDF-1.7\npublic offer")
	key := f.root + "/offer.pdf"
	f.s3.put(key, content, "application/pdf")
	entity := newUploadEntity(t, 1, upload.S3Path(testBucket, key), content)
	repo := newMemoryUploads(entity)
	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)
	ctx := tenantContext()

	published, err := service.SetVisibility(ctx, 1, upload.VisibilityPublic)
	require.NoError(t, err)
	require.Equal(t, upload.S3Path(testPublicBucket, key), published.Path())
	require.Equal(t, entity.ID(), published.ID())
	require.Equal(t, entity.Hash(), published.Hash())
	require.Equal(t, testPublicBaseURL+"/"+key, published.URL().String())
	stored, ok := f.s3.objectIn(testPublicBucket, key)
	require.True(t, ok)
	require.Equal(t, content, stored)
	_, ok = f.s3.objectIn(testBucket, key)
	require.False(t, ok, "the private copy is removed")

	again, err := service.SetVisibility(ctx, 1, upload.VisibilityPublic)
	require.NoError(t, err)
	require.Equal(t, published.Path(), again.Path())

	private, err := service.SetVisibility(ctx, 1, upload.VisibilityPrivate)
	require.NoError(t, err)
	require.Equal(t, upload.S3Path(testBucket, key), private.Path())
	require.Equal(t, "/uploads/1", private.URL().String())
	_, ok = f.s3.objectIn(testPublicBucket, key)
	require.False(t, ok, "the public URL no longer serves the object")

	_, err = service.SetVisibility(ctx, 1, upload.Visibility("internal"))
	require.ErrorIs(t, err, upload.ErrInvalidVisibility)
}

func TestUploadService_SetVisibilityPublishesFilesystemUploadAndKeepsTheFile(t *testing.T) {
	f := newPublishingFixture(t)
	content := []byte("%PDF-1.7\nrules on disk")
	localPath := filepath.Join(f.root, "rules.pdf")
	require.NoError(t, os.WriteFile(localPath, content, 0o644))
	repo := newMemoryUploads(newUploadEntity(t, 1, localPath, content))
	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)

	published, err := service.SetVisibility(tenantContext(), 1, upload.VisibilityPublic)
	require.NoError(t, err)
	require.Equal(t, upload.S3Path(testPublicBucket, filepath.ToSlash(localPath)), published.Path())
	_, err = os.Stat(localPath)
	require.NoError(t, err, "the source file stays on disk")
}

func TestUploadService_SetVisibilityWithoutPublicBucket(t *testing.T) {
	f := newDualStorageFixture(t, true)
	content := []byte("%PDF-1.7\nprivate")
	key := f.root + "/private.pdf"
	f.s3.put(key, content, "application/pdf")
	repo := newMemoryUploads(newUploadEntity(t, 1, upload.S3Path(testBucket, key), content))
	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)

	_, err := service.SetVisibility(tenantContext(), 1, upload.VisibilityPublic)
	require.ErrorIs(t, err, upload.ErrPublicationNotConfigured)
	require.Equal(t, upload.S3Path(testBucket, key), repo.byID[1].Path())
}

func TestUploadService_RelocateCopiesVerifiesAndIsIdempotent(t *testing.T) {
	// Falsely green if Relocate skipped the copy: the object is read back from
	// the bucket and the second call must not touch S3 at all.
	f := newDualStorageFixture(t, false)
	content := []byte("%PDF-1.7\nclaim scan")
	localPath := filepath.Join(f.root, "scan.pdf")
	require.NoError(t, os.WriteFile(localPath, content, 0o644))
	entity := newUploadEntity(t, 1, localPath, content)
	entity.SetUploadedBy(42)
	repo := newMemoryUploads(entity)
	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)
	ctx := tenantContext()

	before, err := service.GetByLayoutPath(ctx, localPath)
	require.NoError(t, err)
	require.Equal(t, uint(1), before.ID())

	relocated, err := service.Relocate(ctx, 1)
	require.NoError(t, err)
	key := filepath.ToSlash(localPath)
	require.Equal(t, upload.S3Path(testBucket, key), relocated.Path())
	require.Equal(t, entity.Hash(), relocated.Hash())
	uploader, ok := relocated.UploadedBy()
	require.True(t, ok)
	require.Equal(t, uint(42), uploader)
	stored, ok := f.s3.object(key)
	require.True(t, ok)
	require.Equal(t, content, stored)
	_, err = os.Stat(localPath)
	require.NoError(t, err, "the source file stays on disk")

	after, err := service.GetByLayoutPath(ctx, "/"+localPath)
	require.NoError(t, err)
	require.Equal(t, uint(1), after.ID())

	requests := f.s3.requestCount()
	again, err := service.Relocate(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, relocated.Path(), again.Path())
	require.Equal(t, requests, f.s3.requestCount())
}

func TestUploadService_RelocateKeepsPathOnHashMismatchOrMissingSource(t *testing.T) {
	f := newDualStorageFixture(t, false)
	content := []byte("%PDF-1.7\nchanged on disk")
	localPath := filepath.Join(f.root, "changed.pdf")
	require.NoError(t, os.WriteFile(localPath, content, 0o644))
	recorded := newUploadEntity(t, 1, localPath, []byte("%PDF-1.7\noriginal"))
	missing := newUploadEntity(t, 2, filepath.Join(f.root, "gone.pdf"), content)
	repo := newMemoryUploads(recorded, missing)
	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)
	ctx := tenantContext()

	_, err := service.Relocate(ctx, 1)
	require.ErrorIs(t, err, upload.ErrHashMismatch)
	require.Equal(t, localPath, repo.byID[1].Path())
	_, ok := f.s3.object(filepath.ToSlash(localPath))
	require.False(t, ok, "a mismatching copy is not left behind")

	_, err = service.Relocate(ctx, 2)
	require.ErrorIs(t, err, upload.ErrSourceMissing)
	require.Equal(t, missing.Path(), repo.byID[2].Path())
}

func TestUploadService_RelocateRefusesWithoutS3AndOtherTenants(t *testing.T) {
	root, err := os.MkdirTemp(".", "upload-fs-only-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	content := []byte("%PDF-1.7\nfs only")
	localPath := filepath.Join(root, "fs.pdf")
	require.NoError(t, os.WriteFile(localPath, content, 0o644))
	f := newDualStorageFixture(t, false)
	fsOnly, err := persistence.NewUploadStorage(f.cfg, nil)
	require.NoError(t, err)
	entity := newUploadEntity(t, 1, localPath, content)
	foreign := upload.NewWithID(2, uuid.MustParse("00000000-0000-0000-0000-000000000002"), entity.Hash(), localPath, entity.Name(), "foreign", len(content), entity.Mimetype(), entity.Type(), time.Now(), time.Now())
	repo := newMemoryUploads(entity, foreign)

	_, err = services.NewConfiguredUploadService(repo, fsOnly, eventbus.NewEventPublisher(logrus.New()), f.cfg).Relocate(tenantContext(), 1)
	require.ErrorIs(t, err, upload.ErrS3NotConfigured)

	_, err = services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg).Relocate(tenantContext(), 2)
	require.ErrorIs(t, err, persistence.ErrUploadNotFound)
}

func TestUploadService_NewUploadNeverReusesUploadOfOtherVisibility(t *testing.T) {
	// Falsely green if content differed: the public upload holds exactly the
	// bytes of the new private one.
	f := newPublishingFixture(t)
	content := []byte("%PDF-1.7\nsame bytes")
	public := withVisibility(newUploadEntity(t, 1, upload.S3Path(testPublicBucket, f.root+"/same.pdf"), content), upload.VisibilityPublic, 0)
	repo := newMemoryUploads(public)
	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)

	_, err := service.Create(tenantContext(), &upload.CreateDTO{File: bytes.NewReader(content), Name: "same.pdf", Size: len(content)})
	require.ErrorIs(t, err, upload.ErrVisibilityConflict)
}

func TestUploadService_CreateRecordsTheSignedInUploader(t *testing.T) {
	f := newDualStorageFixture(t, true)
	repo := newMemoryUploads()
	service := services.NewConfiguredUploadService(repo, f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)
	email, err := internet.NewEmail("author@example.com")
	require.NoError(t, err)
	ctx := composables.WithUser(tenantContext(), user.New("Au", "Thor", email, user.UILanguageEN, user.WithID(11)))
	content := []byte("%PDF-1.7\nauthored")

	created, err := service.Create(ctx, &upload.CreateDTO{File: bytes.NewReader(content), Name: "authored.pdf", Size: len(content)})
	require.NoError(t, err)
	uploader, ok := created.UploadedBy()
	require.True(t, ok)
	require.Equal(t, uint(11), uploader)
	require.Equal(t, upload.VisibilityPrivate, created.Visibility())
}

func TestUploadController_LegacyPathRedirectsRelocatedUploads(t *testing.T) {
	// Falsely green if every legacy URL redirected: the upload still on disk
	// is served from disk and an unknown file stays a 404.
	f := newPublishingFixture(t)
	diskContent := []byte("%PDF-1.7\nstill on disk")
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "disk.pdf"), diskContent, 0o644))
	content := []byte("%PDF-1.7\nrelocated")
	public := withVisibility(newUploadEntity(t, 1, upload.S3Path(testPublicBucket, f.root+"/offer.pdf"), content), upload.VisibilityPublic, 0)
	private := newUploadEntity(t, 2, upload.S3Path(testBucket, f.root+"/claim.pdf"), content)
	onDisk := newUploadEntity(t, 3, filepath.Join(f.root, "disk.pdf"), diskContent)
	service := services.NewConfiguredUploadService(newMemoryUploads(public, private, onDisk), f.storage, eventbus.NewEventPublisher(logrus.New()), f.cfg)
	router := mux.NewRouter()
	controllers.NewUploadController(service, f.cfg).Register(router)

	get := func(name string) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/"+f.root+"/"+name, nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	response := get("offer.pdf")
	require.Equal(t, http.StatusMovedPermanently, response.Code)
	require.Equal(t, testPublicBaseURL+"/"+f.root+"/offer.pdf", response.Header().Get("Location"))

	response = get("claim.pdf")
	require.Equal(t, http.StatusFound, response.Code)
	require.Equal(t, "/uploads/2", response.Header().Get("Location"))

	response = get("disk.pdf")
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, diskContent, response.Body.Bytes())

	require.Equal(t, http.StatusNotFound, get("unknown.pdf").Code)
}
