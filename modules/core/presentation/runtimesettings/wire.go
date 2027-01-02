package runtimesettings

// Props are the initial props of the screen. iota-solid generates the TypeScript type from them
// (web/RuntimeSettings.solid.generated.ts).
type Props struct {
	// BasePath is the page path; the screen keeps the open group, search and filter in its query.
	BasePath string `json:"basePath"`
	// APIPath is the runtime settings HTTP JSON API: GET <APIPath>, PUT <APIPath>/<key>,
	// POST <APIPath>/<key>/reset and GET <APIPath>/<key>/history.
	APIPath string `json:"apiPath"`
	// SettingsPath is the settings hub the page's breadcrumb leads back to.
	SettingsPath string `json:"settingsPath"`
}
