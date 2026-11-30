// Package permissions holds the RBAC permissions of the MCP control-plane module.
package permissions

import (
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
)

const (
	ResourceMCP         permission.Resource = "mcp"
	ResourceMCPApproval permission.Resource = "mcp_approval"
	ResourceMCPActivity permission.Resource = "mcp_activity"
	ResourceMCPPolicy   permission.Resource = "mcp_policy"
	ResourceMCPProblem  permission.Resource = "mcp_problem"
	ResourceMCPToken    permission.Resource = "mcp_token"
)

const (
	ActionManage  permission.Action = "manage"
	ActionDecide  permission.Action = "decide"
	ActionUndo    permission.Action = "undo"
	ActionResolve permission.Action = "resolve"
)

var (
	// MCPManage grants full access to the MCP control plane and all of its screens.
	MCPManage = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b101"),
		"MCP.Manage", ResourceMCP, ActionManage, permission.ModifierAll,
	)
	// MCPApprovalsRead opens the approvals inbox and inspects pending change plans.
	MCPApprovalsRead = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b102"),
		"MCP.Approvals.Read", ResourceMCPApproval, permission.ActionRead, permission.ModifierAll,
	)
	// MCPApprovalsDecide approves (and applies) or rejects pending MCP change plans.
	MCPApprovalsDecide = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b103"),
		"MCP.Approvals.Decide", ResourceMCPApproval, ActionDecide, permission.ModifierAll,
	)
	// MCPActivityRead views the MCP agent activity timeline and active sessions.
	MCPActivityRead = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b104"),
		"MCP.Activity.Read", ResourceMCPActivity, permission.ActionRead, permission.ModifierAll,
	)
	// MCPActivityUndo reverses undoable MCP operations from the activity timeline.
	MCPActivityUndo = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b105"),
		"MCP.Activity.Undo", ResourceMCPActivity, ActionUndo, permission.ModifierAll,
	)
	// MCPPoliciesManage configures autonomy policy presets, CEL rules, and standing grants.
	MCPPoliciesManage = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b106"),
		"MCP.Policies.Manage", ResourceMCPPolicy, ActionManage, permission.ModifierAll,
	)
	// MCPProblemsRead views deduplicated MCP tool errors and slow-call problem reports.
	MCPProblemsRead = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b107"),
		"MCP.Problems.Read", ResourceMCPProblem, permission.ActionRead, permission.ModifierAll,
	)
	// MCPProblemsResolve marks MCP problem reports resolved.
	MCPProblemsResolve = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b108"),
		"MCP.Problems.Resolve", ResourceMCPProblem, ActionResolve, permission.ModifierAll,
	)
	// MCPTokensManage manages personal/contractor MCP access tokens and OAuth client connections.
	MCPTokensManage = permission.MustCreate(
		uuid.MustParse("c3b2f2c4-5d09-4e64-9a8d-7d5c3721b109"),
		"MCP.Tokens.Manage", ResourceMCPToken, ActionManage, permission.ModifierAll,
	)
)

// Permissions are every RBAC permission of the MCP module.
var Permissions = []permission.Permission{
	MCPManage,
	MCPApprovalsRead,
	MCPApprovalsDecide,
	MCPActivityRead,
	MCPActivityUndo,
	MCPPoliciesManage,
	MCPProblemsRead,
	MCPProblemsResolve,
	MCPTokensManage,
}
