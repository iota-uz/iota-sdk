package engine_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/events"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/native"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
)

type acceptance struct {
	Kind   string `json:"kind"`
	Amount int    `json:"amount"`
}

var (
	acceptanceSigned = native.Event[acceptance]("acme.acceptance.signed.v1", native.EventSpec{Subject: "acme.order",
		CatalogNames: map[string]string{"kind": "acceptance_kind"}})
	acceptanceClosed = native.Event[acceptance]("acme.acceptance.closed.v1", native.EventSpec{Subject: "acme.order",
		CatalogNames: map[string]string{"kind": "acceptance_kind"}, Sensitive: map[string][]string{"kind": {permSec}}})
)

func (e *env) publishAcceptance(ev *native.EventDef[acceptance], key string, a acceptance) {
	e.t.Helper()
	err := pgx.BeginFunc(context.Background(), e.db, func(tx pgx.Tx) error {
		_, err := events.Publish(context.Background(), tx, spi.Scope{Subject: spi.Subject{TenantID: e.tenant}}, ev, &spi.ObjectRef{Entity: "acme.order", Key: key}, a)
		return err
	})
	require.NoError(e.t, err)
}

const acceptanceGraph = `{"name": "Acceptance", "triggers": [{"id": "signed", "event": "acme.acceptance.signed.v1",
   "filter": "event.acceptance_kind == 'partial' && event.kind == 'acme.acceptance.signed.v1'"}],
 "nodes": [
  {"id": "pick", "type": "acme.pick_outcome", "params": {"pick": "sent"}},
  {"id": "started", "type": "acme.note", "params": {"text": "{{ event.acceptance_kind }} {{ event.kind }}"}},
  {"id": "w", "type": "wait", "params": {"event": "acme.acceptance.signed.v1", "filter": "event.acceptance_kind == 'final'", "timeout": "1h"}},
  {"id": "woken", "type": "acme.note", "params": {"text": "{{ nodes.w.output.event.acceptance_kind }}"}},
  {"id": "fin", "type": "end", "params": {}}],
 "edges": [
  {"from": {"node": "signed", "outcome": "fired"}, "to": "pick"},
  {"from": {"node": "pick", "outcome": "sent"}, "to": "started"}, {"from": {"node": "pick", "outcome": "none"}, "to": "fin"},
  {"from": {"node": "pick", "outcome": "failed"}, "to": "fin"},
  {"from": {"node": "started", "outcome": "done"}, "to": "w"}, {"from": {"node": "started", "outcome": "failed"}, "to": "fin"},
  {"from": {"node": "w", "outcome": "matched"}, "to": "woken"}, {"from": {"node": "w", "outcome": "timeout"}, "to": "fin"},
  {"from": {"node": "woken", "outcome": "done"}, "to": "fin"}, {"from": {"node": "woken", "outcome": "failed"}, "to": "fin"}]}`

// An event whose payload has a field called kind: graphs read it under its catalog name, event.kind stays
// the key of the event, and a node that asks for the trigger event gets the payload as it was published.
func TestPayloadKindIsReadUnderItsCatalogName(t *testing.T) {
	e, pick := newPickEnv(t)
	p := e.proc()
	a := e.human()
	_, err := p.rt.Authoring().DryRun(context.Background(), a, engine.DryRunInput{Graph: json.RawMessage(acceptanceGraph),
		Subject: engine.SubjectRef{Entity: "acme.order", Key: "o-1"},
		Events:  []json.RawMessage{json.RawMessage(`{"kind": "acme.acceptance.signed.v1", "acceptance_kind": "partial", "amount": 7}`)}})
	require.NoError(t, err)
	am := e.create(p, a, acceptanceGraph)
	e.publishAcceptance(acceptanceSigned, "o-1", acceptance{Kind: "other"})
	e.publishAcceptance(acceptanceSigned, "o-1", acceptance{Kind: "partial", Amount: 7})
	run := onlyRun(t, e, p, a)
	p.until(func() bool { return e.status(p, run.RunID) == engine.RunWaiting }, "the run waits")
	e.publishAcceptance(acceptanceSigned, "o-1", acceptance{Kind: "final"})
	p.until(func() bool { return e.status(p, run.RunID) == engine.RunDone }, "the run is done")
	want := []string{"started:partial acme.acceptance.signed.v1", "woken:final"}
	assert.Equal(t, want, e.effects(run.RunID))

	ref, err := p.rt.Service().Restart(context.Background(), a, run.RunID, *am.EnabledVersion)
	require.NoError(t, err)
	p.until(func() bool { return e.status(p, ref.RunID) == engine.RunWaiting }, "the restarted run waits")
	assert.Equal(t, want[:1], e.effects(ref.RunID))
	steps := pick.steps()
	require.Len(t, steps, 3, "the dry run, the run and the restarted run")
	for _, s := range steps {
		require.NotNil(t, s.trigger)
		assert.Equal(t, "acme.acceptance.signed.v1", s.trigger.Key)
		assert.JSONEq(t, `{"kind": "partial", "amount": 7}`, string(s.trigger.Payload))
	}
}

// An event published while the wait's step is uncommitted is read again by the run itself.
func TestCatchUpReadsPayloadKindUnderItsCatalogName(t *testing.T) {
	e := newEnv(t)
	p := e.proc()
	a := e.human()
	e.create(p, a, `{"name": "Wait", "triggers": [{"id": "created", "event": "acme.order.created.v1"}],
	 "nodes": [{"id": "w", "type": "wait", "params": {"event": "acme.acceptance.signed.v1", "filter": "event.acceptance_kind == 'final'", "timeout": "1h"}},
	  {"id": "woken", "type": "acme.note", "params": {"text": "{{ nodes.w.output.event.acceptance_kind }}"}}, {"id": "fin", "type": "end", "params": {}}],
	 "edges": [{"from": {"node": "created", "outcome": "fired"}, "to": "w"}, {"from": {"node": "w", "outcome": "matched"}, "to": "woken"},
	  {"from": {"node": "w", "outcome": "timeout"}, "to": "fin"},
	  {"from": {"node": "woken", "outcome": "done"}, "to": "fin"}, {"from": {"node": "woken", "outcome": "failed"}, "to": "fin"}]}`)
	var once atomic.Bool
	p.rt.SetTestHook(func(ctx context.Context, tx pgx.Tx, label string) error {
		if label != "step" {
			return nil
		}
		var open int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM automation.waits WHERE status = 'open' AND kind = 'event'`).Scan(&open); err != nil || open == 0 || once.Swap(true) {
			return err
		}
		e.publishAcceptance(acceptanceSigned, "o-1", acceptance{Kind: "final"})
		_, err := p.disp.RunOnce(ctx)
		return err
	})
	e.publish(e.tenant, orderCreated, "o-1", order{}, 0)
	run := onlyRun(t, e, p, a)
	p.until(func() bool { return e.status(p, run.RunID) == engine.RunDone }, "the run is done")
	require.True(t, once.Load())
	assert.Equal(t, []string{"woken:final"}, e.effects(run.RunID))
}

// The access rule of a renamed field follows it to its catalog name.
func TestRenamedFieldKeepsItsAccessRule(t *testing.T) {
	e := newEnv(t)
	p := e.proc()
	a := e.human()
	g := `{"name": "Closed", "triggers": [{"id": "closed", "event": "acme.acceptance.closed.v1"}],
	 "nodes": [{"id": "n", "type": "acme.note", "params": {"text": "closed"}}, {"id": "fin", "type": "end", "params": {}}],
	 "edges": [{"from": {"node": "closed", "outcome": "fired"}, "to": "n"}, {"from": {"node": "n", "outcome": "done"}, "to": "fin"}, {"from": {"node": "n", "outcome": "failed"}, "to": "fin"}]}`
	e.create(p, a, g)
	closed := func(key string) (uuid.UUID, map[string]any) {
		known := map[uuid.UUID]bool{}
		for _, r := range e.runs(p, a, engine.RunFilter{}) {
			known[r.RunID] = true
		}
		e.publishAcceptance(acceptanceClosed, key, acceptance{Kind: "final", Amount: 7})
		var id uuid.UUID
		p.until(func() bool {
			for _, r := range e.runs(p, a, engine.RunFilter{}) {
				if !known[r.RunID] && r.Status == engine.RunDone {
					id = r.RunID
				}
			}
			return id != uuid.Nil
		}, "the run is done")
		var raw []byte
		require.NoError(t, e.db.QueryRow(context.Background(), `SELECT input FROM automation.runs WHERE id = $1`, id).Scan(&raw))
		var input map[string]any
		require.NoError(t, json.Unmarshal(raw, &input))
		return id, input
	}
	_, input := closed("o-1")
	assert.Equal(t, map[string]any{"kind": "acme.acceptance.closed.v1", "acceptance_kind": "final", "amount": float64(7)}, input)

	e.subjects.Grant(1, engine.PermRead, engine.PermAuthor, engine.PermEnable, engine.PermOperate, permRead)
	_, input = closed("o-2")
	assert.Equal(t, map[string]any{"kind": "acme.acceptance.closed.v1", "amount": float64(7)}, input)
}
