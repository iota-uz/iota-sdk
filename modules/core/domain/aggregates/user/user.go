// Package user provides this package.
package user

import (
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/phone"
	"github.com/iota-uz/iota-sdk/pkg/twofactor"
	"github.com/iota-uz/utils/sequence"

	"golang.org/x/crypto/bcrypt"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/role"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
)

type Type string
type Option func(u *user)

const (
	TypeSystem     Type = "system"
	TypeUser       Type = "user"
	TypeSuperAdmin Type = "superadmin"
	// TypeStaff is an employee of a host that keeps employees and clients
	// apart; TypeUser is then an account not classified yet. The host widens
	// users_type_check in its own migration before it stores this type.
	TypeStaff Type = "staff"
)

// WorkerTypes are the types of the people who work in the system: they receive
// notifications and live updates and may own automations.
func WorkerTypes() []Type {
	return []Type{TypeUser, TypeStaff}
}

// IsWorker reports whether t is one of WorkerTypes.
func (t Type) IsWorker() bool {
	return slices.Contains(WorkerTypes(), t)
}

// --- Option setters ---

func WithID(id uint) Option {
	return func(u *user) {
		u.id = id
	}
}

func WithType(type_ Type) Option {
	return func(u *user) {
		u.type_ = type_
	}
}

func WithTenantID(id uuid.UUID) Option {
	return func(u *user) {
		u.tenantID = id
	}
}

func WithMiddleName(middleName string) Option {
	return func(u *user) {
		u.middleName = middleName
	}
}

func WithPassword(password string) Option {
	return func(u *user) {
		u.password = password
	}
}

func WithAvatar(avatar upload.Upload) Option {
	return func(u *user) {
		u.avatar = avatar
		if avatar != nil {
			u.avatarID = avatar.ID()
		}
	}
}

func WithAvatarID(id uint) Option {
	return func(u *user) {
		u.avatarID = id
	}
}

func WithRoles(roles []role.Role) Option {
	return func(u *user) {
		u.roles = roles
	}
}

func WithGroupIDs(groupIDs []uuid.UUID) Option {
	return func(u *user) {
		u.groupIDs = groupIDs
	}
}

func WithPermissions(permissions []permission.Permission) Option {
	return func(u *user) {
		u.permissions = permissions
	}
}

// WithGroupPermissions supplies permissions inherited from the user's groups.
// They remain separate from direct permissions so editing a user cannot turn
// inherited grants into direct ones.
func WithGroupPermissions(permissions []permission.Permission) Option {
	return func(u *user) {
		u.groupPermissions = permissions
	}
}

func WithLastIP(ip string) Option {
	return func(u *user) {
		u.lastIP = ip
	}
}

func WithLastLogin(t time.Time) Option {
	return func(u *user) {
		u.lastLogin = t
	}
}

func WithLastAction(t time.Time) Option {
	return func(u *user) {
		u.lastAction = t
	}
}

func WithCreatedAt(t time.Time) Option {
	return func(u *user) {
		u.createdAt = t
	}
}

func WithUpdatedAt(t time.Time) Option {
	return func(u *user) {
		u.updatedAt = t
	}
}

func WithPhone(p phone.Phone) Option {
	return func(u *user) {
		u.phone = p
	}
}

func WithIsBlocked(blocked bool) Option {
	return func(u *user) {
		u.isBlocked = blocked
	}
}

func WithBlockReason(reason string) Option {
	return func(u *user) {
		u.blockReason = reason
	}
}

func WithBlockedAt(t time.Time) Option {
	return func(u *user) {
		u.blockedAt = t
	}
}

func WithBlockedBy(userID uint) Option {
	return func(u *user) {
		u.blockedBy = userID
	}
}

func WithBlockedByTenantID(tenantID uuid.UUID) Option {
	return func(u *user) {
		u.blockedByTenantID = tenantID
	}
}

func WithStatus(status Status) Option {
	return func(u *user) {
		u.status = status
	}
}

func WithPasswordExpiresAt(t time.Time) Option {
	return func(u *user) {
		u.passwordExpiresAt = t
	}
}

func WithFailedPasswordAttempts(attempts int) Option {
	return func(u *user) {
		u.failedPasswordAttempts = attempts
	}
}

func WithTwoFactorMethod(method twofactor.Method) Option {
	return func(u *user) {
		u.twoFactorMethod = method
	}
}

func WithTwoFactorEnabledAt(t time.Time) Option {
	return func(u *user) {
		u.twoFactorEnabledAt = t
	}
}

func WithTOTPSecretEncrypted(secret string) Option {
	return func(u *user) {
		u.totpSecretEncrypted = secret
	}
}

// ---- Interfaces ----

type User interface {
	ID() uint
	Type() Type
	TenantID() uuid.UUID
	FirstName() string
	LastName() string
	MiddleName() string
	Password() string
	Email() internet.Email
	Phone() phone.Phone
	AvatarID() uint
	Avatar() upload.Upload
	LastIP() string
	UILanguage() UILanguage
	Roles() []role.Role
	GroupIDs() []uuid.UUID
	Permissions() []permission.Permission
	LastLogin() time.Time
	LastAction() time.Time
	CreatedAt() time.Time
	UpdatedAt() time.Time
	TwoFactorMethod() twofactor.Method
	TwoFactorEnabledAt() time.Time
	TOTPSecretEncrypted() string

	Events() []interface{}

	Can(perm permission.Permission) bool
	CanUpdate() bool
	CanDelete() bool

	CheckPassword(password string) bool
	Has2FAEnabled() bool

	AddRole(r role.Role) User
	RemoveRole(r role.Role) User
	SetRoles(roles []role.Role) User
	AddGroupID(groupID uuid.UUID) User
	RemoveGroupID(groupID uuid.UUID) User
	SetGroupIDs(groupIDs []uuid.UUID) User
	AddPermission(perm permission.Permission) User
	RemovePermission(permID uuid.UUID) User
	SetPermissions(perms []permission.Permission) User
	SetName(firstName, lastName, middleName string) User
	SetUILanguage(lang UILanguage) User
	SetAvatarID(id uint) User
	SetLastIP(ip string) User
	SetPassword(password string) (User, error)
	SetPasswordUnsafe(password string) User
	SetEmail(email internet.Email) User
	SetPhone(p phone.Phone) User

	IsBlocked() bool
	BlockReason() string
	BlockedAt() time.Time
	BlockedBy() uint
	BlockedByTenantID() uuid.UUID
	CanBeBlocked() bool
	Block(reason string, blockedBy uint, blockedByTenantID uuid.UUID) User
	Unblock() User

	Status() Status
	IsPendingOnboarding() bool
	PasswordExpiresAt() time.Time
	FailedPasswordAttempts() int
	HasTemporaryPassword() bool
	TemporaryPasswordUsable(now time.Time) error
	IssueTemporaryPassword(password string, expiresAt time.Time) (User, error)
	CompleteOnboarding(newPassword string) (User, error)
}

// ---- Implementation ----

func New(
	firstName, lastName string,
	email internet.Email,
	uiLanguage UILanguage,
	opts ...Option,
) User {
	u := &user{
		id:                     0,
		type_:                  TypeUser,
		tenantID:               uuid.Nil,
		firstName:              firstName,
		lastName:               lastName,
		middleName:             "",
		password:               "",
		email:                  email,
		phone:                  nil,
		avatarID:               0,
		avatar:                 nil,
		lastIP:                 "",
		uiLanguage:             uiLanguage,
		roles:                  []role.Role{},
		groupIDs:               []uuid.UUID{},
		permissions:            []permission.Permission{},
		groupPermissions:       []permission.Permission{},
		lastLogin:              time.Time{},
		lastAction:             time.Time{},
		createdAt:              time.Now(),
		updatedAt:              time.Now(),
		isBlocked:              false,
		blockReason:            "",
		blockedAt:              time.Time{},
		blockedBy:              0,
		blockedByTenantID:      uuid.Nil,
		twoFactorMethod:        "",
		twoFactorEnabledAt:     time.Time{},
		totpSecretEncrypted:    "",
		status:                 StatusActive,
		passwordExpiresAt:      time.Time{},
		failedPasswordAttempts: 0,
		events:                 []interface{}{},
	}
	for _, opt := range opts {
		opt(u)
	}
	return u
}

type user struct {
	id                     uint
	tenantID               uuid.UUID
	type_                  Type
	firstName              string
	lastName               string
	middleName             string
	password               string
	email                  internet.Email
	phone                  phone.Phone
	avatarID               uint
	avatar                 upload.Upload
	lastIP                 string
	uiLanguage             UILanguage
	roles                  []role.Role
	groupIDs               []uuid.UUID
	permissions            []permission.Permission
	groupPermissions       []permission.Permission
	lastLogin              time.Time
	lastAction             time.Time
	createdAt              time.Time
	updatedAt              time.Time
	isBlocked              bool
	blockReason            string
	blockedAt              time.Time
	blockedBy              uint
	blockedByTenantID      uuid.UUID
	twoFactorMethod        twofactor.Method
	twoFactorEnabledAt     time.Time
	totpSecretEncrypted    string
	status                 Status
	passwordExpiresAt      time.Time
	failedPasswordAttempts int
	events                 []interface{}
}

func (u *user) ID() uint {
	return u.id
}

func (u *user) Type() Type {
	return u.type_
}

func (u *user) TenantID() uuid.UUID {
	return u.tenantID
}

func (u *user) FirstName() string {
	return u.firstName
}

func (u *user) LastName() string {
	return u.lastName
}

func (u *user) MiddleName() string {
	return u.middleName
}

func (u *user) Password() string {
	return u.password
}

func (u *user) Email() internet.Email {
	return u.email
}

func (u *user) Phone() phone.Phone {
	return u.phone
}

func (u *user) AvatarID() uint {
	return u.avatarID
}

func (u *user) Avatar() upload.Upload {
	return u.avatar
}

func (u *user) LastIP() string {
	return u.lastIP
}

func (u *user) UILanguage() UILanguage {
	return u.uiLanguage
}

func (u *user) Roles() []role.Role {
	return u.roles
}

func (u *user) GroupIDs() []uuid.UUID {
	return u.groupIDs
}

func (u *user) Permissions() []permission.Permission {
	return u.permissions
}

func (u *user) FullName() string {
	out := new(strings.Builder)
	if u.firstName != "" {
		out.WriteString(u.firstName)
	}
	if u.middleName != "" {
		sequence.Pad(out, " ")
		out.WriteString(u.middleName)
	}
	if u.lastName != "" {
		sequence.Pad(out, " ")
		out.WriteString(u.lastName)
	}
	return out.String()
}

func (u *user) AddRole(r role.Role) User {
	result := *u
	result.roles = append(result.roles, r)
	result.updatedAt = time.Now()
	return &result
}

func (u *user) RemoveRole(r role.Role) User {
	result := *u
	filteredRoles := make([]role.Role, 0, len(result.roles))
	for _, role := range result.roles {
		if role.ID() == r.ID() {
			continue
		}
		filteredRoles = append(filteredRoles, role)
	}
	result.roles = filteredRoles
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetRoles(roles []role.Role) User {
	result := *u
	result.roles = roles
	result.updatedAt = time.Now()
	return &result
}

func (u *user) AddGroupID(groupID uuid.UUID) User {
	result := *u
	result.groupIDs = append(result.groupIDs, groupID)
	result.updatedAt = time.Now()
	return &result
}

func (u *user) RemoveGroupID(groupID uuid.UUID) User {
	result := *u
	filteredGroups := make([]uuid.UUID, 0, len(result.groupIDs))
	for _, id := range result.groupIDs {
		if id == groupID {
			continue
		}
		filteredGroups = append(filteredGroups, id)
	}
	result.groupIDs = filteredGroups
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetGroupIDs(groupIDs []uuid.UUID) User {
	result := *u
	result.groupIDs = groupIDs
	result.updatedAt = time.Now()
	return &result
}

func (u *user) AddPermission(perm permission.Permission) User {
	result := *u
	result.permissions = append(result.permissions, perm)
	result.updatedAt = time.Now()
	return &result
}

func (u *user) RemovePermission(permID uuid.UUID) User {
	result := *u
	filteredPermissions := make([]permission.Permission, 0, len(result.permissions))
	for _, p := range result.permissions {
		if p.ID() == permID {
			continue
		}
		filteredPermissions = append(filteredPermissions, p)
	}
	result.permissions = filteredPermissions
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetPermissions(perms []permission.Permission) User {
	result := *u
	result.permissions = perms
	result.updatedAt = time.Now()
	return &result
}

func (u *user) LastLogin() time.Time {
	return u.lastLogin
}

func (u *user) LastAction() time.Time {
	return u.lastAction
}

func (u *user) CreatedAt() time.Time {
	return u.createdAt
}

func (u *user) UpdatedAt() time.Time {
	return u.updatedAt
}

func (u *user) Events() []interface{} {
	return u.events
}

func (u *user) Can(perm permission.Permission) bool {
	for _, p := range EffectivePermissions(u) {
		if p.ID() == perm.ID() || (p.Resource() == perm.Resource() && p.Action() == perm.Action() &&
			(p.Modifier() == permission.ModifierAll || p.Modifier() == perm.Modifier())) {
			return true
		}
	}
	return false
}

type groupPermissionProvider interface {
	groupInheritedPermissions() []permission.Permission
}

func (u *user) groupInheritedPermissions() []permission.Permission {
	return u.groupPermissions
}

// EffectivePermissions combines direct, direct-role, and group-role grants.
func EffectivePermissions(u User) []permission.Permission {
	if u == nil {
		return nil
	}

	result := make([]permission.Permission, 0, len(u.Permissions()))
	seen := make(map[uuid.UUID]struct{})
	appendPermission := func(p permission.Permission) {
		if p == nil {
			return
		}
		if _, ok := seen[p.ID()]; ok {
			return
		}
		seen[p.ID()] = struct{}{}
		result = append(result, p)
	}

	for _, p := range u.Permissions() {
		appendPermission(p)
	}
	for _, r := range u.Roles() {
		for _, p := range r.Permissions() {
			appendPermission(p)
		}
	}
	if provider, ok := u.(groupPermissionProvider); ok {
		for _, p := range provider.groupInheritedPermissions() {
			appendPermission(p)
		}
	}

	return result
}

func (u *user) CanUpdate() bool {
	return u.type_ != TypeSystem
}

func (u *user) CanDelete() bool {
	return u.type_ != TypeSystem
}

func (u *user) CheckPassword(password string) bool {
	if u.password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(u.password), []byte(password)) == nil
}

func (u *user) SetName(firstName, lastName, middleName string) User {
	result := *u
	result.firstName = firstName
	result.lastName = lastName
	result.middleName = middleName
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetEmail(email internet.Email) User {
	result := *u
	result.email = email
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetPhone(p phone.Phone) User {
	result := *u
	result.phone = p
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetUILanguage(lang UILanguage) User {
	result := *u
	result.uiLanguage = lang
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetAvatarID(id uint) User {
	result := *u
	result.avatarID = id
	result.updatedAt = time.Now()
	return &result
}

func (u *user) SetLastIP(ip string) User {
	result := *u
	result.lastIP = ip
	result.updatedAt = time.Now()
	return &result
}

// PasswordHashCost is the bcrypt work factor of new password hashes, about a
// quarter of a second on a server core. Hashes stored with another factor still
// verify: bcrypt keeps the factor in the hash.
const PasswordHashCost = 12

func (u *user) SetPassword(password string) (User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), PasswordHashCost)
	if err != nil {
		return nil, err
	}

	result := *u
	result.password = string(hash)
	result.updatedAt = time.Now()

	result.events = append(result.events, &UpdatedPasswordEvent{
		UserID: result.id,
	})

	return &result, nil
}

func (u *user) SetPasswordUnsafe(newPassword string) User {
	result := *u
	result.password = newPassword
	result.updatedAt = time.Now()
	return &result
}

func (u *user) IsBlocked() bool {
	return u.isBlocked
}

func (u *user) BlockReason() string {
	return u.blockReason
}

func (u *user) BlockedAt() time.Time {
	return u.blockedAt
}

func (u *user) BlockedBy() uint {
	return u.blockedBy
}

func (u *user) BlockedByTenantID() uuid.UUID {
	return u.blockedByTenantID
}

func (u *user) CanBeBlocked() bool {
	return u.type_ != TypeSystem
}

func (u *user) Block(reason string, blockedBy uint, blockedByTenantID uuid.UUID) User {
	if !u.CanBeBlocked() {
		return u
	}
	result := *u
	result.isBlocked = true
	result.blockReason = reason
	result.blockedAt = time.Now()
	result.blockedBy = blockedBy
	result.blockedByTenantID = blockedByTenantID
	result.updatedAt = time.Now()
	return &result
}

func (u *user) Unblock() User {
	result := *u
	result.isBlocked = false
	result.blockReason = ""
	result.blockedAt = time.Time{}
	result.blockedBy = 0
	result.blockedByTenantID = uuid.Nil
	result.updatedAt = time.Now()
	return &result
}

func (u *user) TwoFactorMethod() twofactor.Method {
	return u.twoFactorMethod
}

func (u *user) TwoFactorEnabledAt() time.Time {
	return u.twoFactorEnabledAt
}

func (u *user) TOTPSecretEncrypted() string {
	return u.totpSecretEncrypted
}

func (u *user) Has2FAEnabled() bool {
	return u.twoFactorMethod != "" && !u.twoFactorEnabledAt.IsZero()
}

// --- DTOs ---

// Update2FADTO represents the data transfer object for updating user 2FA configuration
type Update2FADTO struct {
	Method              twofactor.Method
	TOTPSecretEncrypted string
	EnabledAt           sql.NullTime
}

func (u *user) Status() Status {
	return u.status
}

func (u *user) IsPendingOnboarding() bool {
	return u.status == StatusPendingOnboarding
}

func (u *user) PasswordExpiresAt() time.Time {
	return u.passwordExpiresAt
}

func (u *user) FailedPasswordAttempts() int {
	return u.failedPasswordAttempts
}

func (u *user) HasTemporaryPassword() bool {
	return !u.passwordExpiresAt.IsZero()
}

// TemporaryPasswordUsable reports why a temporary password can no longer
// open the onboarding flow.
func (u *user) TemporaryPasswordUsable(now time.Time) error {
	if !u.HasTemporaryPassword() {
		return nil
	}
	if u.failedPasswordAttempts >= MaxTemporaryPasswordAttempts {
		return ErrTemporaryPasswordExhausted
	}
	if !now.Before(u.passwordExpiresAt) {
		return ErrTemporaryPasswordExpired
	}
	return nil
}

// IssueTemporaryPassword replaces the current password with a temporary one
// and requires the user to finish onboarding before normal access.
func (u *user) IssueTemporaryPassword(password string, expiresAt time.Time) (User, error) {
	if expiresAt.IsZero() {
		return nil, ErrTemporaryPasswordNoExpiry
	}
	if err := ValidatePassword(password); err != nil {
		return nil, err
	}
	updated, err := u.SetPassword(password)
	if err != nil {
		return nil, err
	}
	result := *updated.(*user)
	result.status = StatusPendingOnboarding
	result.passwordExpiresAt = expiresAt
	result.failedPasswordAttempts = 0
	return &result, nil
}

// CompleteOnboarding stores the user's own password and activates the account.
func (u *user) CompleteOnboarding(newPassword string) (User, error) {
	if !u.IsPendingOnboarding() {
		return nil, ErrNotPendingOnboarding
	}
	if err := ValidatePassword(newPassword); err != nil {
		return nil, err
	}
	if u.CheckPassword(newPassword) {
		return nil, ErrPasswordReusesTemporary
	}
	updated, err := u.SetPassword(newPassword)
	if err != nil {
		return nil, err
	}
	result := *updated.(*user)
	result.status = StatusActive
	result.passwordExpiresAt = time.Time{}
	result.failedPasswordAttempts = 0
	return &result, nil
}
