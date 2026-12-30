package integrations

// Wire types of the integrations screen's RPC. iota-solid generates the TypeScript contract from them
// (web/Integrations.solid.generated.ts); a result union of the issue's contract is one struct whose
// variant fields are optional.

// AuthKind is how a connector authenticates.
type AuthKind string

const (
	AuthAPIKey AuthKind = "api_key"
	AuthBasic  AuthKind = "basic"
	AuthOAuth2 AuthKind = "oauth2"
	AuthCustom AuthKind = "custom"
)

// Category groups connector cards.
type Category string

const (
	CategoryMessaging Category = "messaging"
	CategoryEmail     Category = "email"
	CategoryAI        Category = "ai"
	CategoryDocuments Category = "documents"
	CategoryOther     Category = "other"
)

// PlatformPolicy is who may use a platform credential.
type PlatformPolicy string

const (
	PolicyAuto  PlatformPolicy = "auto"
	PolicyOptIn PlatformPolicy = "opt_in"
)

// Status is the state of a connection.
type Status string

const (
	StatusConnected   Status = "connected"
	StatusNeedsReauth Status = "needs_reauth"
	StatusError       Status = "error"
	StatusDisabled    Status = "disabled"
)

// Reason is the category of a provider's refusal; the screen explains it with a step to fix it.
type Reason string

const (
	ReasonAuth          Reason = "auth"
	ReasonNetwork       Reason = "network"
	ReasonRateLimit     Reason = "rate_limit"
	ReasonConfig        Reason = "config"
	ReasonReauth        Reason = "reauth"
	ReasonUnknown       Reason = "unknown"
	ReasonDidoxReauth   Reason = "didox_reauth"
	ReasonAccountLocked Reason = "account_locked"
)

// ErrorCode is the refusal of an action that the screen explains.
type ErrorCode string

const (
	ErrTestFailed      ErrorCode = "test_failed"
	ErrNameTaken       ErrorCode = "name_taken"
	ErrInvalidInput    ErrorCode = "invalid_input"
	ErrVersionConflict ErrorCode = "version_conflict"
	ErrConnectionInUse ErrorCode = "CONNECTION_IN_USE"
	ErrNeedsReauth     ErrorCode = "needs_reauth"
	ErrUnavailable     ErrorCode = "unavailable"
	// ErrInProgress: a request with the same idempotency key is still running; retry with the key.
	ErrInProgress ErrorCode = "in_progress"
	// ErrConfirmationRequired: the connector warns that connecting these credentials changes something
	// elsewhere (a bot another service uses); the screen shows Warnings and resends with them in Confirm.
	ErrConfirmationRequired ErrorCode = "confirmation_required"
)

// Props are the initial props of the screen.
type Props struct {
	// BasePath is the page path; the screen keeps the open drawer in its query.
	BasePath string `json:"basePath"`
	// AutomationsPath links a use to the graph editor: <AutomationsPath>/<id>?node=<node>.
	AutomationsPath string `json:"automationsPath"`
	// Configured is false when no encryption key is configured: connections cannot be saved.
	Configured bool `json:"configured"`
}

// Empty is a request without parameters.
type Empty struct{}

// PlatformView is the platform credential of a connector; null when its policy is none.
type PlatformView struct {
	Policy           PlatformPolicy `json:"policy"`
	Available        bool           `json:"available"`
	EnabledForTenant bool           `json:"enabled_for_tenant"`
}

// ConnectionView is a connection without its credentials.
type ConnectionView struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	DisplayName  string  `json:"display_name"`
	Version      int     `json:"version"`
	Identity     *string `json:"identity"`
	Status       Status  `json:"status"`
	StatusReason *Reason `json:"status_reason"`
	UsedBy       int     `json:"used_by"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	LastChecked  *string `json:"last_checked_at"`
	// Fields are the non-secret credential values for the edit form (administrators only).
	Fields map[string]string `json:"fields,omitempty"`
	// SignIn: the connection signs in through the browser with its own authorization server (an MCP
	// server with OAuth): one that needs re-authorization offers «Sign in», and a new one is signed in
	// right after it is saved.
	SignIn bool `json:"sign_in,omitempty"`
}

// ConnectorView is a registered connector and the tenant's connections.
type ConnectorView struct {
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	Icon        string   `json:"icon"`
	Description string   `json:"description"`
	Category    Category `json:"category"`
	Auth        AuthKind `json:"auth"`
	// CredentialSchema is Descriptor.Credentials with titles in the user's locale; a field with
	// "x-secret": true is write-only.
	CredentialSchema any `json:"credential_schema"`
	// Nodes are the titles of the nodes a connection makes available.
	Nodes []string `json:"nodes"`
	// OAuthPresets are the sign-in presets the connector offers that the application can use (its OAuth2
	// client is configured); empty for a connector with no sign-in besides its form.
	OAuthPresets []string         `json:"oauth_presets,omitempty"`
	Platform     *PlatformView    `json:"platform"`
	Connections  []ConnectionView `json:"connections"`
}

// ListResponse is the result of automations.connectors.list.
type ListResponse struct {
	Connectors []ConnectorView `json:"connectors"`
	Configured bool            `json:"configured"`
	// CanManage is whether the caller holds Connections.Manage.
	CanManage bool `json:"can_manage"`
	// CanManageSecrets is whether the page shows the tenant's secrets: the application manages secrets
	// and the caller holds Secrets.Manage.
	CanManageSecrets bool `json:"can_manage_secrets"`
	// SecretsConfigured is false when the secret store cannot write (the built-in store without an
	// encryption key): the page offers no create or rotation.
	SecretsConfigured bool `json:"secrets_configured"`
}

// IDRequest names a connection.
type IDRequest struct {
	ID string `json:"id"`
}

// UsageView is a graph version that uses a connection.
type UsageView struct {
	AutomationID string   `json:"automation_id"`
	Name         string   `json:"name"`
	Version      int      `json:"version"`
	Enabled      bool     `json:"enabled"`
	NodeIDs      []string `json:"node_ids"`
}

// UsageResponse is the result of automations.connections.usage.
type UsageResponse struct {
	Usages []UsageView `json:"usages"`
}

// CreateRequest creates a connection.
type CreateRequest struct {
	Kind        string         `json:"kind"`
	Name        string         `json:"name"`
	DisplayName string         `json:"display_name"`
	Credentials map[string]any `json:"credentials"`
	// IdempotencyKey identifies the intent: «Retry» resends the same key.
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	// Confirm are the codes of the warnings the person confirmed (SaveResponse.Warnings).
	Confirm []string `json:"confirm,omitempty"`
}

// UpdateRequest changes a connection; credentials absent keep them.
type UpdateRequest struct {
	ID             string         `json:"id"`
	Version        int            `json:"version"`
	DisplayName    *string        `json:"display_name,omitempty"`
	Credentials    map[string]any `json:"credentials,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	// Confirm are the codes of the warnings the person confirmed (SaveResponse.Warnings).
	Confirm []string `json:"confirm,omitempty"`
}

// SaveResponse is the result of create and update: ok with the connection, or the refusal.
type SaveResponse struct {
	OK         bool              `json:"ok"`
	Connection *ConnectionView   `json:"connection,omitempty"`
	Error      ErrorCode         `json:"error,omitempty"`
	Reason     Reason            `json:"reason,omitempty"`
	Fields     map[string]string `json:"fields,omitempty"`
	// Warnings are the codes the person has to confirm (Error is confirmation_required).
	Warnings []string `json:"warnings,omitempty"`
}

// OAuthStartRequest begins an OAuth2 authorization; ConnectionID re-authorizes that connection.
type OAuthStartRequest struct {
	Kind         string `json:"kind"`
	Name         string `json:"name"`
	DisplayName  string `json:"display_name,omitempty"`
	ConnectionID string `json:"connection_id,omitempty"`
	// Preset is the provider of a connector that has a form and a sign-in (gmail, m365); it is one of the
	// connector's oauth_presets.
	Preset string `json:"preset,omitempty"`
	Popup  bool   `json:"popup,omitempty"`
}

// OAuthStartResponse is where to send the browser.
type OAuthStartResponse struct {
	AuthorizeURL string `json:"authorize_url"`
	PopupReceipt string `json:"popup_receipt,omitempty"`
}

// TestResponse is the result of automations.connections.test.
type TestResponse struct {
	OK       bool      `json:"ok"`
	Identity string    `json:"identity,omitempty"`
	Reason   Reason    `json:"reason,omitempty"`
	Error    ErrorCode `json:"error,omitempty"`
}

// SetDisabledRequest disables or enables a connection.
type SetDisabledRequest struct {
	ID       string `json:"id"`
	Disabled bool   `json:"disabled"`
	// Confirm are the codes of the warnings the person confirmed when enabling (ConnectionResponse.Warnings).
	Confirm []string `json:"confirm,omitempty"`
}

// ConnectionResponse is a connection after an action.
type ConnectionResponse struct {
	Connection *ConnectionView `json:"connection,omitempty"`
	// Error is confirmation_required (Warnings are the codes to confirm) or invalid_input (the bot belongs
	// to another connection); the connection is then as it was.
	Error    ErrorCode `json:"error,omitempty"`
	Warnings []string  `json:"warnings,omitempty"`
}

// DeleteResponse is ok, or CONNECTION_IN_USE with the uses.
type DeleteResponse struct {
	OK     bool        `json:"ok"`
	Error  ErrorCode   `json:"error,omitempty"`
	Usages []UsageView `json:"usages,omitempty"`
}

// PlatformRequest grants or revokes the platform credential of a kind.
type PlatformRequest struct {
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
}

// OKResponse is a plain success.
type OKResponse struct {
	OK bool `json:"ok"`
}

// OptionsRequest asks a connection's connector for the choices of a node's param field (the chats of a
// bot): Source is the field's x-options-source, Query narrows them.
type OptionsRequest struct {
	ConnectionID string `json:"connection_id"`
	Source       string `json:"source"`
	Query        string `json:"query,omitempty"`
}

// OptionView is one choice; Group is a key (private, group) the picker names.
type OptionView struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Group string `json:"group,omitempty"`
}

// OptionsResponse is the choices.
type OptionsResponse struct {
	Options []OptionView `json:"options"`
}

// SecretView is a tenant's secret without its value: a saved value is never shown again.
type SecretView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Version is the record's version: an update or a rotation applies to it.
	Version    int     `json:"version"`
	CreatedAt  string  `json:"created_at"`
	UpdatedAt  string  `json:"updated_at"`
	RotatedAt  string  `json:"rotated_at"`
	LastUsedAt *string `json:"last_used_at"`
}

// SecretListResponse is the result of automations.secrets.list.
type SecretListResponse struct {
	Secrets []SecretView `json:"secrets"`
}

// SecretCreateRequest creates a secret; Value is written once and never returned.
type SecretCreateRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Value       string `json:"value"`
}

// SecretUpdateRequest renames a secret or changes its description; a field absent is kept.
type SecretUpdateRequest struct {
	ID          string  `json:"id"`
	Version     int     `json:"version"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// SecretRotateRequest writes a new value of a secret.
type SecretRotateRequest struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	Value   string `json:"value"`
}

// SecretSaveResponse is the result of create, update and rotate: ok with the secret, or the refusal
// (name_taken, invalid_input with the fields, version_conflict, unavailable).
type SecretSaveResponse struct {
	OK     bool              `json:"ok"`
	Secret *SecretView       `json:"secret,omitempty"`
	Error  ErrorCode         `json:"error,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
}
