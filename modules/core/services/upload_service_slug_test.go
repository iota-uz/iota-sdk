package services_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
)

func TestUploadService_RefusesSlugsThatAreNotPlainNames(t *testing.T) {
	t.Parallel()
	slugs := []string{
		"page.html", "../../tmp/evil.html", "../.env", "a/b", `a\b`, ".hidden", "x.", "with space",
		"slug\x00", "ünï", string(bytes.Repeat([]byte("a"), 129)),
	}
	for _, slug := range slugs {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			repo := new(MockUploadRepository)
			storage := new(MockUploadStorage)
			service := services.NewUploadService(repo, storage, nil)
			dto := func() *upload.CreateDTO {
				return &upload.CreateDTO{File: bytes.NewReader([]byte("hello <script>alert(1)</script>")), Name: "note", Size: 31, Slug: slug}
			}
			ctx := context.Background()

			require.ErrorIs(t, service.Check(ctx, dto()), upload.ErrTypeRejected)
			_, err := service.Create(ctx, dto())
			rejection, ok := upload.AsRejection(err)
			require.True(t, ok, "%v", err)
			assert.Equal(t, upload.RejectInvalidSlug, rejection.Reason)
			_, err = service.CreateKeeping(ctx, dto())
			require.ErrorIs(t, err, upload.ErrTypeRejected)
			_, err = service.CreatePrivate(ctx, dto(), filepath.Join(t.TempDir(), ".private"))
			require.ErrorIs(t, err, upload.ErrTypeRejected)
			_, err = service.CreateMany(ctx, []*upload.CreateDTO{dto()})
			require.ErrorIs(t, err, upload.ErrTypeRejected)

			storage.AssertNotCalled(t, "Save", mock.Anything, mock.Anything, mock.Anything)
			repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
		})
	}
}

func TestUploadService_AcceptsPlainSlugs(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"abc", "ABC123", "emailattachment0123abcdef", "brand-logo_v2", string(bytes.Repeat([]byte("a"), 128))} {
		require.NoError(t, upload.ValidateSlug(slug), slug)
	}
	require.NoError(t, upload.ValidateSlug(""), "an empty slug becomes the content hash")
}

// An upload whose bytes match an earlier upload is checked against the name it
// arrives with and the path the earlier upload is served from, not against
// the earlier upload's display name.
func TestUploadService_DeduplicatedUploadIsCheckedByIncomingNameAndServedPath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var logo bytes.Buffer
	require.NoError(t, png.Encode(&logo, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	dto := func(name string) *upload.CreateDTO {
		return &upload.CreateDTO{File: bytes.NewReader(logo.Bytes()), Name: name, Size: logo.Len(), Profile: upload.ProfileImageOrSVG}
	}
	entity, _, err := dto("logo.png").ToEntity()
	require.NoError(t, err)

	t.Run("earlier display name does not decide", func(t *testing.T) {
		t.Parallel()
		earlier := upload.New(entity.Hash(), "static/"+entity.Hash()+".png", "setup.exe.png", entity.Hash(), logo.Len(), entity.Mimetype())
		repo := new(MockUploadRepository)
		repo.On("GetBySlug", ctx, entity.Hash()).Return(earlier, nil).Once()
		storage := new(MockUploadStorage)
		service := services.NewUploadService(repo, storage, nil)
		got, err := service.Create(ctx, dto("logo.png"))
		require.NoError(t, err)
		assert.Equal(t, earlier, got, "the earlier record is returned unchanged")

		tenant := uuid.New()
		stored := upload.NewWithID(9, tenant, earlier.Hash(), earlier.Path(), earlier.Name(), earlier.Slug(), logo.Len(), earlier.Mimetype(), earlier.Type(), earlier.CreatedAt(), earlier.UpdatedAt())
		repo.On("GetByID", mock.Anything, uint(9)).Return(stored, nil).Once()
		storage.On("Open", mock.Anything, earlier.Path()).Return(logo.Bytes(), nil).Once()
		_, err = service.VerifyAssignable(ctx, tenant, 9, upload.ProfileImageOrSVG)
		require.NoError(t, err)
	})

	t.Run("incoming name still decides", func(t *testing.T) {
		t.Parallel()
		repo := new(MockUploadRepository)
		storage := new(MockUploadStorage)
		service := services.NewUploadService(repo, storage, nil)
		_, err := service.Create(ctx, dto("logo.exe.png"))
		require.ErrorIs(t, err, upload.ErrTypeRejected)
	})

	t.Run("served path still decides", func(t *testing.T) {
		t.Parallel()
		earlier := upload.New(entity.Hash(), "static/"+entity.Hash()+".html", "logo.png", entity.Hash(), logo.Len(), entity.Mimetype())
		repo := new(MockUploadRepository)
		repo.On("GetBySlug", ctx, entity.Hash()).Return(earlier, nil).Once()
		storage := new(MockUploadStorage)
		service := services.NewUploadService(repo, storage, nil)
		_, err := service.Create(ctx, dto("logo.png"))
		require.ErrorIs(t, err, upload.ErrTypeRejected)
	})
}

// A batch is checked whole before anything is stored, including the earlier
// uploads it would reuse: a later file matching an upload served as HTML must
// not leave an earlier sibling stored.
func TestUploadService_CreateManyChecksReuseTargetsFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dto := func(name, content string) *upload.CreateDTO {
		return &upload.CreateDTO{File: bytes.NewReader([]byte(content)), Name: name, Size: len(content)}
	}
	fresh, _, err := dto("new.txt", "fresh notes").ToEntity()
	require.NoError(t, err)
	reused, _, err := dto("reused.txt", "legacy notes").ToEntity()
	require.NoError(t, err)
	legacy := upload.New(reused.Hash(), "static/"+reused.Hash()+".html", "legacy.html", reused.Hash(), 12, reused.Mimetype())

	repo := new(MockUploadRepository)
	repo.On("GetBySlug", mock.Anything, fresh.Hash()).Return(nil, persistence.ErrUploadNotFound).Maybe()
	repo.On("GetByHash", mock.Anything, fresh.Hash()).Return(nil, persistence.ErrUploadNotFound).Maybe()
	repo.On("GetBySlug", mock.Anything, reused.Hash()).Return(legacy, nil).Maybe()
	repo.On("GetPaginated", mock.Anything, mock.Anything).Return([]upload.Upload{}, nil).Maybe()
	storage := new(MockUploadStorage)
	service := services.NewUploadService(repo, storage, nil)

	first, second := dto("new.txt", "fresh notes"), dto("reused.txt", "legacy notes")
	_, err = service.CreateMany(ctx, []*upload.CreateDTO{first, second})
	require.ErrorIs(t, err, upload.ErrTypeRejected)
	storage.AssertNotCalled(t, "Save", mock.Anything, mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
	for _, d := range []*upload.CreateDTO{first, second} {
		offset, err := d.File.Seek(0, io.SeekCurrent)
		require.NoError(t, err)
		assert.Zero(t, offset, "%s is rewound", d.Name)
		assert.Empty(t, d.Slug, "%s keeps its slug", d.Name)
	}
}

// A later file of a batch that would reuse what an earlier file of the same
// batch stores is checked against that upload's stored path before anything
// is stored.
func TestUploadService_CreateManyChecksReuseOfAnEarlierSibling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var img bytes.Buffer
	require.NoError(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	first := &upload.CreateDTO{File: bytes.NewReader(img.Bytes()), Name: "first.txt", Size: img.Len(), Profile: upload.ProfilePublic}
	second := &upload.CreateDTO{File: bytes.NewReader(img.Bytes()), Name: "second.png", Size: img.Len(), Profile: upload.ProfileRasterImage}
	entity, _, err := (&upload.CreateDTO{File: bytes.NewReader(img.Bytes()), Name: "x.png", Size: img.Len()}).ToEntity()
	require.NoError(t, err)

	repo := new(MockUploadRepository)
	repo.On("GetBySlug", mock.Anything, entity.Hash()).Return(nil, persistence.ErrUploadNotFound).Maybe()
	repo.On("GetByHash", mock.Anything, entity.Hash()).Return(nil, persistence.ErrUploadNotFound).Maybe()
	repo.On("GetPaginated", mock.Anything, mock.Anything).Return([]upload.Upload{}, nil).Maybe()
	storage := new(MockUploadStorage)
	service := services.NewUploadService(repo, storage, nil)

	_, err = service.CreateMany(ctx, []*upload.CreateDTO{first, second})
	require.ErrorIs(t, err, upload.ErrTypeRejected)
	storage.AssertNotCalled(t, "Save", mock.Anything, mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

// A file that takes over a slug replaces the earlier file of the batch that
// held it: a later file with that earlier content does not resolve to it.
func TestUploadService_CreateManyForgetsAReplacedSibling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pngOf := func(size int) []byte {
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, size, size))))
		return b.Bytes()
	}
	contentA, contentB := pngOf(2), pngOf(3)
	dto := func(name, slug string, content []byte, profile upload.Profile) *upload.CreateDTO {
		return &upload.CreateDTO{File: bytes.NewReader(content), Name: name, Size: len(content), Slug: slug, Profile: profile}
	}
	batch := []*upload.CreateDTO{
		dto("brand.txt", "brand", contentA, upload.ProfilePublic),
		dto("brand.txt", "brand", contentB, upload.ProfilePublic),
		dto("third.png", "third", contentA, upload.ProfileRasterImage),
	}
	repo := new(MockUploadRepository)
	repo.On("GetBySlug", mock.Anything, mock.Anything).Return(nil, persistence.ErrUploadNotFound)
	repo.On("GetByHash", mock.Anything, mock.Anything).Return(nil, persistence.ErrUploadNotFound)
	repo.On("GetPaginated", mock.Anything, mock.Anything).Return([]upload.Upload{}, nil)
	storage := new(MockUploadStorage)
	storage.On("Save", mock.Anything, mock.Anything, mock.Anything).Return(errors.New("stop after the preflight"))
	service := services.NewUploadService(repo, storage, nil)

	_, err := service.CreateMany(ctx, batch)
	require.EqualError(t, err, "stop after the preflight", "the preflight passes and storing starts")
}

// A holder that gives its slug to an upload of other content keeps its stored
// extension under its hash slug, and a later file of the batch that reuses it
// is checked under that path before anything is stored.
func TestUploadService_CreateManyChecksADisplacedHolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pngOf := func(size int) []byte {
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, size, size))))
		return b.Bytes()
	}
	contentA, contentB := pngOf(2), pngOf(3)
	dto := func(name, slug string, content []byte, profile upload.Profile) *upload.CreateDTO {
		return &upload.CreateDTO{File: bytes.NewReader(content), Name: name, Size: len(content), Slug: slug, Profile: profile}
	}
	batch := []*upload.CreateDTO{
		dto("brand.txt", "brand", contentA, upload.ProfilePublic),
		dto("spare.png", "spare", contentB, upload.ProfilePublic),
		dto("replacement.png", "brand", contentB, upload.ProfilePublic),
		dto("final.png", "final", contentA, upload.ProfileRasterImage),
	}
	repo := new(MockUploadRepository)
	repo.On("GetBySlug", mock.Anything, mock.Anything).Return(nil, persistence.ErrUploadNotFound)
	repo.On("GetByHash", mock.Anything, mock.Anything).Return(nil, persistence.ErrUploadNotFound)
	repo.On("GetPaginated", mock.Anything, mock.Anything).Return([]upload.Upload{}, nil)
	storage := new(MockUploadStorage)
	service := services.NewUploadService(repo, storage, nil)

	_, err := service.CreateMany(ctx, batch)
	require.ErrorIs(t, err, upload.ErrTypeRejected)
	storage.AssertNotCalled(t, "Save", mock.Anything, mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

// Several uploads may hold the same content. A content lookup skips the ones
// the batch has changed and checks the next one, as Create will find it.
func TestUploadService_CreateManyChecksTheNextUploadOfTheSameContent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pngOf := func(size int) []byte {
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, size, size))))
		return b.Bytes()
	}
	contentA, contentB := pngOf(2), pngOf(3)
	a, _, err := (&upload.CreateDTO{File: bytes.NewReader(contentA), Name: "a.png", Size: len(contentA)}).ToEntity()
	require.NoError(t, err)
	now := a.CreatedAt()
	brand := upload.NewWithID(1, uuid.Nil, a.Hash(), "static/brand.txt", "brand.txt", "brand", len(contentA), a.Mimetype(), a.Type(), now, now)
	other := upload.NewWithID(2, uuid.Nil, a.Hash(), "static/other.txt", "other.txt", "other", len(contentA), a.Mimetype(), a.Type(), now, now)

	repo := new(MockUploadRepository)
	repo.On("GetBySlug", mock.Anything, "brand").Return(brand, nil)
	repo.On("GetBySlug", mock.Anything, mock.Anything).Return(nil, persistence.ErrUploadNotFound)
	repo.On("GetPaginated", mock.Anything, mock.MatchedBy(func(p *upload.FindParams) bool { return p.Hash == a.Hash() })).Return([]upload.Upload{brand, other}, nil)
	repo.On("GetPaginated", mock.Anything, mock.Anything).Return([]upload.Upload{}, nil)
	storage := new(MockUploadStorage)
	service := services.NewUploadService(repo, storage, nil)

	_, err = service.CreateMany(ctx, []*upload.CreateDTO{
		{File: bytes.NewReader(contentB), Name: "brand.png", Size: len(contentB), Slug: "brand", Profile: upload.ProfilePublic},
		{File: bytes.NewReader(contentA), Name: "logo.png", Size: len(contentA), Profile: upload.ProfileRasterImage},
	})
	require.ErrorIs(t, err, upload.ErrTypeRejected)
	storage.AssertNotCalled(t, "Save", mock.Anything, mock.Anything, mock.Anything)
	repo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
}
