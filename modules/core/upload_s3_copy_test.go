package core_test

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

// newHTTPStorage is the storage of the configuration, with the real S3 client,
// against an object store served over plain HTTP from memory.
func newHTTPStorage(t *testing.T) (*persistence.RoutedStorage, *memoryS3, *uploadsconfig.Config) {
	t.Helper()
	memory := newMemoryS3()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		source := r.Header.Get("X-Amz-Copy-Source")
		var err error
		switch {
		case r.Method == http.MethodPut && source != "":
			_, err = memory.CopyObject(r.Context(), &s3.CopyObjectInput{Bucket: &bucket, Key: &key, CopySource: &source})
			if err == nil {
				_, _ = io.WriteString(w, xml.Header+"<CopyObjectResult></CopyObjectResult>")
			}
		case r.Method == http.MethodPut:
			_, err = memory.PutObject(r.Context(), &s3.PutObjectInput{Bucket: &bucket, Key: &key, Body: r.Body, ContentType: aws.String(r.Header.Get("Content-Type"))})
		case r.Method == http.MethodDelete:
			_, err = memory.DeleteObject(r.Context(), &s3.DeleteObjectInput{Bucket: &bucket, Key: &key})
			w.WriteHeader(http.StatusNoContent)
		default:
			var out *s3.GetObjectOutput
			if out, err = memory.GetObject(r.Context(), &s3.GetObjectInput{Bucket: &bucket, Key: &key}); err == nil {
				w.Header().Set("Content-Type", aws.ToString(out.ContentType))
				_, _ = io.Copy(w, out.Body)
			}
		}
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, xml.Header+"<Error><Code>NoSuchKey</Code></Error>")
		}
	}))
	t.Cleanup(server.Close)

	settings := uploadsconfig.S3Config{
		Endpoint: server.URL,
		Bucket:   testBucket,
		Access:   uploadsconfig.S3CredentialPart{Key: "access"},
		Secret:   uploadsconfig.S3CredentialPart{Key: "secret"},
	}
	settings.Force.Path.Style = true
	cfg := &uploadsconfig.Config{Path: t.TempDir()}
	storage, err := persistence.NewUploadStorage(cfg, &uploadsconfig.StorageConfig{
		Storage: uploadsconfig.StorageBackendConfig{Backend: uploadsconfig.BackendS3}, S3: settings,
	})
	require.NoError(t, err)
	return storage, memory, cfg
}

func TestUploadService_SlugMoveCopiesObjectsOverHTTP(t *testing.T) {
	holderBytes := []byte("%PDF-1.7\nslug holder")
	movedBytes := []byte("%PDF-1.7\nexisting content")
	for _, tt := range []struct {
		name        string
		holderKey   string
		noPathCheck bool
	}{
		{name: "object that another upload has", holderKey: "static/shared report.pdf"},
		{name: "repository without a path check", holderKey: "static/" + upload.StoredFileName(testTenantID, "report", ".pdf"), noPathCheck: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			storage, objects, cfg := newHTTPStorage(t)
			cfg.Path = "static"
			holderPath := upload.S3Path(testBucket, tt.holderKey)
			movedKey := "static/" + upload.StoredFileName(testTenantID, "other", ".pdf")
			objects.put(tt.holderKey, holderBytes, "application/pdf")
			objects.put(movedKey, movedBytes, "application/pdf")
			holder := newUploadEntity(t, 1, holderPath, holderBytes)
			moved := newUploadEntity(t, 2, upload.S3Path(testBucket, movedKey), movedBytes)
			rows := &swapRepo{
				bySlug: map[string]upload.Upload{"report": holder, "other": moved},
				byHash: map[string]upload.Upload{holder.Hash(): holder, moved.Hash(): moved},
			}
			var repo upload.Repository = rows
			if tt.noPathCheck {
				repo = withoutPathCheck{rows}
			} else {
				rows.bySlug["of another tenant"] = newUploadEntity(t, 3, holderPath, holderBytes)
			}
			service := services.NewConfiguredUploadService(repo, storage, eventbus.NewEventPublisher(logrus.New()), cfg)

			got, err := service.Create(t.Context(), &upload.CreateDTO{File: bytes.NewReader(movedBytes), Name: "report.pdf", Slug: "report", Size: len(movedBytes)})
			require.NoError(t, err)
			require.Equal(t, moved.ID(), got.ID())
			parked := upload.S3Path(testBucket, "static/"+upload.StoredFileName(testTenantID, holder.Hash(), ".pdf"))
			for storedPath, want := range map[string][]byte{parked: holderBytes, got.Path(): movedBytes} {
				stored, err := service.Open(t.Context(), storedPath)
				require.NoError(t, err)
				require.Equal(t, want, stored)
			}
			if !tt.noPathCheck {
				stored, ok := objects.object(tt.holderKey)
				require.True(t, ok)
				require.Equal(t, holderBytes, stored)
			}
		})
	}
}

func TestRoutedStorage_Copy(t *testing.T) {
	storage, objects, cfg := newHTTPStorage(t)
	content := []byte("%PDF-1.7\ncontent")
	source := upload.S3Path(testBucket, "static/first report.pdf")
	require.NoError(t, storage.Save(t.Context(), source, content))

	onDisk := filepath.Join(cfg.Path, "first.pdf")
	targets := []string{upload.S3Path(testBucket, "static/second report.pdf"), onDisk, filepath.Join(cfg.Path, "second.pdf"), upload.S3Path(testBucket, "static/third.pdf")}
	from := source
	for _, target := range targets {
		require.NoError(t, storage.Copy(t.Context(), from, target), "%s to %s", from, target)
		for _, stored := range []string{from, target} {
			got, err := storage.Open(t.Context(), stored)
			require.NoError(t, err)
			require.Equal(t, content, got)
		}
		from = target
	}
	_, err := os.Stat(onDisk)
	require.NoError(t, err)

	otherBucket := upload.S3Path("other-bucket", "static/first report.pdf")
	requests := objects.requestCount()
	require.ErrorIs(t, storage.Copy(t.Context(), otherBucket, source), upload.ErrInvalidS3Path)
	require.ErrorIs(t, storage.Copy(t.Context(), source, otherBucket), upload.ErrInvalidS3Path)
	require.Equal(t, requests, objects.requestCount())
	require.Error(t, storage.Copy(t.Context(), upload.S3Path(testBucket, "static/missing.pdf"), source))
}
