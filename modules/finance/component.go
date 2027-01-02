// Package finance provides this package.
package finance

import (
	"embed"

	"github.com/iota-uz/iota-sdk/modules/core/notifications"

	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/finance/infrastructure/query"
	"github.com/iota-uz/iota-sdk/modules/finance/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/finance/services"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/application"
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
		Name:     "finance",
		Requires: []string{"core"},
	}
}

func (c *component) LocaleFS() []*embed.FS {
	return []*embed.FS{&localeFiles}
}

func (c *component) Build(builder *composition.Builder) error {
	contributeSubjectNames(builder)
	composition.AddNavNodes(builder, FinanceLink, FinanceEnumsLink, FinanceReportsLink)
	notifications.ContributeDefinitions(builder, eventNotifications()...)

	composition.ProvideFunc(builder, persistence.NewMoneyAccountRepository)
	composition.ProvideFunc(builder, persistence.NewTransactionRepository)
	composition.ProvideFunc(builder, persistence.NewExpenseCategoryRepository)
	composition.ProvideFunc(builder, persistence.NewPaymentCategoryRepository)
	composition.ProvideFunc(builder, persistence.NewPaymentRepository)
	composition.ProvideFunc(builder, persistence.NewExpenseRepository)
	composition.ProvideFunc(builder, persistence.NewCounterpartyRepository)
	composition.ProvideFunc(builder, persistence.NewInventoryRepository)
	composition.ProvideFunc(builder, persistence.NewDebtRepository)
	composition.ProvideFunc(builder, persistence.NewAccrualRepository)
	composition.ProvideFunc(builder, query.NewPgFinancialReportsQueryRepository)

	historyDefinitions := history.WithResource(services.HistoryDefinitions(), services.CounterpartyResource, func(r *history.Resource) {
		r.Labels = persistence.CounterpartyHistoryLabels
	})
	historyDefinitions = history.WithResource(historyDefinitions, services.MoneyAccountResource, func(r *history.Resource) {
		r.Labels = persistence.MoneyAccountHistoryLabels
	})
	history.ContributeDefinitions(builder, historyDefinitions...)
	composition.ProvideFunc(builder, services.NewMoneyAccountService)
	composition.ProvideFunc(builder, services.NewTransactionService)
	composition.ProvideFunc(builder, services.NewPaymentService)
	composition.ProvideFunc(builder, services.NewExpenseCategoryService)
	composition.ProvideFunc(builder, services.NewPaymentCategoryService)
	composition.ProvideFunc(builder, services.NewExpenseService)
	composition.ProvideFunc(builder, services.NewCounterpartyService)
	composition.ProvideFunc(builder, services.NewInventoryService)
	composition.ProvideFunc(builder, services.NewDebtService)
	composition.ProvideFunc(builder, services.NewAccrualService)
	composition.ProvideFunc(builder, services.NewBalanceService)
	composition.ProvideDefault[services.ProjectDirectory](builder, services.NewNoProjects())
	composition.ProvideFunc(builder, services.NewFinancialReportService)
	composition.ProvideDefault[services.ClientRevenueSource](builder, services.NewNoClientRevenue())

	if builder.Context().HasCapability(composition.CapabilityAPI) {
		composition.ContributeControllersFunc(builder, financeControllers)
	}
	return nil
}

func financeControllers(
	moneyAccountService *services.MoneyAccountService,
	transactionService *services.TransactionService,
	paymentService *services.PaymentService,
	expenseCategoryService *services.ExpenseCategoryService,
	paymentCategoryService *services.PaymentCategoryService,
	counterpartyService *services.CounterpartyService,
	inventoryService *services.InventoryService,
	debtService *services.DebtService,
	balanceService *services.BalanceService,
	projectDirectory services.ProjectDirectory,
	financialReportService *services.FinancialReportService,
	currencyService *coreservices.CurrencyService,
	reportsQueryRepo query.FinancialReportsQueryRepository,
) []application.Controller {
	return []application.Controller{
		controllers.NewFinancialOverviewController(paymentService, moneyAccountService, counterpartyService, paymentCategoryService, transactionService, balanceService),
		controllers.NewMoneyAccountController(moneyAccountService, transactionService, currencyService),
		controllers.NewExpenseCategoriesController(expenseCategoryService),
		controllers.NewPaymentCategoriesController(paymentCategoryService),
		controllers.NewCounterpartiesController(counterpartyService),
		controllers.NewInventoryController(inventoryService, currencyService),
		controllers.NewDebtsController(debtService, counterpartyService, moneyAccountService, currencyService, projectDirectory),
		controllers.NewDebtAggregateController(debtService, counterpartyService),
		controllers.NewFinancialReportController(financialReportService, reportsQueryRepo),
		controllers.NewCashflowController(financialReportService, moneyAccountService, reportsQueryRepo),
	}
}
