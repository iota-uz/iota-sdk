// Package persistence provides this package.
package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/modules/hrm/domain/entities/position"
	"github.com/iota-uz/iota-sdk/modules/hrm/infrastructure/persistence/models"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"
)

var (
	ErrPositionNotFound = errors.New("position not found")
)

// nameSpaces are the characters strings.TrimSpace removes: btrim alone removes
// only the plain space, and a name that is suggested trimmed would not be found.
const nameSpaces = "\t\n\v\f\r \u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"

type GormPositionRepository struct{}

func NewPositionRepository() position.Repository {
	return &GormPositionRepository{}
}

func (g *GormPositionRepository) GetPaginated(
	ctx context.Context, params *position.FindParams,
) ([]*position.Position, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	pool, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}
	where, args := []string{"tenant_id = $1"}, []interface{}{tenantID}
	if params.ID != 0 {
		where, args = append(where, fmt.Sprintf("id = $%d", len(args)+1)), append(args, params.ID)
	}

	rows, err := pool.Query(ctx, `
		SELECT id, tenant_id, name, description,
		       coalesce(created_at, to_timestamp(0)), coalesce(updated_at, to_timestamp(0)) FROM positions
		WHERE `+strings.Join(where, " AND ")+`
		`+repo.FormatLimitOffset(params.Limit, params.Offset)+`
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	positions := make([]*position.Position, 0)
	for rows.Next() {
		var p models.Position
		if err := rows.Scan(
			&p.ID,
			&p.TenantID,
			&p.Name,
			&p.Description,
			&p.CreatedAt,
			&p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		domainPosition, err := toDomainPosition(&p)
		if err != nil {
			return nil, err
		}
		positions = append(positions, domainPosition)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return positions, nil
}

func (g *GormPositionRepository) Count(ctx context.Context) (int64, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	pool, err := composables.UseTx(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) as count FROM positions WHERE tenant_id = $1
	`, tenantID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (g *GormPositionRepository) GetAll(ctx context.Context) ([]*position.Position, error) {
	return g.GetPaginated(ctx, &position.FindParams{
		Limit: 100000,
	})
}

func (g *GormPositionRepository) GetByID(ctx context.Context, id int64) (*position.Position, error) {
	positions, err := g.GetPaginated(ctx, &position.FindParams{
		ID: id,
	})
	if err != nil {
		return nil, err
	}

	if len(positions) == 0 {
		return nil, ErrPositionNotFound
	}
	return positions[0], nil
}

func (g *GormPositionRepository) Create(ctx context.Context, data *position.Position) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}

	dbRow := toDBPosition(data)

	if err := tx.QueryRow(ctx, `
		INSERT INTO positions (tenant_id, name, description) VALUES ($1, $2, $3) RETURNING id
	`, dbRow.TenantID, dbRow.Name, dbRow.Description).Scan(&data.ID); err != nil {
		return err
	}
	return nil
}

// FindOrCreate implements position.Repository.
func (g *GormPositionRepository) FindOrCreate(ctx context.Context, name string) (*position.Position, bool, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("failed to get tenant from context: %w", err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, false, err
	}
	name = strings.TrimSpace(name)
	find := func() (int64, error) {
		var id int64
		err := tx.QueryRow(ctx, `
			SELECT id FROM positions
			WHERE tenant_id = $1 AND btrim(name, $3::text) = $2::text
			ORDER BY name = $2::text DESC, id
			LIMIT 1`, tenantID, name, nameSpaces).Scan(&id)
		return id, err
	}
	id, err := find()
	if err == nil {
		found, err := g.GetByID(ctx, id)
		return found, false, err
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}
	created := true
	err = tx.QueryRow(ctx, `
		INSERT INTO positions (tenant_id, name) VALUES ($1, $2)
		ON CONFLICT (tenant_id, name) DO NOTHING
		RETURNING id`, tenantID, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// A concurrent transaction created it and has committed.
		created = false
		id, err = find()
	}
	if err != nil {
		return nil, false, err
	}
	found, err := g.GetByID(ctx, id)
	return found, created, err
}

func (g *GormPositionRepository) Update(ctx context.Context, data *position.Position) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	dbRow := toDBPosition(data)

	if _, err := tx.Exec(ctx, `
		UPDATE positions
		SET name = $1, description = $2
		WHERE id = $3`,
		dbRow.Name,
		dbRow.Description,
		dbRow.ID,
	); err != nil {
		return err
	}
	return nil
}

func (g *GormPositionRepository) Delete(ctx context.Context, id int64) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM positions WHERE id = $1`, id); err != nil {
		return err
	}
	return nil
}
