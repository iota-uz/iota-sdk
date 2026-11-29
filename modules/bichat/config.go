// Package bichat implements domain and application configuration for BiChat module services.
package bichat

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	bichatagents "github.com/iota-uz/iota-sdk/modules/bichat/agents"
	"github.com/iota-uz/iota-sdk/modules/bichat/services"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/analytics"
	"github.com/iota-uz/iota-sdk/pkg/bichat/agents"
	bichatcontext "github.com/iota-uz/iota-sdk/pkg/bichat/context"
	"github.com/iota-uz/iota-sdk/pkg/bichat/context/renderers"
	"github.com/iota-uz/iota-sdk/pkg/bichat/domain"
	"github.com/iota-uz/iota-sdk/pkg/bichat/hooks"
	"github.com/iota-uz/iota-sdk/pkg/bichat/kb"
	"github.com/iota-uz/iota-sdk/pkg/bichat/learning"
	"github.com/iota-uz/iota-sdk/pkg/bichat/observability"
	"github.com/iota-uz/iota-sdk/pkg/bichat/prompts"
	"github.com/iota-uz/iota-sdk/pkg/bichat/schema"
	bichatservices "github.com/iota-uz/iota-sdk/pkg/bichat/services"
	bichatskills "github.com/iota-uz/iota-sdk/pkg/bichat/skills"
	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
)

// Type aliases for convenience
type (
	Agent         = agents.ExtendedAgent
	Model         = agents.Model
	ModelRegistry = *agents.ModelRegistry // Pointer type to avoid copying mutex
	Checkpointer  = agents.Checkpointer
)

type FeatureProfile string

const (
	FeatureProfileMinimal FeatureProfile = "minimal"
	FeatureProfileDataOps FeatureProfile = "data_ops"
	FeatureProfileFull    FeatureProfile = "full"
)

type Capabilities struct {
	Vision          bool
	WebSearch       bool
	CodeInterpreter bool
	MultiAgent      bool
}

func CapabilitiesForProfile(profile FeatureProfile) (Capabilities, bool) {
	switch profile {
	case FeatureProfileMinimal:
		return Capabilities{}, true
	case FeatureProfileDataOps:
		return Capabilities{
			CodeInterpreter: true,
		}, true
	case FeatureProfileFull:
		return Capabilities{
			Vision:          true,
			WebSearch:       true,
			CodeInterpreter: true,
			MultiAgent:      true,
		}, true
	default:
		return Capabilities{}, false
	}
}

type AttachmentStorageMode string

const (
	AttachmentStorageModeLocal AttachmentStorageMode = "local"
	AttachmentStorageModeNoOp  AttachmentStorageMode = "noop"
)

const (
	defaultSkillsCatalogLimit = 50
	defaultSkillsMaxChars     = 8000
)

// TitleQueueConfig holds Redis-backed async title generation queue settings.
// A nil *TitleQueueConfig means title queueing is disabled (titles are generated synchronously).
type TitleQueueConfig struct {
	RedisURL       string
	Stream         string
	Group          string
	Consumer       string
	PollInterval   time.Duration
	ReadBlock      time.Duration
	BatchSize      int
	MaxRetries     int
	RetryBaseDelay time.Duration
	RetryMaxDelay  time.Duration
	PendingIdle    time.Duration
	ReconcileEvery time.Duration
	ReconcileBatch int
	DedupeTTL      time.Duration
	JobTimeout     time.Duration
}

// DefaultTitleQueueConfig returns a TitleQueueConfig with sensible defaults for the given Redis URL.
func DefaultTitleQueueConfig(redisURL string) *TitleQueueConfig {
	return &TitleQueueConfig{
		RedisURL:       strings.TrimSpace(redisURL),
		Stream:         "bichat:title:jobs",
		Group:          "bichat-title-workers",
		Consumer:       defaultTitleQueueConsumer(),
		PollInterval:   300 * time.Millisecond,
		ReadBlock:      2 * time.Second,
		BatchSize:      16,
		MaxRetries:     3,
		RetryBaseDelay: 5 * time.Second,
		RetryMaxDelay:  2 * time.Minute,
		PendingIdle:    30 * time.Second,
		ReconcileEvery: 1 * time.Minute,
		ReconcileBatch: 200,
		DedupeTTL:      30 * time.Minute,
		JobTimeout:     20 * time.Second,
	}
}

// Validate checks that all TitleQueueConfig fields are valid.
func (tq *TitleQueueConfig) Validate() error {
	if strings.TrimSpace(tq.RedisURL) == "" {
		return errors.New("TitleQueueConfig.RedisURL is required")
	}
	if strings.TrimSpace(tq.Stream) == "" {
		return errors.New("TitleQueueConfig.Stream is required")
	}
	if strings.TrimSpace(tq.Group) == "" {
		return errors.New("TitleQueueConfig.Group is required")
	}
	if tq.BatchSize <= 0 {
		return errors.New("TitleQueueConfig.BatchSize must be > 0")
	}
	if tq.PollInterval <= 0 {
		return errors.New("TitleQueueConfig.PollInterval must be > 0")
	}
	if tq.ReadBlock <= 0 {
		return errors.New("TitleQueueConfig.ReadBlock must be > 0")
	}
	if tq.MaxRetries <= 0 {
		return errors.New("TitleQueueConfig.MaxRetries must be > 0")
	}
	if tq.RetryBaseDelay <= 0 {
		return errors.New("TitleQueueConfig.RetryBaseDelay must be > 0")
	}
	if tq.RetryMaxDelay <= 0 {
		return errors.New("TitleQueueConfig.RetryMaxDelay must be > 0")
	}
	if tq.ReconcileBatch <= 0 {
		return errors.New("TitleQueueConfig.ReconcileBatch must be > 0")
	}
	if tq.ReconcileEvery <= 0 {
		return errors.New("TitleQueueConfig.ReconcileEvery must be > 0")
	}
	if tq.DedupeTTL <= 0 {
		return errors.New("TitleQueueConfig.DedupeTTL must be > 0")
	}
	if tq.JobTimeout <= 0 {
		return errors.New("TitleQueueConfig.JobTimeout must be > 0")
	}
	return nil
}

// ModuleConfig holds configuration for the bichat module.
// It uses functional options pattern for optional dependencies.
type ModuleConfig struct {
	// Required: Core dependencies
	TenantID func(ctx context.Context) uuid.UUID
	UserID   func(ctx context.Context) int64
	ChatRepo domain.ChatRepository

	// Required: LLM Model
	Model Model

	// Optional: LLM Model Registry (for multi-model support)
	ModelRegistry ModelRegistry

	// Required: Context management
	ContextPolicy bichatcontext.ContextPolicy

	// Optional: Parent agent (if nil, BuildParentAgent can construct default from QueryExecutor)
	ParentAgent Agent
	SubAgents   []Agent
	// Optional: markdown definitions source for built-in sub-agents.
	SubAgentDefinitionsFS       fs.FS
	SubAgentDefinitionsBasePath string

	// Optional: Project-scoped prompt extension appended to parent agent system prompt.
	ProjectPromptExtension         string
	ProjectPromptExtensionProvider prompts.ProjectPromptExtensionProvider
	SkillsDir                      string
	SkillsCatalogLimit             int
	SkillsMaxChars                 int

	// Optional: Agent Registry for multi-agent orchestration
	AgentRegistry *agents.AgentRegistry

	// Optional: application tools added to every agent turn, e.g. the shared
	// MCP registry adapted by pkg/mcp/chattools.
	RuntimeTools []agents.Tool

	// Optional services (can be nil)
	QueryExecutor          bichatsql.QueryExecutor
	KBSearcher             kb.KBSearcher
	TenantService          *coreservices.TenantService
	SchemaMetadataProvider schema.MetadataProvider
	LearningStore          learning.LearningStore       // Optional: Dynamic learnings system
	ValidatedQueryStore    learning.ValidatedQueryStore // Optional: Validated query library

	// BiChat query executor pool (restricted permissions)
	// This pool should be configured with bichat_agent_role for SQL security
	QueryExecutorPool *pgxpool.Pool

	// Optional: Token Estimator for cost tracking and budget management
	// If not provided, a no-op estimator will be used
	TokenEstimator agents.TokenEstimator
	// Optional: additional executor options applied to each parent agent run.
	ExecutorOptions []agents.ExecutorOption

	// Optional: Observability
	Logger                 *logrus.Logger
	EventBus               hooks.EventBus
	ObservabilityProviders []observability.Provider

	// Optional: Checkpointer for HITL (defaults to in-memory)
	Checkpointer Checkpointer

	// Capabilities controls frontend and orchestration behavior in a single place.
	Capabilities Capabilities
	Profile      FeatureProfile
	// CodeInterpreterMemoryLimit configures OpenAI code_interpreter container memory.
	// Allowed values: "1g", "4g", "16g", "64g".
	CodeInterpreterMemoryLimit string

	// Renderer for context block formatting (required, defaults to AnthropicRenderer)
	Renderer bichatcontext.Renderer

	// Attachment storage configuration
	AttachmentStorageBasePath string // e.g., "/var/lib/bichat/attachments"
	AttachmentStorageBaseURL  string // e.g., "https://example.com/bichat/attachments"
	AttachmentStorageMode     AttachmentStorageMode

	// Optional: Redis-backed title generation queue.
	// nil means title queueing is disabled (titles generated synchronously).
	// Use WithTitleQueueRedis(url) or set directly.
	TitleQueue *TitleQueueConfig

	// Optional: ViewManager manages analytics view definitions and syncs them to DB.
	// When configured, views are synced on startup and used for permission-based access control.
	ViewManager *analytics.ViewManager

	// Optional: Permission overrides for StreamController.
	// When not set, the module uses BiChat defaults.
	StreamRequireAccessPermission permission.Permission
	StreamReadAllPermission       permission.Permission
	// Optional: decides whether a stream request may enable debug mode.
	// Nil keeps debug mode off for every request.
	StreamDebugModeAuthorizer func(ctx context.Context) bool

	// Optional: Stale-run reaper tuning. Zero values fall back to the
	// defaults in run_reaper.go (15s interval, 60s stale threshold, 30s lock TTL).
	ReaperInterval       time.Duration
	ReaperStaleThreshold time.Duration
	ReaperLockTTL        time.Duration

	// Applet dev-mode settings. Populated from bichatconfig.AppletConfig during Build.
	// IsDev true enables Vite proxy mode; defaults come from bichatconfig.SetDefaults.
	IsDev         bool
	AppletViteURL string
	AppletEntry   string
	AppletClient  string
	// OpenAIAPIKeyConfigured reports whether the OpenAI API key was set at construction
	// time. Used by the React applet context to indicate LLM availability without
	// re-reading env vars at request time.
	OpenAIAPIKeyConfigured bool
	// LangfuseBaseURL is the Langfuse host URL for building trace links in debug
	// traces. Set via WithLangfuseBaseURL when Langfuse is configured.
	LangfuseBaseURL string

	// Internal: Build-time state (resolved once during BuildServices).
	resolvedProjectPromptExtension string
	projectPromptExtensionResolved bool
	capabilitiesConfigured         bool
	subAgentsInitialized           bool
	skillsCatalog                  *bichatskills.Catalog
}

// ServiceContainer holds built services created by ModuleConfig.BuildServices().
// Use accessor methods to retrieve individual services.
type ServiceContainer struct {
	sessionCommands      bichatservices.SessionCommands
	sessionQueries       bichatservices.SessionQueries
	turnCommands         bichatservices.TurnCommands
	continuationCommands bichatservices.ContinuationCommands
	turnQueries          bichatservices.TurnQueries
	streamCommands       bichatservices.StreamCommands
	hitlCommands         bichatservices.HITLCommands
	agentService         bichatservices.AgentService
	attachmentService    bichatservices.AttachmentService
	artifactService      bichatservices.ArtifactService
	observability        *services.StreamObservability
	titleService         services.TitleService
	titleJobQueue        *services.RedisTitleJobQueue
	titleQueueConfig     *TitleQueueConfig
	logger               *logrus.Logger
	// sharedRedis is the single owner of the *redis.Client shared across
	// all Redis-backed components (event log, active-run index, job queue).
	// Background workers hold a lease while they run so shutdown never closes
	// the client under an in-flight job's terminal bookkeeping.
	sharedRedis *composition.OwnedResource
	// Reaper tunables forwarded from ModuleConfig. Zero means use defaults.
	reaperInterval       time.Duration
	reaperStaleThreshold time.Duration
	reaperLockTTL        time.Duration
	// Run-workers wiring. runJobQueue/runSessionQueue/runExecutor are nil
	// when Redis is unconfigured — enqueue mode and the run worker are
	// automatically inactive in that case and sends execute inline.
	runJobQueue     *services.RedisRunJobQueue
	runSessionQueue *services.RedisRunSessionQueue
	runExecutor     services.RunExecutor
	activeRunIndex  services.ActiveRunIndex
	failStalledRun  func(ctx context.Context, job services.RunJobPayload, cause error)
}

// SessionCommands returns session mutating actions.
func (sc *ServiceContainer) SessionCommands() bichatservices.SessionCommands {
	return sc.sessionCommands
}

// SessionQueries returns session/access query actions.
func (sc *ServiceContainer) SessionQueries() bichatservices.SessionQueries { return sc.sessionQueries }

// TurnCommands returns non-streaming turn command actions.
func (sc *ServiceContainer) TurnCommands() bichatservices.TurnCommands { return sc.turnCommands }

// ContinuationCommands returns trusted internal continuation actions.
func (sc *ServiceContainer) ContinuationCommands() bichatservices.ContinuationCommands {
	return sc.continuationCommands
}

// TurnQueries returns turn query actions.
func (sc *ServiceContainer) TurnQueries() bichatservices.TurnQueries { return sc.turnQueries }

// StreamCommands returns streaming turn actions.
func (sc *ServiceContainer) StreamCommands() bichatservices.StreamCommands { return sc.streamCommands }

// HITLCommands returns HITL command actions.
func (sc *ServiceContainer) HITLCommands() bichatservices.HITLCommands { return sc.hitlCommands }

// AgentService returns the AgentService.
func (sc *ServiceContainer) AgentService() bichatservices.AgentService { return sc.agentService }

// AttachmentService returns the AttachmentService.
func (sc *ServiceContainer) AttachmentService() bichatservices.AttachmentService {
	return sc.attachmentService
}

// ArtifactService returns the ArtifactService.
func (sc *ServiceContainer) ArtifactService() bichatservices.ArtifactService {
	return sc.artifactService
}

// StreamObservability returns read-only counters for active BiChat stream state.
func (sc *ServiceContainer) StreamObservability() *services.StreamObservability {
	return sc.observability
}

// NewTitleJobWorker builds a Redis-backed title generation worker when queueing is enabled.
// Returns ErrTitleJobWorkerDisabled when queueing is not configured.
func (sc *ServiceContainer) NewTitleJobWorker(pool *pgxpool.Pool) (*services.TitleJobWorker, error) {
	if sc.titleJobQueue == nil || sc.titleService == nil {
		return nil, ErrTitleJobWorkerDisabled
	}
	if pool == nil {
		return nil, errors.New("database pool is required for title job worker")
	}

	tq := sc.titleQueueConfig
	return services.NewTitleJobWorker(services.TitleJobWorkerConfig{
		Queue:          sc.titleJobQueue,
		TitleService:   sc.titleService,
		Pool:           pool,
		Logger:         sc.logger,
		Group:          tq.Group,
		Consumer:       tq.Consumer,
		BatchSize:      tq.BatchSize,
		PollInterval:   tq.PollInterval,
		ReadBlock:      tq.ReadBlock,
		MaxRetries:     tq.MaxRetries,
		RetryBaseDelay: tq.RetryBaseDelay,
		RetryMaxDelay:  tq.RetryMaxDelay,
		PendingIdle:    tq.PendingIdle,
		ReconcileEvery: tq.ReconcileEvery,
		ReconcileBatch: tq.ReconcileBatch,
		JobTimeout:     tq.JobTimeout,
	})
}

// CloseTitleQueue releases queue resources when Redis queueing is configured.
func (sc *ServiceContainer) CloseTitleQueue() error {
	if sc.titleJobQueue == nil {
		return nil
	}
	err := sc.titleJobQueue.Close()
	sc.titleJobQueue = nil
	return err
}

// AcquireSharedRedis leases the shared *redis.Client for a background
// worker. Call the returned release once the worker (including any in-flight
// job) has exited. Fails with composition.ErrResourceClosing after shutdown
// has begun.
func (sc *ServiceContainer) AcquireSharedRedis() (func(), error) {
	return sc.sharedRedis.Acquire()
}

// ShutdownSharedRedis releases the shared *redis.Client that backs the event
// log, active-run index, and run job queue once every lease is released. When
// ctx ends first it returns composition.ErrResourceInUse and the last release
// closes the client. No-op when Redis was not configured.
func (sc *ServiceContainer) ShutdownSharedRedis(ctx context.Context) error {
	return sc.sharedRedis.Close(ctx)
}

// CloseSharedRedis closes the shared *redis.Client now when no worker holds
// it; otherwise it returns composition.ErrResourceInUse and the last lease
// release closes it. Prefer ShutdownSharedRedis with the shutdown deadline.
func (sc *ServiceContainer) CloseSharedRedis() error {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return sc.ShutdownSharedRedis(ctx)
}

// NewRunReaper builds the stale-run reaper when Redis is configured.
// Returns (nil, nil) when REDIS_URL is unset so the caller can skip
// the reaper without branching on a sentinel. Reaper interval / stale
// threshold / lock TTL are forwarded from the ModuleConfig tunables;
// zero values fall back to the per-constant defaults in run_reaper.go.
// When the Redis run components are configured the reaper also promotes
// the next queued session-FIFO job after reaping a stale run, so the
// FIFO cannot deadlock behind a run whose worker died.
func (sc *ServiceContainer) NewRunReaper() (*services.RunReaper, error) {
	if sc.runSessionQueue != nil && sc.runJobQueue != nil {
		return services.NewConfiguredRunReaperWithHook(
			sc.logger,
			sc.reaperInterval,
			sc.reaperStaleThreshold,
			sc.reaperLockTTL,
			func(ctx context.Context, tenantID, sessionID uuid.UUID) {
				if _, err := services.PromoteNextQueuedRun(ctx, sc.runSessionQueue, sc.runJobQueue, sc.activeRunIndex, tenantID, sessionID); err != nil && sc.logger != nil {
					sc.logger.WithError(err).
						WithField("tenant_id", tenantID.String()).
						WithField("session_id", sessionID.String()).
						Warn("bichat: failed to promote queued run after reaping stale run")
				}
			},
		)
	}
	return services.NewConfiguredRunReaperWithTunables(
		sc.logger,
		sc.reaperInterval,
		sc.reaperStaleThreshold,
		sc.reaperLockTTL,
	)
}

// NewRunJobWorker builds the Redis-backed generation run worker.
// Returns ErrRunJobWorkerDisabled when Redis is unconfigured — enqueue
// mode is inactive in that case and sends execute inline.
func (sc *ServiceContainer) NewRunJobWorker(pool *pgxpool.Pool) (*services.RunJobWorker, error) {
	if sc.runJobQueue == nil || sc.runExecutor == nil {
		return nil, ErrRunJobWorkerDisabled
	}
	return services.NewRunJobWorker(services.RunJobWorkerConfig{
		Queue:                sc.runJobQueue,
		Executor:             sc.runExecutor,
		SessionQueue:         sc.runSessionQueue,
		ActiveRunIndex:       sc.activeRunIndex,
		OnJobTerminalFailure: sc.failStalledRun,
		Pool:                 pool,
		Users:                corepersistence.NewUserRepository(corepersistence.NewUploadRepository()),
		Logger:               sc.logger,
	})
}

// ConfigOption is a functional option for ModuleConfig
type ConfigOption func(*ModuleConfig)

var (
	ErrTitleJobWorkerDisabled = errors.New("title job worker is disabled")
	ErrRunJobWorkerDisabled   = errors.New("run job worker is disabled")
)

// NewModuleConfig creates a new module configuration.
// Use ConfigOption functions to set optional dependencies.
func NewModuleConfig(
	tenantID func(ctx context.Context) uuid.UUID,
	userID func(ctx context.Context) int64,
	chatRepo domain.ChatRepository,
	model Model,
	policy bichatcontext.ContextPolicy,
	parentAgent Agent,
	opts ...ConfigOption,
) *ModuleConfig {
	cfg := &ModuleConfig{
		TenantID:                    tenantID,
		UserID:                      userID,
		ChatRepo:                    chatRepo,
		Model:                       model,
		ContextPolicy:               policy,
		ParentAgent:                 parentAgent,
		SubAgents:                   []Agent{},
		SubAgentDefinitionsFS:       bichatagents.DefaultSubAgentDefinitionsFS(),
		SubAgentDefinitionsBasePath: bichatagents.DefaultSubAgentDefinitionsBasePath,
		Logger:                      logrus.New(),
		Profile:                     FeatureProfileMinimal,
		AttachmentStorageMode:       AttachmentStorageModeLocal,
		SkillsCatalogLimit:          defaultSkillsCatalogLimit,
		SkillsMaxChars:              defaultSkillsMaxChars,
	}

	// Apply options
	for _, opt := range opts {
		opt(cfg)
	}

	// Set defaults
	if cfg.EventBus == nil {
		cfg.EventBus = hooks.NewEventBus()
	}

	if cfg.Checkpointer == nil {
		cfg.Checkpointer = agents.NewInMemoryCheckpointer()
	}

	// Default to proper token estimator (not NoOp)
	if cfg.TokenEstimator == nil {
		cfg.TokenEstimator = agents.NewTiktokenEstimator("cl100k_base")
	} else if _, isNoOp := cfg.TokenEstimator.(*agents.NoOpTokenEstimator); isNoOp {
		cfg.Logger.Warn("NoOpTokenEstimator configured - context window management disabled")
	}

	// Default to AnthropicRenderer
	if cfg.Renderer == nil {
		cfg.Renderer = renderers.NewAnthropicRenderer()
	}

	// Wire summarizer to context policy if compaction is enabled
	if cfg.ContextPolicy.Compaction != nil && cfg.ContextPolicy.Compaction.SummarizeHistory {
		if cfg.ContextPolicy.Summarizer == nil {
			// Create LLM-based summarizer using the configured model and estimator
			cfg.ContextPolicy.Summarizer = bichatcontext.NewLLMHistorySummarizer(
				cfg.Model,
				cfg.TokenEstimator,
			)
		}
	}

	capabilitiesFromProfile, ok := CapabilitiesForProfile(cfg.Profile)
	if !ok {
		cfg.Logger.WithField("profile", cfg.Profile).Warn("Unknown feature profile, defaulting to minimal")
		cfg.Profile = FeatureProfileMinimal
		capabilitiesFromProfile = Capabilities{}
	}
	if !cfg.capabilitiesConfigured {
		cfg.Capabilities = capabilitiesFromProfile
	}

	// Setup multi-agent system if enabled.
	if cfg.Capabilities.MultiAgent {
		if err := cfg.setupMultiAgentSystem(); err != nil {
			cfg.Logger.WithError(err).Warn("Failed to setup multi-agent system, continuing without delegation")
		}
	}

	return cfg
}

func defaultTitleQueueConsumer() string {
	host, err := os.Hostname()
	if err == nil {
		host = strings.TrimSpace(host)
		if host != "" {
			return host
		}
	}
	return fmt.Sprintf("consumer-%d", os.Getpid())
}

// Validate checks that all required configuration is present
func (c *ModuleConfig) Validate() error {
	if c.TenantID == nil {
		return errors.New("TenantID function is required")
	}
	if c.UserID == nil {
		return errors.New("UserID function is required")
	}
	if c.ChatRepo == nil {
		return errors.New("ChatRepository is required")
	}
	if c.Model == nil {
		return errors.New("Model is required")
	}
	if c.ParentAgent == nil && c.QueryExecutor == nil {
		return errors.New("ParentAgent is required when QueryExecutor is not configured")
	}
	if c.ContextPolicy.ContextWindow == 0 {
		return errors.New("ContextPolicy.ContextWindow must be set")
	}

	// Validate Renderer
	if c.Renderer == nil {
		return errors.New("renderer is required")
	}

	// Validate TokenEstimator
	if c.TokenEstimator == nil {
		return errors.New("TokenEstimator is required")
	}

	// Validate OverflowStrategy
	validStrategies := map[bichatcontext.OverflowStrategy]bool{
		bichatcontext.OverflowError:    true,
		bichatcontext.OverflowTruncate: true,
		bichatcontext.OverflowCompact:  true,
	}
	if !validStrategies[c.ContextPolicy.OverflowStrategy] {
		return fmt.Errorf("invalid OverflowStrategy: %s (must be error/truncate/compact)", c.ContextPolicy.OverflowStrategy)
	}

	// Validate OverflowCompact configuration
	if c.ContextPolicy.OverflowStrategy == bichatcontext.OverflowCompact {
		if c.ContextPolicy.Compaction == nil {
			return errors.New("OverflowStrategy=compact requires Compaction config")
		}

		// Warn if using NoOp estimator with compaction
		if _, isNoOp := c.TokenEstimator.(*agents.NoOpTokenEstimator); isNoOp {
			return errors.New("OverflowStrategy=compact requires accurate TokenEstimator (not NoOp)")
		}
	}

	switch c.AttachmentStorageMode {
	case AttachmentStorageModeLocal:
		if c.AttachmentStorageBasePath == "" {
			return errors.New("AttachmentStorageBasePath required for local attachment storage")
		}
		if c.AttachmentStorageBaseURL == "" {
			return errors.New("AttachmentStorageBaseURL required for local attachment storage")
		}
	case AttachmentStorageModeNoOp:
	default:
		return errors.New("AttachmentStorageMode must be one of: local, noop")
	}

	if c.TitleQueue != nil {
		if err := c.TitleQueue.Validate(); err != nil {
			return err
		}
	}

	if c.CodeInterpreterMemoryLimit != "" {
		switch c.CodeInterpreterMemoryLimit {
		case "1g", "4g", "16g", "64g":
		default:
			return errors.New("CodeInterpreterMemoryLimit must be one of: 1g, 4g, 16g, 64g")
		}
	}

	if strings.TrimSpace(c.SkillsDir) != "" {
		if c.SkillsCatalogLimit <= 0 {
			return errors.New("SkillsCatalogLimit must be > 0 when SkillsDir is set")
		}
		if c.SkillsMaxChars <= 0 {
			return errors.New("SkillsMaxChars must be > 0 when SkillsDir is set")
		}
	}

	return nil
}

func defaultKindPriorities() []bichatcontext.KindPriority {
	return []bichatcontext.KindPriority{
		{Kind: bichatcontext.KindPinned, MinTokens: 1000, MaxTokens: 5000, Truncatable: false},
		{Kind: bichatcontext.KindReference, MinTokens: 2000, MaxTokens: 10000, Truncatable: true},
		{Kind: bichatcontext.KindMemory, MinTokens: 1000, MaxTokens: 5000, Truncatable: true},
		{Kind: bichatcontext.KindState, MinTokens: 500, MaxTokens: 2000, Truncatable: false},
		{Kind: bichatcontext.KindToolOutput, MinTokens: 2000, MaxTokens: 20000, Truncatable: true},
		{Kind: bichatcontext.KindHistory, MinTokens: 5000, MaxTokens: 100000, Truncatable: true},
		{Kind: bichatcontext.KindTurn, MinTokens: 1000, MaxTokens: 10000, Truncatable: false},
	}
}

// DefaultContextPolicy returns a sensible default context policy for modern models (e.g. claude-sonnet-4-6, gpt-5.2).
// Uses OverflowTruncate strategy - history is truncated when token budget is exceeded.
// For intelligent summarization, use DefaultContextPolicyWithCompaction.
func DefaultContextPolicy() bichatcontext.ContextPolicy {
	return bichatcontext.ContextPolicy{
		ContextWindow:     200000, // SOTA context window
		CompletionReserve: 8000,   // Reserve for completion
		OverflowStrategy:  bichatcontext.OverflowTruncate,
		KindPriorities:    defaultKindPriorities(),
		Compaction: &bichatcontext.CompactionConfig{
			PruneToolOutputs:   true,
			MaxToolOutputAge:   0, // Keep all by default
			SummarizeHistory:   false,
			MaxHistoryMessages: 0, // Keep all by default
		},
		MaxSensitivity:   bichatcontext.SensitivityInternal,
		RedactRestricted: true,
	}
}

// DefaultContextPolicyWithCompaction returns a context policy with intelligent compaction enabled.
// Uses OverflowCompact strategy with LLM-based history summarization.
// Summarizer will be automatically wired during NewModuleConfig if TokenEstimator is provided.
//
// Example:
//
//	policy := bichat.DefaultContextPolicyWithCompaction()
//	cfg := bichat.NewModuleConfig(
//	    tenantID, userID, chatRepo, model, policy, parentAgent,
//	    bichat.WithTokenEstimator(agents.NewTiktokenEstimator("cl100k_base")),
//	)
func DefaultContextPolicyWithCompaction() bichatcontext.ContextPolicy {
	return bichatcontext.ContextPolicy{
		ContextWindow:     200000,                        // SOTA context window
		CompletionReserve: 8000,                          // Reserve for completion
		OverflowStrategy:  bichatcontext.OverflowCompact, // Intelligent compaction
		KindPriorities:    defaultKindPriorities(),
		Compaction: &bichatcontext.CompactionConfig{
			PruneToolOutputs:      true,
			MaxToolOutputAge:      3600, // 1 hour (remove old tool outputs)
			MaxToolOutputsPerKind: 10,   // Keep max 10 outputs per tool
			SummarizeHistory:      true, // Enable LLM-based summarization
			MaxHistoryMessages:    20,   // Summarize if >20 messages
		},
		MaxSensitivity:   bichatcontext.SensitivityInternal,
		RedactRestricted: true,
		// Summarizer will be set automatically by NewModuleConfig
	}
}

// String provides a human-readable representation of the configuration
func (c *ModuleConfig) String() string {
	return fmt.Sprintf("BIChatConfig{Model: %v, SubAgents: %d, EventBus: %v, QueryExecutor: %v, KBSearcher: %v}",
		c.Model != nil,
		len(c.SubAgents),
		c.EventBus != nil,
		c.QueryExecutor != nil,
		c.KBSearcher != nil,
	)
}
