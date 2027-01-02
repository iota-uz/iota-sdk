// Package bichat provides integration entry points for BiChat services and applet wiring.
package bichat

import (
	"context"
	"strings"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/applets"
	"github.com/iota-uz/iota-sdk/components/sidebar"
	"github.com/iota-uz/iota-sdk/modules/bichat/presentation/assets"
	bichatrpc "github.com/iota-uz/iota-sdk/modules/bichat/rpc"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/layouts"
	appletenginerpc "github.com/iota-uz/iota-sdk/pkg/appletengine/rpc"
	"github.com/iota-uz/iota-sdk/pkg/bichat/agents"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/sirupsen/logrus"
)

var distFS = assets.AppletFS()

// BiChatApplet implements the applets.Applet interface for BiChat.
// This enables BiChat to integrate with the SDK's generic applet system,
// providing context injection, routing, and asset serving.
type BiChatApplet struct {
	config    *ModuleConfig
	container *ServiceContainer
}

// NewBiChatApplet creates a new BiChatApplet instance.
func NewBiChatApplet(config *ModuleConfig, container *ServiceContainer) *BiChatApplet {
	return &BiChatApplet{
		config:    config,
		container: container,
	}
}

// Name returns the unique identifier for the BiChat applets.
// Using lowercase to match existing convention.
func (a *BiChatApplet) Name() string {
	return "bichat"
}

// BasePath returns the URL path where BiChat is mounted.
func (a *BiChatApplet) BasePath() string {
	return "/bi-chat"
}

// RPCMethodContracts declares typed query/mutation contracts for the public
// BiChat RPC methods so the applet RPC registry registers each of them with an
// explicit kind.
func (a *BiChatApplet) RPCMethodContracts() map[string]appletenginerpc.MethodContract {
	return bichatrpc.MethodContracts()
}

// Config returns the applet configuration for BiChat.
// This configures how the SDK integrates with the BiChat Solid application.
//
// Note: This requires the application to be available in the context.
// The middleware uses composables.UseApp() which depends on prior middleware setup.
func (a *BiChatApplet) Config() applets.Config {
	return applets.Config{
		// WindowGlobal specifies the JavaScript global variable for context injection
		// Creates: window.__APPLET_CONTEXT__ = { user, tenant, locale, config, ... }
		WindowGlobal: "__APPLET_CONTEXT__",

		// Endpoints configures API endpoint paths
		Endpoints: applets.EndpointConfig{
			Stream: "/bi-chat/stream", // SSE streaming endpoint
		},

		// Assets configuration for serving the built Solid app
		// Uses Vite manifest for hashed asset resolution
		Assets: applets.AssetConfig{
			FS:           distFS,                // Sub-filesystem rooted at dist/ for direct file access
			BasePath:     "/assets",             // URL prefix for asset serving (relative to applet base path)
			ManifestPath: ".vite/manifest.json", // Vite with manifest: true writes to dist/.vite/manifest.json
			Entrypoint:   "index.html",          // Entry point file name (Vite default, matches manifest key)
			Dev:          a.buildDevAssets(),
		},

		Mount: applets.MountConfig{
			Tag: "bi-chat-root",
			Attributes: map[string]string{
				"base-path":   a.BasePath(),
				"router-mode": "url",
				"shell-mode":  "embedded",
				"style":       "display: flex; flex: 1; flex-direction: column; min-height: 0; height: 100%; width: 100%;",
			},
		},

		// Router uses MuxRouter to extract route parameters (e.g., /sessions/{id})
		Router: applets.NewMuxRouter(),

		// CustomContext injects BiChat capabilities into InitialContext.Extensions
		CustomContext: a.buildCustomContext,

		// Middleware: Required middleware stack for authenticated applet
		// Order matters: Authorize -> User -> Localizer -> PageContext
		Middleware: a.getMiddleware(),

		Shell: applets.ShellConfig{
			Mode: applets.ShellModeEmbedded,
			Layout: func(title string) templ.Component {
				return layouts.Authenticated(layouts.AuthenticatedProps{
					BaseProps: layouts.BaseProps{Title: title},
				})
			},
			Title: "BiChat",
		},

		RPC: func() *applets.RPCConfig {
			if a.container == nil {
				return nil
			}
			sessionCommands := a.container.SessionCommands()
			sessionQueries := a.container.SessionQueries()
			turnCommands := a.container.TurnCommands()
			turnQueries := a.container.TurnQueries()
			hitlCommands := a.container.HITLCommands()
			artifactSvc := a.container.ArtifactService()
			if sessionCommands == nil || sessionQueries == nil || turnCommands == nil || turnQueries == nil || hitlCommands == nil || artifactSvc == nil {
				return nil
			}
			var rpcLogger *logrus.Logger
			if a.config != nil {
				rpcLogger = a.config.Logger
			}
			cfg := bichatrpc.Router(sessionCommands, sessionQueries, turnCommands, turnQueries, hitlCommands, artifactSvc, rpcLogger).Config()
			// Expose internal error details in development mode.
			if a.config != nil && a.config.IsDev {
				t := true
				cfg.ExposeInternalErrors = &t
			}
			return cfg
		}(),
	}
}

// buildDevAssets returns dev-mode Vite config from the ModuleConfig's Applet settings.
// Falls back to well-known defaults when the applet config is not set.
func (a *BiChatApplet) buildDevAssets() *applets.DevAssetConfig {
	isDev := false
	viteURL := "http://localhost:5173"
	entry := "/src/main.tsx"
	client := "/@vite/client"

	if a.config != nil {
		isDev = a.config.IsDev
		if v := strings.TrimSpace(a.config.AppletViteURL); v != "" {
			viteURL = v
		}
		if v := strings.TrimSpace(a.config.AppletEntry); v != "" {
			entry = v
		}
		if v := strings.TrimSpace(a.config.AppletClient); v != "" {
			client = v
		}
	}

	return &applets.DevAssetConfig{
		Enabled:      isDev,
		TargetURL:    viteURL,
		EntryModule:  entry,
		ClientModule: client,
	}
}

// getMiddleware returns the required middleware stack for BiChat.
// ProvideLocalizer is now installed globally in pkg/server/builder.go and
// does not need to be repeated here.
func (a *BiChatApplet) getMiddleware() []mux.MiddlewareFunc {
	return []mux.MiddlewareFunc{
		middleware.Authorize(),                                        // Check authentication token
		middleware.RedirectNotAuthenticated(),                         // Redirect to /login if not authenticated
		middleware.ProvideUser(),                                      // Add user to context from session
		middleware.NavItemsWithInitialState(sidebar.SidebarCollapsed), // Ensure iota sidebar is visible + collapsed by default
		middleware.WithPageContext(),                                  // Add page context (locale, etc.)
	}
}

// buildCustomContext creates custom context fields for the BiChat React app.
// This passes capabilities from ModuleConfig to the frontend via InitialContext.Extensions.
//
// Extensions structure:
//
//	{
//	  "features": {
//	    "vision": true,
//	    "webSearch": false,
//	    "codeInterpreter": true,
//	    "multiAgent": false
//	  },
//	  "debug": {
//	    "allowed": false,
//	    "limits": {
//	      "policyMaxTokens": 180000,
//	      "modelMaxTokens": 400000,
//	      "effectiveMaxTokens": 180000,
//	      "completionReserveTokens": 8000
//	    }
//	  }
//	}
func (a *BiChatApplet) buildCustomContext(ctx context.Context) (map[string]interface{}, error) {
	// If no config provided, return minimal defaults
	if a.config == nil {
		return map[string]interface{}{
			"features": map[string]bool{
				"vision":          false,
				"webSearch":       false,
				"codeInterpreter": false,
				"multiAgent":      false,
			},
			"llm": map[string]interface{}{
				"provider":               "",
				"apiKeyConfigured":       false,
				"reasoningEffortOptions": []string{},
			},
			"debug": map[string]interface{}{
				"allowed": false,
				"limits": map[string]int{
					"policyMaxTokens":         0,
					"modelMaxTokens":          0,
					"effectiveMaxTokens":      0,
					"completionReserveTokens": 0,
				},
			},
		}, nil
	}

	// Extract capabilities from config
	features := map[string]bool{
		"vision":          a.config.Capabilities.Vision,
		"webSearch":       a.config.Capabilities.WebSearch,
		"codeInterpreter": a.config.Capabilities.CodeInterpreter,
		"multiAgent":      a.config.Capabilities.MultiAgent,
	}

	policyMax := a.config.ContextPolicy.ContextWindow
	modelMax := 0
	if a.config.Model != nil {
		modelMax = a.config.Model.Info().ContextWindow
	}

	effectiveMax := 0
	switch {
	case policyMax > 0 && modelMax > 0:
		if policyMax < modelMax {
			effectiveMax = policyMax
		} else {
			effectiveMax = modelMax
		}
	case policyMax > 0:
		effectiveMax = policyMax
	case modelMax > 0:
		effectiveMax = modelMax
	}

	limits := map[string]int{
		"policyMaxTokens":         policyMax,
		"modelMaxTokens":          modelMax,
		"effectiveMaxTokens":      effectiveMax,
		"completionReserveTokens": a.config.ContextPolicy.CompletionReserve,
	}

	modelProvider := ""
	var reasoningEffortOptions []string
	if a.config.Model != nil {
		info := a.config.Model.Info()
		modelProvider = strings.ToLower(strings.TrimSpace(info.Provider))
		reasoningEffortOptions = agents.ReasoningEffortOptionsStrings(agents.ReasoningEffortsForModelInfo(info))
	}
	// apiKeyConfigured: determined from the OpenAI API key stored in ModuleConfig.
	// The config field is set at construction time from bichatconfig, avoiding any
	// runtime os.Getenv call here.
	apiKeyConfigured := a.config.OpenAIAPIKeyConfigured

	return map[string]interface{}{
		"features": features,
		"llm": map[string]interface{}{
			"provider":               modelProvider,
			"apiKeyConfigured":       apiKeyConfigured,
			"reasoningEffortOptions": reasoningEffortOptions,
		},
		"debug": map[string]interface{}{
			// The same rule the stream endpoint applies, so the chat offers only what the server accepts.
			"allowed": a.config.StreamDebugModeAuthorizer != nil && a.config.StreamDebugModeAuthorizer(ctx),
			"limits":  limits,
		},
	}, nil
}
