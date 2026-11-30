package persistence

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

func categoryParentConstraint(err error, table string, conflict error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case table + "_parent_fkey", table + "_parent_not_self":
			return conflict
		}
	}
	return err
}

func categoryCondition(column, table string, argIndex int, includeDescendants bool) string {
	exact := fmt.Sprintf("%s = $%d", column, argIndex)
	if !includeDescendants {
		return exact
	}
	return fmt.Sprintf("(%s OR %s IN (SELECT id FROM %s WHERE tenant_id = $1 AND parent_id = $%d))",
		exact, column, table, argIndex)
}
