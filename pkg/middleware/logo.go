// Package middleware provides this package.
package middleware

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/internal/assets"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/constants"
)

// ProvideDynamicLogo resolves tenant and upload services per-request through the
// composition container.
func ProvideDynamicLogo() mux.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			container, err := composition.UseContainer(ctx)
			if err != nil {
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			tenantService, err := composition.Resolve[*services.TenantService](container)
			if err != nil {
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			uploadService, err := composition.Resolve[*services.UploadService](container)
			if err != nil {
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			user, err := composables.UseUser(ctx)
			if err != nil {
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			tenant, err := tenantService.GetByID(ctx, user.TenantID())
			if err != nil {
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			if tenant.LogoID() == nil && tenant.LogoCompactID() == nil {
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			logoProps := assets.LogoProps{}
			uploadCtx := composables.WithTenantID(ctx, tenant.ID())

			if tenant.LogoID() != nil {
				if upload, err := uploadService.GetByID(uploadCtx, uint(*tenant.LogoID())); err == nil && uploadService.IsAccessible(uploadCtx, upload) {
					logoProps.LogoUpload = mappers.UploadToViewModel(upload)
				}
			}

			if tenant.LogoCompactID() != nil {
				if upload, err := uploadService.GetByID(uploadCtx, uint(*tenant.LogoCompactID())); err == nil && uploadService.IsAccessible(uploadCtx, upload) {
					logoProps.LogoCompactUpload = mappers.UploadToViewModel(upload)
				}
			}

			// Keep app-level default logo provider when tenant logo files are stale or inaccessible.
			if logoProps.LogoUpload == nil && logoProps.LogoCompactUpload == nil {
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			// Provide dynamic logo component
			ctx = context.WithValue(ctx, constants.LogoKey, assets.DynamicLogo(logoProps))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
