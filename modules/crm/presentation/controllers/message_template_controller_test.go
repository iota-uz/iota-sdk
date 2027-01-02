package controllers_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules"
	messagetemplate "github.com/iota-uz/iota-sdk/modules/crm/domain/entities/message-template"
	"github.com/iota-uz/iota-sdk/modules/crm/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/crm/permissions"
	"github.com/iota-uz/iota-sdk/modules/crm/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/crm/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

const templatesPath = "/crm/instant-messages"

func setupMessageTemplates(t *testing.T) (*itf.Suite, *services.MessageTemplateService, messagetemplate.MessageTemplate) {
	t.Helper()
	suite := itf.NewSuite(t, modules.Components()...).AsUser(itf.User(permissions.Permissions...))
	service := itf.GetService[services.MessageTemplateService](suite.Env())
	suite.Register(controllers.NewMessageTemplateController(service, templatesPath))
	created, err := service.Create(suite.Env().Ctx, &messagetemplate.CreateDTO{Template: "Your order is ready"})
	require.NoError(t, err)
	return suite, service, created
}

func TestMessageTemplates_NeedPermissions(t *testing.T) {
	t.Parallel()
	suite, service, created := setupMessageTemplates(t)
	path := fmt.Sprintf("%s/%d", templatesPath, created.ID())
	change := map[string]interface{}{"Template": "Changed"}
	changes := func() []*itf.Request {
		return []*itf.Request{
			suite.GET(templatesPath + "/new"),
			suite.POST(templatesPath).FormFields(change),
			suite.POST(path).FormFields(change),
			suite.DELETE(path),
		}
	}

	suite.AsUser(itf.User())
	suite.GET(templatesPath).Expect(t).Status(http.StatusForbidden)
	suite.GET(path).Expect(t).Status(http.StatusForbidden)
	_, err := service.Count(suite.Env().Ctx)
	require.ErrorIs(t, err, composables.ErrForbidden)
	_, err = service.GetPaginated(suite.Env().Ctx, &messagetemplate.FindParams{Limit: 1})
	require.ErrorIs(t, err, composables.ErrForbidden)
	for _, request := range changes() {
		request.Expect(t).Status(http.StatusForbidden)
	}

	// The chat offers the templates to users who read clients.
	suite.AsUser(itf.User(permissions.ClientRead))
	suite.GET(templatesPath).Expect(t).Status(http.StatusOK).Contains("Your order is ready").NotContains(templatesPath + "/new")
	suite.GET(path).Expect(t).Status(http.StatusOK).NotContains(`id="save-form"`).NotContains(`id="delete-form"`)
	for _, request := range changes() {
		request.Expect(t).Status(http.StatusForbidden)
	}

	suite.AsUser(itf.User(permissions.Permissions...))
	suite.GET(templatesPath).Expect(t).Status(http.StatusOK).Contains(templatesPath + "/new")
	suite.GET(path).Expect(t).Status(http.StatusOK).Contains(`id="save-form"`).Contains(`id="delete-form"`)
	suite.POST(path).FormFields(change).Expect(t)
	changed, err := service.GetByID(suite.Env().Ctx, created.ID())
	require.NoError(t, err)
	require.Equal(t, "Changed", changed.Template())
}

func TestMessageTemplates_StayInTheirTenant(t *testing.T) {
	t.Parallel()
	suite, service, created := setupMessageTemplates(t)
	env := suite.Env()
	own, err := service.GetPaginated(env.Ctx, &messagetemplate.FindParams{Limit: 10})
	require.NoError(t, err)
	require.Len(t, own, 1)

	other, err := itf.CreateTestTenant(env.Ctx, env.Pool)
	require.NoError(t, err)
	ctx := composables.WithTenantID(env.Ctx, other.ID)

	all, err := service.GetAll(ctx)
	require.NoError(t, err)
	require.Empty(t, all)
	page, err := service.GetPaginated(ctx, &messagetemplate.FindParams{Limit: 10})
	require.NoError(t, err)
	require.Empty(t, page)
	count, err := service.Count(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
	_, err = service.GetByID(ctx, created.ID())
	require.ErrorIs(t, err, persistence.ErrMessageTemplateNotFound)

	templates := persistence.NewMessageTemplateRepository()
	_, err = templates.Update(ctx, created.UpdateTemplate("Changed"))
	require.ErrorIs(t, err, persistence.ErrMessageTemplateNotFound)
	require.ErrorIs(t, templates.Delete(ctx, created.ID()), persistence.ErrMessageTemplateNotFound)
	kept, err := service.GetByID(env.Ctx, created.ID())
	require.NoError(t, err)
	require.Equal(t, "Your order is ready", kept.Template())
}
