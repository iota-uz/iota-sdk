package controllers_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/crm/domain/aggregates/chat"
	"github.com/iota-uz/iota-sdk/modules/crm/domain/aggregates/client"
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

// smsProvider is an SMS transport that only counts what it sends.
type smsProvider struct{ sent int }

func (p *smsProvider) Transport() chat.Transport                { return chat.SMSTransport }
func (p *smsProvider) Send(context.Context, chat.Message) error { p.sent++; return nil }
func (p *smsProvider) OnReceived(func(chat.Message) error)      {}

// The chat needs no permission, so a user who may not read the templates still
// opens it and sends messages; an error after a message has gone out would make
// them send it again.
func TestChat_WorksWithoutTemplates(t *testing.T) {
	t.Parallel()
	suite, templates, _ := setupMessageTemplates(t)
	env := suite.Env()
	customer, err := client.New("Ann", client.WithTenantID(env.Tenant.ID))
	require.NoError(t, err)
	clientRepo := persistence.NewClientRepository(corepersistence.NewPassportRepository())
	customer, err = clientRepo.Save(env.Ctx, customer)
	require.NoError(t, err)
	clients := itf.GetService[services.ClientService](env)
	provider := &smsProvider{}
	chats := services.NewChatService(persistence.NewChatRepository(), clientRepo, clients, []chat.Provider{provider}, env.App.EventPublisher())
	conversation, err := chats.GetByClientIDOrCreate(env.Ctx, customer.ID())
	require.NoError(t, err)
	suite.Register(controllers.NewChatController(env.App, itf.GetService[coreservices.UserService](env), clients, chats, templates,
		itf.GetService[coreservices.TenantService](env), nil, "/crm/chats", logrus.New()))
	open := func() *itf.Response {
		return suite.GET(fmt.Sprintf("/crm/chats?chat_id=%d", conversation.ID())).Expect(t).Status(http.StatusOK)
	}

	open().Contains("Your order is ready").Contains(`href="` + templatesPath + `"`)

	operator, err := corepersistence.NewUserRepository(corepersistence.NewUploadRepository()).Create(env.Ctx,
		user.New("Chat", "Operator", internet.MustParseEmail("operator-"+uuid.NewString()+"@example.com"), user.UILanguageEN, user.WithTenantID(env.Tenant.ID)))
	require.NoError(t, err)
	suite.AsUser(operator)
	open().NotContains("Your order is ready").NotContains(templatesPath)
	suite.POST(fmt.Sprintf("/crm/chats/%d/messages", conversation.ID())).
		FormFields(map[string]interface{}{"Message": "Hello"}).Expect(t).Status(http.StatusOK)
	require.Equal(t, 1, provider.sent)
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
