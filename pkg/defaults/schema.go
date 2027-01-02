// Package defaults provides this package.
package defaults

import (
	bichatPerms "github.com/iota-uz/iota-sdk/modules/bichat/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/pkg/rbac"

	automationsPerms "github.com/iota-uz/iota-sdk/modules/automations/permissions"

	billingPerms "github.com/iota-uz/iota-sdk/modules/billing/permissions"
	corePerms "github.com/iota-uz/iota-sdk/modules/core/permissions"
	crmPerms "github.com/iota-uz/iota-sdk/modules/crm/permissions"
	financePerms "github.com/iota-uz/iota-sdk/modules/finance/permissions"
	hrmPerms "github.com/iota-uz/iota-sdk/modules/hrm/permissions"
	loggingPerms "github.com/iota-uz/iota-sdk/modules/logging/permissions"
	projectsPerms "github.com/iota-uz/iota-sdk/modules/projects/permissions"
	warehousePerms "github.com/iota-uz/iota-sdk/modules/warehouse/permissions"
)

// permissionSetBuilder helps create consistent permission sets
type permissionSetBuilder struct {
	module string
	prefix string
}

// newPermissionSetBuilder creates a new builder for a module
func newPermissionSetBuilder(module string) *permissionSetBuilder {
	return &permissionSetBuilder{
		module: module,
		prefix: "PermissionSets." + module + ".",
	}
}

// viewSet creates a "view" permission set for a resource
func (b *permissionSetBuilder) viewSet(resource string, readPerm permission.Permission) rbac.PermissionSet {
	return rbac.PermissionSet{
		Key:         resource + "_view",
		Label:       b.prefix + resource + "View.Label",
		Description: b.prefix + resource + "View._Description",
		Module:      b.module,
		Permissions: []permission.Permission{readPerm},
	}
}

// manageSet creates a "manage" permission set for a resource with full CRUD permissions
func (b *permissionSetBuilder) manageSet(resource string, create, read, update, deletePerm permission.Permission) rbac.PermissionSet {
	return rbac.PermissionSet{
		Key:         resource + "_manage",
		Label:       b.prefix + resource + "Manage.Label",
		Description: b.prefix + resource + "Manage._Description",
		Module:      b.module,
		Permissions: []permission.Permission{create, read, update, deletePerm},
	}
}

// AllPermissions returns all permissions from all modules
// This is used for seeding and RBAC initialization
func AllPermissions() []permission.Permission {
	// Pre-calculate total capacity to avoid slice re-allocations
	totalCapacity := len(corePerms.Permissions) +
		len(automationsPerms.Permissions) +
		len(bichatPerms.Permissions) +
		len(billingPerms.Permissions) +
		len(crmPerms.Permissions) +
		len(financePerms.Permissions) +
		len(hrmPerms.Permissions) +
		len(loggingPerms.Permissions) +
		len(projectsPerms.Permissions) +
		len(warehousePerms.Permissions)

	permissions := make([]permission.Permission, 0, totalCapacity)
	permissions = append(permissions, corePerms.Permissions...)
	permissions = append(permissions, automationsPerms.Permissions...)
	permissions = append(permissions, bichatPerms.Permissions...)
	permissions = append(permissions, billingPerms.Permissions...)
	permissions = append(permissions, crmPerms.Permissions...)
	permissions = append(permissions, financePerms.Permissions...)
	permissions = append(permissions, hrmPerms.Permissions...)
	permissions = append(permissions, loggingPerms.Permissions...)
	permissions = append(permissions, projectsPerms.Permissions...)
	permissions = append(permissions, warehousePerms.Permissions...)
	return permissions
}

// PermissionSchema returns the default permission schema with grouped permissions
func PermissionSchema() *rbac.PermissionSchema {
	sets := buildModulePermissionSets()

	// Add remaining modules as individual permission sets for now
	sets = appendRemainingPermissionSets(sets)

	return &rbac.PermissionSchema{Sets: sets}
}

// buildModulePermissionSets creates permission sets for all modules using the builder pattern
func buildModulePermissionSets() []rbac.PermissionSet {
	sets := make([]rbac.PermissionSet, 0, 37)

	// Core module
	core := newPermissionSetBuilder("Core")
	sets = append(sets,
		rbac.PermissionSet{
			Key: "notification_rules_view", Label: "NotificationSettings.PermissionRead",
			Description: "NotificationSettings.PermissionReadDescription", Module: "Core",
			Permissions: []permission.Permission{corePerms.NotificationRulesRead},
		},
		rbac.PermissionSet{
			Key: "notification_rules_manage", Label: "NotificationSettings.PermissionManage",
			Description: "NotificationSettings.PermissionManageDescription", Module: "Core",
			Permissions: []permission.Permission{corePerms.NotificationRulesRead, corePerms.NotificationRulesManage},
		},
		core.viewSet("RuntimeSettings", corePerms.RuntimeSettingsRead),
		rbac.PermissionSet{
			Key:         "runtime_settings_manage",
			Label:       "PermissionSets.Core.RuntimeSettingsManage.Label",
			Description: "PermissionSets.Core.RuntimeSettingsManage._Description",
			Module:      "Core",
			Permissions: []permission.Permission{corePerms.RuntimeSettingsRead, corePerms.RuntimeSettingsUpdate},
		},
		core.viewSet("Extensions", corePerms.ExtensionsRead),
		rbac.PermissionSet{
			Key: "extensions_author", Label: "PermissionSets.Core.ExtensionsAuthor.Label",
			Description: "PermissionSets.Core.ExtensionsAuthor._Description", Module: "Core",
			Permissions: []permission.Permission{corePerms.ExtensionsRead, corePerms.ExtensionsAuthor},
		},
		rbac.PermissionSet{
			Key: "extensions_review", Label: "PermissionSets.Core.ExtensionsReview.Label",
			Description: "PermissionSets.Core.ExtensionsReview._Description", Module: "Core",
			Permissions: []permission.Permission{corePerms.ExtensionsRead, corePerms.ExtensionsReview},
		},
		rbac.PermissionSet{
			Key: "extensions_publish", Label: "PermissionSets.Core.ExtensionsPublish.Label",
			Description: "PermissionSets.Core.ExtensionsPublish._Description", Module: "Core",
			Permissions: []permission.Permission{corePerms.ExtensionsRead, corePerms.ExtensionsPublish},
		},
		rbac.PermissionSet{
			Key: "extensions_operate", Label: "PermissionSets.Core.ExtensionsOperate.Label",
			Description: "PermissionSets.Core.ExtensionsOperate._Description", Module: "Core",
			Permissions: []permission.Permission{corePerms.ExtensionsRead, corePerms.ExtensionsOperate},
		},
		core.viewSet("User", corePerms.UserRead),
		rbac.PermissionSet{
			Key:         "user_manage",
			Label:       "PermissionSets.Core.UserManage.Label",
			Description: "PermissionSets.Core.UserManage._Description",
			Module:      "Core",
			Permissions: []permission.Permission{
				corePerms.UserCreate,
				corePerms.UserRead,
				corePerms.UserUpdate,
				corePerms.UserDelete,
				corePerms.UserUpdateBlockStatus,
			},
		},
		core.viewSet("Role", corePerms.RoleRead),
		core.manageSet("Role", corePerms.RoleCreate, corePerms.RoleRead, corePerms.RoleUpdate, corePerms.RoleDelete),
		core.viewSet("Group", corePerms.GroupRead),
		core.manageSet("Group", corePerms.GroupCreate, corePerms.GroupRead, corePerms.GroupUpdate, corePerms.GroupDelete),
		core.viewSet("Upload", corePerms.UploadRead),
		core.manageSet("Upload", corePerms.UploadCreate, corePerms.UploadRead, corePerms.UploadUpdate, corePerms.UploadDelete),
		rbac.PermissionSet{
			Key: "upload_read_all", Label: "PermissionSets.Core.UploadReadAll.Label",
			Description: "PermissionSets.Core.UploadReadAll._Description", Module: "Core",
			Permissions: []permission.Permission{corePerms.UploadReadAll},
		},
	)

	// Finance module
	finance := newPermissionSetBuilder("Finance")
	sets = append(sets,
		finance.viewSet("Payment", financePerms.PaymentRead),
		finance.manageSet("Payment", financePerms.PaymentCreate, financePerms.PaymentRead, financePerms.PaymentUpdate, financePerms.PaymentDelete),
		finance.viewSet("Expense", financePerms.ExpenseRead),
		finance.manageSet("Expense", financePerms.ExpenseCreate, financePerms.ExpenseRead, financePerms.ExpenseUpdate, financePerms.ExpenseDelete),
		finance.viewSet("ExpenseCategory", financePerms.ExpenseCategoryRead),
		finance.manageSet("ExpenseCategory", financePerms.ExpenseCategoryCreate, financePerms.ExpenseCategoryRead, financePerms.ExpenseCategoryUpdate, financePerms.ExpenseCategoryDelete),
		finance.viewSet("Debt", financePerms.DebtRead),
		finance.manageSet("Debt", financePerms.DebtCreate, financePerms.DebtRead, financePerms.DebtUpdate, financePerms.DebtDelete),
	)

	// Projects module
	projects := newPermissionSetBuilder("Projects")
	sets = append(sets,
		projects.viewSet("Project", projectsPerms.ProjectRead),
		projects.manageSet("Project", projectsPerms.ProjectCreate, projectsPerms.ProjectRead, projectsPerms.ProjectUpdate, projectsPerms.ProjectDelete),
		projects.viewSet("ProjectStage", projectsPerms.ProjectStageRead),
		projects.manageSet("ProjectStage", projectsPerms.ProjectStageCreate, projectsPerms.ProjectStageRead, projectsPerms.ProjectStageUpdate, projectsPerms.ProjectStageDelete),
	)

	// Billing module
	billing := newPermissionSetBuilder("Billing")
	sets = append(sets, billing.viewSet("Transaction", billingPerms.BillingTransactionRead))

	// Warehouse module
	warehouse := newPermissionSetBuilder("Warehouse")
	sets = append(sets,
		warehouse.viewSet("Product", warehousePerms.ProductRead),
		warehouse.manageSet("Product", warehousePerms.ProductCreate, warehousePerms.ProductRead, warehousePerms.ProductUpdate, warehousePerms.ProductDelete),
		warehouse.viewSet("Position", warehousePerms.PositionRead),
		warehouse.manageSet("Position", warehousePerms.PositionCreate, warehousePerms.PositionRead, warehousePerms.PositionUpdate, warehousePerms.PositionDelete),
		warehouse.viewSet("Order", warehousePerms.OrderRead),
		warehouse.manageSet("Order", warehousePerms.OrderCreate, warehousePerms.OrderRead, warehousePerms.OrderUpdate, warehousePerms.OrderDelete),
		warehouse.viewSet("Unit", warehousePerms.UnitRead),
		warehouse.manageSet("Unit", warehousePerms.UnitCreate, warehousePerms.UnitRead, warehousePerms.UnitUpdate, warehousePerms.UnitDelete),
		warehouse.viewSet("Inventory", warehousePerms.InventoryRead),
		warehouse.manageSet("Inventory", warehousePerms.InventoryCreate, warehousePerms.InventoryRead, warehousePerms.InventoryUpdate, warehousePerms.InventoryDelete),
	)

	// CRM module
	crm := newPermissionSetBuilder("CRM")
	sets = append(sets,
		crm.viewSet("Client", crmPerms.ClientRead),
		crm.manageSet("Client", crmPerms.ClientCreate, crmPerms.ClientRead, crmPerms.ClientUpdate, crmPerms.ClientDelete),
	)

	// HRM module
	hrm := newPermissionSetBuilder("HRM")
	sets = append(sets,
		hrm.viewSet("Employee", hrmPerms.EmployeeRead),
		hrm.manageSet("Employee", hrmPerms.EmployeeCreate, hrmPerms.EmployeeRead, hrmPerms.EmployeeUpdate, hrmPerms.EmployeeDelete),
	)

	// BiChat module
	bichat := newPermissionSetBuilder("BiChat")
	sets = append(sets,
		bichat.viewSet("Access", bichatPerms.BiChatAccess),
		bichat.viewSet("ReadAll", bichatPerms.BiChatReadAll),
		rbac.PermissionSet{
			Key:         "bichat_export",
			Label:       "PermissionSets.BiChat.Export.Label",
			Description: "PermissionSets.BiChat.Export._Description",
			Module:      "BiChat",
			Permissions: []permission.Permission{bichatPerms.BiChatExport},
		},
	)

	// Automations module
	sets = append(sets, automationPermissionSets()...)

	return sets
}

// automationPermissionSets are the sets of the automations module: every set includes reading, and
// connection management stands on its own (an integrations administrator need not author graphs).
func automationPermissionSets() []rbac.PermissionSet {
	set := func(key, name string, perms ...permission.Permission) rbac.PermissionSet {
		return rbac.PermissionSet{
			Key: key, Label: "PermissionSets.Automations." + name + ".Label",
			Description: "PermissionSets.Automations." + name + "._Description",
			Module:      "Automations", Permissions: perms,
		}
	}
	return []rbac.PermissionSet{
		set("automations_view", "View", automationsPerms.AutomationsRead),
		set("automations_author", "Author", automationsPerms.AutomationsRead, automationsPerms.AutomationsAuthor),
		set("automations_enable", "Enable", automationsPerms.AutomationsRead, automationsPerms.AutomationsEnable),
		set("automations_operate", "Operate", automationsPerms.AutomationsRead, automationsPerms.AutomationsOperate),
		set("connections_manage", "ConnectionsManage", automationsPerms.ConnectionsManage),
		set("secrets_manage", "SecretsManage", automationsPerms.SecretsManage),
		set("secrets_use", "SecretsUse", automationsPerms.SecretsUse),
		set("connections_use", "ConnectionsUse", automationsPerms.ConnectionsUse),
	}
}

// appendRemainingPermissionSets adds remaining modules as individual permission sets
func appendRemainingPermissionSets(sets []rbac.PermissionSet) []rbac.PermissionSet {
	// Collect all remaining permissions
	remainingPermissions := make([]permission.Permission, 0, len(loggingPerms.Permissions))
	remainingPermissions = append(remainingPermissions, loggingPerms.Permissions...)

	// Convert each permission to a permission set
	for _, perm := range remainingPermissions {
		sets = append(sets, rbac.PermissionSet{
			Key:         perm.ID().String(),
			Label:       "Permissions." + perm.Name(),
			Module:      "Core", // Assign to Core module for now
			Permissions: []permission.Permission{perm},
		})
	}

	return sets
}
