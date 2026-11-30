package notifications

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Cutover is the outbox position at which a tenant's event notifications
// (the definitions built with FromEvent) moved from rule routing to
// notification graphs (#1351).
//
// Events are the events handed to the graphs, each with the outbox position
// after which the graphs deliver it: the outbox bridge delivers an event's rows
// up to its position by the tenant's rules and leaves later ones to the
// graphs, whose triggers start after it, so each outbox row is delivered by
// exactly one path whatever the order in which the two read it. An event not
// listed (one no graph could start on at the migration) stays on rule routing
// until a trigger delivering it is enabled, which hands it over (HandOff) at
// that trigger's position in the same transaction.
type Cutover struct {
	TenantID   uuid.UUID
	Seq        int64
	MigratedAt time.Time
	Events     map[string]int64
}

// GraphsDeliver reports whether the graphs deliver the outbox row of an event at seq.
func (c Cutover) GraphsDeliver(event string, seq int64) bool {
	at, ok := c.Events[event]
	return ok && seq > at
}

// CutoverRepository stores the cutovers. Every method joins the transaction
// carried by ctx (composables.WithTx), else uses the pool in ctx.
//
// The cutover and its readers are serialized per tenant by a transaction-level
// advisory lock: Get takes it shared, Lock exclusively. A migration takes Lock
// before it reads the outbox position it stores, so a row the bridge delivered
// by the rules in a transaction still open then is at or below the position,
// and a row the bridge reads after the cutover commits sees it.
type CutoverRepository interface {
	// Lock takes the tenant's cutover lock exclusively until the transaction
	// in ctx ends. Take it before reading the outbox position of a cutover.
	Lock(ctx context.Context, tenantID uuid.UUID) error
	// Get returns the tenant's cutover; found is false while the tenant is on
	// rule routing. It takes the tenant's cutover lock shared.
	Get(ctx context.Context, tenantID uuid.UUID) (cutover Cutover, found bool, err error)
	// Create stores a cutover with its events; created is false when the
	// tenant already has one (it is left unchanged).
	Create(ctx context.Context, c Cutover) (created bool, err error)
	// HandOff adds events to the tenant's cutover at the given positions; an
	// event already handed over keeps its position. The caller holds Lock and
	// the tenant has a cutover.
	HandOff(ctx context.Context, tenantID uuid.UUID, events map[string]int64) error
	// Delete removes the tenant's cutover, which returns every outbox row of
	// the tenant to rule routing; deleted is false when there was none.
	Delete(ctx context.Context, tenantID uuid.UUID) (deleted bool, err error)
}

// GraphRoutedEvents tells which event keys notification graphs deliver after a cutover: the events with a
// native event that can start a graph. An event no graph can start (a signal for waiting nodes, an event left
// out of the automation catalog) stays on rule routing whatever the cutover, so nothing it delivers is lost.
// The automations module provides it; without it the bridge delivers every row by the rules.
type GraphRoutedEvents interface {
	GraphRouted(ctx context.Context, eventKey string) (bool, error)
}

// GraphRoutedFunc adapts a function to GraphRoutedEvents.
type GraphRoutedFunc func(ctx context.Context, eventKey string) (bool, error)

func (f GraphRoutedFunc) GraphRouted(ctx context.Context, eventKey string) (bool, error) {
	return f(ctx, eventKey)
}
