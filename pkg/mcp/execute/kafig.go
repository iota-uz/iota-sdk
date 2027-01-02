package execute

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	esbuild "github.com/evanw/esbuild/pkg/api"
	lru "github.com/hashicorp/golang-lru/v2"
	kafig "github.com/iota-uz/kafig/kafig-go"
	"github.com/tetratelabs/wazero"
	"golang.org/x/sync/semaphore"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

//go:embed kafig_driver.js
var kafigDriverJS string

const (
	// DefaultKafigMemoryPages is the WASM memory cap per sandbox: 2048 × 64 KiB = 128 MiB.
	DefaultKafigMemoryPages = 2048
	// DefaultKafigMaxConcurrent caps simultaneous kafig WASM sandboxes in one Runtime.
	DefaultKafigMaxConcurrent = 16

	kafigWasmPageBytes      = 64 << 10
	kafigMaxConcurrentReads = 4
	kafigMaxStagedToolBytes = 16 << 20
	kafigKeyHintWindow      = 8
	kafigCompileCacheSize   = 64
	kafigEntryHeader        = "\nvar __mcpEntry = async function(tools, emit, console) {\n"
	kafigEntryFooter        = "\n};\n"
	jsObjectCallHint        = `execute runs JavaScript/TypeScript, not Python; pass a single JS object argument, e.g. await tools.<name>({ ... })`
)

var (
	// ErrUnsupportedInExecute is returned when a script attempts to use
	// disallowed module primitives (import/require) instead of tools.*.
	ErrUnsupportedInExecute = errors.New("UnsupportedInExecute")

	kafigScriptOffset = strings.Count(kafigDriverJS, "\n") + strings.Count(kafigEntryHeader, "\n")
)

// KafigOption configures NewKafigRuntime.
type KafigOption func(*kafigOptions)

type kafigOptions struct {
	ctx           context.Context
	memoryPages   uint32
	jsHeapBytes   uint32
	maxConcurrent int
	cacheDir      string
	logger        *slog.Logger
}

// WithKafigMemoryPages sets the hard WASM memory limit in 64 KiB pages (default 2048 = 128 MiB).
func WithKafigMemoryPages(pages uint32) KafigOption {
	return func(o *kafigOptions) {
		if pages > 0 {
			o.memoryPages = pages
		}
	}
}

// WithKafigJSHeapBytes sets the QuickJS-ng JS heap cap in bytes. Defaults to 7/8 of WASM memory.
func WithKafigJSHeapBytes(bytes uint32) KafigOption {
	return func(o *kafigOptions) {
		if bytes > 0 {
			o.jsHeapBytes = bytes
		}
	}
}

// WithKafigMaxConcurrent sets the maximum concurrent sandboxes (default 16).
func WithKafigMaxConcurrent(n int) KafigOption {
	return func(o *kafigOptions) {
		if n > 0 {
			o.maxConcurrent = n
		}
	}
}

// WithKafigCompilationCacheDir persists wazero's compiled WASM module in dir.
func WithKafigCompilationCacheDir(dir string) KafigOption {
	return func(o *kafigOptions) { o.cacheDir = dir }
}

// WithKafigLogger sets the logger for the kafig runtime.
func WithKafigLogger(l *slog.Logger) KafigOption {
	return func(o *kafigOptions) {
		if l != nil {
			o.logger = l
		}
	}
}

// WithKafigContext sets the initialization context passed to kafig.New.
func WithKafigContext(ctx context.Context) KafigOption {
	return func(o *kafigOptions) {
		if ctx != nil {
			o.ctx = ctx
		}
	}
}

type kafigRuntime struct {
	rt       *kafig.Runtime
	cache    wazero.CompilationCache
	jsHeap   uint32
	logger   *slog.Logger
	sem      *semaphore.Weighted
	compiled *lru.Cache[string, *compiledScript]
	closed   atomic.Bool
}

type compiledScript struct {
	source    string
	script    string
	sourceMap []byte
}

// NewKafigRuntime initializes a hardened in-process QuickJS-ng WASM runtime
// backed by kafig and esbuild. Each Run executes inside a fresh WASM instance
// with zero host filesystem, zero host network, and zero host environment.
func NewKafigRuntime(opts ...KafigOption) (Runtime, error) {
	const op serrors.Op = "execute.NewKafigRuntime"
	o := kafigOptions{
		ctx:           context.Background(),
		memoryPages:   DefaultKafigMemoryPages,
		maxConcurrent: DefaultKafigMaxConcurrent,
		logger:        slog.Default(),
	}
	for _, opt := range opts {
		opt(&o)
	}
	capBytes := int64(o.memoryPages) * kafigWasmPageBytes
	if o.jsHeapBytes == 0 {
		o.jsHeapBytes = uint32(capBytes / 8 * 7)
	}

	var cache wazero.CompilationCache
	rtOpts := []kafig.RuntimeOption{
		kafig.WithWASMMemoryLimitPages(o.memoryPages),
		kafig.WithCloseOnContextDone(true),
		kafig.WithLogger(o.logger),
	}
	if o.cacheDir != "" {
		c, err := wazero.NewCompilationCacheWithDir(o.cacheDir)
		if err != nil {
			return nil, serrors.Wrap(op, err)
		}
		cache = c
		rtOpts = append(rtOpts, kafig.WithCompilationCache(c))
	}
	rt, err := kafig.New(o.ctx, rtOpts...)
	if err != nil {
		if cache != nil {
			_ = cache.Close(o.ctx)
		}
		return nil, serrors.Wrap(op, err)
	}
	compCache, err := lru.New[string, *compiledScript](kafigCompileCacheSize)
	if err != nil {
		_ = rt.Close(o.ctx)
		if cache != nil {
			_ = cache.Close(o.ctx)
		}
		return nil, serrors.Wrap(op, err)
	}
	return &kafigRuntime{
		rt:       rt,
		cache:    cache,
		jsHeap:   o.jsHeapBytes,
		logger:   o.logger,
		sem:      semaphore.NewWeighted(int64(o.maxConcurrent)),
		compiled: compCache,
	}, nil
}

func (k *kafigRuntime) Name() string { return "kafig" }

func (k *kafigRuntime) Close(ctx context.Context) error {
	const op serrors.Op = "execute.kafigRuntime.Close"
	if !k.closed.CompareAndSwap(false, true) {
		return nil
	}
	err := k.rt.Close(ctx)
	if k.cache != nil {
		err = errors.Join(err, k.cache.Close(ctx))
	}
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func (k *kafigRuntime) Run(ctx context.Context, req RunRequest) (Result, error) {
	if k.closed.Load() {
		return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "the JavaScript runtime is closed")
	}
	if !utf8.ValidString(req.Code) {
		return Result{
			RunID:        req.RunID,
			Status:       StatusFailed,
			Emitted:      []json.RawMessage{},
			Artifacts:    []Artifact{},
			OperationIDs: []string{},
			Namespace:    Namespace{ID: req.NamespaceID, Generation: req.RunID, Reset: true},
			Error:        &RunError{Code: ErrorJS, Message: "SyntaxError: script is not valid UTF-8"},
		}, nil
	}

	started := time.Now()
	compiled, compileRunErr := k.compile(req.Code)
	if compileRunErr != nil {
		return Result{
			RunID:        req.RunID,
			Status:       StatusFailed,
			Emitted:      []json.RawMessage{},
			Artifacts:    []Artifact{},
			OperationIDs: []string{},
			DurationMS:   time.Since(started).Milliseconds(),
			Namespace:    Namespace{ID: req.NamespaceID, Generation: req.RunID, Reset: true},
			Error:        compileRunErr,
		}, nil
	}

	if err := k.sem.Acquire(ctx, 1); err != nil {
		if ctx.Err() != nil {
			return cancelledBeforeStart(), nil
		}
		return Result{}, mcp.Fail(mcp.CodeBusy, mcp.RecoveryRetryLater, "the JavaScript runtime is at capacity").
			WithRetryAfter(busyRetryAfter.Milliseconds())
	}
	defer k.sem.Release(1)

	runCtx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()
	evalCtx, stop := context.WithCancel(runCtx)
	defer stop()

	dl, _ := runCtx.Deadline()
	st := newKafigRunState(evalCtx, req, stop)

	inst, err := k.rt.Instance(evalCtx,
		kafig.WithRouter(st.router()),
		kafig.WithJSMemoryLimit(k.jsHeap),
		kafig.WithInterruptCallback(func(uint64, uint64) bool { return !time.Now().Before(dl) }),
	)
	if err != nil {
		if ctx.Err() != nil {
			return cancelledBeforeStart(), nil
		}
		return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "the JavaScript runtime is not available")
	}

	program := kafigDriverJS + kafigEntryHeader + compiled.script + kafigEntryFooter
	_, evalErr := inst.Eval(evalCtx, program, kafig.WithAsync())

	if evalErr == nil {
		toolNames := make([]string, 0, len(req.Operations))
		for _, spec := range req.Operations {
			if spec.HostOnly {
				continue
			}
			toolNames = append(toolNames, spec.Name)
		}
		specsJSON, err := json.Marshal(toolNames)
		if err != nil {
			_ = inst.Close(context.WithoutCancel(ctx))
			return Result{}, mcp.Fail(mcp.CodeDependencyUnavailable, mcp.RecoveryRetryLater, "failed to serialize tool declarations")
		}
		limitsJSON := fmt.Appendf(nil, `{"maxLogChars":%d}`, max(req.MaxOutputBytes, 256))
		var call strings.Builder
		call.Grow(len(specsJSON) + len(limitsJSON) + 48)
		call.WriteString("__mcpRun(__mcpEntry,")
		call.Write(quoteJSONString(string(specsJSON)))
		call.WriteString(",")
		call.Write(quoteJSONString(string(limitsJSON)))
		call.WriteString(")")
		_, evalErr = inst.Eval(evalCtx, call.String(), kafig.WithAsync())
	}
	_ = inst.Close(context.WithoutCancel(ctx))

	return k.buildResult(ctx, runCtx, req, st, compiled, evalErr, time.Since(started)), nil
}

var noExecuteImports = esbuild.Plugin{
	Name: "mcp-execute-no-imports",
	Setup: func(b esbuild.PluginBuild) {
		b.OnResolve(esbuild.OnResolveOptions{Filter: ".*"}, func(args esbuild.OnResolveArgs) (esbuild.OnResolveResult, error) {
			return esbuild.OnResolveResult{Errors: []esbuild.Message{{
				Text: fmt.Sprintf("UnsupportedInExecute: imports and require are not available in execute (%q); use tools.<name>(...) instead", args.Path),
			}}}, nil
		})
	},
}

func (k *kafigRuntime) compile(code string) (*compiledScript, *RunError) {
	sum := sha256.Sum256([]byte(code))
	key := hex.EncodeToString(sum[:])
	if hit, ok := k.compiled.Get(key); ok {
		return hit, nil
	}

	res := esbuild.Build(esbuild.BuildOptions{
		Stdin: &esbuild.StdinOptions{
			Contents:   code,
			Sourcefile: "execute.ts",
			Loader:     esbuild.LoaderTS,
		},
		Bundle:    true,
		Write:     false,
		Format:    esbuild.FormatESModule,
		Target:    esbuild.ES2022,
		Platform:  esbuild.PlatformNeutral,
		Sourcemap: esbuild.SourceMapExternal,
		Outfile:   "__execute.js",
		Charset:   esbuild.CharsetASCII,
		LogLevel:  esbuild.LogLevelSilent,
		Plugins:   []esbuild.Plugin{noExecuteImports},
	})
	if len(res.Errors) > 0 {
		return nil, formatCompileError(code, res.Errors)
	}
	out := &compiledScript{source: code}
	for _, f := range res.OutputFiles {
		switch {
		case strings.HasSuffix(f.Path, ".js.map"):
			out.sourceMap = f.Contents
		case strings.HasSuffix(f.Path, ".js"):
			out.script = string(f.Contents)
		}
	}
	if out.script == "" {
		out.script = ""
	}
	k.compiled.Add(key, out)
	return out, nil
}

func formatCompileError(source string, msgs []esbuild.Message) *RunError {
	for _, m := range msgs {
		if strings.Contains(m.Text, ErrUnsupportedInExecute.Error()) {
			return &RunError{Code: ErrorUnsupportedInExecute, Message: formatEsbuildMessage(m)}
		}
	}
	m := msgs[0]
	msg := formatEsbuildMessage(m)
	if len(msgs) > 1 {
		msg += " (and more errors)"
	}
	out := "SyntaxError: " + msg
	if looksLikePythonSyntax(source) {
		out += " (" + jsObjectCallHint + ")"
	}
	return &RunError{Code: ErrorJS, Message: out}
}

var pythonCallKwargRe = regexp.MustCompile(`\btools\.[A-Za-z0-9_.]+\s*\([^)]*\b[A-Za-z_][A-Za-z0-9_]*\s*=[^=>]`)
var pythonKeywordRe = regexp.MustCompile(`(?m)^\s*(?:def\s+[A-Za-z_]|from\s+[A-Za-z_].*\s+import\s+|import\s+[A-Za-z_][A-Za-z0-9_]*\s*$)|\b(?:None|True|False)\b`)

func looksLikePythonSyntax(source string) bool {
	return pythonCallKwargRe.MatchString(source) || pythonKeywordRe.MatchString(source)
}

func formatEsbuildMessage(m esbuild.Message) string {
	if m.Location == nil {
		return m.Text
	}
	col := utf16Column(m.Location.LineText, m.Location.Column) + 1
	return fmt.Sprintf("%s (execute.ts:%d:%d)", m.Text, m.Location.Line, col)
}

func utf16Column(line string, byteCol int) int {
	if byteCol > len(line) {
		byteCol = len(line)
	}
	if byteCol < 0 {
		return 0
	}
	n := 0
	for _, r := range line[:byteCol] {
		n += len(utf16.Encode([]rune{r}))
	}
	return n
}

type kafigReported struct {
	OK    bool `json:"ok"`
	Error *struct {
		Name    string `json:"name"`
		Message string `json:"message"`
		Stack   string `json:"stack"`
	} `json:"error"`
}

type toolKeyHint struct {
	tool string
	keys string
}

type kafigRunState struct {
	evalCtx        context.Context
	engine         *mcp.Engine
	ops            map[string]mcp.Spec
	maxOutputBytes int
	stop           func()

	readSem  chan struct{}
	writeSem chan struct{}

	mu          sync.Mutex
	stdout      strings.Builder
	stderr      strings.Builder
	truncated   Truncated
	emitBytes   int
	emitted     []json.RawMessage
	opIDs       []string
	keyHints    []toolKeyHint
	reported    *kafigReported
	staged      map[int64][]byte
	stagedBytes int64
	nextTicket  int64
}

func newKafigRunState(evalCtx context.Context, req RunRequest, stop func()) *kafigRunState {
	ops := make(map[string]mcp.Spec, len(req.Operations))
	for _, spec := range req.Operations {
		if !spec.HostOnly {
			ops[spec.Name] = spec
		}
	}
	return &kafigRunState{
		evalCtx:        evalCtx,
		engine:         req.Engine,
		ops:            ops,
		maxOutputBytes: req.MaxOutputBytes,
		stop:           stop,
		readSem:        make(chan struct{}, kafigMaxConcurrentReads),
		writeSem:       make(chan struct{}, 1),
		staged:         make(map[int64][]byte),
	}
}

func (s *kafigRunState) router() *kafig.RPCRouter {
	return kafig.NewRPCRouter().
		WithSync("log", s.handleLog).
		WithSync("emit", s.handleEmit).
		WithSync("toolStage", s.handleToolStage).
		WithAsync("toolCall", s.handleToolCall).
		WithSync("__result", s.handleResult)
}

func (s *kafigRunState) handleResult(_ context.Context, params json.RawMessage) (json.RawMessage, error) {
	var rep kafigReported
	if err := json.Unmarshal(params, &rep); err != nil {
		return nil, errors.New("invalid result")
	}
	s.mu.Lock()
	if s.reported != nil {
		s.mu.Unlock()
		return nil, errors.New("result already reported")
	}
	s.reported = &rep
	s.mu.Unlock()
	s.stop()
	return nil, nil
}

func (s *kafigRunState) handleLog(_ context.Context, params json.RawMessage) (json.RawMessage, error) {
	var p struct {
		Stream string `json:"stream"`
		Line   string `json:"line"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, errors.New("invalid log arguments")
	}
	chunk := []byte(p.Line + "\n")
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Stream == "stderr" {
		s.truncated.Stderr = appendCapped(&s.stderr, chunk, s.maxOutputBytes) || s.truncated.Stderr
	} else {
		s.truncated.Stdout = appendCapped(&s.stdout, chunk, s.maxOutputBytes) || s.truncated.Stdout
	}
	return nil, nil
}

func (s *kafigRunState) handleEmit(_ context.Context, params json.RawMessage) (json.RawMessage, error) {
	var text string
	if err := json.Unmarshal(params, &text); err != nil {
		return nil, errors.New("emit takes a JSON string")
	}
	raw := json.RawMessage(text)
	if !json.Valid(raw) {
		return nil, errors.New("emit value is not valid JSON")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.emitBytes+len(raw) > s.maxOutputBytes {
		s.truncated.Emitted = true
		return nil, nil
	}
	s.emitBytes += len(raw)
	s.emitted = append(s.emitted, raw)
	return nil, nil
}

func (s *kafigRunState) handleToolStage(_ context.Context, params json.RawMessage) (json.RawMessage, error) {
	n := int64(len(params))
	if n > kafigMaxStagedToolBytes {
		return nil, errors.New("tool request is too large")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stagedBytes+n > kafigMaxStagedToolBytes {
		return nil, errors.New("too many pending tool request bytes")
	}
	s.nextTicket++
	s.staged[s.nextTicket] = append([]byte(nil), params...)
	s.stagedBytes += n
	return json.Marshal(s.nextTicket)
}

func (s *kafigRunState) takeStaged(params json.RawMessage) ([]byte, func(), bool) {
	var ticket int64
	if err := json.Unmarshal(params, &ticket); err != nil {
		return nil, nil, false
	}
	s.mu.Lock()
	data, ok := s.staged[ticket]
	delete(s.staged, ticket)
	s.mu.Unlock()
	if !ok {
		return nil, nil, false
	}
	return data, func() {
		s.mu.Lock()
		s.stagedBytes -= int64(len(data))
		s.mu.Unlock()
	}, true
}

func (s *kafigRunState) handleToolCall(rpcCtx context.Context, params json.RawMessage) (json.RawMessage, error) {
	staged, releaseStage, ok := s.takeStaged(params)
	if !ok {
		return nil, errors.New("unknown tool call ticket")
	}
	defer releaseStage()

	var wire string
	if err := json.Unmarshal(staged, &wire); err != nil {
		return nil, errors.New("invalid tool call arguments")
	}
	var req struct {
		Tool  string `json:"tool"`
		Input string `json:"input"`
	}
	if err := json.Unmarshal([]byte(wire), &req); err != nil {
		return nil, errors.New("invalid tool call payload")
	}

	callCtx, cancel := context.WithCancel(s.evalCtx)
	defer cancel()
	go func() {
		select {
		case <-rpcCtx.Done():
			cancel()
		case <-callCtx.Done():
		}
	}()

	spec, known := s.ops[req.Tool]
	readOnly := known && spec.Annotations.ReadOnly

	releaseGate, err := s.acquireToolGate(callCtx, readOnly)
	if err != nil {
		return nil, err
	}
	defer releaseGate()

	res := s.engine.Call(mcp.WithNestedCaller(callCtx), req.Tool, json.RawMessage(req.Input))
	s.recordOperation(mcp.OperationIDOf(res))
	s.recordKeyHint(req.Tool, res)

	raw, err := json.Marshal(res)
	if err != nil {
		return nil, err
	}
	return quoteJSONString(string(raw)), nil
}

// acquireToolGate enforces up to 4 concurrent read-only calls and strictly
// serialized mutating calls (exclusive with both other writes and reads).
func (s *kafigRunState) acquireToolGate(ctx context.Context, readOnly bool) (func(), error) {
	if readOnly {
		select {
		case s.readSem <- struct{}{}:
			return func() { <-s.readSem }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	select {
	case s.writeSem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	acquired := 0
	for i := 0; i < kafigMaxConcurrentReads; i++ {
		select {
		case s.readSem <- struct{}{}:
			acquired++
		case <-ctx.Done():
			for j := 0; j < acquired; j++ {
				<-s.readSem
			}
			<-s.writeSem
			return nil, ctx.Err()
		}
	}
	return func() {
		for i := 0; i < kafigMaxConcurrentReads; i++ {
			<-s.readSem
		}
		<-s.writeSem
	}, nil
}

func (s *kafigRunState) recordOperation(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.opIDs, id) {
		s.opIDs = append(s.opIDs, id)
	}
}

func (s *kafigRunState) recordKeyHint(tool string, res mcp.Result) {
	keys := topLevelKeyShape(res)
	if keys == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.keyHints) >= kafigKeyHintWindow {
		s.keyHints = append(s.keyHints[1:], toolKeyHint{tool: tool, keys: keys})
	} else {
		s.keyHints = append(s.keyHints, toolKeyHint{tool: tool, keys: keys})
	}
}

func (s *kafigRunState) formatKeyHints() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.keyHints) == 0 {
		return ""
	}
	parts := make([]string, 0, len(s.keyHints))
	for _, h := range s.keyHints {
		parts = append(parts, fmt.Sprintf("tools.%s -> %s", h.tool, h.keys))
	}
	return "Recent tool result keys: " + strings.Join(parts, "; ")
}

func topLevelKeyShape(res mcp.Result) string {
	if !res.OK {
		return "{ok, error}"
	}
	trimmed := bytes.TrimSpace(res.Data)
	if len(trimmed) == 0 {
		return ""
	}
	switch trimmed[0] {
	case '{':
		var m map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return ""
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return "{" + strings.Join(keys, ", ") + "}"
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return ""
		}
		if len(arr) > 0 {
			first := bytes.TrimSpace(arr[0])
			if len(first) > 0 && first[0] == '{' {
				var m map[string]json.RawMessage
				if err := json.Unmarshal(first, &m); err == nil {
					keys := make([]string, 0, len(m))
					for k := range m {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					return "[{" + strings.Join(keys, ", ") + "}]"
				}
			}
		}
		return "[]"
	default:
		return ""
	}
}

func (k *kafigRuntime) buildResult(
	parentCtx, runCtx context.Context,
	req RunRequest,
	st *kafigRunState,
	compiled *compiledScript,
	evalErr error,
	duration time.Duration,
) Result {
	st.mu.Lock()
	emitted := append([]json.RawMessage{}, st.emitted...)
	opIDs := append([]string{}, st.opIDs...)
	stdout := st.stdout.String()
	stderr := st.stderr.String()
	trunc := st.truncated
	rep := st.reported
	st.mu.Unlock()

	res := Result{
		RunID:        req.RunID,
		Status:       StatusSucceeded,
		Emitted:      emitted,
		Stdout:       stdout,
		Stderr:       stderr,
		Truncated:    trunc,
		Artifacts:    []Artifact{},
		OperationIDs: opIDs,
		DurationMS:   duration.Milliseconds(),
		Namespace:    Namespace{ID: req.NamespaceID, Generation: req.RunID, Reset: true},
	}

	dl, _ := runCtx.Deadline()
	timedOut := errors.Is(runCtx.Err(), context.DeadlineExceeded) || !time.Now().Before(dl)

	if rep != nil {
		if rep.Error == nil {
			return res
		}
		status, runErr, mappedStack := classifyJSFailure(
			parentCtx, st, compiled,
			rep.Error.Name, rep.Error.Message, rep.Error.Stack, timedOut,
		)
		res.Status = status
		res.Error = runErr
		if mappedStack != "" {
			var sb strings.Builder
			sb.WriteString(res.Stderr)
			if sb.Len() > 0 && !strings.HasSuffix(res.Stderr, "\n") {
				sb.WriteByte('\n')
			}
			res.Truncated.Stderr = appendCapped(&sb, []byte(mappedStack+"\n"), req.MaxOutputBytes) || res.Truncated.Stderr
			res.Stderr = sb.String()
		}
		return res
	}

	if evalErr == nil {
		if timedOut {
			res.Status = StatusTimedOut
			res.Error = &RunError{Code: ErrorTimeout, Message: "the run exceeded its time limit"}
			return res
		}
		res.Status = StatusFailed
		res.Error = &RunError{Code: ErrorJS, Message: "the script finished without settling (unresolved promise)"}
		return res
	}

	if errors.Is(parentCtx.Err(), context.Canceled) {
		res.Status = StatusCancelled
		res.Error = &RunError{Code: ErrorCancelled, Message: "the run was cancelled"}
		return res
	}

	var jsErr *kafig.JsError
	if errors.As(evalErr, &jsErr) {
		stack := ""
		if jsErr.Stack != nil {
			stack = *jsErr.Stack
		}
		status, runErr, mappedStack := classifyJSFailure(
			parentCtx, st, compiled,
			jsErr.Name, jsErr.Message, stack, timedOut,
		)
		res.Status = status
		res.Error = runErr
		if mappedStack != "" {
			var sb strings.Builder
			sb.WriteString(res.Stderr)
			if sb.Len() > 0 && !strings.HasSuffix(res.Stderr, "\n") {
				sb.WriteByte('\n')
			}
			res.Truncated.Stderr = appendCapped(&sb, []byte(mappedStack+"\n"), req.MaxOutputBytes) || res.Truncated.Stderr
			res.Stderr = sb.String()
		}
		return res
	}

	var rtErr *kafig.RuntimeError
	if errors.As(evalErr, &rtErr) {
		switch rtErr.Code {
		case kafig.ErrorCodeMemoryLimitExceeded:
			res.Status = StatusFailed
			res.Error = &RunError{Code: ErrorLimitExceeded, Message: "the script ran out of memory"}
			return res
		case kafig.ErrorCodeStackOverflow:
			res.Status = StatusFailed
			res.Error = &RunError{Code: ErrorLimitExceeded, Message: "maximum call stack size exceeded"}
			return res
		case kafig.ErrorCodeDeadlineExceeded, kafig.ErrorCodeCPULimitExceeded:
			res.Status = StatusTimedOut
			res.Error = &RunError{Code: ErrorTimeout, Message: "the run exceeded its time limit"}
			return res
		case kafig.ErrorCodeCanceled:
			if timedOut {
				res.Status = StatusTimedOut
				res.Error = &RunError{Code: ErrorTimeout, Message: "the run exceeded its time limit"}
				return res
			}
			res.Status = StatusCancelled
			res.Error = &RunError{Code: ErrorCancelled, Message: "the run was cancelled"}
			return res
		case kafig.ErrorCodeRuntimeError:
			res.Status = StatusFailed
			res.Error = &RunError{Code: ErrorJS, Message: rtErr.Error()}
			return res
		}
	}

	if timedOut {
		res.Status = StatusTimedOut
		res.Error = &RunError{Code: ErrorTimeout, Message: "the run exceeded its time limit"}
		return res
	}
	msg := evalErr.Error()
	if strings.Contains(msg, "out of memory") || strings.Contains(msg, "memory_limit") {
		res.Status = StatusFailed
		res.Error = &RunError{Code: ErrorLimitExceeded, Message: "the script ran out of memory"}
		return res
	}
	res.Status = StatusFailed
	res.Error = &RunError{Code: ErrorJS, Message: msg}
	return res
}

func classifyJSFailure(
	parentCtx context.Context,
	st *kafigRunState,
	compiled *compiledScript,
	name, message, stack string,
	timedOut bool,
) (string, *RunError, string) {
	lower := strings.ToLower(message)
	switch {
	case (name == "RangeError" || name == "InternalError") &&
		(lower == "maximum call stack size exceeded" || lower == "stack overflow"):
		return StatusFailed, &RunError{Code: ErrorLimitExceeded, Message: "maximum call stack size exceeded"}, ""
	case name == "InternalError" && lower == "out of memory":
		return StatusFailed, &RunError{Code: ErrorLimitExceeded, Message: "the script ran out of memory"}, ""
	case name == "InternalError" && lower == "interrupted":
		if errors.Is(parentCtx.Err(), context.Canceled) {
			return StatusCancelled, &RunError{Code: ErrorCancelled, Message: "the run was cancelled"}, ""
		}
		if timedOut {
			return StatusTimedOut, &RunError{Code: ErrorTimeout, Message: "the run exceeded its time limit"}, ""
		}
		return StatusFailed, &RunError{Code: ErrorJS, Message: "the script was interrupted before it finished"}, ""
	case strings.Contains(lower, "could not load module") || strings.Contains(lower, "dynamic import"):
		return StatusFailed, &RunError{
			Code:    ErrorUnsupportedInExecute,
			Message: "UnsupportedInExecute: dynamic import is not available in execute; use tools.<name>(...) instead",
		}, ""
	}

	sm := parseKafigSourceMap(compiled.sourceMap)
	filename := "execute.ts"
	if sm != nil && sm.source != "" {
		filename = sm.source
	}
	mappedStack, line, col := mapKafigStack(stack, sm, filename, kafigScriptOffset, strings.Count(compiled.script, "\n")+1)

	full := message
	if name != "" {
		full = name + ": " + message
	}
	if line > 0 {
		full = fmt.Sprintf("%s (%s:%d:%d)", full, filename, line, col)
	}
	if name == "TypeError" || name == "SyntaxError" {
		if hints := st.formatKeyHints(); hints != "" {
			full += "\n" + hints
		}
	}
	if name == "ReferenceError" && strings.Contains(lower, "is not defined") && looksLikePythonSyntax(compiled.source) {
		full += " (" + jsObjectCallHint + ")"
	}
	return StatusFailed, &RunError{Code: ErrorJS, Message: full}, mappedStack
}

func quoteJSONString(s string) json.RawMessage {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return json.RawMessage(`""`)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

// Source map v3 decoder for remapping QuickJS stack traces back to user script lines.
type kafigSourceMap struct {
	source string
	lines  [][]kafigMapping
}

type kafigMapping struct {
	genCol, line, col int
}

func parseKafigSourceMap(data []byte) *kafigSourceMap {
	var raw struct {
		Sources  []string `json:"sources"`
		Mappings string   `json:"mappings"`
	}
	if len(data) == 0 || json.Unmarshal(data, &raw) != nil {
		return nil
	}
	sm := &kafigSourceMap{}
	if len(raw.Sources) > 0 {
		sm.source = raw.Sources[0]
	}
	var src, line, col int
	for _, group := range strings.Split(raw.Mappings, ";") {
		var segs []kafigMapping
		genCol := 0
		for _, seg := range strings.Split(group, ",") {
			if seg == "" {
				continue
			}
			fields, ok := decodeKafigVLQ(seg)
			if !ok || len(fields) == 0 {
				return nil
			}
			genCol += fields[0]
			if len(fields) < 4 {
				continue
			}
			src += fields[1]
			line += fields[2]
			col += fields[3]
			if src == 0 {
				segs = append(segs, kafigMapping{genCol: genCol, line: line, col: col})
			}
		}
		sm.lines = append(sm.lines, segs)
	}
	return sm
}

const kafigVLQChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func decodeKafigVLQ(s string) ([]int, bool) {
	var out []int
	value, shift := 0, 0
	for i := 0; i < len(s); i++ {
		d := strings.IndexByte(kafigVLQChars, s[i])
		if d < 0 || shift > 30 {
			return nil, false
		}
		value += (d & 31) << shift
		if d&32 != 0 {
			shift += 5
			continue
		}
		n := value >> 1
		if value&1 != 0 {
			n = -n
		}
		out = append(out, n)
		value, shift = 0, 0
	}
	return out, shift == 0
}

func (sm *kafigSourceMap) lookup(line, col int) (int, int, bool) {
	if sm == nil || line < 1 || line > len(sm.lines) {
		return 0, 0, false
	}
	segs := sm.lines[line-1]
	i := sort.Search(len(segs), func(i int) bool { return segs[i].genCol > col-1 }) - 1
	if i < 0 {
		if len(segs) == 0 {
			return 0, 0, false
		}
		i = 0
	}
	return segs[i].line + 1, segs[i].col + 1, true
}

var kafigEvalFrame = regexp.MustCompile(`<(?:eval|compile)>:(\d+):(\d+)`)

func mapKafigStack(stack string, sm *kafigSourceMap, filename string, offset, scriptLines int) (string, int, int) {
	frames := strings.Split(strings.TrimRight(stack, "\n"), "\n")
	out := make([]string, 0, len(frames))
	firstLine, firstCol := 0, 0
	for _, frame := range frames {
		if strings.TrimSpace(frame) == "" {
			continue
		}
		m := kafigEvalFrame.FindStringSubmatchIndex(frame)
		if m == nil {
			continue
		}
		line, _ := strconv.Atoi(frame[m[2]:m[3]])
		col, _ := strconv.Atoi(frame[m[4]:m[5]])
		line -= offset
		if line < 1 || line > scriptLines {
			continue
		}
		srcLine, srcCol, ok := sm.lookup(line, col)
		if !ok {
			continue
		}
		if firstLine == 0 {
			firstLine, firstCol = srcLine, srcCol
		}
		pos := filename + ":" + strconv.Itoa(srcLine) + ":" + strconv.Itoa(srcCol)
		out = append(out, frame[:m[0]]+pos+frame[m[1]:])
	}
	return strings.Join(out, "\n"), firstLine, firstCol
}
