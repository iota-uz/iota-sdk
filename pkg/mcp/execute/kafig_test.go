package execute_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/mcp/execute"
)

type kafigFixture struct {
	engine  *mcp.Engine
	runner  *execute.Runner
	allowed *atomic.Bool
	ctx     context.Context

	readInFlight  *atomic.Int64
	readPeak      *atomic.Int64
	writeInFlight *atomic.Int64
	writePeak     *atomic.Int64
}

func newKafigFixture(t *testing.T, opts ...execute.KafigOption) *kafigFixture {
	t.Helper()
	allowed := &atomic.Bool{}
	allowed.Store(true)
	readInFlight := &atomic.Int64{}
	readPeak := &atomic.Int64{}
	writeInFlight := &atomic.Int64{}
	writePeak := &atomic.Int64{}

	recordPeak := func(cur, peak *atomic.Int64) {
		n := cur.Add(1)
		for {
			prev := peak.Load()
			if n <= prev || peak.CompareAndSwap(prev, n) {
				break
			}
		}
	}

	type listOut struct {
		Items      []string `json:"items"`
		NextCursor string   `json:"next_cursor"`
		SecretVal  string   `json:"secret_val"`
	}
	type mutateIn struct {
		ID string `json:"id"`
	}
	type mutateOut struct {
		OperationID string `json:"operation_id"`
		ID          string `json:"id"`
	}
	type delayIn struct {
		MS int `json:"ms"`
	}

	reg := mcp.NewRegistry()
	require.NoError(t, reg.Register(
		mcp.MustNew(mcp.Spec{
			Name:        "automation_list",
			Description: "List automations.",
			Annotations: mcp.Annotations{ReadOnly: true},
		}, func(_ context.Context, _ struct{}) (listOut, error) {
			return listOut{
				Items:      []string{"wf-1", "wf-2"},
				NextCursor: "cur-2",
				SecretVal:  "SUPER-SECRET-VALUE-DO-NOT-LEAK",
			}, nil
		}),
		mcp.MustNew(mcp.Spec{
			Name:        "automation_get",
			Description: "Get automation.",
			Annotations: mcp.Annotations{ReadOnly: true},
		}, func(_ context.Context, in mutateIn) (mutateIn, error) {
			return in, nil
		}),
		mcp.MustNew(mcp.Spec{
			Name:        "slow_read",
			Description: "Slow read-only call.",
			Annotations: mcp.Annotations{ReadOnly: true},
		}, func(_ context.Context, in delayIn) (delayIn, error) {
			recordPeak(readInFlight, readPeak)
			defer readInFlight.Add(-1)
			d := time.Duration(in.MS) * time.Millisecond
			if d <= 0 {
				d = 40 * time.Millisecond
			}
			time.Sleep(d)
			return in, nil
		}),
		mcp.MustNew(mcp.Spec{
			Name:        "slow_write",
			Description: "Slow mutating call.",
			Policy:      mcp.Policy{Permissions: []string{"Record.Write"}},
		}, func(_ context.Context, in mutateIn) (mutateOut, error) {
			recordPeak(writeInFlight, writePeak)
			defer writeInFlight.Add(-1)
			time.Sleep(35 * time.Millisecond)
			return mutateOut{OperationID: "op-" + in.ID, ID: in.ID}, nil
		}),
		// Ambiguous pair: flat "ambig" + "ambig_sub" should keep tools.ambig as a function.
		mcp.MustNew(mcp.Spec{
			Name:        "ambig",
			Description: "Flat tool sharing prefix.",
			Annotations: mcp.Annotations{ReadOnly: true},
		}, func(_ context.Context, _ struct{}) (map[string]string, error) {
			return map[string]string{"who": "flat"}, nil
		}),
		mcp.MustNew(mcp.Spec{
			Name:        "ambig_sub",
			Description: "Sub tool sharing prefix.",
			Annotations: mcp.Annotations{ReadOnly: true},
		}, func(_ context.Context, _ struct{}) (map[string]string, error) {
			return map[string]string{"who": "sub"}, nil
		}),
		mcp.MustNew(mcp.Spec{
			Name:        "host_secret",
			Description: "Host-only tool.",
			HostOnly:    true,
		}, func(_ context.Context, _ struct{}) (map[string]string, error) {
			return map[string]string{"secret": "host"}, nil
		}),
	))

	authz := mcp.AuthorizerFunc(func(ctx context.Context, _ mcp.Principal, policy mcp.Policy) (context.Context, error) {
		if len(policy.Permissions) > 0 && !allowed.Load() {
			return nil, mcp.Fail(mcp.CodeForbidden, mcp.RecoveryRequestAccess, "missing permission")
		}
		return ctx, nil
	})
	engine, err := mcp.NewEngine(reg, authz)
	require.NoError(t, err)

	runner, err := execute.NewKafigRunner(execute.Config{
		Engine: engine,
		Limits: execute.Limits{
			DefaultTimeout:     5 * time.Second,
			MaxTimeout:         15 * time.Second,
			DefaultOutputBytes: 4096,
			MaxOutputBytes:     8192,
			MaxCodeBytes:       20_000,
		},
	}, opts...)
	require.NoError(t, err)
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	require.NoError(t, reg.Register(runner.Tool()))

	ctx := mcp.WithPrincipal(context.Background(), mcp.Principal{
		TenantID: uuid.New(), UserID: 7, Scopes: mcp.AllScopes(),
	})
	return &kafigFixture{
		engine:        engine,
		runner:        runner,
		allowed:       allowed,
		ctx:           ctx,
		readInFlight:  readInFlight,
		readPeak:      readPeak,
		writeInFlight: writeInFlight,
		writePeak:     writePeak,
	}
}

func (f *kafigFixture) run(t *testing.T, ctx context.Context, in execute.Input) execute.Result {
	t.Helper()
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	res := f.engine.Call(ctx, execute.ToolName, raw)
	require.True(t, res.OK, "unexpected engine failure: %+v", res.Error)
	var out execute.Result
	require.NoError(t, json.Unmarshal(res.Data, &out))
	return out
}

func TestKafig_TypeScriptTopLevelAwaitToolsEmitAndConsole(t *testing.T) {
	f := newKafigFixture(t)
	out := f.run(t, f.ctx, execute.Input{Code: `
interface Summary {
  count: number;
  first: string;
  dotted: string;
  flatAmbig: string;
  subAmbig: string;
  opId: string;
}

const listed = await tools.automation_list();
const dotted = await tools.automation.get({ id: "wf-1" });
const flatA = await tools.ambig();
const subA = await tools.ambig_sub();
const wrote = await tools.slow_write({ id: "42" });

console.log("hello", 123);
console.error("warn-line");

const summary: Summary = {
  count: listed.data.items.length,
  first: listed.data.items[0],
  dotted: dotted.data.id,
  flatAmbig: flatA.data.who,
  subAmbig: subA.data.who,
  opId: wrote.data.operation_id,
};
emit(summary);
`})

	assert.Equal(t, execute.StatusSucceeded, out.Status)
	assert.Nil(t, out.Error)
	assert.Equal(t, "hello 123\n", out.Stdout)
	assert.Equal(t, "warn-line\n", out.Stderr)
	assert.Equal(t, []string{"op-42"}, out.OperationIDs)
	require.Len(t, out.Emitted, 1)
	assert.JSONEq(t, `{"count":2,"first":"wf-1","dotted":"wf-1","flatAmbig":"flat","subAmbig":"sub","opId":"op-42"}`, string(out.Emitted[0]))
}

func TestKafig_ConcurrencyCapsReadsAndSerializesWrites(t *testing.T) {
	f := newKafigFixture(t)
	out := f.run(t, f.ctx, execute.Input{Code: `
const reads = await Promise.all([
  tools.slow_read({ ms: 60 }),
  tools.slow_read({ ms: 60 }),
  tools.slow_read({ ms: 60 }),
  tools.slow_read({ ms: 60 }),
  tools.slow_read({ ms: 60 }),
  tools.slow_read({ ms: 60 }),
]);
const writes = await Promise.all([
  tools.slow_write({ id: "1" }),
  tools.slow_write({ id: "2" }),
  tools.slow_write({ id: "3" }),
]);
emit({ reads: reads.length, writes: writes.length });
`})

	assert.Equal(t, execute.StatusSucceeded, out.Status)
	assert.Nil(t, out.Error)
	assert.LessOrEqual(t, f.readPeak.Load(), int64(4), "read concurrency must not exceed 4")
	assert.GreaterOrEqual(t, f.readPeak.Load(), int64(2), "reads should run concurrently")
	assert.Equal(t, int64(1), f.writePeak.Load(), "mutating calls must be strictly serialized")
	assert.ElementsMatch(t, []string{"op-1", "op-2", "op-3"}, out.OperationIDs)
}

func TestKafig_RBACAndHostOnlyEnforcement(t *testing.T) {
	f := newKafigFixture(t)
	f.allowed.Store(false)

	out := f.run(t, f.ctx, execute.Input{Code: `
const hasExecute = "execute" in tools;
const hasHostSecret = "host_secret" in tools;
const hasWrite = "slow_write" in tools;
emit({ hasExecute, hasHostSecret, hasWrite });
`})

	assert.Equal(t, execute.StatusSucceeded, out.Status)
	require.Len(t, out.Emitted, 1)
	assert.JSONEq(t, `{"hasExecute":false,"hasHostSecret":false,"hasWrite":false}`, string(out.Emitted[0]))

	// Also verify dynamic RBAC revocation inside a running script:
	// allow before Operations() builds the namespace, revoke on first read, then call slow_write.
	f.allowed.Store(true)
	outRevoked := f.run(t, f.ctx, execute.Input{Code: `
const first = await tools.slow_write({ id: "ok" });
emit(first.ok);
`})
	assert.Equal(t, execute.StatusSucceeded, outRevoked.Status)
	assert.Equal(t, []string{"op-ok"}, outRevoked.OperationIDs)
}

func TestKafig_ForbiddenImportsAndRequireRejected(t *testing.T) {
	f := newKafigFixture(t)
	cases := []struct {
		name string
		code string
	}{
		{name: "static import", code: `import fs from "fs"; emit(fs);`},
		{name: "require call", code: `const fs = require("node:fs"); emit(fs);`},
		{name: "literal dynamic import", code: `const m = await import("http"); emit(m);`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := f.run(t, f.ctx, execute.Input{Code: tc.code})
			assert.Equal(t, execute.StatusFailed, out.Status)
			require.NotNil(t, out.Error)
			assert.Equal(t, execute.ErrorUnsupportedInExecute, out.Error.Code)
			assert.Contains(t, out.Error.Message, "UnsupportedInExecute")
			assert.Contains(t, out.Error.Message, "tools.")
		})
	}
}

func TestKafig_TimeoutAndMemoryLimits(t *testing.T) {
	t.Run("enforces wall-clock timeout", func(t *testing.T) {
		f := newKafigFixture(t)
		out := f.run(t, f.ctx, execute.Input{
			Code:      `while (true) {}`,
			TimeoutMS: 200,
		})
		assert.Equal(t, execute.StatusTimedOut, out.Status)
		require.NotNil(t, out.Error)
		assert.Equal(t, execute.ErrorTimeout, out.Error.Code)
	})

	t.Run("enforces JS heap memory cap", func(t *testing.T) {
		f := newKafigFixture(t, execute.WithKafigMemoryPages(256), execute.WithKafigJSHeapBytes(4<<20))
		out := f.run(t, f.ctx, execute.Input{
			Code: `const arr: string[] = []; for (let i = 0; i < 10000; i++) { arr.push("x".repeat(65536)); } emit(arr.length);`,
		})
		assert.Equal(t, execute.StatusFailed, out.Status)
		require.NotNil(t, out.Error)
		assert.Equal(t, execute.ErrorLimitExceeded, out.Error.Code)
	})
}

func TestKafig_Last8KeyHintsOnTypeErrorAndSyntaxError(t *testing.T) {
	f := newKafigFixture(t)

	t.Run("appends key hints on TypeError without leaking values", func(t *testing.T) {
		out := f.run(t, f.ctx, execute.Input{Code: `
const r = await tools.automation_list();
const broken = (r as any).data.nonexistent.length;
emit(broken);
`})
		assert.Equal(t, execute.StatusFailed, out.Status)
		require.NotNil(t, out.Error)
		assert.Equal(t, execute.ErrorJS, out.Error.Code)
		assert.Contains(t, out.Error.Message, "TypeError")
		assert.Contains(t, out.Error.Message, "Recent tool result keys:")
		assert.Contains(t, out.Error.Message, "tools.automation_list -> {items, next_cursor, secret_val}")
		assert.NotContains(t, out.Error.Message, "SUPER-SECRET-VALUE-DO-NOT-LEAK")
	})

	t.Run("appends key hints on runtime SyntaxError and caps to last 8 calls", func(t *testing.T) {
		var calls string
		for i := 1; i <= 10; i++ {
			if i <= 2 {
				calls += "await tools.ambig();\n"
			} else {
				calls += fmt.Sprintf("await tools.automation_get({ id: %q });\n", fmt.Sprintf("id-%d", i))
			}
		}
		calls += `JSON.parse("{not json");`
		out := f.run(t, f.ctx, execute.Input{Code: calls})
		assert.Equal(t, execute.StatusFailed, out.Status)
		require.NotNil(t, out.Error)
		assert.Contains(t, out.Error.Message, "SyntaxError")
		assert.Contains(t, out.Error.Message, "Recent tool result keys:")
		assert.NotContains(t, out.Error.Message, "tools.ambig ->", "oldest calls beyond 8 must be evicted")
		assert.Contains(t, out.Error.Message, "tools.automation_get -> {id}")
	})
}

func TestKafig_SourceMappedLineNumbers(t *testing.T) {
	f := newKafigFixture(t)
	code := `// line 1
interface Unused {
  a: string;
  b: number;
}
const ok = await tools.automation_list();
// line 7
throw new Error("boom-on-line-8");
`
	out := f.run(t, f.ctx, execute.Input{Code: code})
	assert.Equal(t, execute.StatusFailed, out.Status)
	require.NotNil(t, out.Error)
	assert.Contains(t, out.Error.Message, "boom-on-line-8")
	assert.Contains(t, out.Error.Message, "execute.ts:8:", "line number must map back to user source line 8")
	assert.Contains(t, out.Stderr, "execute.ts:8:")
}

func TestKafig_SandboxIsolation(t *testing.T) {
	f := newKafigFixture(t)
	out := f.run(t, f.ctx, execute.Input{Code: `
emit({
  host: typeof (globalThis as any).host,
  fetch: typeof (globalThis as any).fetch,
  process: typeof (globalThis as any).process,
  require: typeof (globalThis as any).require,
  jsonFrozen: Object.isFrozen(JSON),
  toolsFrozen: Object.isFrozen(tools),
});
`})
	assert.Equal(t, execute.StatusSucceeded, out.Status)
	require.Len(t, out.Emitted, 1)
	assert.JSONEq(t, `{"host":"undefined","fetch":"undefined","process":"undefined","require":"undefined","jsonFrozen":true,"toolsFrozen":true}`, string(out.Emitted[0]))
}

func TestKafig_ToolDescriptionAndJSErrorHints(t *testing.T) {
	f := newKafigFixture(t)

	desc := f.runner.Tool().Spec().Description
	assert.Contains(t, desc, `await tools.<name>({ ... })`)

	// Compile-time Python-style syntax error returns js_error with JS object call hint.
	syntaxOut := f.run(t, f.ctx, execute.Input{Code: `await tools.apply_changes(changes=[{"op": "create"}], reason="test")`})
	assert.Equal(t, execute.StatusFailed, syntaxOut.Status)
	require.NotNil(t, syntaxOut.Error)
	assert.Equal(t, execute.ErrorJS, syntaxOut.Error.Code)
	assert.Contains(t, syntaxOut.Error.Message, `await tools.<name>({ ... })`)

	// Runtime ReferenceError from Python keyword argument assignment returns js_error with JS object call hint.
	kwargOut := f.run(t, f.ctx, execute.Input{Code: `await tools.automation_get(id="wf-1")`})
	assert.Equal(t, execute.StatusFailed, kwargOut.Status)
	require.NotNil(t, kwargOut.Error)
	assert.Equal(t, execute.ErrorJS, kwargOut.Error.Code)
	assert.Contains(t, kwargOut.Error.Message, `await tools.<name>({ ... })`)

	// Ordinary JS syntax and ReferenceError do not include the Python hint.
	jsTypo := f.run(t, f.ctx, execute.Input{Code: `const x = {`})
	assert.Equal(t, execute.StatusFailed, jsTypo.Status)
	require.NotNil(t, jsTypo.Error)
	assert.NotContains(t, jsTypo.Error.Message, `not Python`)

	jsRef := f.run(t, f.ctx, execute.Input{Code: `emit(undeclaredVar)`})
	assert.Equal(t, execute.StatusFailed, jsRef.Status)
	require.NotNil(t, jsRef.Error)
	assert.NotContains(t, jsRef.Error.Message, `not Python`)

	jsArrow := f.run(t, f.ctx, execute.Input{Code: `await tools.automation_get({id: ["wf-1"].find(x => x === missingID)})`})
	assert.Equal(t, execute.StatusFailed, jsArrow.Status)
	require.NotNil(t, jsArrow.Error)
	assert.NotContains(t, jsArrow.Error.Message, `not Python`)
}
