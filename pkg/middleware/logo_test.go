package middleware_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
)

// The logo is the one of the user's tenant, whatever tenant the request
// resolved to, for example by its host.
func TestProvideDynamicLogo_UsesTheTenantOfTheUser(t *testing.T) {
	t.Chdir("../..") // migrations are read relative to the repository root
	env := itf.Setup(t, itf.WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema: &rbac.PermissionSchema{Sets: []rbac.PermissionSet{}},
	})))
	tenants := itf.GetService[services.TenantService](env)
	uploads := itf.GetService[services.UploadService](env)

	own, err := tenants.Create(env.Ctx, "Logo Tenant", "logo.example.com")
	require.NoError(t, err)
	var content bytes.Buffer
	require.NoError(t, png.Encode(&content, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	logo, err := uploads.Create(composables.WithTenantID(env.Ctx, own.ID()), &upload.CreateDTO{
		File: bytes.NewReader(content.Bytes()), Name: "logo.png", Size: content.Len(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Remove(logo.Path()) })
	logoID := int(logo.ID())
	_, err = tenants.Update(env.Ctx, own.SetLogoID(&logoID))
	require.NoError(t, err)

	viewer := user.New("View", "Er", internet.MustParseEmail("viewer@example.com"), user.UILanguageEN, user.WithTenantID(own.ID()))
	for name, requestTenant := range map[string]uuid.UUID{
		"tenant of the user": own.ID(),
		"another tenant":     env.TenantID(),
		"no tenant":          uuid.Nil,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.WithValue(env.Ctx, constants.ContainerKey, env.Container)
			ctx = composables.WithUser(composables.WithTenantID(ctx, requestTenant), viewer)
			var page bytes.Buffer
			var logoErr error
			handler := middleware.ProvideDynamicLogo()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				component, err := composables.UseLogo(r.Context())
				if err == nil {
					err = component.Render(r.Context(), &page)
				}
				logoErr = err
			}))
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx))
			require.NoError(t, logoErr, "the logo of the user's tenant is provided")
			require.Contains(t, page.String(), logo.Slug())
		})
	}
}
