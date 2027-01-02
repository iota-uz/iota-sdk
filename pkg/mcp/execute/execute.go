// Package execute runs model-authored Python against the shared tool registry
// on the SDK pykernel runtime. Every tools.<name>() call inside the script goes
// through the same Engine as a direct call, so policy is enforced per call and
// the script cannot reach anything the caller could not reach directly.
package execute

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/pykernel"
	"github.com/iota-uz/iota-sdk/pkg/pykernel/isolation"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	ToolName = "execute"

	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
	StatusTimedOut  = "timed_out"

	ErrorPython               = "python_error"
	ErrorJS                   = "js_error"
	ErrorUnsupportedInExecute = "unsupported_in_execute"
	ErrorCancelled            = "cancelled"
	ErrorTimeout              = "timeout"
	ErrorLimitExceeded        = "limit_exceeded"
	ErrorRuntimeLost          = "runtime_lost"

	busyRetryAfter = time.Second
	outputDir      = "out"
)

// Limits come from trusted configuration and are published in the tool
// schema; call arguments may only lower them.
type Limits struct {
	DefaultTimeout     time.Duration
	MaxTimeout         time.Duration
	DefaultOutputBytes int
	MaxOutputBytes     int
	MaxCodeBytes       int
	// MemoryBytes is enforced by the pykernel isolation limits and only
	// published here.
	MemoryBytes int64
}

type Config struct {
	Engine *mcp.Engine
	// Runtime is a pluggable script runtime (e.g. NewKafigRuntime). When set,
	// Execute delegates to Runtime instead of the legacy Python Manager.
	Runtime Runtime
	// UseDefaultKafig creates a default kafig JS/TS runtime inside NewRunner
	// when both Runtime and Manager are nil.
	UseDefaultKafig bool
	// Manager is the legacy local Python runtime. When both Runtime and Manager
	// are nil (and UseDefaultKafig is false), execute answers dependency_unavailable.
	Manager  pykernel.Manager
	WorkRoot string
	Limits   Limits
	// Artifacts receives files the script leaves in ./out; nil disables them.
	Artifacts        ArtifactStore
	MaxArtifacts     int
	MaxArtifactBytes int64
	// Workspace scopes warm sessions below the account; empty means "default".
	Workspace func(ctx context.Context) string
	Policy    mcp.Policy
	// InsecureAllowUnconfinedRuntime accepts a Manager that cannot prove a
	// complete, verified OS sandbox (development only). Without it NewRunner
	// requires Manager to report Isolation() with a nil Err.
	InsecureAllowUnconfinedRuntime bool
}

// isolationReporter is implemented by pykernel/manager.Manager.
type isolationReporter interface {
	Isolation() isolation.Report
}

type Input struct {
	Code           string `json:"code"`
	TimeoutMS      int64  `json:"timeout_ms,omitempty"`
	MaxOutputBytes int    `json:"max_output_bytes,omitempty"`
}

type Truncated struct {
	Emitted bool `json:"emitted"`
	Stdout  bool `json:"stdout"`
	Stderr  bool `json:"stderr"`
}

type Namespace struct {
	ID         string `json:"id"`
	Generation string `json:"generation"`
	Reset      bool   `json:"reset"`
	// FilesPreserved reports that files in the workdir from earlier runs are
	// intact, also when Reset says the variables are gone.
	FilesPreserved bool `json:"files_preserved"`
}

type RunError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Result struct {
	RunID        string            `json:"run_id"`
	Status       string            `json:"status"`
	Emitted      []json.RawMessage `json:"emitted"`
	Stdout       string            `json:"stdout"`
	Stderr       string            `json:"stderr"`
	Truncated    Truncated         `json:"truncated"`
	Artifacts    []Artifact        `json:"artifacts"`
	OperationIDs []string          `json:"operation_ids"`
	DurationMS   int64             `json:"duration_ms"`
	Namespace    Namespace         `json:"namespace"`
	Error        *RunError         `json:"error"`
}

type Runner struct {
	cfg Config

	mu          sync.Mutex
	generations map[string]generation
	gates       map[string]*gate
}

// gate serializes one session's workspace: from clearing ./out through
// artifact collection, only one request owns it.
type gate struct {
	mu   sync.Mutex
	refs int
}

// enter claims the session's workspace, or reports false when another
// request holds it.
func (r *Runner) enter(key string) (func(), bool) {
	r.mu.Lock()
	g := r.gates[key]
	if g == nil {
		g = &gate{}
		r.gates[key] = g
	}
	g.refs++
	r.mu.Unlock()
	if !g.mu.TryLock() {
		r.leave(key, g)
		return nil, false
	}
	return func() { g.mu.Unlock(); r.leave(key, g) }, true
}

func (r *Runner) leave(key string, g *gate) {
	r.mu.Lock()
	g.refs--
	if g.refs == 0 && r.gates[key] == g {
		delete(r.gates, key)
	}
	r.mu.Unlock()
}

type generation struct {
	kernel pykernel.Kernel
	id     string
}

func NewRunner(cfg Config) (*Runner, error) {
	const op serrors.Op = "execute.NewRunner"
	if cfg.Engine == nil {
		return nil, serrors.New(serrors.Invalid, "engine is required").WithOp(op)
	}
	if cfg.Runtime == nil && cfg.Manager != nil && cfg.WorkRoot == "" {
		return nil, serrors.New(serrors.Invalid, "work root is required with a runtime").WithOp(op)
	}
	if cfg.Runtime == nil && cfg.Manager != nil && !cfg.InsecureAllowUnconfinedRuntime {
		rep, ok := cfg.Manager.(isolationReporter)
		if !ok {
			return nil, serrors.New(serrors.Invalid, "the Python runtime does not report its sandbox").WithOp(op)
		}
		if err := rep.Isolation().Err(); err != nil {
			return nil, serrors.Wrap(op, err)
		}
	}
	l := cfg.Limits
	if l.DefaultTimeout <= 0 || l.MaxTimeout < l.DefaultTimeout || l.DefaultOutputBytes <= 0 ||
		l.MaxOutputBytes < l.DefaultOutputBytes || l.MaxCodeBytes <= 0 {
		return nil, serrors.New(serrors.Invalid, "runtime limits need positive defaults not above their maxima").WithOp(op)
	}
	if cfg.Runtime == nil && cfg.Manager == nil && cfg.UseDefaultKafig {
		rt, err := NewKafigRuntime()
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		cfg.Runtime = rt
	}
	return &Runner{cfg: cfg, generations: make(map[string]generation), gates: make(map[string]*gate)}, nil
}

// NewKafigRunner builds a Runner backed by the in-process kafig JS/TS runtime.
// If cfg.Runtime is nil, NewKafigRuntime(opts...) is created automatically.
func NewKafigRunner(cfg Config, opts ...KafigOption) (*Runner, error) {
	const op serrors.Op = "execute.NewKafigRunner"
	if cfg.Runtime == nil {
		rt, err := NewKafigRuntime(opts...)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		cfg.Runtime = rt
	}
	return NewRunner(cfg)
}

// Close releases resources held by a pluggable Runtime, if configured.
func (r *Runner) Close(ctx context.Context) error {
	if r.cfg.Runtime != nil {
		return r.cfg.Runtime.Close(ctx)
	}
	return nil
}

// Tool registers execute itself as an entry point: transports publish it, and
// it is host-only so isolated code cannot call execute recursively.
func (r *Runner) Tool() mcp.Tool {
	l := r.cfg.Limits
	desc := "Run Python with a typed `tools` namespace generated from the same tools you can call directly. " +
		"Top-level await is supported: `r = await tools.<name>(...)` returns {ok, data} or {ok: false, error}. " +
		"Only values passed to emit(value) reach you as data; stdout and stderr are returned truncated. " +
		"Files written to ./out are returned as artifacts. Writes inside the script are separate operations, not one transaction. " +
		"r = await tools.describe() lists the operations available to you when the application registers describe. " +
		"Pass an argument named after a Python keyword with **, e.g. **{\"from\": \"2026-01-01\"}."
	if r.cfg.Runtime != nil {
		desc = "Run JavaScript/TypeScript in an isolated WASM sandbox with a `tools` namespace generated from the tools you can call directly. " +
			"Top-level await is supported; pass a single JS object argument (not Python keyword args), e.g. `await tools.<name>({ ... })` (dotted namespaces like `tools.automation.list(input)` also work when unambiguous); each call returns {ok, data} or {ok: false, error}. " +
			"Only values passed to emit(value) reach you as data; console.log/console.error output is returned truncated. " +
			"Imports and require are disabled; use tools.* instead. Writes inside the script are separate operations, not one transaction."
	}
	return &tool{runner: r, spec: mcp.Spec{
		Name:        ToolName,
		Description: desc,
		Input: &jsonschema.Schema{
			Type:                 "object",
			AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			Required:             []string{"code"},
			Properties: map[string]*jsonschema.Schema{
				"code": {Type: "string", MinLength: jsonschema.Ptr(1), MaxLength: jsonschema.Ptr(l.MaxCodeBytes)},
				"timeout_ms": {Type: "integer", Minimum: jsonschema.Ptr(1.0),
					Maximum: jsonschema.Ptr(float64(l.MaxTimeout.Milliseconds())), Default: rawInt(l.DefaultTimeout.Milliseconds())},
				"max_output_bytes": {Type: "integer", Minimum: jsonschema.Ptr(1.0),
					Maximum: jsonschema.Ptr(float64(l.MaxOutputBytes)), Default: rawInt(int64(l.DefaultOutputBytes))},
			},
		},
		Annotations: mcp.Annotations{OpenWorld: false, Destructive: true},
		Policy:      r.cfg.Policy,
		Meta: map[string]any{"limits": map[string]any{
			"timeout_ms":       map[string]int64{"default": l.DefaultTimeout.Milliseconds(), "max": l.MaxTimeout.Milliseconds()},
			"max_output_bytes": map[string]int{"default": l.DefaultOutputBytes, "max": l.MaxOutputBytes},
			"code_bytes":       map[string]int{"max": l.MaxCodeBytes},
			"memory_bytes":     map[string]int64{"max": l.MemoryBytes},
		}},
		EntryPoint: true,
	}}
}

func rawInt(n int64) json.RawMessage {
	return json.RawMessage(strconv.FormatInt(n, 10))
}

type tool struct {
	runner *Runner
	spec   mcp.Spec
}

func (t *tool) Spec() mcp.Spec { return t.spec }

func (t *tool) Call(ctx context.Context, input json.RawMessage) (any, error) {
	var in Input
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, mcp.Fail(mcp.CodeInvalidInput, mcp.RecoveryFixInput, "input does not match the tool schema")
	}
	return t.runner.Execute(ctx, in)
}

// Execute runs one bounded script synchronously. Busy rejects before running;
// cancellation and timeouts never undo commits already made by the script,
// whose operation ids are returned so they can be checked instead of rerun.
func (r *Runner) Execute(ctx context.Context, in Input) (Result, error) {
	if r.cfg.Runtime == nil && r.cfg.Manager == nil {
		return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "the script runtime is not available")
	}
	p, ok := mcp.PrincipalFrom(ctx)
	if !ok {
		return Result{}, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryReauthenticate, "the caller is not authenticated")
	}
	timeout, outputCap, err := r.limits(in)
	if err != nil {
		return Result{}, err
	}

	workspace := "default"
	if r.cfg.Workspace != nil {
		if w := r.cfg.Workspace(ctx); w != "" {
			workspace = w
		}
	}
	key := p.TenantID.String() + "/" + p.Subject() + "/" + workspace
	sum := sha256.Sum256([]byte(key))
	nsID := hex.EncodeToString(sum[:16])

	if r.cfg.Runtime != nil {
		res, err := r.cfg.Runtime.Run(ctx, RunRequest{
			RunID:          uuid.NewString(),
			NamespaceID:    nsID,
			Code:           in.Code,
			Timeout:        timeout,
			MaxOutputBytes: outputCap,
			Engine:         r.cfg.Engine,
			Operations:     r.cfg.Engine.Operations(ctx),
		})
		if err != nil {
			return Result{}, err
		}
		if res.Emitted == nil {
			res.Emitted = []json.RawMessage{}
		}
		if res.Artifacts == nil {
			res.Artifacts = []Artifact{}
		}
		if res.OperationIDs == nil {
			res.OperationIDs = []string{}
		}
		return res, nil
	}

	workdir := filepath.Join(r.cfg.WorkRoot, nsID)
	outDir := filepath.Join(workdir, outputDir)
	release, ok := r.enter(key)
	if !ok {
		return Result{}, mcp.Fail(mcp.CodeBusy, mcp.RecoveryRetryLater, "another run is in progress in this session").
			WithRetryAfter(busyRetryAfter.Milliseconds())
	}
	defer release()
	if err := os.RemoveAll(outDir); err != nil {
		return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "the run workspace is not available")
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "the run workspace is not available")
	}

	caps, err := r.capabilities()
	if err != nil {
		return Result{}, err
	}
	k, err := r.cfg.Manager.Acquire(ctx, session{key: key, tenant: p.TenantID, caps: caps, workdir: workdir})
	if errors.Is(err, pykernel.ErrPoolExhausted) {
		return Result{}, mcp.Fail(mcp.CodeBusy, mcp.RecoveryRetryLater, "the runtime is at capacity").
			WithRetryAfter(busyRetryAfter.Milliseconds())
	}
	if err != nil && ctx.Err() != nil {
		return cancelledBeforeStart(), nil
	}
	if err != nil {
		return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "the Python runtime is not available")
	}
	defer func() { _ = r.cfg.Manager.Release(k) }()

	res := Result{
		RunID:     uuid.NewString(),
		Emitted:   []json.RawMessage{},
		Artifacts: []Artifact{},
		Namespace: r.namespace(key, nsID, k),
	}
	state := &runState{maxEmit: outputCap}
	started := time.Now()
	events, err := k.Exec(withRun(ctx, state), pykernel.ExecRequest{
		Code: in.Code, Timeout: timeout, OutputCap: outputCap, Label: res.RunID,
		SeparateStderr: true, BindContext: true,
	})
	if errors.Is(err, pykernel.ErrKernelBusy) {
		return Result{}, mcp.Fail(mcp.CodeBusy, mcp.RecoveryRetryLater, "another run is in progress in this session").
			WithRetryAfter(busyRetryAfter.Milliseconds())
	}
	if err != nil && ctx.Err() != nil {
		return cancelledBeforeStart(), nil
	}
	if errors.Is(err, pykernel.ErrRequestTooLarge) {
		return Result{}, mcp.Fail(mcp.CodeLimitExceeded, mcp.RecoveryFixInput, "the code exceeds the size limit")
	}
	if err != nil {
		return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "the Python runtime is not available")
	}

	var stdout, stderr strings.Builder
	var execErr *pykernel.ExecError
	var done *pykernel.DonePayload
	for ev := range events {
		switch ev.Kind {
		case pykernel.EventStdout:
			if ev.Stderr {
				res.Truncated.Stderr = appendCapped(&stderr, ev.Stdout, outputCap) || res.Truncated.Stderr
			} else {
				res.Truncated.Stdout = appendCapped(&stdout, ev.Stdout, outputCap) || res.Truncated.Stdout
			}
		case pykernel.EventError:
			execErr = ev.Err
		case pykernel.EventDone:
			if ev.Done != nil {
				done = ev.Done
				res.Truncated.Stdout = res.Truncated.Stdout || ev.Done.StdoutTruncated || ev.Done.EventsDropped > 0
				res.Truncated.Stderr = res.Truncated.Stderr || ev.Done.StderrTruncated
			}
		case pykernel.EventResult, pykernel.EventMetric, pykernel.EventLog, pykernel.EventTruncated:
		}
	}
	res.DurationMS = time.Since(started).Milliseconds()
	res.Stdout, res.Stderr = stdout.String(), stderr.String()
	res.Emitted, res.Truncated.Emitted, res.OperationIDs = state.snapshot()
	res.Status, res.Error = classify(ctx, execErr, done, time.Since(started) >= timeout)
	if execErr != nil && res.Status == StatusFailed && execErr.Traceback != "" {
		res.Truncated.Stderr = appendCapped(&stderr, []byte(execErr.Traceback), outputCap) || res.Truncated.Stderr
		res.Stderr = stderr.String()
	}
	res.Artifacts = r.collectArtifacts(ctx, workdir)
	return res, nil
}

// cancelledBeforeStart is the result of a run the caller cancelled before the
// kernel took its code: nothing ran.
func cancelledBeforeStart() Result {
	return Result{
		RunID: uuid.NewString(), Status: StatusCancelled, Emitted: []json.RawMessage{}, Artifacts: []Artifact{},
		OperationIDs: []string{}, Error: &RunError{Code: ErrorCancelled, Message: "the run was cancelled before it started"},
	}
}

func (r *Runner) limits(in Input) (time.Duration, int, error) {
	l := r.cfg.Limits
	if len(in.Code) > l.MaxCodeBytes {
		return 0, 0, mcp.Fail(mcp.CodeLimitExceeded, mcp.RecoveryFixInput, "the code exceeds the size limit")
	}
	timeout := l.DefaultTimeout
	if in.TimeoutMS != 0 {
		timeout = time.Duration(in.TimeoutMS) * time.Millisecond
	}
	outputCap := l.DefaultOutputBytes
	if in.MaxOutputBytes != 0 {
		outputCap = in.MaxOutputBytes
	}
	if timeout <= 0 || timeout > l.MaxTimeout || outputCap <= 0 || outputCap > l.MaxOutputBytes {
		return 0, 0, mcp.Fail(mcp.CodeLimitExceeded, mcp.RecoveryFixInput, "limits may only be lowered below the published maxima")
	}
	return timeout, outputCap, nil
}

// namespace reports whether this run sees the same interpreter state as the
// previous run of the session in this process; a new generation means
// variables were lost while files in the workdir survived.
func (r *Runner) namespace(key, id string, k pykernel.Kernel) Namespace {
	r.mu.Lock()
	defer r.mu.Unlock()
	info := k.Info()
	prev, seen := r.generations[key]
	if seen && prev.kernel == k && !info.NamespaceReset {
		return Namespace{ID: id, Generation: prev.id, FilesPreserved: true}
	}
	gen := generation{kernel: k, id: uuid.NewString()}
	r.generations[key] = gen
	// After a host restart this process has not seen the session, but the
	// kernel knows from its host-owned record that an earlier namespace was
	// lost. Whether files survived is only what the kernel verified (the
	// same workdir directory), never inferred from having seen the session.
	return Namespace{ID: id, Generation: gen.id, Reset: seen || info.NamespaceReset, FilesPreserved: info.FilesPreserved}
}

func classify(ctx context.Context, execErr *pykernel.ExecError, done *pykernel.DonePayload, pastDeadline bool) (string, *RunError) {
	// The terminal reason is authoritative: an EventError lost to
	// backpressure is still in DonePayload.Error.
	if done != nil {
		if execErr == nil {
			execErr = done.Error
		}
		switch done.Reason {
		case pykernel.ReasonCompleted:
			return StatusSucceeded, nil
		case pykernel.ReasonCancelled:
			return StatusCancelled, &RunError{Code: ErrorCancelled, Message: "the run was cancelled"}
		case pykernel.ReasonTimeout:
			return StatusTimedOut, &RunError{Code: ErrorTimeout, Message: "the run exceeded its time limit"}
		case pykernel.ReasonQuotaExceeded:
			return StatusFailed, &RunError{Code: ErrorLimitExceeded, Message: "the run exceeded the workspace size limit"}
		case pykernel.ReasonKernelExited:
			return StatusFailed, &RunError{Code: ErrorRuntimeLost, Message: "the Python runtime stopped during the run"}
		case pykernel.ReasonError:
			if execErr == nil {
				return StatusFailed, &RunError{Code: ErrorPython, Message: "the run raised an error"}
			}
		}
	}
	switch {
	case execErr == nil:
		return StatusSucceeded, nil
	case ctx.Err() != nil:
		return StatusCancelled, &RunError{Code: ErrorCancelled, Message: "the run was cancelled"}
	case pastDeadline && (execErr.Type == "KernelCancelled" || execErr.Type == "KernelExited"):
		return StatusTimedOut, &RunError{Code: ErrorTimeout, Message: "the run exceeded its time limit"}
	case execErr.Type == "KernelExited":
		return StatusFailed, &RunError{Code: ErrorRuntimeLost, Message: "the Python runtime stopped during the run"}
	case execErr.Type == "MemoryError":
		return StatusFailed, &RunError{Code: ErrorLimitExceeded, Message: execErr.Error()}
	default:
		return StatusFailed, &RunError{Code: ErrorPython, Message: execErr.Error()}
	}
}

func appendCapped(b *strings.Builder, chunk []byte, limit int) bool {
	room := limit - b.Len()
	if room <= 0 {
		return len(chunk) > 0
	}
	if len(chunk) <= room {
		b.Write(chunk)
		return false
	}
	cut := room
	for cut > 0 && cut < len(chunk) && chunk[cut]&0xC0 == 0x80 {
		cut--
	}
	b.Write(chunk[:cut])
	return true
}

type session struct {
	key     string
	tenant  uuid.UUID
	caps    pykernel.CapabilitySet
	workdir string
}

func (s session) Key() string                          { return s.key }
func (s session) TenantID() uuid.UUID                  { return s.tenant }
func (s session) Capabilities() pykernel.CapabilitySet { return s.caps }
func (s session) Mode() pykernel.Mode                  { return pykernel.ModeApply }
func (s session) Workdir() string                      { return s.workdir }
