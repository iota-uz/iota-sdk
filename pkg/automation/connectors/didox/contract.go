// Package didox connects automation graphs to the Didox partner API.
package didox

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/workflow"
)

const Kind catalog.ConnectorKind = "didox"

const (
	SubjectEntity = "didox.document"
	SignKind      = "didox.sign"
)

type PlatformConfig struct {
	BaseURL       string            `koanf:"baseurl"`
	PartnerToken  string            `koanf:"partnertoken" secret:"true"`
	SigningOrigin string            `koanf:"signingorigin"`
	EimzoAPIKey   string            `koanf:"eimzoapikey" secret:"true"`
	EimzoAPIKeys  map[string]string `koanf:"eimzoapikeys" secret:"true"`
	PollInterval  time.Duration     `koanf:"pollinterval" default:"2m"`
}

func (PlatformConfig) ConfigPrefix() string { return "automation.didox" }

func (c PlatformConfig) IsConfigured() bool {
	return c.BaseURL != "" && c.PartnerToken != ""
}

type Credentials struct {
	TIN        string `json:"tin"`
	Auth       string `json:"auth"`
	Password   string `json:"password,omitempty" secret:"true"`
	CompanyTIN string `json:"company_tin,omitempty"`
	Locale     string `json:"locale"`
}

type Status string

const (
	StatusDraft           Status = "draft"
	StatusAwaitingPartner Status = "awaiting_partner"
	StatusAwaitingUs      Status = "awaiting_us"
	StatusSigned          Status = "signed"
	StatusRejected        Status = "rejected"
	StatusCancelled       Status = "cancelled"
	StatusInvalid         Status = "invalid"
	StatusDraftDeleted    Status = "draft_deleted"
	StatusOther           Status = "other"
)

type DocumentRef struct {
	ID          string    `json:"id"`
	DocType     string    `json:"doctype"`
	Direction   string    `json:"direction"`
	Status      Status    `json:"status"`
	StatusCode  int       `json:"status_code"`
	Number      string    `json:"number"`
	Date        string    `json:"date"`
	PartnerTIN  string    `json:"partner_tin"`
	PartnerName string    `json:"partner_name"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type CreateDraftParams struct {
	Connection string          `json:"connection"`
	DocType    string          `json:"doctype"`
	Payload    json.RawMessage `json:"payload"`
}

type UpdateDraftParams struct {
	Connection string          `json:"connection"`
	DocumentID string          `json:"document_id"`
	DocType    string          `json:"doctype"`
	Payload    json.RawMessage `json:"payload"`
}

type GetDocumentParams struct {
	Connection string `json:"connection"`
	DocumentID string `json:"document_id"`
}

type GetPDFParams struct {
	Connection string `json:"connection"`
	DocumentID string `json:"document_id"`
	Locale     string `json:"locale"`
}

type DocumentOutput struct {
	Document DocumentRef     `json:"document"`
	Data     json.RawMessage `json:"data,omitempty"`
}

type PDFOutput struct {
	UploadID uuid.UUID `json:"upload_id"`
	Size     int64     `json:"size"`
}

type DocumentEventPayload struct {
	Connection string      `json:"connection"`
	Document   DocumentRef `json:"document"`
	PrevStatus *Status     `json:"prev_status"`
}

type SignParams struct {
	Connection string                  `json:"connection"`
	DocumentID string                  `json:"document_id"`
	Actions    []string                `json:"actions"`
	Assignees  []workflow.TaskAssignee `json:"assignees"`
	DueIn      *time.Duration          `json:"due_in,omitempty"`
}

type SignFields struct {
	Action     string          `json:"action"`
	Document   DocumentRef     `json:"document"`
	Reconciled bool            `json:"reconciled,omitempty"`
	SignerCN   string          `json:"signer_cn"`
	SignerTIN  string          `json:"signer_tin"`
	Comment    string          `json:"comment,omitempty"`
	Warnings   json.RawMessage `json:"warnings,omitempty"`
}
