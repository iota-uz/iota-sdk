package graphs

import "encoding/json"

// Wire types of the automations screens' RPC. iota-solid generates the TypeScript contract from them
// (web/Automations.solid.generated.ts); a result union of the issue's contract is one struct whose
// variant fields are optional.

// View is the screen a route renders.
type View string

const (
	ViewList   View = "list"
	ViewNew    View = "new"
	ViewEditor View = "editor"
	// ViewRun is a link that knows only a run's id (/automations/runs/{run}): the screen finds the run's
	// graph and opens its Runs tab there, or says the run is not found.
	ViewRun View = "run"
	// ViewBacktests is the section «Backtests» of a graph (/automations/{id}/backtests, #1389).
	ViewBacktests View = "backtests"
)

// Props are the initial props of the screen.
type Props struct {
	// BasePath is the path of the list (/automations); a graph is <BasePath>/<id>.
	BasePath string `json:"basePath"`
	// IntegrationsPath is the integrations page a missing connection links to.
	IntegrationsPath string `json:"integrationsPath"`
	View             View   `json:"view"`
	// ID is the graph of the editor.
	ID string `json:"id,omitempty"`
	// Run is the run the editor opens on its Runs tab.
	Run string `json:"run,omitempty"`
	Can Can    `json:"can"`
	// Agent: the session is an agent's; enabling is a human's.
	Agent bool `json:"agent"`
	// State: the memory of a graph between runs can be listed and edited (the engine's Memory is wired).
	State bool `json:"state"`
	// Backtests: the section «Backtests» is offered (the composition runs the backtest service).
	Backtests bool `json:"backtests"`
	// TimeZone is the IANA zone the screen shows timestamps in (Asia/Tashkent); empty: the browser's own.
	TimeZone string `json:"timeZone,omitempty"`
}

// Can is what the caller may do.
type Can struct {
	Author            bool `json:"author"`
	Enable            bool `json:"enable"`
	Operate           bool `json:"operate"`
	ConnectionsManage bool `json:"connections_manage,omitempty"`
}

// RunStatus is engine.RunStatus.
type RunStatus string

const (
	RunQueued       RunStatus = "queued"
	RunRunning      RunStatus = "running"
	RunWaiting      RunStatus = "waiting"
	RunBlocked      RunStatus = "blocked"
	RunDone         RunStatus = "done"
	RunFailed       RunStatus = "failed"
	RunCancelled    RunStatus = "cancelled"
	RunFilterFailed RunStatus = "filter_failed"
)

// RunState is a run's state as the editor shows it (RunState of #1347): queued is waiting and
// filter_failed is failed with the error code filter_failed.
type RunState string

const (
	StateRunning   RunState = "running"
	StateWaiting   RunState = "waiting"
	StateBlocked   RunState = "blocked"
	StateDone      RunState = "done"
	StateFailed    RunState = "failed"
	StateCancelled RunState = "cancelled"
)

// StatusFilter selects graphs of the list.
type StatusFilter string

const (
	FilterEnabled   StatusFilter = "enabled"
	FilterDisabled  StatusFilter = "disabled"
	FilterAttention StatusFilter = "attention"
)

// TriggerKind is how a trigger starts a graph.
type TriggerKind string

const (
	TriggerEvent    TriggerKind = "event"
	TriggerSchedule TriggerKind = "schedule"
	TriggerManual   TriggerKind = "manual"
	TriggerInbound  TriggerKind = "inbound"
)

// Origin is who saved a version.
type Origin string

const (
	OriginHuman Origin = "human"
	OriginAgent Origin = "agent"
)

// ErrorCode is a refusal the screen explains.
type ErrorCode string

const (
	ErrReviewRequired   ErrorCode = "review_required"
	ErrHumanRequired    ErrorCode = "HUMAN_REQUIRED"
	ErrValidationFailed ErrorCode = "VALIDATION_FAILED"
	ErrForbidden        ErrorCode = "forbidden"
	ErrNotEnabled       ErrorCode = "not_enabled"
	ErrInvalidInput     ErrorCode = "invalid_input"
	ErrVersionConflict  ErrorCode = "VERSION_CONFLICT"
	ErrRunFinished      ErrorCode = "run_finished"
	ErrConnectionGone   ErrorCode = "connection_unavailable"
	ErrUnavailable      ErrorCode = "unavailable"
)

// ListRequest is automations.list.
type ListRequest struct {
	Query  string       `json:"query,omitempty"`
	Status StatusFilter `json:"status,omitempty"`
	Cursor string       `json:"cursor,omitempty"`
	Limit  int          `json:"limit,omitempty"`
}

// TriggerView is a trigger as the list names it: its kind and the title of its event.
type TriggerView struct {
	Kind  TriggerKind `json:"kind"`
	Title string      `json:"title"`
}

// LastRun is the last run of a graph.
type LastRun struct {
	RunID  string    `json:"run_id"`
	Status RunStatus `json:"status"`
	At     string    `json:"at"`
}

// ListItem is a graph of the list.
type ListItem struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Description    *string `json:"description"`
	Enabled        bool    `json:"enabled"`
	EnabledVersion *int    `json:"enabled_version"`
	LatestVersion  int     `json:"latest_version"`
	// PendingVersion: the latest version is saved but not enabled (an agent saved it, or its code changed).
	PendingVersion bool          `json:"pending_version"`
	SavedByAgent   bool          `json:"saved_by_agent"`
	Triggers       []TriggerView `json:"triggers"`
	LastRun        *LastRun      `json:"last_run"`
	// Attention counts the kept runs that failed, are blocked or whose filter failed.
	Attention int    `json:"attention"`
	UpdatedAt string `json:"updated_at"`
	UpdatedBy string `json:"updated_by"`
}

// ListResponse is a page of the list.
type ListResponse struct {
	Items      []ListItem `json:"items"`
	NextCursor *string    `json:"next_cursor"`
	Can        Can        `json:"can"`
}

// GetRequest is automations.get.
type GetRequest struct {
	ID      string `json:"id"`
	Version int    `json:"version,omitempty"`
}

// UserRef is a user by name.
type UserRef struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
}

// AutomationView is a graph in the editor.
type AutomationView struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Enabled        bool          `json:"enabled"`
	EnabledVersion *int          `json:"enabled_version"`
	LatestVersion  int           `json:"latest_version"`
	Owner          *UserRef      `json:"owner"`
	Layout         map[string]XY `json:"layout"`
	LayoutRevision int           `json:"layout_revision"`
}

// XY is a position on the canvas.
type XY struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// SavedBy is who saved a version.
type SavedBy struct {
	Name   string `json:"name"`
	Origin Origin `json:"origin"`
}

// VersionEntry is a version in the versions menu.
type VersionEntry struct {
	Version int    `json:"version"`
	Note    string `json:"note,omitempty"`
	Enabled bool   `json:"enabled,omitempty"`
	By      string `json:"by,omitempty"`
	Origin  Origin `json:"origin"`
	At      string `json:"at"`
}

// ReadOnly is why the editor is read-only.
type ReadOnly struct {
	Reason string `json:"reason"`
	// Code is no_author (no Automations.Author) or old_version.
	Code string `json:"code"`
}

// ConnectionOption is a working connection a node may pick.
type ConnectionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// GetResponse is automations.get.
type GetResponse struct {
	Automation AutomationView  `json:"automation"`
	Graph      json.RawMessage `json:"graph"`
	Version    int             `json:"version"`
	SavedBy    SavedBy         `json:"saved_by"`
	Versions   []VersionEntry  `json:"versions"`
	Catalog    EditorCatalog   `json:"catalog"`
	// Connections are the tenant's working connections by connector kind.
	Connections map[string][]ConnectionOption `json:"connections"`
	ReadOnly    *ReadOnly                     `json:"read_only"`
	Can         Can                           `json:"can"`
	// ManualTriggers are the manual triggers of the enabled version (what «Run» starts); empty when
	// the graph is off.
	ManualTriggers []ManualTrigger `json:"manual_triggers"`
}

// ManualTrigger is a manual trigger of the enabled version and the schema of its input.
type ManualTrigger struct {
	TriggerID   string         `json:"trigger_id"`
	Title       string         `json:"title"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

// CatalogRequest is automations.catalog: the catalog of a new graph.
type CatalogRequest struct{}

// CatalogResponse is the catalog an author sees and the tenant's connections.
type CatalogResponse struct {
	Catalog     EditorCatalog                 `json:"catalog"`
	Connections map[string][]ConnectionOption `json:"connections"`
	Can         Can                           `json:"can"`
}

// GraphError is a validation error of a graph.
type GraphError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
	// Fix is an action that resolves the issue: remove the value at its path (the next save fills it
	// again, e.g. pins a tool's schema anew).
	Fix *GraphFix `json:"fix,omitempty"`
}

// GraphFix is GraphError.Fix.
type GraphFix struct {
	Remove string `json:"remove"`
	Label  string `json:"label"`
	// Split, instead of Remove, gives a trigger its own copy of a node (graph.SplitFix).
	Split *GraphSplit `json:"split,omitempty"`
}

// GraphSplit moves a trigger off a node onto a copy of it without the values Drop names (graph.SplitFix).
type GraphSplit struct {
	Trigger string `json:"trigger"`
	// Event is the trigger's event the check judged: the editor does not apply the split once it changed.
	Event   string              `json:"event"`
	Node    string              `json:"node"`
	Drop    map[string][]string `json:"drop"`
	Require []string            `json:"require,omitempty"`
}

// Conflict is VERSION_CONFLICT of a save: the latest version and who saved it.
type Conflict struct {
	By      string `json:"by"`
	Version int    `json:"version"`
	// At is when the other version was saved (RFC 3339), when known.
	At string `json:"at,omitempty"`
}

// SaveResult is SaveResult of #1331: ok with the saved graph, validation errors, or a conflict.
type SaveResult struct {
	OK      bool            `json:"ok"`
	Graph   json.RawMessage `json:"graph,omitempty"`
	Version int             `json:"version,omitempty"`
	// PendingReview: saved; the enabled version keeps running until a review.
	PendingReview bool         `json:"pending_review,omitempty"`
	Errors        []GraphError `json:"errors,omitempty"`
	Warnings      []GraphError `json:"warnings,omitempty"`
	Conflict      *Conflict    `json:"conflict,omitempty"`
	// ID is the graph a create made.
	ID string `json:"id,omitempty"`
	// LayoutRevision is the layout's revision after the save.
	LayoutRevision int `json:"layout_revision,omitempty"`
	// LayoutChanged: another tab moved steps since the layout revision the save was made over; its
	// Positions were kept.
	LayoutChanged bool          `json:"layout_changed,omitempty"`
	Positions     map[string]XY `json:"positions,omitempty"`
}

// CreateRequest is automations.create.
type CreateRequest struct {
	Graph  json.RawMessage `json:"graph"`
	Layout map[string]XY   `json:"layout"`
}

// SaveRequest is automations.save.
type SaveRequest struct {
	ID     string          `json:"id"`
	Base   int             `json:"base"`
	Graph  json.RawMessage `json:"graph"`
	Layout map[string]XY   `json:"layout"`
	// LayoutRevision is the layout revision the editor's positions were made over.
	LayoutRevision *int   `json:"layout_revision,omitempty"`
	Note           string `json:"note,omitempty"`
}

// SaveLayoutRequest is automations.save_layout.
type SaveLayoutRequest struct {
	ID           string        `json:"id"`
	BaseRevision int           `json:"base_revision"`
	Positions    map[string]XY `json:"positions"`
}

// SaveLayoutResponse is ok with the new revision, or VERSION_CONFLICT with the layout of now.
type SaveLayoutResponse struct {
	OK        bool          `json:"ok"`
	Revision  int           `json:"revision"`
	Error     ErrorCode     `json:"error,omitempty"`
	Positions map[string]XY `json:"positions,omitempty"`
}

// ValidateRequest is automations.validate.
type ValidateRequest struct {
	Graph json.RawMessage `json:"graph"`
}

// ValidateResponse is the result of a validation.
type ValidateResponse struct {
	OK       bool         `json:"ok"`
	Errors   []GraphError `json:"errors"`
	Warnings []GraphError `json:"warnings"`
}

// ReviewRequest is automations.enable_review.
type ReviewRequest struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// CodeLang is the language of a Code node.
type CodeLang string

const (
	LangTS CodeLang = "ts"
	LangJS CodeLang = "js"
)

// CodeNodeView is a Code node as the reviewer sees it.
type CodeNodeView struct {
	NodeID  string   `json:"node_id"`
	Title   string   `json:"title"`
	Lang    CodeLang `json:"lang"`
	Source  string   `json:"source"`
	Secrets []string `json:"secrets"`
	Fetch   bool     `json:"fetch"`
}

// ReviewTrigger is a trigger of the reviewed version.
type ReviewTrigger struct {
	TriggerID string      `json:"trigger_id"`
	Kind      TriggerKind `json:"kind"`
	Title     string      `json:"title"`
	Event     *string     `json:"event"`
	Schedule  *string     `json:"schedule"`
}

// RunAs is whose rights a run has.
type RunAs string

const (
	RunAsOwner     RunAs = "owner"
	RunAsInitiator RunAs = "initiator"
)

// ReviewResponse is what a human sees before enabling a version.
type ReviewResponse struct {
	Version    int             `json:"version"`
	CodeNodes  []CodeNodeView  `json:"code_nodes"`
	Triggers   []ReviewTrigger `json:"triggers"`
	RunAs      RunAs           `json:"run_as"`
	CodeDigest string          `json:"code_digest"`
	// Live counts what disabling cancels now (the toggle's confirmation).
	Live LiveView `json:"live"`
	// Problems are why the version does not enable now; empty when it does.
	Problems []GraphError `json:"problems"`
}

// LiveView is what disabling or deleting a graph cancels.
type LiveView struct {
	Runs  int `json:"runs"`
	Waits int `json:"waits"`
}

// IDRequest names a graph.
type IDRequest struct {
	ID string `json:"id"`
}

// EnableRequest is automations.enable.
type EnableRequest struct {
	ID         string `json:"id"`
	Version    int    `json:"version"`
	CodeDigest string `json:"code_digest"`
}

// EnableResponse is ok with the enabled version, or the refusal.
type EnableResponse struct {
	OK             bool         `json:"ok"`
	EnabledVersion int          `json:"enabled_version,omitempty"`
	Error          ErrorCode    `json:"error,omitempty"`
	Errors         []GraphError `json:"errors,omitempty"`
}

// DisableResponse is automations.disable.
type DisableResponse struct {
	OK            bool `json:"ok"`
	CancelledRuns int  `json:"cancelled_runs"`
}

// OKResponse is a plain success.
type OKResponse struct {
	OK bool `json:"ok"`
}

// Subject is what a run is about.
type Subject struct {
	Entity string `json:"entity"`
	Key    string `json:"key"`
	Label  string `json:"label,omitempty"`
}

// RunManualRequest is automations.run_manual.
type RunManualRequest struct {
	ID        string          `json:"id"`
	TriggerID string          `json:"trigger_id"`
	Input     json.RawMessage `json:"input"`
	Subject   *Subject        `json:"subject,omitempty"`
}

// RunManualResponse is the started run, or the refusal.
type RunManualResponse struct {
	RunID  string            `json:"run_id,omitempty"`
	OK     bool              `json:"ok"`
	Error  ErrorCode         `json:"error,omitempty"`
	Fields map[string]string `json:"fields,omitempty"`
}

// DryRunRequest is automations.dry_run.
type DryRunRequest struct {
	// ID is the saved graph whose memory (state) the dry run reads; empty: a graph that is not saved.
	ID      string                     `json:"id,omitempty"`
	Graph   json.RawMessage            `json:"graph"`
	Subject Subject                    `json:"subject"`
	Context map[string]json.RawMessage `json:"context,omitempty"`
	Events  []json.RawMessage          `json:"events"`
	// Decisions is how the decisions of models (an LLM, a classifier) are taken: scripted (the default: from
	// the context), cached (from the decision cache, else a real call recorded there) or live (a real call).
	Decisions Decisions `json:"decisions,omitempty"`
}

// Decisions is how a dry run takes the decisions of models.
type Decisions string

const (
	DecisionsScripted Decisions = "scripted"
	DecisionsCached   Decisions = "cached"
	DecisionsLive     Decisions = "live"
)

// TraceStep is a step of a dry run.
type TraceStep struct {
	Node    string            `json:"node"`
	Token   string            `json:"token,omitempty"`
	Kind    string            `json:"kind"`
	Outcome string            `json:"outcome,omitempty"`
	Path    string            `json:"path,omitempty"`
	Message string            `json:"message,omitempty"`
	Status  string            `json:"status,omitempty"`
	Effects []json.RawMessage `json:"effects,omitempty"`
	Output  json.RawMessage   `json:"output,omitempty"`
}

// DryRunResponse is the trace of a dry run and the number of calls it made to providers (a decision
// taken from the cache is a step with status cached, not a call).
type DryRunResponse struct {
	Trace     []TraceStep `json:"trace"`
	LiveCalls int         `json:"live_calls"`
}

// TestNodeRequest is automations.test_node.
type TestNodeRequest struct {
	// ID is the saved graph whose memory (state) the node reads; empty: a graph that is not saved.
	ID      string                     `json:"id,omitempty"`
	Graph   json.RawMessage            `json:"graph"`
	NodeID  string                     `json:"node_id"`
	Subject *Subject                   `json:"subject,omitempty"`
	Context map[string]json.RawMessage `json:"context,omitempty"`
	// IdempotencyKey names the test the author confirmed: a retry with it gets the first answer and makes
	// no second call (F3).
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

// TestNodeError is why a tested node failed.
type TestNodeError struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// TestNodeResponse is TestNodeResult of #1331.
type TestNodeResponse struct {
	Outcome string          `json:"outcome"`
	Output  json.RawMessage `json:"output,omitempty"`
	Logs    []string        `json:"logs,omitempty"`
	// Request is the rendered params of the call the node made (its prompt, its classifier input), the
	// connection's secrets masked.
	Request    json.RawMessage `json:"request,omitempty"`
	DurationMS int64           `json:"duration_ms,omitempty"`
	Error      *TestNodeError  `json:"error,omitempty"`
}

// SearchSubjectsRequest is automations.search_subjects.
type SearchSubjectsRequest struct {
	Entity string `json:"entity"`
	Query  string `json:"query"`
	Limit  int    `json:"limit,omitempty"`
}

// SubjectOption is a subject an author may pick.
type SubjectOption struct {
	Subject Subject `json:"subject"`
	Label   string  `json:"label"`
	Note    string  `json:"note,omitempty"`
}

// RunsRequest is automations.runs.
type RunsRequest struct {
	AutomationID string     `json:"automation_id"`
	Version      int        `json:"version,omitempty"`
	State        []RunState `json:"state,omitempty"`
	// Subject narrows the runs to subjects whose key starts with it (case-insensitive) or whose name the
	// host finds by it (engine.SubjectSearcher, with the viewer's rights).
	Subject string `json:"subject,omitempty"`
	// Node narrows the runs to those that took a step on the node (a Test node's example).
	Node   string `json:"node,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// StepError is why a step or a run failed.
type StepError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Path      string `json:"path,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

// RunSummary is a run in a list (RunSummary of #1347).
type RunSummary struct {
	RunID        string    `json:"run_id"`
	AutomationID string    `json:"automation_id"`
	Version      int       `json:"version"`
	State        RunState  `json:"state"`
	Status       RunStatus `json:"status"`
	Reason       string    `json:"reason,omitempty"`
	TriggerKind  string    `json:"trigger_kind"`
	TriggerID    string    `json:"trigger_id"`
	Subject      Subject   `json:"subject"`
	CurrentNodes []string  `json:"current_nodes"`
	// SubjectURL is the page of the run's subject (automations.run only; "" without a link).
	SubjectURL string     `json:"subject_url,omitempty"`
	Error      *StepError `json:"error"`
	CreatedAt  string     `json:"created_at"`
	UpdatedAt  string     `json:"updated_at"`
}

// RunsResponse is a page of runs.
type RunsResponse struct {
	Items      []RunSummary `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

// RunRequest names a run. Nodes adds the latest step of each named node (≤ 50) to the run's latest
// steps, wherever it is in the run (a node test's example).
type RunRequest struct {
	RunID string   `json:"run_id"`
	Nodes []string `json:"nodes,omitempty"`
}

// TokenView is a token of a run.
type TokenView struct {
	ID           string  `json:"id"`
	Parent       *string `json:"parent"`
	NodeID       string  `json:"node_id"`
	Status       string  `json:"status"`
	Branch       string  `json:"branch,omitempty"`
	ForeachIndex *int    `json:"foreach_index"`
}

// StepView is a step of a run; Hidden steps carry no input or output.
type StepView struct {
	TokenID   string          `json:"token_id"`
	Seq       int             `json:"seq"`
	NodeID    string          `json:"node_id"`
	Attempt   int             `json:"attempt"`
	Input     json.RawMessage `json:"input,omitempty"`
	Output    json.RawMessage `json:"output,omitempty"`
	Outcome   string          `json:"outcome,omitempty"`
	Error     *StepError      `json:"error"`
	StartedAt string          `json:"started_at"`
	EndedAt   *string         `json:"ended_at"`
	Warnings  []string        `json:"warnings,omitempty"`
	// Logs are what the node logged, masked by the engine.
	Logs   []string `json:"logs,omitempty"`
	Hidden bool     `json:"hidden,omitempty"`
}

// WaitView is a wait of a run.
type WaitView struct {
	TokenID string `json:"token_id"`
	// NodeID is the node the wait belongs to.
	NodeID    string  `json:"node_id"`
	WaitID    string  `json:"wait_id"`
	Kind      string  `json:"kind"`
	EventKind string  `json:"event_kind,omitempty"`
	TimeoutAt *string `json:"timeout_at"`
	Status    string  `json:"status"`
}

// RunData is a run with its tokens, steps and waits (RunData of #1347).
type RunData struct {
	Run RunSummary `json:"run"`
	// Event is the event that started the run, projected for the viewer.
	Event  json.RawMessage `json:"event,omitempty"`
	Tokens []TokenView     `json:"tokens"`
	Steps  []StepView      `json:"steps"`
	Waits  []WaitView      `json:"waits"`
}

// RunCancelResponse is ok, or run_finished.
type RunCancelResponse struct {
	OK    bool      `json:"ok"`
	Error ErrorCode `json:"error,omitempty"`
}

// RunResolveRequest is automations.run_resolve.
type RunResolveRequest struct {
	RunID   string          `json:"run_id"`
	WaitID  string          `json:"wait_id"`
	Outcome string          `json:"outcome"`
	Output  json.RawMessage `json:"output,omitempty"`
}

// RunRetryRequest is automations.run_retry.
type RunRetryRequest struct {
	RunID  string `json:"run_id"`
	WaitID string `json:"wait_id"`
}

// RunRestartRequest is automations.run_restart.
type RunRestartRequest struct {
	RunID   string `json:"run_id"`
	Version int    `json:"version"`
}

// RunRef is a started run.
type RunRef struct {
	RunID string `json:"run_id"`
}

// SearchOptionsRequest is automations.search_options: the choices of a param field with x-options-source (its
// source) for the step's connection.
type SearchOptionsRequest struct {
	Source     string `json:"source"`
	Query      string `json:"query"`
	Connection string `json:"connection"`
}

// SearchOptionsResponse are the choices; none for a connection that offers none (a platform credential).
type SearchOptionsResponse struct {
	Options []OptionView `json:"options"`
}

// OptionView is a choice; Group is a key the editor names (private, group).
type OptionView struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Group string `json:"group,omitempty"`
}

// MCPToolsRequest is automations.mcp_tools: the tools of an MCP connection.
type MCPToolsRequest struct {
	Connection string `json:"connection"`
}

// MCPTool is a tool of an MCP server.
type MCPTool struct {
	Name         string          `json:"name"`
	Title        string          `json:"title,omitempty"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"input_schema"`
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
	ReadOnly     bool            `json:"read_only,omitempty"`
}

// MCPToolsResponse is the tools, or error "unavailable" when the server could not be asked.
type MCPToolsResponse struct {
	Tools []MCPTool `json:"tools"`
	Error string    `json:"error,omitempty"`
}

// StateListRequest is automations.state_list: the keys of a graph's memory between runs.
type StateListRequest struct {
	ID string `json:"id"`
	// Search is a substring of the key.
	Search string `json:"search,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// StateEntry is one key of the memory.
type StateEntry struct {
	Key          string          `json:"key"`
	Value        json.RawMessage `json:"value"`
	ExpiresAt    *string         `json:"expires_at"`
	UpdatedAt    string          `json:"updated_at"`
	UpdatedByRun *string         `json:"updated_by_run"`
}

// StateListResponse is a page of keys in key order; Total counts every key the graph holds.
type StateListResponse struct {
	Items      []StateEntry `json:"items"`
	NextCursor *string      `json:"next_cursor"`
	Total      int          `json:"total"`
}

// StateSetRequest is automations.state_set: write a key. TTL is a duration (20m, 2h, 7d) or empty.
type StateSetRequest struct {
	ID    string          `json:"id"`
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
	TTL   string          `json:"ttl,omitempty"`
}

// StateSetResponse is the key as written.
type StateSetResponse struct {
	Entry StateEntry `json:"entry"`
}

// StateKeyRequest is automations.state_delete.
type StateKeyRequest struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

// ViewNotifications is the section «Notifications» (/automations/notifications, #1351).
const ViewNotifications View = "notifications"

// NotificationsRequest is automations.notifications: the catalog of the section «Notifications».
type NotificationsRequest struct{}

// NotificationsResponse is the catalog of events with a notification, the notification graphs (for
// «Configure»), the graphs that cannot start, the channels and what the caller may do.
type NotificationsResponse struct {
	Events    []NotificationEvent     `json:"events"`
	Graphs    []NotificationGraph     `json:"graphs"`
	Attention []NotificationAttention `json:"attention"`
	Channels  []ChannelOption         `json:"channels"`
	Can       NotificationsCan        `json:"can"`
	// ChannelsPath is the page of the channels and the delivery queue ("" when none).
	ChannelsPath string `json:"channels_path"`
}

// NotificationsCan is what the caller may do in the section.
type NotificationsCan struct {
	// Manage: add an event to a graph, create a graph (NotificationRules.Manage or Automations.Author).
	Manage bool `json:"manage"`
	// Enable: enable a notification graph, take its ownership.
	Enable bool `json:"enable"`
	// Test: send the test notice of an event (NotificationRules.Manage).
	Test bool `json:"test"`
}

// NotificationEvent is an event of the catalog.
type NotificationEvent struct {
	Key         string `json:"key"`
	Module      string `json:"module"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Native: graphs deliver it; false: its rule does (Legacy, read-only).
	Native        bool                   `json:"native"`
	Graphs        []NotificationGraphRef `json:"graphs"`
	Legacy        *NotificationLegacy    `json:"legacy,omitempty"`
	RecipientKeys []RecipientKeyOption   `json:"recipient_keys"`
}

// NotificationGraphRef is a graph with the event as a trigger.
type NotificationGraphRef struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Delivers: a delivery node is reachable from the event's trigger.
	Delivers bool `json:"delivers"`
}

// NotificationLegacy is the rule of an event without a native event («Prior setup»).
type NotificationLegacy struct {
	Enabled       bool     `json:"enabled"`
	Users         []string `json:"users"`
	Groups        []string `json:"groups"`
	Roles         []string `json:"roles"`
	RecipientKeys []string `json:"recipient_keys"`
	Channels      []string `json:"channels"`
	// Params are the same recipients and channels as a delivery node takes them.
	Params DeliverParams `json:"params"`
}

// RecipientKeyOption is a recipient an event declares.
type RecipientKeyOption struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// NotificationGraph is a notification graph and its delivery nodes.
type NotificationGraph struct {
	ID      string                    `json:"id"`
	Name    string                    `json:"name"`
	Enabled bool                      `json:"enabled"`
	Version int                       `json:"version"`
	Nodes   []NotificationDeliverNode `json:"nodes"`
}

// NotificationDeliverNode is a notifications.deliver_rule node and the trigger events that reach it.
type NotificationDeliverNode struct {
	ID            string   `json:"id"`
	Events        []string `json:"events"`
	RecipientKeys []string `json:"recipient_keys"`
}

// NotificationAttention is a notification graph that cannot start: reason no_owner or owner_lost_access.
type NotificationAttention struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Owner  string `json:"owner,omitempty"`
}

// ChannelOption is a notification channel the tenant can use.
type ChannelOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// NotificationsAddRequest is automations.notifications_add: the event becomes a trigger of the graph with
// an edge to the delivery node, as a version over ExpectedVersion.
type NotificationsAddRequest struct {
	EventKey        string `json:"event_key"`
	AutomationID    string `json:"automation_id"`
	DeliverNodeID   string `json:"deliver_node_id"`
	ExpectedVersion int    `json:"expected_version"`
}

// DeliverParams are the params of a delivery node.
type DeliverParams struct {
	Users         []int64  `json:"users"`
	Groups        []string `json:"groups"`
	Roles         []int64  `json:"roles"`
	RecipientKeys []string `json:"recipient_keys"`
	Channels      []string `json:"channels"`
	// Level is info, success, warning or error; "" is the event's default.
	Level string `json:"level"`
}

// NotificationsCreateRequest is automations.notifications_create: a graph trigger(events) →
// notifications.deliver_rule → end.
type NotificationsCreateRequest struct {
	Name      string        `json:"name"`
	EventKeys []string      `json:"event_keys"`
	Params    DeliverParams `json:"params"`
}

// NotificationsSaveResult is the result of add and create: OK with the graph's id, a conflict (VERSION_CONFLICT:
// who saved another version and when), or the problems of the graph.
type NotificationsSaveResult struct {
	OK       bool         `json:"ok"`
	ID       string       `json:"id,omitempty"`
	Conflict *Conflict    `json:"conflict,omitempty"`
	Errors   []GraphError `json:"errors,omitempty"`
	// EnableFailed: the graph was created and could not be enabled.
	EnableFailed bool `json:"enable_failed,omitempty"`
}

// NotificationsTestRequest is automations.notifications_test.
type NotificationsTestRequest struct {
	EventKey string `json:"event_key"`
}

// NotificationsTestResponse is what the test send queued.
type NotificationsTestResponse struct {
	Recipients int `json:"recipients"`
	// ToSelf: nothing delivers the event yet: the test went to the caller.
	ToSelf bool `json:"to_self"`
	// SkippedKeys are the event's recipients a test cannot resolve without a real event.
	SkippedKeys []string `json:"skipped_keys"`
}

// RecipientsRequest is automations.recipients: users (a page by Query, or by IDs), groups or roles.
type RecipientsRequest struct {
	Kind   string   `json:"kind"`
	Query  string   `json:"query"`
	Offset int      `json:"offset"`
	IDs    []string `json:"ids"`
}

// RecipientsResponse are recipient options.
type RecipientsResponse struct {
	Items   []RecipientOption `json:"items"`
	HasMore bool              `json:"has_more"`
}

// RecipientOption is a person, group or role a delivery node names.
type RecipientOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
}
