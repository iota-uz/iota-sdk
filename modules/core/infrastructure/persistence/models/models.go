// Package models provides this package.
package models

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type Tenant struct {
	ID            string
	Name          string
	Domain        sql.NullString
	Phone         sql.NullString
	Email         sql.NullString
	IsActive      bool
	LogoID        sql.NullInt32
	LogoCompactID sql.NullInt32
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Upload struct {
	ID         uint
	TenantID   string
	Hash       string
	Path       string
	Slug       string
	Name       string
	Size       int
	Mimetype   string
	Type       string
	GeoPoint   *Point
	Visibility string
	UploadedBy sql.NullInt64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type Currency struct {
	Code      string
	Name      string
	Symbol    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Company struct {
	ID        uint
	TenantID  string
	Name      string
	About     string
	Address   string
	Phone     string
	LogoID    *uint
	CreatedAt time.Time
	UpdatedAt time.Time
	Logo      Upload
}

type Permission struct {
	ID          string
	Name        string
	Resource    string
	Action      string
	Modifier    string
	Description sql.NullString
}

type RolePermission struct {
	RoleID       uint
	PermissionID uint
}

type Role struct {
	ID          uint
	Type        string
	TenantID    string
	Name        string
	Description sql.NullString
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type User struct {
	ID                     uint
	TenantID               string // UUID stored as string
	Type                   string
	FirstName              string
	LastName               string
	MiddleName             sql.NullString
	Email                  string
	Phone                  sql.NullString
	Password               sql.NullString
	AvatarID               sql.NullInt32
	LastLogin              sql.NullTime
	LastIP                 sql.NullString
	UILanguage             string
	LastAction             sql.NullTime
	CreatedAt              time.Time
	UpdatedAt              time.Time
	IsBlocked              bool
	BlockReason            sql.NullString
	BlockedAt              sql.NullTime
	BlockedBy              sql.NullInt64
	BlockedByTenantID      sql.NullString
	TwoFactorMethod        sql.NullString
	TOTPSecretEncrypted    sql.NullString
	TwoFactorEnabledAt     sql.NullTime
	Status                 string
	PasswordExpiresAt      sql.NullTime
	FailedPasswordAttempts int
}

type UserRole struct {
	UserID    uint
	RoleID    uint
	CreatedAt time.Time
}

type UploadedImage struct {
	ID        uint
	UploadID  uint
	Type      string
	Size      float64
	Width     int
	Height    int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Session struct {
	Restricted     bool
	Token          string
	TenantID       string // UUID stored as string
	UserID         uint
	ExpiresAt      time.Time
	IP             string
	UserAgent      string
	CreatedAt      time.Time
	LastActivityAt time.Time
	Audience       string
	Status         string
}

type AuthenticationLog struct {
	ID        uint
	TenantID  string // UUID stored as string
	UserID    uint
	IP        string
	UserAgent string
	CreatedAt time.Time
}

type Passport struct {
	ID                  string
	TenantID            string
	FirstName           sql.NullString
	LastName            sql.NullString
	MiddleName          sql.NullString
	Gender              sql.NullString
	BirthDate           sql.NullTime
	BirthPlace          sql.NullString
	Nationality         sql.NullString
	PassportType        sql.NullString
	PassportNumber      sql.NullString
	Series              sql.NullString
	IssuingCountry      sql.NullString
	IssuedAt            sql.NullTime
	IssuedBy            sql.NullString
	ExpiresAt           sql.NullTime
	MachineReadableZone sql.NullString
	BiometricData       []byte // JSONB data stored as bytes
	SignatureImage      []byte // Binary data
	Remarks             sql.NullString
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type Group struct {
	ID          string
	Type        string
	TenantID    string
	Name        string
	Description sql.NullString
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type GroupUser struct {
	GroupID   string
	UserID    uint
	CreatedAt time.Time
}

type GroupRole struct {
	GroupID   string
	RoleID    uint
	CreatedAt time.Time
}

type Department struct {
	ID        string
	TenantID  string
	ParentID  sql.NullString
	Code      string
	Name      []byte // MultiLang jsonb
	Order     int
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ParsedID parses the ID string to a UUID, returning uuid.Nil on failure.
func (d *Department) ParsedID() uuid.UUID {
	id, err := uuid.Parse(d.ID)
	if err != nil {
		id = uuid.Nil
	}
	return id
}

// ParsedTenantID parses the TenantID string to a UUID, returning uuid.Nil on failure.
func (d *Department) ParsedTenantID() uuid.UUID {
	tenantID, err := uuid.Parse(d.TenantID)
	if err != nil {
		tenantID = uuid.Nil
	}
	return tenantID
}

// ParsedParentID parses the nullable ParentID string to a *UUID. It returns nil
// when the parent is NULL/empty or unparsable.
func (d *Department) ParsedParentID() *uuid.UUID {
	if !d.ParentID.Valid || d.ParentID.String == "" {
		return nil
	}
	parentID, err := uuid.Parse(d.ParentID.String)
	if err != nil {
		return nil
	}
	return &parentID
}

type UserPosition struct {
	ID           string
	TenantID     string
	UserID       uint
	DepartmentID string
	Title        []byte // MultiLang jsonb
	IsManager    bool
	IsPrimary    bool
	Status       string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ParsedID parses the ID string to a UUID, returning uuid.Nil on failure.
func (p *UserPosition) ParsedID() uuid.UUID {
	id, err := uuid.Parse(p.ID)
	if err != nil {
		id = uuid.Nil
	}
	return id
}

// ParsedTenantID parses the TenantID string to a UUID, returning uuid.Nil on failure.
func (p *UserPosition) ParsedTenantID() uuid.UUID {
	tenantID, err := uuid.Parse(p.TenantID)
	if err != nil {
		tenantID = uuid.Nil
	}
	return tenantID
}

// ParsedDepartmentID parses the DepartmentID string to a UUID, returning uuid.Nil on failure.
func (p *UserPosition) ParsedDepartmentID() uuid.UUID {
	departmentID, err := uuid.Parse(p.DepartmentID)
	if err != nil {
		departmentID = uuid.Nil
	}
	return departmentID
}

type Point struct {
	X float64
	Y float64
}

func (p *Point) Value() (driver.Value, error) {
	buf := new(bytes.Buffer)
	fmt.Fprintf(buf, "(%f, %f)", p.X, p.Y)
	return buf.Bytes(), nil
}

func (p *Point) Scan(val any) error {
	var s string
	switch v := val.(type) {
	case []byte:
		s = string(v)
	case string:
		s = v
	default:
		return fmt.Errorf("unsupported type: %s", fmt.Sprintf("%T", v))
	}

	_, err := fmt.Sscanf(s, "(%f,%f)", &p.X, &p.Y)
	if err != nil {
		return err
	}
	return nil
}

func (p *Point) String() string {
	return fmt.Sprintf("(%v, %v)", p.X, p.Y)
}

type RecoveryCode struct {
	ID        uint
	UserID    uint
	CodeHash  string
	UsedAt    *time.Time
	CreatedAt time.Time
	TenantID  string // UUID stored as string
}

// ParsedTenantID parses the TenantID string to a UUID
func (rc *RecoveryCode) ParsedTenantID() uuid.UUID {
	tenantID, err := uuid.Parse(rc.TenantID)
	if err != nil {
		tenantID = uuid.Nil
	}
	return tenantID
}

type OTP struct {
	ID         uint
	Identifier string
	CodeHash   string
	Channel    string // OTPChannel stored as string
	ExpiresAt  time.Time
	UsedAt     *time.Time
	Attempts   int
	CreatedAt  time.Time
	TenantID   string // UUID stored as string
	UserID     uint
}

// ParsedTenantID parses the TenantID string to a UUID
func (o *OTP) ParsedTenantID() uuid.UUID {
	tenantID, err := uuid.Parse(o.TenantID)
	if err != nil {
		tenantID = uuid.Nil
	}
	return tenantID
}
