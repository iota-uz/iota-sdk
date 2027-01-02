// Package persistence provides this package.
package persistence

import (
	"context"
	"fmt"
	"time"

	"github.com/go-faster/errors"
	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence/models"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/mapping"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

var (
	ErrUserNotFound error = serrors.NewNotFound("user not found")
)

const (
	userFindQuery = `
        SELECT
            u.id,
            u.type,
            u.tenant_id,
            u.first_name,
            u.last_name,
            u.middle_name,
            u.email,
            u.phone,
            u.password,
            u.ui_language,
            u.avatar_id,
            u.last_login,
            u.last_ip,
            u.last_action,
            u.created_at,
            u.updated_at,
            u.is_blocked,
            u.block_reason,
            u.blocked_at,
            u.blocked_by,
            u.blocked_by_tenant_id,
            u.two_factor_method,
            u.totp_secret_encrypted,
            u.two_factor_enabled_at,
            u.status,
            u.password_expires_at,
            u.failed_password_attempts
        FROM users u`

	userCountQuery = `SELECT COUNT(u.id) FROM users u`

	userCountByTenantQuery = `SELECT COUNT(*) FROM users WHERE tenant_id = $1`

	userExistsQuery = `SELECT 1 FROM users u`

	userUpdateLastLoginQuery = `UPDATE users SET last_login = NOW() WHERE id = $1 AND tenant_id = $2`

	userUpdateLastActionQuery = `UPDATE users SET last_action = NOW() WHERE id = $1 AND tenant_id = $2`

	userUpdateLastLoginWithoutCtxTenantQuery = `
			UPDATE users
			SET last_login = NOW()
			WHERE id = $1
			  -- Keep tenant scoping explicit even without tenant in context.
			  AND tenant_id = (SELECT tenant_id FROM users WHERE id = $1)
		`

	userUpdateLastActionWithoutCtxTenantQuery = `
			UPDATE users
			SET last_action = NOW()
			WHERE id = $1
			  -- Keep tenant scoping explicit even without tenant in context.
			  AND tenant_id = (SELECT tenant_id FROM users WHERE id = $1)
		`

	userDeleteQuery     = `DELETE FROM users WHERE id = $1 AND tenant_id = $2`
	userRoleDeleteQuery = `DELETE FROM user_roles WHERE user_id = $1`
	userRoleInsertQuery = `INSERT INTO user_roles (user_id, role_id) VALUES`

	userGroupDeleteQuery = `DELETE FROM group_users WHERE user_id = $1`
	userGroupInsertQuery = `INSERT INTO group_users (user_id, group_id) VALUES`

	userPermissionDeleteQuery = `DELETE FROM user_permissions WHERE user_id = $1`
	userPermissionInsertQuery = `INSERT INTO user_permissions (user_id, permission_id) VALUES`

	userRolePermissionsQuery = `
					SELECT p.id, p.name, p.resource, p.action, p.modifier, p.description
					FROM role_permissions rp
					JOIN roles r ON r.id = rp.role_id
					JOIN permissions p ON rp.permission_id = p.id
					WHERE rp.role_id = $1 AND r.tenant_id = $2`

	userPermissionsQuery = `
					SELECT p.id, p.name, p.resource, p.action, p.modifier, p.description
					FROM user_permissions up
					JOIN users u ON u.id = up.user_id
					JOIN permissions p ON up.permission_id = p.id
					WHERE up.user_id = $1 AND u.tenant_id = $2`

	userGroupPermissionsQuery = `
					SELECT DISTINCT p.id, p.name, p.resource, p.action, p.modifier, p.description
					FROM group_users gu
					JOIN user_groups g ON g.id = gu.group_id
					JOIN group_roles gr ON gr.group_id = g.id
					JOIN roles r ON r.id = gr.role_id AND r.tenant_id = g.tenant_id
					JOIN role_permissions rp ON rp.role_id = r.id
					JOIN permissions p ON p.id = rp.permission_id
					WHERE gu.user_id = $1 AND g.tenant_id = $2`

	userRolesQuery = `
					SELECT
						r.id,
						r.type,
						r.tenant_id,
					r.name,
					r.description,
					r.created_at,
					r.updated_at
					FROM user_roles ur
					JOIN roles r ON ur.role_id = r.id
					WHERE ur.user_id = $1 AND r.tenant_id = $2
			`

	userGroupsQuery = `
					SELECT gu.group_id
					FROM group_users gu
					JOIN user_groups g ON g.id = gu.group_id
					WHERE gu.user_id = $1 AND g.tenant_id = $2
			`
)

type PgUserRepository struct {
	uploadRepo upload.Repository
	fieldMap   map[user.Field]string
}

func NewUserRepository(uploadRepo upload.Repository) user.Repository {
	return &PgUserRepository{
		uploadRepo: uploadRepo,
		fieldMap: map[user.Field]string{
			user.FirstNameField:    "u.first_name",
			user.LastNameField:     "u.last_name",
			user.MiddleNameField:   "u.middle_name",
			user.EmailField:        "u.email",
			user.GroupIDField:      "gu.group_id",
			user.RoleIDField:       "ur.role_id",
			user.PhoneField:        "u.phone",
			user.PermissionIDField: "rp.permission_id",
			user.LastLoginField:    "u.last_login",
			user.CreatedAtField:    "u.created_at",
			user.UpdatedAtField:    "u.updated_at",
			user.TenantIDField:     "u.tenant_id",
		},
	}
}

func (g *PgUserRepository) buildUserFilters(ctx context.Context, params *user.FindParams) ([]string, []interface{}, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to get tenant from context")
	}

	where := []string{"u.tenant_id = $1"}
	args := []interface{}{tenantID}

	for _, filter := range params.Filters {
		column, ok := g.fieldMap[filter.Column]
		if !ok {
			return nil, nil, errors.Wrap(fmt.Errorf("unknown filter field: %v", filter.Column), "invalid filter")
		}

		where = append(where, filter.Filter.String(column, len(args)+1))
		args = append(args, filter.Filter.Value()...)
	}

	if params.Search != "" {
		index := len(args) + 1
		where = append(
			where,
			fmt.Sprintf(
				"(u.first_name ILIKE $%d OR u.last_name ILIKE $%d OR u.middle_name ILIKE $%d OR u.email ILIKE $%d OR u.phone ILIKE $%d)",
				index,
				index,
				index,
				index,
				index,
			),
		)
		args = append(args, "%"+params.Search+"%")
	}

	return where, args, nil
}

func (g *PgUserRepository) GetPaginated(ctx context.Context, params *user.FindParams) ([]user.User, error) {
	where, args, err := g.buildUserFilters(ctx, params)
	if err != nil {
		return nil, err
	}

	baseQuery := userFindQuery
	for _, f := range params.Filters {
		if f.Column == user.RoleIDField {
			baseQuery += " JOIN user_roles ur ON u.id = ur.user_id"
		}

		if f.Column == user.GroupIDField {
			baseQuery += " JOIN group_users gu ON u.id = gu.user_id"
		}

		if f.Column == user.PermissionIDField {
			baseQuery += " JOIN role_permissions rp ON ur.role_id = rp.role_id"
		}
	}

	query := repo.Join(
		baseQuery,
		repo.JoinWhere(where...),
		params.SortBy.ToSQL(g.fieldMap),
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)
	users, err := g.queryUsers(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get paginated users")
	}
	return users, nil
}

func (g *PgUserRepository) Count(ctx context.Context, params *user.FindParams) (int64, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, errors.Wrap(err, "failed to get transaction")
	}

	where, args, err := g.buildUserFilters(ctx, params)
	if err != nil {
		return 0, err
	}

	baseQuery := userCountQuery

	for _, f := range params.Filters {
		if f.Column == user.RoleIDField {
			baseQuery += " JOIN user_roles ur ON u.id = ur.user_id"
		}

		if f.Column == user.GroupIDField {
			baseQuery += " JOIN group_users gu ON u.id = gu.user_id"
		}

		if f.Column == user.PermissionIDField {
			baseQuery += " JOIN role_permissions rp ON ur.role_id = rp.role_id"
		}
	}

	query := repo.Join(
		baseQuery,
		repo.JoinWhere(where...),
	)

	var count int64
	err = tx.QueryRow(ctx, query, args...).Scan(&count)
	if err != nil {
		return 0, errors.Wrap(err, "failed to count users")
	}
	return count, nil
}

func (g *PgUserRepository) CountByTenantID(ctx context.Context, tenantID uuid.UUID) (int64, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, errors.Wrap(err, "failed to get transaction")
	}

	var count int64
	err = tx.QueryRow(ctx, userCountByTenantQuery, tenantID).Scan(&count)
	if err != nil {
		return 0, errors.Wrap(err, "failed to count users by tenant ID")
	}
	return count, nil
}

func (g *PgUserRepository) GetAll(ctx context.Context) ([]user.User, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get tenant from context")
	}

	users, err := g.queryUsers(ctx, userFindQuery+" WHERE u.tenant_id = $1", tenantID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get all users")
	}
	return users, nil
}

func (g *PgUserRepository) GetByID(ctx context.Context, id uint) (user.User, error) {
	tenantID, err := composables.UseTenantID(ctx)

	var users []user.User
	if err == nil {
		users, err = g.queryUsers(ctx, userFindQuery+" WHERE u.id = $1 AND u.tenant_id = $2", id, tenantID)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to query user with id: %d", id))
		}
	} else {
		users, err = g.queryUsers(ctx, userFindQuery+" WHERE u.id = $1", id)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to query user with id: %d", id))
		}
	}

	if len(users) == 0 {
		return nil, fmt.Errorf("id: %d: %w", id, ErrUserNotFound)
	}

	return users[0], nil
}

func (g *PgUserRepository) GetByIDs(ctx context.Context, ids []uint) ([]user.User, error) {
	if len(ids) == 0 {
		return []user.User{}, nil
	}

	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get tenant from context")
	}

	users, err := g.queryUsers(ctx, userFindQuery+" WHERE u.id = ANY($1) AND u.tenant_id = $2", ids, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query users by ids")
	}
	return users, nil
}

func (g *PgUserRepository) GetByEmail(ctx context.Context, email string) (user.User, error) {
	tenantID, err := composables.UseTenantID(ctx)
	var users []user.User
	if err == nil {
		// If we have a tenant, use it to filter
		users, err = g.queryUsers(ctx, userFindQuery+" WHERE u.email = $1 AND u.tenant_id = $2", email, tenantID)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to query user with email: %s", email))
		}
	} else {
		// If no tenant in context (like during login), get user by email across all tenants
		users, err = g.queryUsers(ctx, userFindQuery+" WHERE u.email = $1", email)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to query user with email: %s", email))
		}
	}

	if len(users) == 0 {
		return nil, fmt.Errorf("email: %s: %w", email, ErrUserNotFound)
	}

	return users[0], nil
}

func (g *PgUserRepository) GetByPhone(ctx context.Context, phone string) (user.User, error) {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get tenant from context")
	}

	users, err := g.queryUsers(ctx, userFindQuery+" WHERE u.phone = $1 AND u.tenant_id = $2", phone, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to query user with phone: %s", phone))
	}
	if len(users) == 0 {
		return nil, fmt.Errorf("phone: %s: %w", phone, ErrUserNotFound)
	}
	return users[0], nil
}

func (g *PgUserRepository) PhoneExists(ctx context.Context, phone string) (bool, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return false, errors.Wrap(err, "failed to get transaction")
	}

	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return false, errors.Wrap(err, "failed to get tenant from context")
	}
	base := repo.Join(userExistsQuery, "WHERE u.phone = $1 AND u.tenant_id = $2")
	query := repo.Exists(base)

	exists := false
	if err := tx.QueryRow(ctx, query, phone, tenantID).Scan(&exists); err != nil {
		return false, errors.Wrap(err, "checking phone existence failed")
	}
	return exists, nil
}

func (g *PgUserRepository) EmailExists(ctx context.Context, email string) (bool, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return false, errors.Wrap(err, "failed to get transaction")
	}

	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return false, errors.Wrap(err, "failed to get tenant from context")
	}
	base := repo.Join(userExistsQuery, "WHERE u.email = $1 AND u.tenant_id = $2")
	query := repo.Exists(base)

	exists := false
	if err := tx.QueryRow(ctx, query, email, tenantID).Scan(&exists); err != nil {
		return false, errors.Wrap(err, "checking email existence failed")
	}
	return exists, nil
}

func (g *PgUserRepository) Create(ctx context.Context, data user.User) (user.User, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get tenant from context")
	}
	if err := g.validateUserRelations(ctx, data, tenantID, 0); err != nil {
		return nil, err
	}

	dbUser, _ := toDBUser(data)
	dbUser.TenantID = tenantID.String()

	fields := []string{
		"type",
		"tenant_id",
		"first_name",
		"last_name",
		"middle_name",
		"email",
		"phone",
		"password",
		"ui_language",
		"avatar_id",
		"created_at",
		"updated_at",
		"is_blocked",
		"block_reason",
		"blocked_at",
		"blocked_by",
		"blocked_by_tenant_id",
		"two_factor_method",
		"totp_secret_encrypted",
		"two_factor_enabled_at",
		"status",
		"password_expires_at",
		"failed_password_attempts",
	}

	values := []interface{}{
		dbUser.Type,
		dbUser.TenantID,
		dbUser.FirstName,
		dbUser.LastName,
		dbUser.MiddleName,
		dbUser.Email,
		dbUser.Phone,
		dbUser.Password,
		dbUser.UILanguage,
		dbUser.AvatarID,
		dbUser.CreatedAt,
		dbUser.UpdatedAt,
		dbUser.IsBlocked,
		dbUser.BlockReason,
		dbUser.BlockedAt,
		dbUser.BlockedBy,
		dbUser.BlockedByTenantID,
		dbUser.TwoFactorMethod,
		dbUser.TOTPSecretEncrypted,
		dbUser.TwoFactorEnabledAt,
		dbUser.Status,
		dbUser.PasswordExpiresAt,
		dbUser.FailedPasswordAttempts,
	}

	if efs, ok := data.(repo.ExtendedFieldSet); ok {
		fields = append(fields, efs.Fields()...)
		for _, f := range efs.Fields() {
			values = append(values, efs.Value(f))
		}
	}
	q := repo.Insert("users", fields, "id")
	err = tx.QueryRow(ctx, q, values...).Scan(&dbUser.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to insert user")
	}

	if err := g.updateUserRoles(ctx, dbUser.ID, data.Roles()); err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to update roles for user ID: %d", dbUser.ID))
	}

	if err := g.updateUserGroups(ctx, dbUser.ID, data.GroupIDs()); err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to update group IDs for user ID: %d", dbUser.ID))
	}

	if err := g.updateUserPermissions(ctx, dbUser.ID, data.Permissions()); err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to update permissions for user ID: %d", dbUser.ID))
	}

	return g.GetByID(ctx, dbUser.ID)
}

func (g *PgUserRepository) Update(ctx context.Context, data user.User) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get tenant from context")
	}

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get transaction")
	}
	dbUser, _ := toDBUser(data)
	if data.TenantID() != tenantID {
		return errors.New("user tenant does not match context tenant")
	}
	if err := g.validateUserRelations(ctx, data, tenantID, data.ID()); err != nil {
		return err
	}

	fields := []string{
		"first_name",
		"last_name",
		"middle_name",
		"email",
		"phone",
		"ui_language",
		"avatar_id",
		"updated_at",
		"is_blocked",
		"block_reason",
		"blocked_at",
		"blocked_by",
		"blocked_by_tenant_id",
	}

	values := []interface{}{
		dbUser.FirstName,
		dbUser.LastName,
		dbUser.MiddleName,
		dbUser.Email,
		dbUser.Phone,
		dbUser.UILanguage,
		dbUser.AvatarID,
		dbUser.UpdatedAt,
		dbUser.IsBlocked,
		dbUser.BlockReason,
		dbUser.BlockedAt,
		dbUser.BlockedBy,
		dbUser.BlockedByTenantID,
	}

	if dbUser.Password.Valid && dbUser.Password.String != "" {
		fields = append(fields, "password")
		values = append(values, dbUser.Password)
	}

	if efs, ok := data.(repo.ExtendedFieldSet); ok {
		fields = append(fields, efs.Fields()...)
		for _, f := range efs.Fields() {
			values = append(values, efs.Value(f))
		}
	}

	values = append(values, dbUser.ID, tenantID)

	_, err = tx.Exec(ctx, repo.Update("users", fields, fmt.Sprintf("id = $%d AND tenant_id = $%d", len(values)-1, len(values))), values...)

	if err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to update user with ID: %d", dbUser.ID))
	}

	if err := g.updateUserRoles(ctx, data.ID(), data.Roles()); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to update roles for user ID: %d", data.ID()))
	}

	if err := g.updateUserGroups(ctx, data.ID(), data.GroupIDs()); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to update group IDs for user ID: %d", data.ID()))
	}

	if err := g.updateUserPermissions(ctx, data.ID(), data.Permissions()); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to update permissions for user ID: %d", data.ID()))
	}

	return nil
}

func (g *PgUserRepository) UpdatePassword(ctx context.Context, userID uint, passwordHash string, updatedAt time.Time) error {
	const op serrors.Op = "PgUserRepository.UpdatePassword"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE users
		SET password = $1, updated_at = $2
		WHERE id = $3 AND tenant_id = $4`, passwordHash, updatedAt, userID, tenantID)
	if err != nil {
		return serrors.FromDB(op, err)
	}
	if tag.RowsAffected() != 1 {
		return serrors.Wrap(op, ErrUserNotFound)
	}
	return nil
}

// UpdateCredentials stores the password together with the onboarding state
// that governs how that password may be used.
func (g *PgUserRepository) UpdateCredentials(ctx context.Context, data user.User) error {
	const op serrors.Op = "PgUserRepository.UpdateCredentials"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE users
		SET password = $1, status = $2, password_expires_at = $3, failed_password_attempts = $4, updated_at = $5
		WHERE id = $6 AND tenant_id = $7`,
		data.Password(),
		string(data.Status()),
		mapping.ValueToSQLNullTime(data.PasswordExpiresAt()),
		data.FailedPasswordAttempts(),
		data.UpdatedAt(),
		data.ID(),
		tenantID,
	)
	if err != nil {
		return serrors.FromDB(op, err)
	}
	if tag.RowsAffected() != 1 {
		return serrors.Wrap(op, ErrUserNotFound)
	}
	return nil
}

// ReserveTemporaryPasswordAttempt atomically claims one of the limited
// attempts against the given temporary password hash. It reports false once
// the attempts are exhausted or the password has been replaced.
func (g *PgUserRepository) ReserveTemporaryPasswordAttempt(ctx context.Context, userID uint, passwordHash string, limit int) (bool, error) {
	const op serrors.Op = "PgUserRepository.ReserveTemporaryPasswordAttempt"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE users
		SET failed_password_attempts = failed_password_attempts + 1
		WHERE id = $1 AND tenant_id = $2 AND password = $3 AND password_expires_at IS NOT NULL AND failed_password_attempts < $4`,
		userID, tenantID, passwordHash, limit)
	if err != nil {
		return false, serrors.FromDB(op, err)
	}
	return tag.RowsAffected() == 1, nil
}

// ReleaseTemporaryPasswordAttempt returns an attempt claimed by a correct
// temporary password.
func (g *PgUserRepository) ReleaseTemporaryPasswordAttempt(ctx context.Context, userID uint) error {
	const op serrors.Op = "PgUserRepository.ReleaseTemporaryPasswordAttempt"
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if err := g.execQuery(ctx, `
		UPDATE users
		SET failed_password_attempts = GREATEST(failed_password_attempts - 1, 0)
		WHERE id = $1 AND tenant_id = $2 AND password_expires_at IS NOT NULL`, userID, tenantID); err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func (g *PgUserRepository) UpdateLastLogin(ctx context.Context, id uint) error {
	// First check if we have a tenant in context
	tenantID, err := composables.UseTenantID(ctx)

	// If tenant exists in context, use it
	if err == nil {
		if err := g.execQuery(ctx, userUpdateLastLoginQuery, id, tenantID); err != nil {
			return errors.Wrap(err, fmt.Sprintf("failed to update last login for user ID: %d", id))
		}
		return nil
	}

	// If no tenant exists in context, update using tenant derived from the same user row.
	if err := g.execQuery(ctx, userUpdateLastLoginWithoutCtxTenantQuery, id); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to update last login for user ID: %d", id))
	}
	return nil
}

func (g *PgUserRepository) UpdateLastAction(ctx context.Context, id uint) error {
	// First check if we have a tenant in context
	tenantID, err := composables.UseTenantID(ctx)

	// If tenant exists in context, use it
	if err == nil {
		if err := g.execQuery(ctx, userUpdateLastActionQuery, id, tenantID); err != nil {
			return errors.Wrap(err, fmt.Sprintf("failed to update last action for user ID: %d", id))
		}
		return nil
	}

	// If no tenant exists in context, update using tenant derived from the same user row.
	if err := g.execQuery(ctx, userUpdateLastActionWithoutCtxTenantQuery, id); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to update last action for user ID: %d", id))
	}
	return nil
}

func (g *PgUserRepository) Update2FASettings(ctx context.Context, userID uint, dto user.Update2FADTO) error {
	const op serrors.Op = "PgUserRepository.Update2FASettings"

	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	query := `
		UPDATE users
		SET two_factor_method = $1,
			totp_secret_encrypted = $2,
			two_factor_enabled_at = $3
		WHERE id = $4 AND tenant_id = $5`

	_, err = tx.Exec(
		ctx,
		query,
		string(dto.Method),
		dto.TOTPSecretEncrypted,
		dto.EnabledAt,
		userID,
		tenantID.String(),
	)

	if err != nil {
		return serrors.FromDB(op, err)
	}

	return nil
}

func (g *PgUserRepository) Delete(ctx context.Context, id uint) error {
	tenantID, err := composables.UseTenantID(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get tenant from context")
	}
	if _, err := g.GetByID(ctx, id); err != nil {
		return err
	}

	if err := g.execQuery(ctx, userRoleDeleteQuery, id); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to delete roles for user ID: %d", id))
	}
	if err := g.execQuery(ctx, userGroupDeleteQuery, id); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to delete groups for user ID: %d", id))
	}
	if err := g.execQuery(ctx, userPermissionDeleteQuery, id); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to delete permissions for user ID: %d", id))
	}
	if err := g.execQuery(ctx, userDeleteQuery, id, tenantID); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to delete user with ID: %d", id))
	}
	return nil
}

func (g *PgUserRepository) queryUsers(ctx context.Context, query string, args ...interface{}) ([]user.User, error) {
	const op serrors.Op = "PgUserRepository.queryUsers"
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query")
	}
	defer rows.Close()

	var users []*models.User
	for rows.Next() {
		var u models.User

		if err := rows.Scan(
			&u.ID,
			&u.Type,
			&u.TenantID,
			&u.FirstName,
			&u.LastName,
			&u.MiddleName,
			&u.Email,
			&u.Phone,
			&u.Password,
			&u.UILanguage,
			&u.AvatarID,
			&u.LastLogin,
			&u.LastIP,
			&u.LastAction,
			&u.CreatedAt,
			&u.UpdatedAt,
			&u.IsBlocked,
			&u.BlockReason,
			&u.BlockedAt,
			&u.BlockedBy,
			&u.BlockedByTenantID,
			&u.TwoFactorMethod,
			&u.TOTPSecretEncrypted,
			&u.TwoFactorEnabledAt,
			&u.Status,
			&u.PasswordExpiresAt,
			&u.FailedPasswordAttempts,
		); err != nil {
			return nil, errors.Wrap(err, "failed to scan user row")
		}
		users = append(users, &u)
	}

	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "row iteration error")
	}

	entities := make([]user.User, 0, len(users))
	for _, u := range users {
		roles, err := g.userRoles(ctx, u.ID, u.TenantID)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to get roles for user ID: %d", u.ID))
		}

		groupIDs, err := g.userGroupIDs(ctx, u.ID, u.TenantID)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to get group IDs for user ID: %d", u.ID))
		}

		userPermissions, err := g.userPermissions(ctx, u.ID, u.TenantID)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to get permissions for user ID: %d", u.ID))
		}

		groupPermissions, err := g.userGroupPermissions(ctx, u.ID, u.TenantID)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to get group permissions for user ID: %d", u.ID))
		}

		var avatar upload.Upload
		if u.AvatarID.Valid {
			tenantID, parseErr := uuid.Parse(u.TenantID)
			if parseErr != nil {
				return nil, serrors.Wrap(op, fmt.Errorf("failed to parse tenant of user ID: %d: %w", u.ID, parseErr))
			}
			// Sign-in and session lookups run before the context has a tenant.
			avatar, err = g.uploadRepo.GetByID(composables.WithTenantID(ctx, tenantID), uint(u.AvatarID.Int32))
			if err != nil && !errors.Is(err, ErrUploadNotFound) {
				return nil, errors.Wrap(err, fmt.Sprintf("failed to get avatar for user ID: %d", u.ID))
			}
		}

		var domainUser user.User
		if avatar != nil {
			domainUser, err = ToDomainUser(u, ToDBUpload(avatar), roles, groupIDs, userPermissions, groupPermissions)
		} else {
			domainUser, err = ToDomainUser(u, nil, roles, groupIDs, userPermissions, groupPermissions)
		}
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to convert user ID: %d to domain entity", u.ID))
		}
		entities = append(entities, domainUser)
	}

	return entities, nil
}

func (g *PgUserRepository) rolePermissions(ctx context.Context, roleID uint, tenantID string) ([]*models.Permission, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, userRolePermissionsQuery, roleID, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to query permissions for role ID: %d", roleID))
	}
	defer rows.Close()

	var permissions []*models.Permission
	for rows.Next() {
		var p models.Permission
		if err := rows.Scan(
			&p.ID,
			&p.Name,
			&p.Resource,
			&p.Action,
			&p.Modifier,
			&p.Description,
		); err != nil {
			return nil, errors.Wrap(err, "failed to scan permission row")
		}
		permissions = append(permissions, &p)
	}

	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "row iteration error")
	}

	return permissions, nil
}

func (g *PgUserRepository) userRoles(ctx context.Context, userID uint, tenantID string) ([]role.Role, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, userRolesQuery, userID, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to query roles for user ID: %d", userID))
	}
	defer rows.Close()

	var roles []*models.Role
	for rows.Next() {
		var r models.Role
		if err := rows.Scan(
			&r.ID,
			&r.Type,
			&r.TenantID,
			&r.Name,
			&r.Description,
			&r.CreatedAt,
			&r.UpdatedAt,
		); err != nil {
			return nil, errors.Wrap(err, "failed to scan role row")
		}
		roles = append(roles, &r)
	}

	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "row iteration error")
	}

	entities := make([]role.Role, 0, len(roles))
	for _, r := range roles {
		permissions, err := g.rolePermissions(ctx, r.ID, tenantID)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to get permissions for role ID: %d", r.ID))
		}
		entity, err := toDomainRole(r, permissions)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to convert role ID: %d to domain entity", r.ID))
		}
		entities = append(entities, entity)
	}

	return entities, nil
}

func (g *PgUserRepository) userGroupIDs(ctx context.Context, userID uint, tenantID string) ([]uuid.UUID, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, userGroupsQuery, userID, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to query group IDs for user ID: %d", userID))
	}
	defer rows.Close()

	var groupIDs []uuid.UUID
	for rows.Next() {
		var groupIDStr string
		if err := rows.Scan(&groupIDStr); err != nil {
			return nil, errors.Wrap(err, "failed to scan group ID")
		}

		groupID, err := uuid.Parse(groupIDStr)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to parse group ID: %s", groupIDStr))
		}

		groupIDs = append(groupIDs, groupID)
	}

	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "row iteration error")
	}

	return groupIDs, nil
}

func (g *PgUserRepository) userPermissions(ctx context.Context, userID uint, tenantID string) ([]permission.Permission, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, userPermissionsQuery, userID, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to query permissions for user ID: %d", userID))
	}
	defer rows.Close()

	var permissions []*models.Permission
	for rows.Next() {
		var p models.Permission
		if err := rows.Scan(
			&p.ID,
			&p.Name,
			&p.Resource,
			&p.Action,
			&p.Modifier,
			&p.Description,
		); err != nil {
			return nil, errors.Wrap(err, "failed to scan permission row")
		}
		permissions = append(permissions, &p)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "row iteration error")
	}

	domainPermissions := make([]permission.Permission, 0, len(permissions))
	for _, p := range permissions {
		domainPerm, err := toDomainPermission(p)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to convert permission ID: %s to domain entity", p.ID))
		}
		domainPermissions = append(domainPermissions, domainPerm)
	}
	return domainPermissions, nil
}

func (g *PgUserRepository) userGroupPermissions(ctx context.Context, userID uint, tenantID string) ([]permission.Permission, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, userGroupPermissionsQuery, userID, tenantID)
	if err != nil {
		return nil, errors.Wrap(err, fmt.Sprintf("failed to query group permissions for user ID: %d", userID))
	}
	defer rows.Close()

	result := make([]permission.Permission, 0)
	for rows.Next() {
		var p models.Permission
		if err := rows.Scan(&p.ID, &p.Name, &p.Resource, &p.Action, &p.Modifier, &p.Description); err != nil {
			return nil, errors.Wrap(err, "failed to scan group permission row")
		}
		domainPermission, err := toDomainPermission(&p)
		if err != nil {
			return nil, errors.Wrap(err, fmt.Sprintf("failed to convert permission ID: %s", p.ID))
		}
		result = append(result, domainPermission)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "row iteration error")
	}
	return result, nil
}

func (g *PgUserRepository) execQuery(ctx context.Context, query string, args ...interface{}) error {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get transaction")
	}
	_, err = tx.Exec(ctx, query, args...)
	if err != nil {
		return errors.Wrap(err, "failed to execute query")
	}
	return nil
}

func (g *PgUserRepository) updateUserRoles(ctx context.Context, userID uint, roles []role.Role) error {
	if err := g.execQuery(ctx, userRoleDeleteQuery, userID); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to delete existing roles for user ID: %d", userID))
	}

	if len(roles) == 0 {
		return nil
	}

	values := make([][]interface{}, 0, len(roles)*2)
	for _, r := range roles {
		values = append(values, []interface{}{userID, r.ID()})
	}
	q, args := repo.BatchInsertQueryN(userRoleInsertQuery, values)
	if err := g.execQuery(ctx, q, args...); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to insert roles for user ID: %d", userID))
	}
	return nil
}

func (g *PgUserRepository) updateUserGroups(ctx context.Context, userID uint, groupIDs []uuid.UUID) error {
	if err := g.execQuery(ctx, userGroupDeleteQuery, userID); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to delete existing groups for user ID: %d", userID))
	}

	if len(groupIDs) == 0 {
		return nil
	}

	values := make([][]interface{}, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		values = append(values, []interface{}{userID, groupID.String()})
	}
	q, args := repo.BatchInsertQueryN(userGroupInsertQuery, values)
	if err := g.execQuery(ctx, q, args...); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to insert groups for user ID: %d", userID))
	}
	return nil
}

func (g *PgUserRepository) updateUserPermissions(ctx context.Context, userID uint, permissions []permission.Permission) error {
	if err := g.execQuery(ctx, userPermissionDeleteQuery, userID); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to delete existing permissions for user ID: %d", userID))
	}
	if len(permissions) == 0 {
		return nil
	}
	values := make([][]interface{}, 0, len(permissions))
	for _, perm := range permissions {
		values = append(values, []interface{}{userID, perm.ID()})
	}
	q, args := repo.BatchInsertQueryN(userPermissionInsertQuery, values)
	if err := g.execQuery(ctx, q, args...); err != nil {
		return errors.Wrap(err, fmt.Sprintf("failed to insert permissions for user ID: %d", userID))
	}
	return nil
}

func (g *PgUserRepository) validateUserRelations(ctx context.Context, entity user.User, tenantID uuid.UUID, existingUserID uint) error {
	if err := validateUniqueRoles(entity.Roles(), tenantID); err != nil {
		return err
	}
	if err := validateUniqueGroups(entity.GroupIDs()); err != nil {
		return err
	}
	if err := validateUniquePermissions(entity.Permissions()); err != nil {
		return err
	}

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return err
	}
	if id := entity.AvatarID(); id != 0 {
		files, err := g.uploadRepo.GetByIDs(composables.WithTenantID(ctx, tenantID), []uint{id})
		if err != nil {
			return err
		}
		if len(files) != 1 {
			return upload.ErrAvatarType
		}
		// The repository has no storage: the type sniffed when the upload was
		// stored decides, which is enough for the raster-image profile. The
		// served path decides, not the display name of an upload the avatar's
		// bytes were deduplicated onto.
		if err := upload.DefaultPolicy().CheckServed(upload.ProfileRasterImage, files[0], nil); err != nil {
			if existingUserID == 0 {
				return err
			}
			// Keep legacy avatars usable while unrelated profile fields are edited.
			var unchanged bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE tenant_id = $1 AND id = $2 AND avatar_id = $3)", tenantID, existingUserID, id).Scan(&unchanged); err != nil {
				return err
			}
			if !unchanged {
				return upload.ErrAvatarType
			}
		}
	}
	roleIDs := make([]int32, 0, len(entity.Roles()))
	for _, candidate := range entity.Roles() {
		roleIDs = append(roleIDs, int32(candidate.ID()))
	}
	if len(roleIDs) > 0 {
		var count int
		if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM roles WHERE tenant_id = $1 AND id = ANY($2::int[])", tenantID, roleIDs).Scan(&count); err != nil {
			return err
		}
		if count != len(roleIDs) {
			return errors.New("user contains an invalid or cross-tenant role")
		}
	}

	if len(entity.GroupIDs()) > 0 {
		var count int
		if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM user_groups WHERE tenant_id = $1 AND id = ANY($2::uuid[])", tenantID, entity.GroupIDs()).Scan(&count); err != nil {
			return err
		}
		if count != len(entity.GroupIDs()) {
			return errors.New("user contains an invalid or cross-tenant group")
		}
	}

	permissionIDs := make([]uuid.UUID, 0, len(entity.Permissions()))
	for _, candidate := range entity.Permissions() {
		permissionIDs = append(permissionIDs, candidate.ID())
	}
	if len(permissionIDs) > 0 {
		var count int
		if err := tx.QueryRow(ctx, "SELECT COUNT(*) FROM permissions WHERE id = ANY($1::uuid[])", permissionIDs).Scan(&count); err != nil {
			return err
		}
		if count != len(permissionIDs) {
			return errors.New("user contains an invalid permission")
		}
	}
	return nil
}

func validateUniqueRoles(roles []role.Role, tenantID uuid.UUID) error {
	seen := make(map[uint]struct{}, len(roles))
	for _, candidate := range roles {
		if candidate == nil || candidate.ID() == 0 || candidate.TenantID() != tenantID {
			return errors.New("user contains an invalid or cross-tenant role")
		}
		if _, ok := seen[candidate.ID()]; ok {
			return errors.New("user contains a duplicate role")
		}
		seen[candidate.ID()] = struct{}{}
	}
	return nil
}

func validateUniqueGroups(groupIDs []uuid.UUID) error {
	seen := make(map[uuid.UUID]struct{}, len(groupIDs))
	for _, id := range groupIDs {
		if id == uuid.Nil {
			return errors.New("user contains an invalid group")
		}
		if _, ok := seen[id]; ok {
			return errors.New("user contains a duplicate group")
		}
		seen[id] = struct{}{}
	}
	return nil
}

func validateUniquePermissions(permissions []permission.Permission) error {
	seen := make(map[uuid.UUID]struct{}, len(permissions))
	for _, candidate := range permissions {
		if candidate == nil || candidate.ID() == uuid.Nil {
			return errors.New("user contains an invalid permission")
		}
		if _, ok := seen[candidate.ID()]; ok {
			return errors.New("user contains a duplicate permission")
		}
		seen[candidate.ID()] = struct{}{}
	}
	return nil
}
