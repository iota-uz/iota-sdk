package credentials

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// DatabaseTenants lists the companies of the tenants table, through the transaction or pool ctx carries.
func DatabaseTenants() TenantLister { return databaseTenants{} }

type databaseTenants struct{}

const tenantIDsQuery = `SELECT id FROM tenants ORDER BY id`

func (databaseTenants) TenantIDs(ctx context.Context) ([]uuid.UUID, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		pool, poolErr := composables.UsePool(ctx)
		if poolErr != nil {
			return nil, fmt.Errorf("listing tenants needs a transaction or a pool: %w", poolErr)
		}
		rows, err := pool.Query(ctx, tenantIDsQuery)
		if err != nil {
			return nil, fmt.Errorf("failed to list tenants: %w", err)
		}
		defer rows.Close()
		return scanIDs(rows)
	}
	rows, err := tx.Query(ctx, tenantIDsQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to list tenants: %w", err)
	}
	defer rows.Close()
	return scanIDs(rows)
}

type idRows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}

func scanIDs(rows idRows) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan tenant: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to list tenants: %w", err)
	}
	return ids, nil
}
