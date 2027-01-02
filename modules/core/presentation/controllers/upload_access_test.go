package controllers_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/interfaces/graph/authorizers"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/defaults"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

// uploadCreators lets only holders of Upload.Create upload.
type uploadCreators struct{ types.UploadsAuthorizer }

func (uploadCreators) CanUploadFile(ctx context.Context) error {
	if composables.CanUser(ctx, permissions.UploadCreate) != nil {
		return errors.New("no permission to upload")
	}
	return nil
}

func TestUploadController_FormAccess(t *testing.T) {
	var photo bytes.Buffer
	require.NoError(t, png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	person := func(perms ...permission.Permission) user.User {
		return user.New("Form", "Access", internet.MustParseEmail("form-access@example.test"), user.UILanguageEN, user.WithPermissions(perms))
	}
	restricted := uploadCreators{authorizers.NewDefaultUploadsAuthorizer()}
	denials := map[int]string{
		http.StatusUnauthorized: "Sign in to upload files.",
		http.StatusForbidden:    "You do not have permission to upload files.",
	}

	for _, tt := range []struct {
		name         string
		user         user.User
		authorizer   types.UploadsAuthorizer
		form, avatar int
	}{
		{"anonymous", nil, nil, http.StatusUnauthorized, http.StatusUnauthorized},
		{"signed in", person(), nil, http.StatusOK, http.StatusOK},
		{"refused by the authorizer", person(), restricted, http.StatusForbidden, http.StatusOK},
		{"allowed by the authorizer", person(permissions.UploadCreate), restricted, http.StatusOK, http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			suite := itf.NewSuiteBuilder(t).WithComponents(core.NewComponent(&core.ModuleOptions{
				PermissionSchema: defaults.PermissionSchema(),
			})).Build()
			if tt.user != nil {
				suite.AsUser(tt.user)
			}
			env := suite.Environment()
			uploads := itf.GetService[services.UploadService](env)
			suite.Register(controllers.NewUploadController(uploads, itf.GetService[uploadsconfig.Config](env), controllers.WithUploadsAuthorizer(tt.authorizer)))

			post := func(path string) int {
				data := itf.NewMultipart().AddFile("file", "photo.png", photo.Bytes()).AddField("_name", "File")
				response := suite.POST(path).MultipartData(data).Expect(t).Raw()
				body, err := io.ReadAll(response.Body)
				require.NoError(t, err)
				require.NoError(t, response.Body.Close())
				if text, ok := denials[response.StatusCode]; ok {
					require.Equal(t, text, string(body))
				}
				return response.StatusCode
			}
			require.Equal(t, tt.form, post("/uploads"))
			stored, err := uploads.GetAll(env.Ctx)
			require.NoError(t, err)
			require.Equal(t, tt.form == http.StatusOK, len(stored) == 1, "a refused file is not stored")
			require.Equal(t, tt.avatar, post("/uploads/avatar"))
		})
	}
}

// graphqlAuthorizer reports its refusals the way GraphQL authorizers do.
type graphqlAuthorizer struct{ types.UploadsAuthorizer }

func (graphqlAuthorizer) CanUploadFile(ctx context.Context) error {
	graphql.AddError(ctx, errors.New("no uploads today"))
	return errors.New("no uploads today")
}

func TestUploadRoutes_GraphQLAuthorizer(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema: defaults.PermissionSchema(),
	})).Build()
	suite.AsUser(user.New("Form", "Access", internet.MustParseEmail("form-access@example.test"), user.UILanguageEN))
	env := suite.Environment()
	uploads, cfg := itf.GetService[services.UploadService](env), itf.GetService[uploadsconfig.Config](env)
	authorizer := graphqlAuthorizer{authorizers.NewDefaultUploadsAuthorizer()}
	suite.Register(controllers.NewUploadController(uploads, cfg, controllers.WithUploadsAuthorizer(authorizer)))
	suite.Register(controllers.NewUploadAPIController(uploads, cfg, controllers.WithAPIUploadsAuthorizer(authorizer)))
	for _, path := range []string{"/uploads", "/api/uploads"} {
		data := itf.NewMultipart().AddFile("file", "note.txt", []byte("note"))
		suite.POST(path).MultipartData(data).Expect(t).Status(http.StatusForbidden)
	}
}

// The permissions of the settings link also guard the page and its form:
// ProvideUser refuses a route whose policy the user does not meet.
func TestSettingsLogo_RoutePolicy(t *testing.T) {
	suite := itf.NewSuiteBuilder(t).WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema:        defaults.PermissionSchema(),
		SettingsLinkPermissions: []permission.Permission{permissions.RoleUpdate},
	})).Build()
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		policy, ok := suite.Environment().Container.AuthPolicyForRoute(method, "example.com", "/settings/logo")
		require.True(t, ok, method)
		require.Equal(t, []permission.Permission{permissions.RoleUpdate}, policy.Permissions, method)
	}
}
