package services_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

// tenantStorageEnv has two tenants that share one uploads root.
type tenantStorageEnv struct {
	a, b    context.Context
	root    string
	private string
	repo    upload.Repository
	svc     *services.UploadService
}

func newTenantStorageEnv(t *testing.T) tenantStorageEnv {
	t.Helper()
	env := setupTest(t)
	other, err := itf.CreateTestTenant(env.Ctx, env.Pool)
	require.NoError(t, err)
	cfg := &uploadsconfig.Config{Path: t.TempDir()}
	storage, err := persistence.NewFSStorage(cfg)
	require.NoError(t, err)
	repo := persistence.NewUploadRepository()
	return tenantStorageEnv{
		a: env.Ctx, b: composables.WithTenantID(env.Ctx, other.ID), root: cfg.Path, private: cfg.PrivatePath(), repo: repo,
		svc: services.NewConfiguredUploadService(repo, storage, eventbus.NewEventPublisher(logrus.New()), cfg),
	}
}

func tenantDTO(name, slug, content string) *upload.CreateDTO {
	return &upload.CreateDTO{File: strings.NewReader(content), Name: name, Size: len(content), Slug: slug}
}

// record stores a row, and the file unless content is empty, at the path.
func (e tenantStorageEnv) record(t *testing.T, ctx context.Context, path, slug, hash, content string) upload.Upload {
	t.Helper()
	if content != "" {
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	created, err := e.repo.Create(ctx, upload.New(hash, path, "brand"+filepath.Ext(path), slug, 4, mimetype.Detect([]byte("text"))))
	require.NoError(t, err)
	return created
}

func (e tenantStorageEnv) requireContent(t *testing.T, ctx context.Context, id uint, want string) upload.Upload {
	t.Helper()
	entity, err := e.repo.GetByID(ctx, id)
	require.NoError(t, err)
	stored, err := os.ReadFile(entity.Path())
	require.NoError(t, err)
	require.Equal(t, want, string(stored))
	return entity
}

func TestUploadService_TenantsNeverShareAStoredFile(t *testing.T) {
	type store func(e tenantStorageEnv, ctx context.Context, slug, content string) (upload.Upload, error)
	adopt := func(e tenantStorageEnv, ctx context.Context, slug, content, private string) (upload.Upload, error) {
		staged := filepath.Join(e.private, "staged")
		if err := os.WriteFile(staged, []byte(content), 0o600); err != nil {
			return nil, err
		}
		if private != "" {
			return e.svc.AdoptLocalFilePrivate(ctx, staged, &upload.CreateDTO{Name: "brand.txt", Slug: slug}, private)
		}
		return e.svc.AdoptLocalFile(ctx, staged, &upload.CreateDTO{Name: "brand.txt", Slug: slug})
	}
	stores := map[string]store{
		"Create": func(e tenantStorageEnv, ctx context.Context, slug, content string) (upload.Upload, error) {
			return e.svc.Create(ctx, tenantDTO("brand.txt", slug, content))
		},
		"CreateKeeping": func(e tenantStorageEnv, ctx context.Context, slug, content string) (upload.Upload, error) {
			return e.svc.CreateKeeping(ctx, tenantDTO("brand.txt", slug, content))
		},
		"CreateMany": func(e tenantStorageEnv, ctx context.Context, slug, content string) (upload.Upload, error) {
			many, err := e.svc.CreateMany(ctx, []*upload.CreateDTO{tenantDTO("brand.txt", slug, content)})
			if err != nil {
				return nil, err
			}
			return many[0], nil
		},
		"CreatePrivate": func(e tenantStorageEnv, ctx context.Context, slug, content string) (upload.Upload, error) {
			return e.svc.CreatePrivate(ctx, tenantDTO("brand.txt", slug, content), e.private)
		},
		"AdoptLocalFile": func(e tenantStorageEnv, ctx context.Context, slug, content string) (upload.Upload, error) {
			return adopt(e, ctx, slug, content, "")
		},
		"AdoptLocalFilePrivate": func(e tenantStorageEnv, ctx context.Context, slug, content string) (upload.Upload, error) {
			return adopt(e, ctx, slug, content, e.private)
		},
	}
	for name, save := range stores {
		t.Run(name, func(t *testing.T) {
			e := newTenantStorageEnv(t)
			ofA, err := save(e, e.a, "brand", "file of A")
			require.NoError(t, err)
			ofB, err := save(e, e.b, "brand", "file of B")
			require.NoError(t, err)
			e.requireContent(t, e.a, ofA.ID(), "file of A")
			e.requireContent(t, e.b, ofB.ID(), "file of B")

			sameA, err := save(e, e.a, "", "same content")
			require.NoError(t, err)
			sameB, err := save(e, e.b, "", "same content")
			require.NoError(t, err)
			assert.NotEqual(t, sameA.Path(), sameB.Path())
			assert.Equal(t, filepath.Dir(ofA.Path()), filepath.Dir(sameA.Path()), "files stay in the directory of the call")
		})
	}
}

// Giving a slug to an upload the tenant already has renames files. They are
// the tenant's own, and stay in the directory they are in.
func TestUploadService_SlugMoveTouchesOnlyTheTenantsFiles(t *testing.T) {
	e := newTenantStorageEnv(t)
	holder, err := e.svc.CreatePrivate(e.a, tenantDTO("brand.txt", "brand", "first"), e.private)
	require.NoError(t, err)
	existing, err := e.svc.Create(e.a, tenantDTO("brand.txt", "", "second"))
	require.NoError(t, err)
	ofB, err := e.svc.Create(e.b, tenantDTO("brand.txt", "brand", "file of B"))
	require.NoError(t, err)

	moved, err := e.svc.Create(e.a, tenantDTO("brand.txt", "brand", "second"))
	require.NoError(t, err)
	assert.Equal(t, existing.ID(), moved.ID())
	assert.Equal(t, "brand", e.requireContent(t, e.a, moved.ID(), "second").Slug())
	parked := e.requireContent(t, e.a, holder.ID(), "first")
	assert.Equal(t, e.private, filepath.Dir(parked.Path()), "a private file stays private")
	e.requireContent(t, e.b, ofB.ID(), "file of B")
}

// The address of a public file never leads to a private one: the slug stays
// where it is, and a batch stores nothing.
func TestUploadService_PublicSlugIsNotGivenToAPrivateUpload(t *testing.T) {
	e := newTenantStorageEnv(t)
	public, err := e.svc.Create(e.a, tenantDTO("brand.txt", "brand", "first"))
	require.NoError(t, err)
	private, err := e.svc.CreatePrivate(e.a, tenantDTO("letter.txt", "letter", "second"), e.private)
	require.NoError(t, err)

	_, err = e.svc.Create(e.a, tenantDTO("brand.txt", "brand", "second"))
	require.ErrorIs(t, err, services.ErrUploadSlugConflict)
	_, err = e.svc.CreateMany(e.a, []*upload.CreateDTO{tenantDTO("other.txt", "other", "third"), tenantDTO("brand.txt", "brand", "second")})
	require.ErrorIs(t, err, services.ErrUploadSlugConflict)
	_, err = e.repo.GetBySlug(e.a, "other")
	require.ErrorIs(t, err, persistence.ErrUploadNotFound)

	for stored, content := range map[upload.Upload]string{public: "first", private: "second"} {
		got := e.requireContent(t, e.a, stored.ID(), content)
		assert.Equal(t, stored.Slug(), got.Slug())
		assert.Equal(t, stored.Path(), got.Path())
	}
	assert.True(t, e.svc.DownloadableByRoute(public.Path()))
	assert.False(t, e.svc.DownloadableByRoute(private.Path()))
}

// A call for one upload leaves the stored file of every other upload as it is.
func TestUploadService_KeepsFilesOfOtherUploads(t *testing.T) {
	t.Run("replaced content", func(t *testing.T) {
		e := newTenantStorageEnv(t)
		shared := filepath.Join(e.root, "brand.txt")
		rowA := e.record(t, e.a, shared, "brand", "hash-a", "shared file")
		rowB := e.record(t, e.b, shared, "brand", "hash-b", "")

		replaced, err := e.svc.Create(e.a, tenantDTO("brand.txt", "brand", "new file of A"))
		require.NoError(t, err)
		assert.Equal(t, rowA.ID(), replaced.ID())
		e.requireContent(t, e.a, rowA.ID(), "new file of A")
		e.requireContent(t, e.b, rowB.ID(), "shared file")
	})

	t.Run("moved slug", func(t *testing.T) {
		e := newTenantStorageEnv(t)
		shared := filepath.Join(e.root, "brand.txt")
		rowA := e.record(t, e.a, shared, "brand", "hash-a", "shared file")
		rowB := e.record(t, e.b, shared, "brand", "hash-b", "")
		existing, err := e.svc.Create(e.a, tenantDTO("brand.txt", "", "second"))
		require.NoError(t, err)

		moved, err := e.svc.Create(e.a, tenantDTO("brand.txt", "brand", "second"))
		require.NoError(t, err)
		assert.Equal(t, existing.ID(), moved.ID())
		e.requireContent(t, e.a, moved.ID(), "second")
		e.requireContent(t, e.a, rowA.ID(), "shared file")
		assert.Equal(t, shared, e.requireContent(t, e.b, rowB.ID(), "shared file").Path())
	})

	t.Run("relative and absolute path", func(t *testing.T) {
		e := newTenantStorageEnv(t)
		shared := filepath.Join(e.root, "brand.txt")
		workDir, err := os.Getwd()
		require.NoError(t, err)
		relative, err := filepath.Rel(workDir, shared)
		require.NoError(t, err)
		e.record(t, e.a, shared, "brand", "hash-a", "shared file")
		rowB := e.record(t, e.b, relative, "brand", "hash-b", "")

		_, err = e.svc.Create(e.a, tenantDTO("brand.txt", "brand", "new file of A"))
		require.NoError(t, err)
		e.requireContent(t, e.b, rowB.ID(), "shared file")
	})

	t.Run("adopted", func(t *testing.T) {
		e := newTenantStorageEnv(t)
		rowB := e.record(t, e.b, filepath.Join(e.root, "brand.txt"), "brand", "hash-b", "file of B")
		adopted, err := e.svc.AdoptLocalFile(e.a, rowB.Path(), &upload.CreateDTO{Name: "brand.txt"})
		require.NoError(t, err)
		e.requireContent(t, e.a, adopted.ID(), "file of B")
		e.requireContent(t, e.b, rowB.ID(), "file of B")
	})
}

func TestUploadService_RefusesAPathOfAnotherUpload(t *testing.T) {
	e := newTenantStorageEnv(t)
	tenantA, err := composables.UseTenantID(e.a)
	require.NoError(t, err)
	rowB := e.record(t, e.b, filepath.Join(e.root, upload.StoredFileName(tenantA, "brand", ".txt")), "brand", "hash-b", "file of B")

	_, err = e.svc.Create(e.a, tenantDTO("brand.txt", "brand", "file of A"))
	require.ErrorIs(t, err, services.ErrUploadPathInUse)
	staged := filepath.Join(e.private, "staged")
	require.NoError(t, os.WriteFile(staged, []byte("file of A"), 0o600))
	_, err = e.svc.AdoptLocalFile(e.a, staged, &upload.CreateDTO{Name: "brand.txt", Slug: "brand"})
	require.ErrorIs(t, err, services.ErrUploadPathInUse)
	require.FileExists(t, staged)
	e.requireContent(t, e.b, rowB.ID(), "file of B")
}

// A page that links a file by a fixed slug keeps its URL when the content is
// replaced, whatever the file is called.
func TestUploadService_ReplacedContentKeepsItsPath(t *testing.T) {
	e := newTenantStorageEnv(t)
	legacy := e.record(t, e.a, filepath.Join(e.root, "brand.txt"), "brand", "hash-a", "first")
	for _, content := range []string{"second", "third"} {
		replaced, err := e.svc.Create(e.a, tenantDTO("brand.txt", "brand", content))
		require.NoError(t, err)
		assert.Equal(t, legacy.ID(), replaced.ID())
		assert.Equal(t, legacy.Path(), e.requireContent(t, e.a, legacy.ID(), content).Path())
	}

	created, err := e.svc.Create(e.a, tenantDTO("brand.txt", "banner", "first banner"))
	require.NoError(t, err)
	replaced, err := e.svc.Create(e.a, tenantDTO("brand.txt", "banner", "second banner"))
	require.NoError(t, err)
	assert.Equal(t, created.Path(), replaced.Path())
	e.requireContent(t, e.a, created.ID(), "second banner")
}

func TestStoredFileName(t *testing.T) {
	t.Parallel()
	tenantID := uuid.MustParse("6f1f0a52-6f7b-4f0e-9d0c-3a1f5b0c9d11")
	assert.Equal(t, "6f1f0a52-6f7b-4f0e-9d0c-3a1f5b0c9d11-brand.png", upload.StoredFileName(tenantID, "brand", ".png"))
	longest := upload.StoredFileName(tenantID, strings.Repeat("a", 128), "."+strings.Repeat("ж", 100))
	assert.LessOrEqual(t, len(longest), 255, "a name that ends in a sentence fits a file name")

	entity, _, err := (&upload.CreateDTO{File: bytes.NewReader([]byte("x")), Name: "a.txt", Size: 1, Slug: "slug", TenantID: tenantID, StorageLocation: "s3://bucket"}).ToEntity()
	require.NoError(t, err)
	assert.Equal(t, "s3://bucket/static/"+tenantID.String()+"-slug.txt", entity.Path())
	entity.SetSlug("other")
	assert.Equal(t, "s3://bucket/static/"+tenantID.String()+"-other.txt", entity.Path())
}
