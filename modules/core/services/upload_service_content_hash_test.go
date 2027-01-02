package services_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gabriel-vasile/mimetype"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

// Two different contents with one MD5, a published test vector.
const (
	sameMD5A = "d131dd02c5e6eec4693d9a0698aff95c2fcab58712467eab4004583eb8fb7f8955ad340609f4b30283e488832571415a085125e8f7cdc99fd91dbdf280373c5bd8823e3156348f5bae6dacd436c919c6dd53e2b487da03fd02396306d248cda0e99f33420f577ee8ce54b67080a80d1ec69821bcb6a8839396f9652b6ff72a70"
	sameMD5B = "d131dd02c5e6eec4693d9a0698aff95c2fcab50712467eab4004583eb8fb7f8955ad340609f4b30283e4888325f1415a085125e8f7cdc99fd91dbd7280373c5bd8823e3156348f5bae6dacd436c919c6dd53e23487da03fd02396306d248cda0e99f33420f577ee8ce54b67080280d1ec69821bcb6a8839396f965ab6ff72a70"
)

type contentHashEnv struct {
	ctx  context.Context
	root string
	repo upload.Repository
	svc  *services.UploadService
}

func newContentHashEnv(t *testing.T) contentHashEnv {
	t.Helper()
	env := setupTest(t)
	cfg := &uploadsconfig.Config{Path: t.TempDir()}
	storage, err := persistence.NewFSStorage(cfg)
	require.NoError(t, err)
	repo := persistence.NewUploadRepository()
	return contentHashEnv{
		ctx: env.Ctx, root: cfg.Path, repo: repo,
		svc: services.NewConfiguredUploadService(repo, storage, eventbus.NewEventPublisher(logrus.New()), cfg),
	}
}

func uploadDTO(name, slug string, content []byte) *upload.CreateDTO {
	return &upload.CreateDTO{File: bytes.NewReader(content), Name: name, Size: len(content), Slug: slug}
}

func md5Hex(content []byte) string {
	sum := md5.Sum(content)
	return hex.EncodeToString(sum[:])
}

// legacy stores an upload the way earlier releases did: keyed by MD5, which
// was also the default slug and file name.
func (e contentHashEnv) legacy(t *testing.T, dir, name, slug string, content []byte) upload.Upload {
	t.Helper()
	if slug == "" {
		slug = md5Hex(content)
	}
	stored := filepath.Join(dir, slug+filepath.Ext(name))
	require.NoError(t, os.WriteFile(stored, content, 0o600))
	created, err := e.repo.Create(e.ctx, upload.New(md5Hex(content), stored, name, slug, len(content), mimetype.Detect(content)))
	require.NoError(t, err)
	return created
}

func (e contentHashEnv) requireStored(t *testing.T, u upload.Upload, content []byte) {
	t.Helper()
	stored, err := os.ReadFile(u.Path())
	require.NoError(t, err)
	require.Equal(t, content, stored)
}

func TestUploadService_NewUploadsAreKeyedBySHA256(t *testing.T) {
	e := newContentHashEnv(t)
	content := []byte("quarterly notes")

	created, err := e.svc.Create(e.ctx, uploadDTO("notes.txt", "", content))
	require.NoError(t, err)
	assert.Len(t, created.Hash(), 64)
	assert.Equal(t, upload.ContentHash(content), created.Hash())
	assert.Equal(t, created.Hash(), created.Slug())
	assert.Equal(t, upload.StoredFileName(created.TenantID(), created.Hash(), ".txt"), filepath.Base(created.Path()))

	again, err := e.svc.Create(e.ctx, uploadDTO("copy.txt", "", content))
	require.NoError(t, err)
	assert.Equal(t, created.ID(), again.ID(), "the same content is one upload")

	source := filepath.Join(t.TempDir(), "staged")
	require.NoError(t, os.WriteFile(source, content, 0o600))
	adopted, err := e.svc.AdoptLocalFile(e.ctx, source, &upload.CreateDTO{Name: "adopted.txt"})
	require.NoError(t, err)
	assert.Equal(t, created.ID(), adopted.ID(), "an adopted file has the same hash")

	found, err := e.svc.GetByContent(e.ctx, bytes.NewReader(content))
	require.NoError(t, err)
	assert.Equal(t, created.ID(), found.ID())
}

func TestUploadService_LegacyUploadIsReusedAsItIs(t *testing.T) {
	e := newContentHashEnv(t)
	content := []byte("signed contract")
	legacy := e.legacy(t, e.root, "contract.txt", "", content)
	same := func(t *testing.T, got upload.Upload, err error) {
		t.Helper()
		require.NoError(t, err)
		assert.Equal(t, legacy.ID(), got.ID())
		assert.Equal(t, legacy.Hash(), got.Hash())
		assert.Equal(t, legacy.Slug(), got.Slug())
		assert.Equal(t, legacy.Path(), got.Path())
		e.requireStored(t, got, content)
	}

	got, err := e.svc.Create(e.ctx, uploadDTO("again.txt", "", content))
	same(t, got, err)
	got, err = e.svc.CreateKeeping(e.ctx, uploadDTO("again.txt", "", content))
	same(t, got, err)
	many, err := e.svc.CreateMany(e.ctx, []*upload.CreateDTO{uploadDTO("again.txt", "", content)})
	require.NoError(t, err)
	same(t, many[0], err)
	source := filepath.Join(t.TempDir(), "staged")
	require.NoError(t, os.WriteFile(source, content, 0o600))
	got, err = e.svc.AdoptLocalFile(e.ctx, source, &upload.CreateDTO{Name: "again.txt"})
	same(t, got, err)
	reader := bytes.NewReader(content)
	got, err = e.svc.GetByContent(e.ctx, reader)
	same(t, got, err)
	assert.Equal(t, len(content), reader.Len(), "the reader is rewound")
	got, err = e.svc.GetBySlug(e.ctx, md5Hex(content))
	same(t, got, err)
}

func TestUploadService_LegacyHashMatchAloneIsNotTheSameContent(t *testing.T) {
	a, err := hex.DecodeString(sameMD5A)
	require.NoError(t, err)
	b, err := hex.DecodeString(sameMD5B)
	require.NoError(t, err)
	require.NotEqual(t, a, b)
	require.Equal(t, md5Hex(a), md5Hex(b))

	t.Run("by content", func(t *testing.T) {
		e := newContentHashEnv(t)
		legacy := e.legacy(t, e.root, "a.bin", "", a)

		_, err := e.svc.GetByContent(e.ctx, bytes.NewReader(b))
		require.ErrorIs(t, err, persistence.ErrUploadNotFound)
		created, err := e.svc.Create(e.ctx, uploadDTO("b.bin", "", b))
		require.NoError(t, err)
		assert.NotEqual(t, legacy.ID(), created.ID())
		e.requireStored(t, created, b)
		e.requireStored(t, legacy, a)
	})

	t.Run("adopted file", func(t *testing.T) {
		e := newContentHashEnv(t)
		legacy := e.legacy(t, e.root, "a.bin", "", a)
		source := filepath.Join(t.TempDir(), "staged")
		require.NoError(t, os.WriteFile(source, b, 0o600))

		adopted, err := e.svc.AdoptLocalFile(e.ctx, source, &upload.CreateDTO{Name: "b.bin"})
		require.NoError(t, err)
		assert.NotEqual(t, legacy.ID(), adopted.ID())
		e.requireStored(t, adopted, b)
	})

	t.Run("held slug", func(t *testing.T) {
		e := newContentHashEnv(t)
		e.legacy(t, e.root, "a.bin", "report", a)
		_, err := e.svc.CreateKeeping(e.ctx, uploadDTO("b.bin", "report", b))
		require.ErrorIs(t, err, services.ErrUploadSlugConflict)
	})
}

// A private upload is found by its slug, so a file received again resolves to
// the upload an earlier release stored under that slug.
func TestUploadService_LegacyPrivateSlugResolvesToTheSameContent(t *testing.T) {
	e := newContentHashEnv(t)
	private := filepath.Join(e.root, uploadsconfig.PrivateDirectory)
	content := []byte("private letter")
	legacy := e.legacy(t, private, "letter.txt", "letter", content)

	got, err := e.svc.CreatePrivate(e.ctx, uploadDTO("letter.txt", "letter", content), private)
	require.NoError(t, err)
	assert.Equal(t, legacy.ID(), got.ID())

	_, err = e.svc.CreatePrivate(e.ctx, uploadDTO("letter.txt", "letter", []byte("another letter")), private)
	require.ErrorIs(t, err, services.ErrUploadSlugConflict)
}

// An upload of an earlier release whose file is gone cannot be compared, so the
// content is stored again instead of resolving to a record nobody can open.
func TestUploadService_LegacyUploadWithoutItsFileIsNotReused(t *testing.T) {
	e := newContentHashEnv(t)
	content := []byte("lost and found")
	legacy := e.legacy(t, e.root, "lost.txt", "", content)
	require.NoError(t, os.Remove(legacy.Path()))

	created, err := e.svc.Create(e.ctx, uploadDTO("lost.txt", "", content))
	require.NoError(t, err)
	assert.NotEqual(t, legacy.ID(), created.ID())
	e.requireStored(t, created, content)
}

// The batch check reads a legacy upload where it is stored now, also after an
// earlier file of the batch is planned to move it.
func TestUploadService_CreateManyFollowsAMovedLegacyUpload(t *testing.T) {
	e := newContentHashEnv(t)
	first, second := []byte("first brand"), []byte("second brand")
	holder := e.legacy(t, e.root, "page.html", "brand", first)
	existing := e.legacy(t, e.root, "second.txt", "spare", second)

	_, err := e.svc.CreateMany(e.ctx, []*upload.CreateDTO{
		uploadDTO("second.txt", "brand", second), // takes the slug of holder
		uploadDTO("first.txt", "other", first),   // resolves to holder, served as HTML
	})
	require.ErrorIs(t, err, upload.ErrTypeRejected)
	for _, want := range []upload.Upload{holder, existing} {
		got, err := e.repo.GetByID(e.ctx, want.ID())
		require.NoError(t, err)
		assert.Equal(t, want.Slug(), got.Slug(), "nothing moved before the refusal")
	}
}

// A private upload of an earlier release that got no slug is found by the
// default slug of that time.
func TestUploadService_LegacyDefaultPrivateSlugResolvesToTheSameContent(t *testing.T) {
	create := map[string]func(contentHashEnv, string, string, []byte) (upload.Upload, error){
		"CreatePrivate": func(e contentHashEnv, private, slug string, content []byte) (upload.Upload, error) {
			return e.svc.CreatePrivate(e.ctx, uploadDTO("letter.bin", slug, content), private)
		},
		"AdoptLocalFilePrivate": func(e contentHashEnv, private, slug string, content []byte) (upload.Upload, error) {
			source := filepath.Join(e.root, "staged")
			if err := os.WriteFile(source, content, 0o600); err != nil {
				return nil, err
			}
			return e.svc.AdoptLocalFilePrivate(e.ctx, source, &upload.CreateDTO{Name: "letter.bin", Slug: slug}, private)
		},
	}
	a, err := hex.DecodeString(sameMD5A)
	require.NoError(t, err)
	b, err := hex.DecodeString(sameMD5B)
	require.NoError(t, err)

	tests := []struct {
		name    string
		public  bool
		slug    string
		content []byte
		same    bool
	}{
		{name: "same content", content: a, same: true},
		{name: "same hash only", content: b},
		{name: "slug of the caller", slug: "letter", content: a},
		{name: "public upload", public: true, content: a},
	}
	for call, run := range create {
		for _, tt := range tests {
			t.Run(call+"/"+tt.name, func(t *testing.T) {
				e := newContentHashEnv(t)
				private := filepath.Join(e.root, uploadsconfig.PrivateDirectory)
				require.NoError(t, os.MkdirAll(private, 0o700))
				dir := private
				if tt.public {
					dir = e.root
				}
				legacy := e.legacy(t, dir, "letter.bin", "", a)

				got, err := run(e, private, tt.slug, tt.content)
				require.NoError(t, err)
				assert.Equal(t, tt.same, got.ID() == legacy.ID())
				assert.Equal(t, private, filepath.Dir(got.Path()))
				e.requireStored(t, got, tt.content)
				e.requireStored(t, legacy, a)
			})
		}
	}
}

// readFails is a storage whose reads fail with err.
type readFails struct {
	upload.Storage
	err error
}

func (s readFails) Open(context.Context, string) ([]byte, error) { return nil, s.err }

// An upload in an object store the deployment is not configured for cannot be
// compared, so the content is stored again. A read that may work later fails
// the call instead of storing a second upload.
func TestUploadService_LegacyUploadThatCannotBeRead(t *testing.T) {
	content := []byte("archived elsewhere")
	setup := func(t *testing.T, dir string) (contentHashEnv, *persistence.FSStorage) {
		t.Helper()
		e := newContentHashEnv(t)
		storage, err := persistence.NewFSStorage(&uploadsconfig.Config{Path: e.root})
		require.NoError(t, err)
		_, err = e.repo.Create(e.ctx, upload.New(md5Hex(content), dir+"/"+md5Hex(content)+".txt", "a.txt", md5Hex(content), len(content), mimetype.Detect(content)))
		require.NoError(t, err)
		return e, storage
	}
	service := func(e contentHashEnv, storage upload.Storage) *services.UploadService {
		return services.NewConfiguredUploadService(e.repo, storage, eventbus.NewEventPublisher(logrus.New()), &uploadsconfig.Config{Path: e.root})
	}
	for name, s3 := range map[string]upload.Storage{
		"S3 is not configured": nil,
		"another bucket":       persistence.NewS3StorageWithClient("current", nil, nil),
	} {
		t.Run(name, func(t *testing.T) {
			e, local := setup(t, "s3://former/uploads")
			routed, err := persistence.NewRoutedStorage(local, s3, false)
			require.NoError(t, err)

			created, err := service(e, routed).Create(e.ctx, uploadDTO("a.txt", "", content))
			require.NoError(t, err)
			assert.Equal(t, upload.ContentHash(content), created.Hash())
			e.requireStored(t, created, content)
		})
	}
	t.Run("temporary error", func(t *testing.T) {
		e, local := setup(t, "s3://former/uploads")
		timeout := errors.New("connection timed out")

		_, err := service(e, readFails{Storage: local, err: timeout}).Create(e.ctx, uploadDTO("a.txt", "", content))
		require.ErrorIs(t, err, timeout)
		_, err = e.repo.GetByHash(e.ctx, upload.ContentHash(content))
		require.ErrorIs(t, err, persistence.ErrUploadNotFound)
	})
}

// An upload whose file is gone does not keep its slug from another upload.
func TestUploadService_SlugMovesAwayFromAnUploadWithoutItsFile(t *testing.T) {
	e := newContentHashEnv(t)
	lost, err := e.svc.Create(e.ctx, uploadDTO("old.txt", "brand", []byte("old brand")))
	require.NoError(t, err)
	content := []byte("new brand")
	existing, err := e.svc.Create(e.ctx, uploadDTO("new.txt", "", content))
	require.NoError(t, err)
	require.NoError(t, os.Remove(lost.Path()))

	got, err := e.svc.Create(e.ctx, uploadDTO("new.txt", "brand", content))
	require.NoError(t, err)
	assert.Equal(t, existing.ID(), got.ID())
	assert.Equal(t, "brand", got.Slug())
	e.requireStored(t, got, content)

	parked, err := e.repo.GetByID(e.ctx, lost.ID())
	require.NoError(t, err)
	assert.Equal(t, parked.Hash(), parked.Slug())
	assert.NotEqual(t, got.Path(), parked.Path(), "the record without a file does not show the file of another upload")
}
