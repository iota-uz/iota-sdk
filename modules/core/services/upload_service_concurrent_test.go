package services_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

// overtakenRepo lets another call finish right after the first lookup by slug.
type overtakenRepo struct {
	upload.Repository
	upload.PathUsageRepository
	other func()
}

func (r *overtakenRepo) GetBySlug(ctx context.Context, slug string) (upload.Upload, error) {
	found, err := r.Repository.GetBySlug(ctx, slug)
	if other := r.other; other != nil {
		r.other = nil
		other()
	}
	return found, err
}

func TestUploadService_ConcurrentCallsForOneUpload(t *testing.T) {
	type call func(svc *services.UploadService, e tenantStorageEnv, slug string) (upload.Upload, error)
	adopt := func(e tenantStorageEnv, run func(source string) (upload.Upload, error)) (upload.Upload, error) {
		source, err := os.CreateTemp(e.private, "staged")
		if err != nil {
			return nil, err
		}
		if _, err := source.WriteString("attachment"); err != nil {
			return nil, err
		}
		if err := source.Close(); err != nil {
			return nil, err
		}
		return run(source.Name())
	}
	calls := map[string]call{
		"CreatePrivate": func(svc *services.UploadService, e tenantStorageEnv, slug string) (upload.Upload, error) {
			return svc.CreatePrivate(e.a, tenantDTO("letter.txt", slug, "attachment"), e.private)
		},
		"AdoptLocalFile": func(svc *services.UploadService, e tenantStorageEnv, slug string) (upload.Upload, error) {
			return adopt(e, func(source string) (upload.Upload, error) {
				return svc.AdoptLocalFile(e.a, source, &upload.CreateDTO{Name: "letter.txt", Slug: slug})
			})
		},
		"AdoptLocalFilePrivate": func(svc *services.UploadService, e tenantStorageEnv, slug string) (upload.Upload, error) {
			return adopt(e, func(source string) (upload.Upload, error) {
				return svc.AdoptLocalFilePrivate(e.a, source, &upload.CreateDTO{Name: "letter.txt", Slug: slug}, e.private)
			})
		},
	}
	for name, save := range calls {
		for _, slug := range []string{"letter", ""} {
			t.Run(name+" slug "+slug, func(t *testing.T) {
				e := newTenantStorageEnv(t)
				cfg := &uploadsconfig.Config{Path: e.root}
				storage, err := persistence.NewFSStorage(cfg)
				require.NoError(t, err)
				var first upload.Upload
				repo := &overtakenRepo{Repository: e.repo, PathUsageRepository: e.repo.(upload.PathUsageRepository), other: func() {
					var err error
					first, err = save(e.svc, e, slug)
					require.NoError(t, err)
				}}
				slow := services.NewConfiguredUploadService(repo, storage, eventbus.NewEventPublisher(logrus.New()), cfg)

				second, err := save(slow, e, slug)
				require.NoError(t, err)
				assert.Equal(t, first.ID(), second.ID())
				e.requireContent(t, e.a, second.ID(), "attachment")
				left, err := filepath.Glob(filepath.Join(e.private, "staged*"))
				require.NoError(t, err)
				assert.Empty(t, left)
			})
		}
	}
}
