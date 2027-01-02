// Package persistence provides this package.
package persistence

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/iota-uz/iota-sdk/modules/hrm/domain/aggregates/employee"
	"github.com/iota-uz/iota-sdk/modules/hrm/domain/entities/position"
	"github.com/iota-uz/iota-sdk/modules/hrm/infrastructure/persistence/models"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"

	"github.com/go-faster/errors"
)

var (
	ErrEmployeeNotFound = errors.New("employee not found")
)

const (
	employeeFindQuery = `
		SELECT e.id,
		       e.tenant_id,
		       e.first_name,
		       e.last_name,
		       e.middle_name,
		       e.email,
		       e.phone,
		       e.salary,
		       e.salary_currency_id,
		       e.hourly_rate,
		       e.coefficient,
		       e.avatar_id,
		       e.level,
		       e.employment_status,
		       e.created_at,
		       e.updated_at,
		       em.primary_language,
		       em.secondary_language,
		       em.tin,
		       em.notes,
		       em.birth_date,
		       em.hire_date,
		       em.resignation_date
		  FROM employees e
		       LEFT JOIN employee_meta em ON e.id = em.employee_id`
	employeeCountQuery  = `SELECT COUNT(*) as count FROM employees WHERE tenant_id = $1`
	employeeInsertQuery = `
		INSERT INTO employees (
			tenant_id, first_name, last_name, middle_name, email, phone, salary, salary_currency_id,
			hourly_rate, coefficient, avatar_id, created_at, updated_at,
			level, employment_status
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) RETURNING id`
	employeeMetaInsertQuery = `
		INSERT INTO employee_meta (
			employee_id,
			primary_language,
			secondary_language,
			tin,
			pin,
			notes,
			birth_date,
			hire_date,
			resignation_date
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	employeeUpdateQuery = `
		UPDATE employees
		   SET first_name = $1, last_name = $2, middle_name = $3, email = $4, phone = $5,
		       salary = $6, salary_currency_id = $7, hourly_rate = $8, coefficient = $9,
		       avatar_id = $10, updated_at = $11, level = $12, employment_status = $13
		WHERE id = $14 AND tenant_id = $15`

	employeeUpdateMetaQuery = `
		UPDATE employee_meta
		   SET primary_language = $1, secondary_language = $2, tin = $3, notes = $4,
		       birth_date = $5, hire_date = $6, resignation_date = $7
		WHERE employee_id = $8`

	employeePositionsQuery = `
		SELECT ep.employee_id, p.id, p.tenant_id, p.name, p.description,
		       coalesce(p.created_at, to_timestamp(0)), coalesce(p.updated_at, to_timestamp(0))
		  FROM employee_positions ep
		       JOIN employees e ON e.id = ep.employee_id
		       JOIN positions p ON p.id = ep.position_id AND p.tenant_id = e.tenant_id
		 WHERE ep.employee_id = ANY($1)
		 ORDER BY ep.employee_id, p.id`
	employeePositionsKnownQuery  = `SELECT COUNT(*) FROM positions WHERE tenant_id = $1 AND id = ANY($2)`
	employeePositionsDeleteQuery = `
		DELETE FROM employee_positions ep
		 USING employees e
		 WHERE e.id = ep.employee_id AND e.id = $1 AND e.tenant_id = $2 AND ep.position_id <> ALL($3)`
	employeePositionsInsertQuery = `
		INSERT INTO employee_positions (employee_id, position_id)
		SELECT e.id, p.id
		  FROM employees e
		       JOIN positions p ON p.tenant_id = e.tenant_id
		 WHERE e.id = $1 AND e.tenant_id = $2 AND p.id = ANY($3)
		ON CONFLICT DO NOTHING`

	employeeDeleteQuery     = `DELETE FROM employees WHERE id = $1 AND tenant_id = $2`
	employeeMetaDeleteQuery = `DELETE FROM employee_meta WHERE employee_id = $1`
)

type GormEmployeeRepository struct{}

func NewEmployeeRepository() employee.Repository {
	return &GormEmployeeRepository{}
}

func (g *GormEmployeeRepository) GetPaginated(ctx context.Context, params *employee.FindParams) ([]employee.Employee, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	var args []interface{}
	where := []string{"e.tenant_id = $1"}
	args = append(args, tenantID)

	if params.Query != "" && params.Field != "" {
		where = append(where, fmt.Sprintf("e.%s::VARCHAR ILIKE $%d", params.Field, len(args)+1))
		args = append(args, "%"+params.Query+"%")
	}

	switch params.Status {
	case employee.StatusActive:
		where = append(where, "em.resignation_date IS NULL")
	case employee.StatusFormer:
		where = append(where, "em.resignation_date IS NOT NULL")
	}

	q := repo.Join(
		employeeFindQuery,
		repo.JoinWhere(where...),
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)
	return g.queryEmployees(ctx, q, args...)
}

func (g *GormEmployeeRepository) Count(ctx context.Context) (int64, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := tx.QueryRow(ctx, employeeCountQuery, tenantID).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (g *GormEmployeeRepository) GetAll(ctx context.Context) ([]employee.Employee, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}
	return g.queryEmployees(ctx, repo.Join(employeeFindQuery, "WHERE e.tenant_id = $1"), tenantID)
}

// LockByID implements employee.Repository.
func (g *GormEmployeeRepository) LockByID(ctx context.Context, id uint) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return fmt.Errorf("failed to get tenant from context: %w", err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return fmt.Errorf("failed to get transaction: %w", err)
	}
	var locked uint
	err = tx.QueryRow(ctx, "SELECT id FROM employees WHERE id = $1 AND tenant_id = $2 FOR UPDATE", id, tenantID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrEmployeeNotFound
	}
	return err
}

func (g *GormEmployeeRepository) GetByID(ctx context.Context, id uint) (employee.Employee, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}
	employees, err := g.queryEmployees(ctx, repo.Join(employeeFindQuery, "WHERE e.id = $1 AND e.tenant_id = $2"), id, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get employee by id")
	}
	if len(employees) == 0 {
		return nil, ErrEmployeeNotFound
	}
	return employees[0], nil
}

func (g *GormEmployeeRepository) Create(ctx context.Context, data employee.Employee) (employee.Employee, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get tenant from context: %w", err)
	}

	dbEmployee, dbMeta := toDBEmployee(data)
	dbEmployee.TenantID = tenantID.String() // Set tenant ID from context

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}
	row := tx.QueryRow(
		ctx,
		employeeInsertQuery,
		dbEmployee.TenantID,
		dbEmployee.FirstName,
		dbEmployee.LastName,
		dbEmployee.MiddleName,
		dbEmployee.Email,
		dbEmployee.Phone,
		dbEmployee.Salary,
		dbEmployee.SalaryCurrencyID,
		dbEmployee.HourlyRate,
		dbEmployee.Coefficient,
		dbEmployee.AvatarID,
		dbEmployee.CreatedAt,
		dbEmployee.UpdatedAt,
		dbEmployee.Level,
		dbEmployee.EmploymentStatus,
	)
	var id uint
	if err := row.Scan(&id); err != nil {
		return nil, errors.Wrap(err, "failed to create employee")
	}
	if _, err := tx.Exec(ctx, employeeMetaInsertQuery,
		id,
		dbMeta.PrimaryLanguage,
		dbMeta.SecondaryLanguage,
		dbMeta.Tin,
		dbMeta.Pin,
		dbMeta.Notes,
		dbMeta.BirthDate,
		dbMeta.HireDate,
		dbMeta.ResignationDate,
	); err != nil {
		return nil, errors.Wrap(err, "failed to create employee meta")
	}
	if err := savePositions(ctx, tenantID, id, data.Positions()); err != nil {
		return nil, err
	}
	return g.GetByID(ctx, id)
}

func (g *GormEmployeeRepository) Update(ctx context.Context, data employee.Employee) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return fmt.Errorf("failed to get tenant from context: %w", err)
	}

	dbEmployee, dbMeta := toDBEmployee(data)
	if err := g.execQuery(
		ctx,
		employeeUpdateQuery,
		dbEmployee.FirstName,
		dbEmployee.LastName,
		dbEmployee.MiddleName,
		dbEmployee.Email,
		dbEmployee.Phone,
		dbEmployee.Salary,
		dbEmployee.SalaryCurrencyID,
		dbEmployee.HourlyRate,
		dbEmployee.Coefficient,
		dbEmployee.AvatarID,
		dbEmployee.UpdatedAt,
		dbEmployee.Level,
		dbEmployee.EmploymentStatus,
		dbEmployee.ID,
		tenantID,
	); err != nil {
		return err
	}
	if err := savePositions(ctx, tenantID, dbEmployee.ID, data.Positions()); err != nil {
		return err
	}
	return g.execQuery(
		ctx,
		employeeUpdateMetaQuery,
		dbMeta.PrimaryLanguage,
		dbMeta.SecondaryLanguage,
		dbMeta.Tin,
		dbMeta.Notes,
		dbMeta.BirthDate,
		dbMeta.HireDate,
		dbMeta.ResignationDate,
		dbEmployee.ID,
	)
}

func (g *GormEmployeeRepository) Delete(ctx context.Context, id uint) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return fmt.Errorf("failed to get tenant from context: %w", err)
	}

	if err := g.execQuery(ctx, employeeMetaDeleteQuery, id); err != nil {
		return err
	}
	return g.execQuery(ctx, employeeDeleteQuery, id, tenantID)
}

func (g *GormEmployeeRepository) queryEmployees(ctx context.Context, query string, args ...interface{}) ([]employee.Employee, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type employeeRecord struct {
		row  models.Employee
		meta models.EmployeeMeta
	}
	var records []employeeRecord
	for rows.Next() {
		var employeeRow models.Employee
		var metaRow models.EmployeeMeta
		if err := rows.Scan(
			&employeeRow.ID,
			&employeeRow.TenantID,
			&employeeRow.FirstName,
			&employeeRow.LastName,
			&employeeRow.MiddleName,
			&employeeRow.Email,
			&employeeRow.Phone,
			&employeeRow.Salary,
			&employeeRow.SalaryCurrencyID,
			&employeeRow.HourlyRate,
			&employeeRow.Coefficient,
			&employeeRow.AvatarID,
			&employeeRow.Level,
			&employeeRow.EmploymentStatus,
			&employeeRow.CreatedAt,
			&employeeRow.UpdatedAt,
			&metaRow.PrimaryLanguage,
			&metaRow.SecondaryLanguage,
			&metaRow.Tin,
			&metaRow.Notes,
			&metaRow.BirthDate,
			&metaRow.HireDate,
			&metaRow.ResignationDate,
		); err != nil {
			return nil, err
		}
		records = append(records, employeeRecord{row: employeeRow, meta: metaRow})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(records))
	for _, r := range records {
		ids = append(ids, int64(r.row.ID))
	}
	positions, err := queryEmployeePositions(ctx, ids)
	if err != nil {
		return nil, err
	}
	employees := make([]employee.Employee, 0, len(records))
	for _, r := range records {
		held := positions[r.row.ID]
		if held == nil {
			held = []*position.Position{}
		}
		employeeEntity, err := toDomainEmployee(&r.row, &r.meta, held)
		if err != nil {
			return nil, err
		}
		employees = append(employees, employeeEntity)
	}
	return employees, nil
}

func queryEmployeePositions(ctx context.Context, employeeIDs []int64) (map[uint][]*position.Position, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, employeePositionsQuery, employeeIDs)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get employee positions")
	}
	defer rows.Close()
	positions := make(map[uint][]*position.Position)
	for rows.Next() {
		var employeeID uint
		var row models.Position
		if err := rows.Scan(&employeeID, &row.ID, &row.TenantID, &row.Name, &row.Description, &row.CreatedAt, &row.UpdatedAt); err != nil {
			return nil, err
		}
		p, err := toDomainPosition(&row)
		if err != nil {
			return nil, err
		}
		positions[employeeID] = append(positions[employeeID], p)
	}
	return positions, rows.Err()
}

// savePositions makes positions the positions the employee holds and refuses
// one of another tenant. Nil positions are unknown, the stored ones stay.
func savePositions(ctx context.Context, tenantID uuid.UUID, employeeID uint, positions []*position.Position) error {
	if positions == nil {
		return nil
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(positions))
	for _, p := range positions {
		if !slices.Contains(ids, int64(p.ID)) {
			ids = append(ids, int64(p.ID))
		}
	}
	var known int
	if err := tx.QueryRow(ctx, employeePositionsKnownQuery, tenantID, ids).Scan(&known); err != nil {
		return errors.Wrap(err, "failed to check employee positions")
	}
	if known != len(ids) {
		return employee.ErrInvalidPosition
	}
	if _, err := tx.Exec(ctx, employeePositionsDeleteQuery, employeeID, tenantID, ids); err != nil {
		return errors.Wrap(err, "failed to remove employee positions")
	}
	if _, err := tx.Exec(ctx, employeePositionsInsertQuery, employeeID, tenantID, ids); err != nil {
		return errors.Wrap(err, "failed to save employee positions")
	}
	return nil
}

func (g *GormEmployeeRepository) execQuery(ctx context.Context, query string, args ...interface{}) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, query, args...)
	return err
}
