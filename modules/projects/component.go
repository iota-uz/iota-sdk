// Package projects provides this package.
package projects

import (
	"embed"
	"errors"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	financeservices "github.com/iota-uz/iota-sdk/modules/finance/services"

	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/modules/projects/domain/aggregates/project"
	"github.com/iota-uz/iota-sdk/modules/projects/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/projects/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/projects/services"
	"github.com/iota-uz/iota-sdk/pkg/composition"
)

//go:embed presentation/locales/*.json
var localeFiles embed.FS

func NewComponent() composition.Component {
	return &component{}
}

type component struct{}

func (c *component) Descriptor() composition.Descriptor {
	return composition.Descriptor{
		Name:     "projects",
		Requires: []string{"core"},
	}
}

func (c *component) LocaleFS() []*embed.FS {
	return []*embed.FS{&localeFiles}
}

func (c *component) Build(builder *composition.Builder) error {
	composition.AddNavNodes(builder, ProjectsNavNode)
	history.ContributeDefinitions(builder, services.HistoryDefinitions()...)
	notifications.ContributeDefinitions(builder, eventNotifications()...)

	composition.ProvideFunc(builder, persistence.NewProjectRepository)
	composition.ProvideFunc(builder, persistence.NewProjectStageRepository)
	composition.ProvideFunc(builder, persistence.NewAcceptanceRepository)
	composition.ProvideFunc(builder, services.NewProjectService)
	composition.ProvideFunc(builder, services.NewProjectStageService)
	composition.ProvideDefault[services.AcceptanceAccrualHook](builder, func(container *composition.Container) (services.AcceptanceAccrualHook, error) {
		if !composition.Has[*financeservices.AccrualService](container) {
			return services.NewNoAcceptanceAccrualHook(), nil
		}
		accruals, err := composition.Resolve[*financeservices.AccrualService](container)
		if err != nil {
			return nil, err
		}
		if accruals == nil {
			return nil, errors.New("projects: finance AccrualService resolved to nil")
		}
		projects, err := composition.Resolve[project.Repository](container)
		if err != nil {
			return nil, err
		}
		return services.NewFinanceAcceptanceAccrualHook(accruals, projects), nil
	})
	composition.ProvideFunc(builder, services.NewAcceptanceService)
	composition.ProvideDefault[services.InvoiceSource](builder, services.NewNoInvoices())
	composition.ProvideDefault[services.AcceptanceKinds](builder, services.NewDefaultAcceptanceKinds())
	composition.ProvideDefault[services.AcceptanceCurrencyPolicy](builder, func(container *composition.Container) (services.AcceptanceCurrencyPolicy, error) {
		projects, err := composition.Resolve[project.Repository](container)
		if err != nil {
			return nil, err
		}
		return services.NewContractCurrencyPolicy(projects), nil
	})
	composition.ProvideDefault[controllers.AcceptanceSaveHook](builder, controllers.NewAcceptanceTabRefresh())
	composition.ProvideFunc(builder, services.NewAcceptanceFormService)
	composition.ProvideFunc(builder, services.NewRevenueService)
	composition.ProvideFunc(builder, services.NewClientRevenue)
	composition.ProvideFunc(builder, services.NewProjectDirectory)

	if builder.Context().HasCapability(composition.CapabilityAPI) {
		composition.AddControllers(builder,
			controllers.NewProjectController(),
			controllers.NewProjectStageController(),
			controllers.NewAcceptanceController(),
		)
	}
	return nil
}
