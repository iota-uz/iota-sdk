package persistence_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/pkg/composables"

	"github.com/gabriel-vasile/mimetype"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGormUploadRepository_CRUD(t *testing.T) {
	t.Parallel()
	f := setupTest(t)

	uploadRepository := persistence.NewUploadRepository()

	t.Run("Create", func(t *testing.T) {
		// Create test data
		mime := mimetype.Lookup("image/jpeg")
		uploadData := upload.New(
			"test-hash",
			"uploads/test.jpg",
			"test.jpg",
			"",
			1024,
			mime,
		)

		// Create upload
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)
		assert.NotEqual(t, uint(0), createdUpload.ID())
		assert.Equal(t, "test-hash", createdUpload.Hash())
		assert.Equal(t, "uploads/test.jpg", createdUpload.Path())
		assert.Equal(t, "test.jpg", createdUpload.Name())
		assert.Equal(t, 1024, createdUpload.Size().Bytes())
		assert.Equal(t, "image/jpeg", createdUpload.Mimetype().String())
		assert.Equal(t, upload.UploadTypeImage, createdUpload.Type())
		assert.True(t, createdUpload.IsImage())
		assert.NotZero(t, createdUpload.CreatedAt())
		assert.NotZero(t, createdUpload.UpdatedAt())
	})

	t.Run("GetByID", func(t *testing.T) {
		// Create test data
		mime := mimetype.Lookup("application/pdf")
		uploadData := upload.New(
			"pdf-hash",
			"uploads/document.pdf",
			"document.pdf",
			"",
			2048,
			mime,
		)

		// Create upload
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Get upload by ID
		retrievedUpload, err := uploadRepository.GetByID(f.Ctx, createdUpload.ID())
		require.NoError(t, err)
		assert.Equal(t, createdUpload.ID(), retrievedUpload.ID())
		assert.Equal(t, "pdf-hash", retrievedUpload.Hash())
		assert.Equal(t, "uploads/document.pdf", retrievedUpload.Path())
		assert.Equal(t, "document.pdf", retrievedUpload.Name())
		assert.Equal(t, 2048, retrievedUpload.Size().Bytes())
		assert.Equal(t, "application/pdf", retrievedUpload.Mimetype().String())
		assert.Equal(t, upload.UploadTypeDocument, retrievedUpload.Type())
		assert.False(t, retrievedUpload.IsImage())
		// BiChat stores this URL as the attachment download link. A loaded
		// upload carries no host, so the link must stay on the serving origin
		// instead of pointing browsers at "http://localhost/...".
		// Falsely green if the repository started returning a different path.
		assert.Equal(t, "/uploads/document.pdf", retrievedUpload.URL().String())
	})

	t.Run("GetByHash", func(t *testing.T) {
		// Create test data with unique hash
		uniqueHash := "unique-hash-" + time.Now().Format("20060102150405")
		mime := mimetype.Lookup("text/plain")
		uploadData := upload.New(
			uniqueHash,
			"uploads/text.txt",
			"text.txt",
			"",
			512,
			mime,
		)

		// Create upload
		_, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Get upload by hash
		retrievedUpload, err := uploadRepository.GetByHash(f.Ctx, uniqueHash)
		require.NoError(t, err)
		assert.Equal(t, uniqueHash, retrievedUpload.Hash())
		assert.Equal(t, "uploads/text.txt", retrievedUpload.Path())
		assert.Equal(t, "text.txt", retrievedUpload.Name())
		assert.Equal(t, 512, retrievedUpload.Size().Bytes())
		assert.Equal(t, "text/plain", retrievedUpload.Mimetype().String())
		assert.Equal(t, upload.UploadTypeDocument, retrievedUpload.Type())
	})

	t.Run("GetBySlug", func(t *testing.T) {
		uniqueHash := "unique-slug-hash-" + time.Now().Format("20060102150405")
		slug := "unique-slug-" + time.Now().Format("20060102150405")
		mime := mimetype.Lookup("text/plain")

		uploadData := upload.New(uniqueHash, "uploads/unique-hash.txt", "text.txt", slug, 512, mime)

		_, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		retrievedUpload, err := uploadRepository.GetBySlug(f.Ctx, slug)
		require.NoError(t, err)

		assert.Equal(t, slug, retrievedUpload.Slug())
		assert.Equal(t, "uploads/unique-hash.txt", retrievedUpload.Path())
		assert.Equal(t, "text.txt", retrievedUpload.Name())
		assert.Equal(t, 512, retrievedUpload.Size().Bytes())
		assert.Equal(t, "text/plain", retrievedUpload.Mimetype().String())
		assert.Equal(t, upload.UploadTypeDocument, retrievedUpload.Type())
	})

	t.Run("GetAll", func(t *testing.T) {
		// Get all uploads
		uploads, err := uploadRepository.GetAll(f.Ctx)
		require.NoError(t, err)
		assert.NotEmpty(t, uploads)
	})

	t.Run("Count", func(t *testing.T) {
		// Count uploads
		count, err := uploadRepository.Count(f.Ctx)
		require.NoError(t, err)
		assert.NotZero(t, count)
	})

	t.Run("Update", func(t *testing.T) {
		// Create test data
		mime := mimetype.Lookup("image/png")
		uploadData := upload.New(
			"update-hash",
			"uploads/update.png",
			"update.png",
			"",
			4096,
			mime,
		)

		// Create upload
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Create a new upload with the same ID for update
		updatedMime := mimetype.Lookup("image/png")
		updatedUpload := upload.NewWithID(
			createdUpload.ID(),
			createdUpload.TenantID(),
			"updated-hash",
			"uploads/updated.png",
			"updated.png",
			"",
			8192,
			updatedMime,
			upload.UploadTypeImage,
			createdUpload.CreatedAt(),
			time.Now(),
		)

		// Update upload
		err = uploadRepository.Update(f.Ctx, updatedUpload)
		require.NoError(t, err)

		// Get updated upload
		retrievedUpload, err := uploadRepository.GetByID(f.Ctx, createdUpload.ID())
		require.NoError(t, err)
		assert.Equal(t, "updated-hash", retrievedUpload.Hash())
		assert.Equal(t, "uploads/updated.png", retrievedUpload.Path())
		assert.Equal(t, "updated.png", retrievedUpload.Name())
		assert.Equal(t, 8192, retrievedUpload.Size().Bytes())
	})

	t.Run("GetPaginated", func(t *testing.T) {
		// Create multiple test uploads
		for i := 0; i < 5; i++ {
			mime := mimetype.Lookup("image/jpeg")
			uploadData := upload.New(
				"page-hash-"+time.Now().Format("20060102150405")+"-"+string(rune(i+48)),
				"uploads/page"+string(rune(i+48))+".jpg",
				"page"+string(rune(i+48))+".jpg",
				"",
				1024*(i+1),
				mime,
			)
			_, err := uploadRepository.Create(f.Ctx, uploadData)
			require.NoError(t, err)
		}

		// Test pagination
		params := &upload.FindParams{
			Limit:  3,
			Offset: 0,
			SortBy: upload.SortBy{
				Fields: []upload.SortByField{{
					Field:     upload.FieldSize,
					Ascending: true,
				}},
			},
		}

		uploads, err := uploadRepository.GetPaginated(f.Ctx, params)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(uploads), 3)

		// Verify sorting by size (ascending)
		for i := 0; i < len(uploads)-1; i++ {
			assert.LessOrEqual(t, uploads[i].Size().Bytes(), uploads[i+1].Size().Bytes())
		}

		// Test with different sort order
		params.SortBy.Fields[0].Ascending = false
		uploadsDesc, err := uploadRepository.GetPaginated(f.Ctx, params)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(uploadsDesc), 3)

		// Verify sorting by size (descending)
		for i := 0; i < len(uploadsDesc)-1; i++ {
			assert.GreaterOrEqual(t, uploadsDesc[i].Size().Bytes(), uploadsDesc[i+1].Size().Bytes())
		}

		// Test filtering by mimetype
		params = &upload.FindParams{
			Mimetype: mimetype.Lookup("image/jpeg"),
			Limit:    10,
			SortBy: upload.SortBy{
				Fields: []upload.SortByField{{
					Field:     upload.FieldName,
					Ascending: true,
				}},
			},
		}

		imageUploads, err := uploadRepository.GetPaginated(f.Ctx, params)
		require.NoError(t, err)
		for _, u := range imageUploads {
			assert.True(t, u.IsImage())
			assert.Equal(t, "image/jpeg", u.Mimetype().String())
		}
	})

	t.Run("Delete", func(t *testing.T) {
		// Create test data
		mime := mimetype.Lookup("image/gif")
		uploadData := upload.New(
			"delete-hash",
			"uploads/delete.gif",
			"delete.gif",
			"",
			2048,
			mime,
		)

		// Create upload
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Delete upload
		err = uploadRepository.Delete(f.Ctx, createdUpload.ID())
		require.NoError(t, err)

		// Try to get deleted upload
		_, err = uploadRepository.GetByID(f.Ctx, createdUpload.ID())
		require.Error(t, err)
		require.ErrorIs(t, err, persistence.ErrUploadNotFound)
	})

	t.Run("NotFound", func(t *testing.T) {
		// Try to get non-existent upload
		_, err := uploadRepository.GetByID(f.Ctx, 99999)
		require.Error(t, err)
		require.ErrorIs(t, err, persistence.ErrUploadNotFound)

		// Try to get upload with non-existent hash
		_, err = uploadRepository.GetByHash(f.Ctx, "non-existent-hash")
		require.Error(t, err)
		require.ErrorIs(t, err, persistence.ErrUploadNotFound)
	})

	t.Run("GetByIDs - Empty slice", func(t *testing.T) {
		// Get by empty slice should return empty slice
		uploads, err := uploadRepository.GetByIDs(f.Ctx, []uint{})
		require.NoError(t, err)
		assert.Empty(t, uploads)
	})

	t.Run("GetByIDs - Single upload", func(t *testing.T) {
		// Create test data
		mime := mimetype.Lookup("image/jpeg")
		uploadData := upload.New(
			"batch-hash-1",
			"uploads/batch1.jpg",
			"batch1.jpg",
			"",
			1024,
			mime,
		)

		// Create upload
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Get by IDs with single ID
		uploads, err := uploadRepository.GetByIDs(f.Ctx, []uint{createdUpload.ID()})
		require.NoError(t, err)
		assert.Len(t, uploads, 1)
		assert.Equal(t, createdUpload.ID(), uploads[0].ID())
		assert.Equal(t, "batch-hash-1", uploads[0].Hash())
	})

	t.Run("GetByIDs - Multiple uploads", func(t *testing.T) {
		// Create multiple test uploads
		var createdIDs []uint
		for i := 0; i < 5; i++ {
			mime := mimetype.Lookup("image/jpeg")
			uploadData := upload.New(
				"multi-hash-"+time.Now().Format("20060102150405")+"-"+string(rune(i+48)),
				"uploads/multi"+string(rune(i+48))+".jpg",
				"multi"+string(rune(i+48))+".jpg",
				"",
				1024*(i+1),
				mime,
			)
			createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
			require.NoError(t, err)
			createdIDs = append(createdIDs, createdUpload.ID())
		}

		// Get all by IDs
		uploads, err := uploadRepository.GetByIDs(f.Ctx, createdIDs)
		require.NoError(t, err)
		assert.Len(t, uploads, len(createdIDs))

		// Verify all IDs are present
		returnedIDMap := make(map[uint]bool)
		for _, upload := range uploads {
			returnedIDMap[upload.ID()] = true
		}
		for _, id := range createdIDs {
			assert.True(t, returnedIDMap[id], "ID %d should be in results", id)
		}
	})

	t.Run("GetByIDs - Deduplication", func(t *testing.T) {
		// Create test upload
		mime := mimetype.Lookup("image/jpeg")
		uploadData := upload.New(
			"dedup-hash",
			"uploads/dedup.jpg",
			"dedup.jpg",
			"",
			1024,
			mime,
		)
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Request with duplicate IDs
		duplicateIDs := []uint{createdUpload.ID(), createdUpload.ID(), createdUpload.ID()}
		uploads, err := uploadRepository.GetByIDs(f.Ctx, duplicateIDs)
		require.NoError(t, err)

		// Should still return only one upload
		assert.Len(t, uploads, 1)
		assert.Equal(t, createdUpload.ID(), uploads[0].ID())
	})

	t.Run("GetByIDs - Non-existent IDs", func(t *testing.T) {
		// Create test upload
		mime := mimetype.Lookup("image/jpeg")
		uploadData := upload.New(
			"exists-hash",
			"uploads/exists.jpg",
			"exists.jpg",
			"",
			1024,
			mime,
		)
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Request with mix of existing and non-existent IDs
		ids := []uint{createdUpload.ID(), 99998, 99999}
		uploads, err := uploadRepository.GetByIDs(f.Ctx, ids)
		require.NoError(t, err)

		// Should return only existing upload (gracefully skip non-existent IDs)
		assert.Len(t, uploads, 1)
		assert.Equal(t, createdUpload.ID(), uploads[0].ID())
	})

	t.Run("GetByIDs - Tenant isolation", func(t *testing.T) {
		// Create test upload in current tenant
		mime := mimetype.Lookup("image/jpeg")
		uploadData := upload.New(
			"tenant-hash",
			"uploads/tenant.jpg",
			"tenant.jpg",
			"",
			1024,
			mime,
		)
		createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
		require.NoError(t, err)

		// Get the upload (should work in current tenant context)
		uploads, err := uploadRepository.GetByIDs(f.Ctx, []uint{createdUpload.ID()})
		require.NoError(t, err)
		assert.Len(t, uploads, 1)
		assert.Equal(t, createdUpload.ID(), uploads[0].ID())
	})

	t.Run("GetByIDs - Large batch", func(t *testing.T) {
		// Create 100 test uploads
		var createdIDs []uint
		for i := 0; i < 100; i++ {
			mime := mimetype.Lookup("image/jpeg")
			uploadData := upload.New(
				"batch-large-"+time.Now().Format("20060102150405")+"-"+string(rune(i%10+48))+string(rune((i/10)%10+48)),
				"uploads/batch_large_"+string(rune(i%10+48))+string(rune((i/10)%10+48))+".jpg",
				"batch_large_"+string(rune(i%10+48))+string(rune((i/10)%10+48))+".jpg",
				"",
				1024*(i%10+1),
				mime,
			)
			createdUpload, err := uploadRepository.Create(f.Ctx, uploadData)
			require.NoError(t, err)
			createdIDs = append(createdIDs, createdUpload.ID())
		}

		// Get all by IDs in a single query
		uploads, err := uploadRepository.GetByIDs(f.Ctx, createdIDs)
		require.NoError(t, err)
		assert.Len(t, uploads, len(createdIDs))

		// Verify all IDs are present
		returnedIDMap := make(map[uint]bool)
		for _, upload := range uploads {
			returnedIDMap[upload.ID()] = true
		}
		for _, id := range createdIDs {
			assert.True(t, returnedIDMap[id], "ID %d should be in results", id)
		}
	})
}

func TestGormUploadRepository_VisibilityUploaderAndLayoutPath(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	uploadRepository := persistence.NewUploadRepository()

	var uploaderID uint
	require.NoError(t, f.Tx.QueryRow(f.Ctx, `INSERT INTO users (first_name, last_name, email, ui_language, type, tenant_id)
		VALUES ('Up', 'Loader', 'uploader-layout@example.com', 'en', 'user', $1) RETURNING id`, f.TenantID()).Scan(&uploaderID))

	mime := mimetype.Lookup("application/pdf")
	onDisk := upload.New("layout-disk-hash", "static/offer.pdf", "offer.pdf", "", 10, mime)
	onDisk.SetUploadedBy(uploaderID)
	created, err := uploadRepository.Create(f.Ctx, onDisk)
	require.NoError(t, err)
	assert.Equal(t, upload.VisibilityPrivate, created.Visibility())
	gotUploader, ok := created.UploadedBy()
	require.True(t, ok)
	assert.Equal(t, uploaderID, gotUploader)

	inS3, err := uploadRepository.Create(f.Ctx, upload.New("layout-s3-hash", upload.S3Path("granite-public", "static/rules.pdf"), "rules.pdf", "", 10, mime, upload.WithVisibility(upload.VisibilityPublic)))
	require.NoError(t, err)
	assert.Equal(t, upload.VisibilityPublic, inS3.Visibility())
	_, ok = inS3.UploadedBy()
	assert.False(t, ok)

	found, err := uploadRepository.GetByLayoutPath(f.Ctx, "static/offer.pdf")
	require.NoError(t, err)
	assert.Equal(t, created.ID(), found.ID())
	found, err = uploadRepository.GetByLayoutPath(f.Ctx, "static/rules.pdf")
	require.NoError(t, err)
	assert.Equal(t, inS3.ID(), found.ID())
	anonymous := composables.WithTenantID(f.Ctx, uuid.Nil)
	found, err = uploadRepository.GetByLayoutPath(anonymous, "static/rules.pdf")
	require.NoError(t, err)
	assert.Equal(t, inS3.ID(), found.ID())
	_, err = uploadRepository.GetByLayoutPath(composables.WithTenantID(f.Ctx, uuid.New()), "static/rules.pdf")
	require.ErrorIs(t, err, persistence.ErrUploadNotFound, "another tenant does not see the upload")
	for _, miss := range []string{"static/other.pdf", "rules.pdf", "granite-public/static/rules.pdf", "static/%"} {
		_, err = uploadRepository.GetByLayoutPath(f.Ctx, miss)
		require.ErrorIs(t, err, persistence.ErrUploadNotFound, miss)
	}

	moved := upload.NewWithID(created.ID(), created.TenantID(), created.Hash(), upload.S3Path("granite-private", "static/offer.pdf"), created.Name(), created.Slug(), 10, mime, created.Type(), created.CreatedAt(), time.Now(), upload.WithVisibility(upload.VisibilityPublic))
	moved.SetUploadedBy(uploaderID)
	require.NoError(t, uploadRepository.Update(f.Ctx, moved))
	found, err = uploadRepository.GetByLayoutPath(f.Ctx, "static/offer.pdf")
	require.NoError(t, err)
	assert.Equal(t, upload.S3Path("granite-private", "static/offer.pdf"), found.Path())
	assert.Equal(t, upload.VisibilityPublic, found.Visibility())
	gotUploader, ok = found.UploadedBy()
	require.True(t, ok)
	assert.Equal(t, uploaderID, gotUploader)
}
