package controllers_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/finance/domain/entities/counterparty"
	financeservices "github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/modules/projects/domain/aggregates/project"
	projectstage "github.com/iota-uz/iota-sdk/modules/projects/domain/aggregates/project_stage"
	"github.com/iota-uz/iota-sdk/modules/projects/permissions"
	"github.com/iota-uz/iota-sdk/modules/projects/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/projects/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

func setupProjectAccess(t *testing.T) (*itf.Suite, project.Project, projectstage.ProjectStage) {
	t.Helper()

	suite := newProjectStageSuiteBuilder(t).Build().AsUser(itf.User(permissions.Permissions...))
	env := suite.Env()
	customer, err := itf.GetService[financeservices.CounterpartyService](env).Create(env.Ctx, counterparty.New(
		"Customer", counterparty.Customer, counterparty.Individual, counterparty.WithTenantID(env.Tenant.ID)))
	require.NoError(t, err)
	proj, err := itf.GetService[services.ProjectService](env).Save(env.Ctx, project.New("Bridge", customer.ID(), project.WithTenantID(env.Tenant.ID)))
	require.NoError(t, err)
	stage, err := itf.GetService[services.ProjectStageService](env).Save(env.Ctx, projectstage.New(proj.ID(), 1, 100000))
	require.NoError(t, err)
	suite.Register(controllers.NewProjectController()).
		Register(controllers.NewProjectStageController()).
		Register(controllers.NewAcceptanceController())
	return suite, proj, stage
}

func TestProjectPages_NeedProjectPermissions(t *testing.T) {
	t.Parallel()
	suite, proj, stage := setupProjectAccess(t)
	projectPath := "/projects/" + proj.ID().String()
	stagePath := "/project-stages/" + stage.ID().String()
	acceptancePath := projectPath + "/acceptance"
	documentPath := acceptancePath + "/" + uuid.NewString()
	changes := func() []*itf.Request {
		return []*itf.Request{
			suite.GET("/projects/new/drawer"), suite.POST("/projects"), suite.POST(projectPath), suite.DELETE(projectPath),
			suite.GET("/project-stages/new/drawer"), suite.POST("/project-stages"), suite.POST(stagePath), suite.DELETE(stagePath),
			suite.POST(acceptancePath), suite.GET(acceptancePath + "/drawer"), suite.POST(acceptancePath + "/drawer"),
			suite.GET(documentPath + "/drawer"), suite.POST(documentPath + "/drawer"), suite.DELETE(documentPath + "/drawer"),
			suite.POST(documentPath + "/sign"), suite.POST(documentPath + "/cancel"), suite.DELETE(documentPath),
		}
	}
	reads := []string{
		"/projects", projectPath + "/drawer", acceptancePath,
		"/project-stages", stagePath + "/drawer", "/project-stages/by-project/" + proj.ID().String(),
	}

	suite.AsUser(itf.User())
	for _, path := range reads {
		suite.GET(path).Expect(t).Status(http.StatusForbidden)
	}
	for _, request := range changes() {
		request.Expect(t).Status(http.StatusForbidden)
	}

	suite.AsUser(itf.User(permissions.ProjectRead, permissions.ProjectStageRead))
	for _, path := range reads {
		suite.GET(path).Expect(t).Status(http.StatusOK).
			NotContains("/new/drawer").NotContains("hx-delete").NotContains(`value="save"`).NotContains("acceptance-new")
	}
	for _, request := range changes() {
		request.Expect(t).Status(http.StatusForbidden)
	}
}

// The form of a new stage lists the projects.
func TestNewProjectStage_NeedsProjectRead(t *testing.T) {
	t.Parallel()
	suite, _, _ := setupProjectAccess(t)
	const form = "/project-stages/new/drawer"

	suite.AsUser(itf.User(permissions.ProjectStageRead, permissions.ProjectStageCreate))
	suite.GET("/project-stages").Expect(t).Status(http.StatusOK).NotContains(form)
	suite.GET(form).Expect(t).Status(http.StatusForbidden)

	suite.AsUser(itf.User(permissions.ProjectStageRead, permissions.ProjectStageCreate, permissions.ProjectRead))
	suite.GET("/project-stages").Expect(t).Status(http.StatusOK).Contains(form)
	suite.GET(form).Expect(t).Status(http.StatusOK).Contains("Bridge")
}

func TestProjectServices_NeedProjectPermissions(t *testing.T) {
	t.Parallel()
	suite, proj, stage := setupProjectAccess(t)
	env := suite.Env()
	projects := itf.GetService[services.ProjectService](env)
	stages := itf.GetService[services.ProjectStageService](env)
	ctx := composables.WithUser(env.Ctx, itf.User(permissions.ProjectUpdate, permissions.ProjectStageUpdate))

	var refused []error
	add := func(_ any, err error) { refused = append(refused, err) }
	add(projects.GetByID(ctx, proj.ID()))
	add(projects.GetAll(ctx))
	add(projects.GetPaginated(ctx, 1, 0, nil))
	add(projects.GetByCounterpartyID(ctx, proj.CounterpartyID()))
	add(projects.Save(ctx, project.New("New", proj.CounterpartyID(), project.WithTenantID(env.Tenant.ID))))
	add(projects.Save(ctx, project.New("New", proj.CounterpartyID(), project.WithTenantID(env.Tenant.ID), project.WithID(uuid.New()))))
	add(projects.Delete(ctx, proj.ID()))
	add(stages.GetByID(ctx, stage.ID()))
	add(stages.GetAll(ctx))
	add(stages.GetPaginated(ctx, 1, 0, nil))
	add(stages.Find(ctx, &projectstage.FindParams{}))
	add(stages.CountFound(ctx, &projectstage.FindParams{}))
	add(stages.Count(ctx))
	add(stages.GetByProjectID(ctx, proj.ID()))
	add(stages.Save(ctx, projectstage.New(proj.ID(), 2, 100)))
	add(stages.Save(ctx, projectstage.New(proj.ID(), 2, 100, projectstage.WithID(uuid.New()))))
	add(stages.Delete(ctx, stage.ID()))
	for i, err := range refused {
		require.ErrorIs(t, err, composables.ErrForbidden, i)
	}

	_, err := projects.Save(ctx, proj.UpdateName("Bridge 2"))
	require.NoError(t, err)
	readOnly := composables.WithUser(env.Ctx, itf.User(permissions.ProjectRead, permissions.ProjectStageRead))
	_, err = projects.Save(readOnly, proj)
	require.ErrorIs(t, err, composables.ErrForbidden)
	_, err = stages.Save(readOnly, stage)
	require.ErrorIs(t, err, composables.ErrForbidden)

	directory, err := composition.Resolve[financeservices.ProjectDirectory](env.Container)
	require.NoError(t, err)
	found, err := directory.Has(composables.WithUser(env.Ctx, itf.User()), proj.ID())
	require.NoError(t, err)
	require.True(t, found)
}
