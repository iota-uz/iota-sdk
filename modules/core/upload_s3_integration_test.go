package core_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

// TestUploadS3Integration_RelocatePublishAndUnpublish runs against a real
// S3-compatible server (the s3 service of compose.testing.yml):
//
//	UPLOAD_S3_TEST_ENDPOINT=localhost:9000 UPLOAD_S3_TEST_ACCESS_KEY=... UPLOAD_S3_TEST_SECRET_KEY=...
func TestUploadS3Integration_RelocatePublishAndUnpublish(t *testing.T) {
	endpoint := os.Getenv("UPLOAD_S3_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("UPLOAD_S3_TEST_ENDPOINT is not set")
	}
	suffix := fmt.Sprint(time.Now().UnixNano())
	privateBucket, publicBucket := "it-private-"+suffix, "it-public-"+suffix
	cfg := uploadsconfig.S3Config{
		Endpoint: endpoint,
		Bucket:   privateBucket,
		Region:   "us-east-1",
		Access:   uploadsconfig.S3CredentialPart{Key: os.Getenv("UPLOAD_S3_TEST_ACCESS_KEY")},
		Secret:   uploadsconfig.S3CredentialPart{Key: os.Getenv("UPLOAD_S3_TEST_SECRET_KEY")},
		Force:    uploadsconfig.S3ForceConfig{Path: uploadsconfig.S3PathConfig{Style: true}},
		Public: uploadsconfig.S3PublicConfig{
			Bucket: publicBucket,
			Base:   uploadsconfig.S3PublicBaseConfig{URL: "http://" + endpoint + "/" + publicBucket},
		},
	}
	admin := s3.NewFromConfig(aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider(cfg.Access.Key, cfg.Secret.Key, ""),
	}, func(o *s3.Options) {
		o.UsePathStyle = true
		o.BaseEndpoint = aws.String("http://" + endpoint)
	})
	ctx := tenantContext()
	for _, bucket := range []string{privateBucket, publicBucket} {
		_, err := admin.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
		require.NoError(t, err)
	}
	_, err := admin.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{
		Bucket: aws.String(publicBucket),
		Policy: aws.String(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::` + publicBucket + `/*"]}]}`),
	})
	require.NoError(t, err)

	root, err := os.MkdirTemp(".", "upload-s3-it-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	uploadsCfg := &uploadsconfig.Config{Path: filepath.Clean(root)}
	storage, err := persistence.NewUploadStorage(uploadsCfg, &uploadsconfig.StorageConfig{
		Storage: uploadsconfig.StorageBackendConfig{Backend: uploadsconfig.BackendFS},
		S3:      cfg,
	})
	require.NoError(t, err)

	content := []byte("%PDF-1.7\npublic offer over a real S3 server")
	localPath := filepath.Join(root, "offer.pdf")
	require.NoError(t, os.WriteFile(localPath, content, 0o644))
	repo := newMemoryUploads(newUploadEntity(t, 1, localPath, content))
	service := services.NewConfiguredUploadService(repo, storage, eventbus.NewEventPublisher(logrus.New()), uploadsCfg)
	key := filepath.ToSlash(localPath)

	anonymousGet := func(u string) (int, []byte) {
		response, err := http.Get(u) //nolint:gosec,noctx // test URL
		require.NoError(t, err)
		defer func() { require.NoError(t, response.Body.Close()) }()
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, body
	}

	relocated, err := service.Relocate(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, upload.S3Path(privateBucket, key), relocated.Path())
	status, _ := anonymousGet("http://" + endpoint + "/" + privateBucket + "/" + key)
	require.NotEqual(t, http.StatusOK, status, "the private bucket refuses anonymous reads")

	published, err := service.SetVisibility(ctx, 1, upload.VisibilityPublic)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(published.URL().String(), cfg.Public.Base.URL+"/"), published.URL().String())
	status, body := anonymousGet(published.URL().String())
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, content, body)

	_, err = service.SetVisibility(ctx, 1, upload.VisibilityPrivate)
	require.NoError(t, err)
	status, _ = anonymousGet(published.URL().String())
	require.NotEqual(t, http.StatusOK, status, "the public URL stops serving once the upload is private")

	reader, _, err := service.OpenReader(ctx, repo.byID[1].Path())
	require.NoError(t, err)
	stored, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, content, stored)
}
