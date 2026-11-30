package mcp

import (
	"strings"

	icons "github.com/iota-uz/icons/phosphor"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/mcp/permissions"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/types"
)

// DefaultBasePath is where the MCP control-plane UI and JSON/SSE API are mounted.
const DefaultBasePath = "/mcp-ui"

// SettingsPageMCP is the settings hub key for the AI & MCP section.
const SettingsPageMCP = "mcp.connections"

// MCPNavNode is the top-level navigation group for AI & MCP.
var MCPNavNode = application.NavNode{
	ID:       "mcp",
	TitleKey: "NavigationLinks.MCP.Title",
	Icon:     icons.PlugsConnected(icons.Props{Size: "20"}),
	Order:    85,
}

// NavNodes returns the child navigation items for the MCP control plane rooted at basePath.
func NavNodes(basePath string) []application.NavNode {
	base := normalizeBasePath(basePath)
	return []application.NavNode{
		{
			ID:       "mcp.connections",
			Parent:   MCPNavNode.ID,
			TitleKey: "NavigationLinks.MCP.Connections",
			Path:     base + "/connections",
			Order:    10,
		},
		{
			ID:       "mcp.approvals",
			Parent:   MCPNavNode.ID,
			TitleKey: "NavigationLinks.MCP.Approvals",
			Path:     base + "/approvals",
			Order:    20,
		},
		{
			ID:       "mcp.activity",
			Parent:   MCPNavNode.ID,
			TitleKey: "NavigationLinks.MCP.Activity",
			Path:     base + "/activity",
			Order:    30,
		},
		{
			ID:       "mcp.policies",
			Parent:   MCPNavNode.ID,
			TitleKey: "NavigationLinks.MCP.Policies",
			Path:     base + "/policies",
			Order:    40,
		},
		{
			ID:       "mcp.problems",
			Parent:   MCPNavNode.ID,
			TitleKey: "NavigationLinks.MCP.Problems",
			Path:     base + "/problems",
			Order:    50,
		},
	}
}

// SettingsPage returns the settings hub entry pointing to the MCP connections screen.
func SettingsPage(basePath string) types.SettingsPage {
	base := normalizeBasePath(basePath)
	return types.SettingsPage{
		Key:         SettingsPageMCP,
		Name:        "Settings.Hub.Pages.MCP.Name",
		Description: "Settings.Hub.Pages.MCP.Summary",
		Href:        base + "/connections",
		Icon:        icons.PlugsConnected(icons.Props{Size: "20"}),
		Order:       65,
		Permissions: []permission.Permission{permissions.MCPManage, permissions.MCPTokensManage},
		Logic:       types.PermissionLogicAny,
	}
}

func normalizeBasePath(basePath string) string {
	base := strings.TrimRight(strings.TrimSpace(basePath), "/")
	if base == "" {
		return DefaultBasePath
	}
	if !strings.HasPrefix(base, "/") {
		base = "/" + base
	}
	return base
}
