package notifications

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Cutover is the outbox position at which a tenant's event notifications
// (the definitions built with FromEvent) moved from rule routing to
// notification graphs (#1351). The outbox bridge delivers the tenant's rows
// with Seq <= the cutover by the tenant's rules and leaves later ones to the
// graphs, whose triggers start after it: each outbox row is delivered by
// exactly one path, whatever the order in which the two read it.
type Cutover struct {
	TenantID   uuid.UUID
	Seq        int64
	MigratedAt time.Time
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
	// Create stores a cutover; created is false when the tenant already has
	// one (it is left unchanged).
	Create(ctx context.Context, c Cutover) (created bool, err error)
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
