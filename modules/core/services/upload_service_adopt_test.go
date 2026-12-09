package services_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

type memUploadRepo struct {
	byID   map[uint]upload.Upload
	byHash map[string]upload.Upload
	bySlug map[string]upload.Upload
	nextID uint
}

func newMemUploadRepo() *memUploadRepo {
	return &memUploadRepo{
		byID:   map[uint]upload.Upload{},
		byHash: map[string]upload.Upload{},
		bySlug: map[string]upload.Upload{},
		nextID: 1,
	}
}

func (r *memUploadRepo) GetAll(context.Context) ([]upload.Upload, error) { return nil, nil }
func (r *memUploadRepo) Count(context.Context) (int64, error)            { return int64(len(r.byID)), nil }
func (r *memUploadRepo) GetPaginated(context.Context, *upload.FindParams) ([]upload.Upload, error) {
	return nil, nil
}
func (r *memUploadRepo) GetByID(_ context.Context, id uint) (upload.Upload, error) {
	u, ok := r.byID[id]
	if !ok {
		return nil, persistence.ErrUploadNotFound
	}
	return u, nil
}
func (r *memUploadRepo) GetByIDs(context.Context, []uint) ([]upload.Upload, error) { return nil, nil }
func (r *memUploadRepo) GetByHash(_ context.Context, hash string) (upload.Upload, error) {
	u, ok := r.byHash[hash]
	if !ok {
		return nil, persistence.ErrUploadNotFound
	}
	return u, nil
}
func (r *memUploadRepo) GetBySlug(_ context.Context, slug string) (upload.Upload, error) {
	u, ok := r.bySlug[slug]
	if !ok {
		return nil, persistence.ErrUploadNotFound
	}
	return u, nil
}
func (r *memUploadRepo) GetByLayoutPath(_ context.Context, layoutPath string) (upload.Upload, error) {
	for _, u := range r.byID {
		if upload.LayoutPath(u.Path()) == layoutPath {
			return u, nil
		}
	}
	return nil, persistence.ErrUploadNotFound
}
func (r *memUploadRepo) Exists(_ context.Context, id uint) (bool, error) {
	_, ok := r.byID[id]
	return ok, nil
}
func (r *memUploadRepo) Create(_ context.Context, data upload.Upload) (upload.Upload, error) {
	id := r.nextID
	r.nextID++
	data.SetID(id)
	r.byID[id] = data
	r.byHash[data.Hash()] = data
	r.bySlug[data.Slug()] = data
	return data, nil
}
func (r *memUploadRepo) Update(_ context.Context, data upload.Upload) error {
	r.byID[data.ID()] = data
	return nil
}
func (r *memUploadRepo) Delete(_ context.Context, id uint) error {
	delete(r.byID, id)
	return nil
}

type streamingStubStorage struct {
	location      string
	savedByReader map[string][]byte
	savedByBytes  int
	renamedFromTo [2]string
	renameErr     error
}

func (s *streamingStubStorage) StorageLocation() string { return s.location }
func (s *streamingStubStorage) Open(_ context.Context, name string) ([]byte, error) {
	return s.savedByReader[name], nil
}
func (s *streamingStubStorage) Save(_ context.Context, _ string, _ []byte) error {
	s.savedByBytes++
	return nil
}
func (s *streamingStubStorage) SaveReader(_ context.Context, name string, r io.Reader, _ int64, _ string) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if s.savedByReader == nil {
		s.savedByReader = map[string][]byte{}
	}
	s.savedByReader[name] = data
	return nil
}
func (s *streamingStubStorage) Rename(_ context.Context, oldPath, newPath string) error {
	if s.renameErr != nil {
		return s.renameErr
	}
	s.renamedFromTo = [2]string{oldPath, newPath}
	return nil
}

// TestUploadService_AdoptLocalFile verifies streaming adoption on filesystem and S3
// backends: files inside the uploads root are moved atomically with os.Rename,
// S3 targets stream through SaveReader instead of buffering Save([]byte), policy
// refusals leave the source file untouched, and duplicate hashes reuse the existing upload.
// What would make this falsely green: calling Create/io.ReadAll instead of Rename/SaveReader.
func TestUploadService_AdoptLocalFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	mp4Bytes := append([]byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, bytes.Repeat([]byte("A"), 4096)...)

	t.Run("moves local file inside uploads root without copying and deduplicates by hash", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		cfg := &uploadsconfig.Config{Path: root}
		fsStorage, err := persistence.NewFSStorage(cfg)
		require.NoError(t, err)
		repo := newMemUploadRepo()
		svc := services.NewConfiguredUploadService(repo, fsStorage, eventbus.NewEventPublisher(logrus.New()), cfg)

		tusDir := filepath.Join(root, ".tus")
		require.NoError(t, os.MkdirAll(tusDir, 0o700))
		src1 := filepath.Join(tusDir, "rec-1")
		require.NoError(t, os.WriteFile(src1, mp4Bytes, 0o600))

		created, err := svc.AdoptLocalFile(ctx, src1, &upload.CreateDTO{
			Name:     "inspection.mp4",
			GeoPoint: &upload.GeoPoint{Lat: 41.31, Lng: 69.28},
		})
		require.NoError(t, err)
		assert.Equal(t, len(mp4Bytes), created.Size().Bytes())
		assert.NotNil(t, created.GeoPoint())
		_, statSrcErr := os.Stat(src1)
		assert.True(t, os.IsNotExist(statSrcErr), "source file should have been moved into uploads root")
		storedBytes, err := os.ReadFile(created.Path())
		require.NoError(t, err)
		assert.Equal(t, mp4Bytes, storedBytes)

		// Second file with identical content reuses the existing record and removes the staging file.
		src2 := filepath.Join(tusDir, "rec-2")
		require.NoError(t, os.WriteFile(src2, mp4Bytes, 0o600))
		reused, err := svc.AdoptLocalFile(ctx, src2, &upload.CreateDTO{Name: "inspection-dup.mp4"})
		require.NoError(t, err)
		assert.Equal(t, created.ID(), reused.ID())
		_, statSrc2Err := os.Stat(src2)
		assert.True(t, os.IsNotExist(statSrc2Err), "duplicate staging file should be removed")
	})

	t.Run("rejects disallowed file type and leaves source untouched", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		cfg := &uploadsconfig.Config{Path: root}
		fsStorage, err := persistence.NewFSStorage(cfg)
		require.NoError(t, err)
		svc := services.NewConfiguredUploadService(newMemUploadRepo(), fsStorage, eventbus.NewEventPublisher(logrus.New()), cfg)

		src := filepath.Join(root, "bad.sh")
		require.NoError(t, os.WriteFile(src, []byte("#!/bin/sh\necho hi\n"), 0o600))

		_, err = svc.AdoptLocalFile(ctx, src, &upload.CreateDTO{Name: "bad.sh"})
		require.Error(t, err)
		require.ErrorIs(t, err, upload.ErrTypeRejected)
		_, statErr := os.Stat(src)
		assert.NoError(t, statErr, "rejected source file must remain untouched for caller cleanup")
	})

	t.Run("streams to S3 via SaveReader instead of buffered Save", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		src := filepath.Join(tmpDir, "s3-source")
		require.NoError(t, os.WriteFile(src, mp4Bytes, 0o600))

		stub := &streamingStubStorage{location: "s3://private-bucket"}
		cfg := &uploadsconfig.Config{Path: "static"}
		svc := services.NewConfiguredUploadService(newMemUploadRepo(), stub, eventbus.NewEventPublisher(logrus.New()), cfg)

		created, err := svc.AdoptLocalFile(ctx, src, &upload.CreateDTO{Name: "kasko-" + uuid.NewString() + ".mp4"})
		require.NoError(t, err)
		assert.Equal(t, 0, stub.savedByBytes, "must stream via SaveReader, not buffered Save")
		assert.Equal(t, mp4Bytes, stub.savedByReader[created.Path()])
		_, statErr := os.Stat(src)
		assert.True(t, os.IsNotExist(statErr), "local staging file should be removed after S3 SaveReader")
	})
}
