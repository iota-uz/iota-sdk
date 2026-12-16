package didox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/digitorus/pkcs7"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
)

const MaxSignedForm = 16 << 20

type DocumentLocker interface {
	WithDocumentLock(context.Context, Session, string, func() error) error
}

type SigningData struct {
	Base64    string `json:"base64,omitempty"`
	Digest    string `json:"-"`
	Revision  string `json:"-"`
	Completed bool   `json:"completed,omitempty"`
}

func actionStatus(action string, doc DocumentRef) (bool, bool) {
	switch action {
	case "send":
		return doc.Direction == "outgoing" && doc.Status == StatusDraft,
			doc.Direction == "outgoing" && (doc.Status == StatusAwaitingPartner || doc.Status == StatusSigned || doc.Status == StatusRejected)
	case "accept":
		return doc.Direction == "incoming" && doc.Status == StatusAwaitingUs, doc.Direction == "incoming" && doc.Status == StatusSigned
	case "reject":
		return doc.Direction == "incoming" && doc.Status == StatusAwaitingUs, doc.Direction == "incoming" && doc.Status == StatusRejected
	default:
		return false, false
	}
}

func ActionAvailable(action string, doc DocumentRef) bool {
	ready, _ := actionStatus(action, doc)
	return ready
}

func ActionCompleted(action string, doc DocumentRef) bool {
	_, completed := actionStatus(action, doc)
	return completed
}

const DocumentChangedMessage = "The Didox document has changed"

func (c *Connector) CompanyTIN(ctx context.Context, s Session, personal bool) (string, error) {
	if c.config.Connections == nil {
		return "", reauth()
	}
	conn, creds, err := c.config.Connections.Get(ctx, s.TenantID, s.ConnectionID)
	if err != nil || conn.Kind != Kind {
		return "", reauth()
	}
	p, err := parseCredentials(creds)
	if err != nil {
		return "", err
	}
	if personal {
		return p.TIN, nil
	}
	return p.company(), nil
}

func documentOwner(action string) int {
	if action == "send" {
		return 1
	}
	return 0
}

func (c *Connector) SigningData(ctx context.Context, s Session, id, action, comment, reviewedRevision string, reconcile bool) (SigningData, error) {
	doc, err := c.requestDocument(ctx, s, id, documentOwner(action))
	if err != nil {
		return SigningData{}, err
	}
	if doc.Revision() != reviewedRevision {
		return SigningData{}, callError(catalog.CallInvalidRequest, DocumentChangedMessage)
	}
	ready, completed := actionStatus(action, doc.Ref)
	if completed && reconcile {
		return SigningData{Completed: true, Revision: reviewedRevision}, nil
	}
	if reconcile || !ready || (action == "reject" && strings.TrimSpace(comment) == "") {
		return SigningData{}, callError(catalog.CallInvalidRequest, "The document no longer allows this action")
	}
	data, err := c.signingData(ctx, s, doc, action, comment)
	if err != nil {
		return SigningData{}, err
	}
	if err := c.checkRevision(ctx, s, id, action, reviewedRevision); err != nil {
		return SigningData{}, err
	}
	return data, nil
}

func (c *Connector) checkRevision(ctx context.Context, s Session, id, action, expected string) error {
	doc, err := c.requestDocument(ctx, s, id, documentOwner(action))
	if err != nil {
		return err
	}
	if doc.Revision() != expected {
		return callError(catalog.CallInvalidRequest, DocumentChangedMessage)
	}
	return nil
}

func (c *Connector) signingData(ctx context.Context, s Session, doc Document, action, comment string) (SigningData, error) {
	path := "/v1/documents/" + doc.Ref.ID
	in := request{method: http.MethodPost, path: path + "/tosign", body: map[string]string{"action": action, "comment": comment}, retry: true}
	if action == "accept" {
		in = request{method: http.MethodGet, path: path + "/documentBase64", retry: true}
	}
	res, _, err := c.authorized(ctx, s.TenantID, s.ConnectionID, in)
	var raw json.RawMessage
	switch {
	case action == "send" && res.status == 422 && strings.Contains(strings.ToLower(string(res.body)), "unsupported action"):
		// Some partner API versions provide the outgoing signing content only in GET document.
		raw = doc.original
	case err != nil:
		return SigningData{}, err
	default:
		var envelope struct {
			Data           json.RawMessage `json:"data"`
			DocumentBase64 json.RawMessage `json:"documentBase64"`
		}
		if json.Unmarshal(res.body, &envelope) == nil {
			raw = envelope.Data
			if len(raw) == 0 {
				raw = envelope.DocumentBase64
			}
		} else {
			raw = res.body
		}
	}
	content, err := signContent(raw)
	if err != nil || len(content) == 0 {
		return SigningData{}, callError(catalog.CallUnavailable, "Didox did not provide document data to sign")
	}
	return SigningData{Base64: base64.StdEncoding.EncodeToString(content), Digest: signDigest(content), Revision: doc.Revision()}, nil
}

func signContent(raw json.RawMessage) ([]byte, error) {
	var encoded string
	if json.Unmarshal(raw, &encoded) == nil {
		return base64.StdEncoding.DecodeString(encoded)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return nil, err
	}
	return compact.Bytes(), nil
}

func (doc Document) Revision() string {
	var compact bytes.Buffer
	_ = json.Compact(&compact, doc.original)
	return signDigest([]byte(fmt.Sprintf("%d:%s:%q:%q:%q:%q:%s", doc.Ref.StatusCode, doc.Ref.UpdatedAt.Format(time.RFC3339Nano),
		doc.Ref.Number, doc.Ref.PartnerName, doc.Ref.PartnerTIN, doc.Amount, compact.String())))
}

func signDigest(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

type browserSignature struct {
	hex, cn, tin string
}

func readBrowserSignature(pkcs, digest, requiredTIN string, now time.Time) (browserSignature, error) {
	invalid := callError(catalog.CallInvalidRequest, "Choose a valid E-IMZO key for this company and sign again")
	if len(pkcs) == 0 || len(pkcs) > MaxSignedForm {
		return browserSignature{}, invalid
	}
	binary, err := base64.StdEncoding.DecodeString(pkcs)
	if err != nil || !boundedBER(binary) {
		return browserSignature{}, invalid
	}
	parsed, err := pkcs7.Parse(binary)
	if err != nil || len(parsed.Signers) != 1 || signDigest(parsed.Content) != digest {
		return browserSignature{}, invalid
	}
	cert := parsed.GetOnlySigner()
	if cert == nil || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return browserSignature{}, invalid
	}
	for _, att := range cert.Subject.Names {
		switch att.Type.String() {
		case "0.9.2342.19200300.100.1.1", "1.2.860.3.16.1.1", "1.2.860.3.16.1.2":
			if tin, ok := att.Value.(string); ok && tin == requiredTIN {
				return browserSignature{hex: hex.EncodeToString(parsed.Signers[0].EncryptedDigest), cn: cert.Subject.CommonName, tin: tin}, nil
			}
		}
	}
	return browserSignature{}, invalid
}

func (c *Connector) timestamp(ctx context.Context, s Session, pkcs, hex, locale string, login bool) (string, error) {
	in := request{method: http.MethodPost, path: "/v1/dsvs/timestamp", body: map[string]string{"pkcs7": pkcs, "signatureHex": hex}, retry: true}
	var res response
	var err error
	if login {
		res, err = c.raw(ctx, s.ConnectionID, "", locale, in)
		if err == nil {
			err = res.err()
		}
	} else {
		res, _, err = c.authorized(ctx, s.TenantID, s.ConnectionID, in)
	}
	if err != nil {
		return "", err
	}
	var out struct {
		Token   string `json:"timeStampTokenB64"`
		Success bool   `json:"success"`
	}
	if json.Unmarshal(res.body, &out) != nil || !out.Success || out.Token == "" {
		return "", callError(catalog.CallUnavailable, "Didox did not attach a timestamp")
	}
	return out.Token, nil
}

type SignatureInput struct {
	Action, Comment, PKCS7, Digest, Revision string
	Reconcile                                bool
}

func (c *Connector) SubmitSignature(ctx context.Context, s Session, id string, in SignatureInput) (SignFields, error) {
	if c.config.DocumentLocks == nil {
		return SignFields{}, callError(catalog.CallUnavailable, "Didox signing is unavailable")
	}
	var out SignFields
	err := c.config.DocumentLocks.WithDocumentLock(ctx, s, strings.ToLower(id), func() error {
		var err error
		out, err = c.submitSignature(ctx, s, id, in)
		return err
	})
	return out, err
}

func (c *Connector) submitSignature(ctx context.Context, s Session, id string, in SignatureInput) (SignFields, error) {
	if Outcome(in.Action) == "" || (in.Action == "reject" && !in.Reconcile && strings.TrimSpace(in.Comment) == "") {
		return SignFields{}, callError(catalog.CallInvalidRequest, "Choose an action and enter a reason for rejection")
	}
	doc, err := c.requestDocument(ctx, s, id, documentOwner(in.Action))
	if err != nil {
		return SignFields{}, err
	}
	ready, completed := actionStatus(in.Action, doc.Ref)
	if completed {
		if in.Reconcile && doc.Revision() != in.Revision {
			return SignFields{}, callError(catalog.CallInvalidRequest, DocumentChangedMessage)
		}
		return SignFields{Action: in.Action, Document: doc.Ref, Reconciled: true}, nil
	}
	if !ready || in.Reconcile {
		return SignFields{}, callError(catalog.CallInvalidRequest, "The document status has changed. Reopen the task")
	}
	tin, err := c.CompanyTIN(ctx, s, false)
	if err != nil {
		return SignFields{}, err
	}
	signer, err := readBrowserSignature(in.PKCS7, in.Digest, tin, c.config.Now())
	if err != nil {
		return SignFields{}, err
	}
	out := SignFields{Action: in.Action, Document: doc.Ref, Comment: in.Comment, SignerCN: signer.cn, SignerTIN: signer.tin}
	if doc.Revision() != in.Revision {
		return SignFields{}, callError(catalog.CallInvalidRequest, DocumentChangedMessage)
	}
	if in.Action == "accept" && len(doc.toSign) == 0 {
		return SignFields{}, callError(catalog.CallUnavailable, "Didox did not return the partner’s signature")
	}
	stamped, err := c.timestamp(ctx, s, in.PKCS7, signer.hex, doc.Locale, false)
	if err != nil {
		return SignFields{}, err
	}
	if in.Action == "accept" {
		stamped, err = c.join(ctx, s, doc.toSign, stamped)
		if err != nil {
			return SignFields{}, err
		}
	}
	if err := c.checkRevision(ctx, s, id, in.Action, in.Revision); err != nil {
		return SignFields{}, err
	}
	endpoint := "/sign"
	body := map[string]string{"signature": stamped}
	if in.Action == "reject" {
		endpoint = "/reject"
		body["comment"] = in.Comment
	}
	res, creds, err := c.authorized(ctx, s.TenantID, s.ConnectionID, request{method: http.MethodPost, path: "/v1/documents/" + id + endpoint, body: body, mutation: true})
	if res.status == http.StatusServiceUnavailable {
		return SignFields{}, err
	}
	var failure *catalog.CallError
	if err != nil && (!errors.As(err, &failure) || (failure.Code != catalog.CallOutcomeUnknown && failure.Code != catalog.CallInvalidRequest && failure.Code != catalog.CallUnavailable)) {
		return SignFields{}, err
	}
	var answer struct {
		Data     bool            `json:"data"`
		Warnings json.RawMessage `json:"warningDetails"`
	}
	confirmed := err == nil && json.Unmarshal(res.body, &answer) == nil && answer.Data
	if confirmed {
		out.Warnings = c.safeJSON(answer.Warnings, creds["password"], creds[userKey], creds[expiresAt], in.PKCS7, stamped)
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	latest, readErr := c.requestDocument(readCtx, s, id, documentOwner(in.Action))
	if readErr == nil {
		_, done := actionStatus(in.Action, latest.Ref)
		if done {
			if !confirmed {
				return SignFields{Action: in.Action, Document: latest.Ref, Reconciled: true}, nil
			}
			out.Document = latest.Ref
			out.SignerCN = c.mask(out.SignerCN, creds["password"], creds[userKey], creds[expiresAt])
			out.Comment = c.mask(out.Comment, creds["password"], creds[userKey], creds[expiresAt])
			return out, nil
		}
	}
	if confirmed {
		out.Document.Status, out.Document.StatusCode = targetStatus(in.Action)
		out.SignerCN = c.mask(out.SignerCN, creds["password"], creds[userKey], creds[expiresAt])
		out.Comment = c.mask(out.Comment, creds["password"], creds[userKey], creds[expiresAt])
		return out, nil
	}
	if err != nil && failure.Code == catalog.CallInvalidRequest {
		return SignFields{}, err
	}
	return SignFields{}, callError(catalog.CallOutcomeUnknown, "Could not confirm the Didox decision. Try again")
}

func targetStatus(action string) (Status, int) {
	switch action {
	case "send":
		return StatusAwaitingPartner, 1
	case "accept":
		return StatusSigned, 3
	default:
		return StatusRejected, 4
	}
}

func (c *Connector) join(ctx context.Context, s Session, previous json.RawMessage, current string) (string, error) {
	var first string
	if json.Unmarshal(previous, &first) != nil || first == "" {
		return "", callError(catalog.CallUnavailable, "Didox did not return the partner’s signature")
	}
	res, _, err := c.authorized(ctx, s.TenantID, s.ConnectionID, request{
		method: http.MethodPost, path: "/v1/dsvs/signature/join", body: map[string]string{"signature1": first, "signature2": current}, retry: true,
	})
	if err != nil {
		return "", err
	}
	var reply struct {
		PKCS7 string `json:"pkcs7B64"`
	}
	if json.Unmarshal(res.body, &reply) != nil || reply.PKCS7 == "" {
		return "", callError(catalog.CallUnavailable, "Didox could not join the signatures")
	}
	return reply.PKCS7, nil
}

func (c *Connector) AuthorizeSignature(ctx context.Context, s Session, pkcs string, check func(connectors.Connection) bool) (connectors.Credentials, error) {
	var refused error
	_, creds, err := c.config.Connections.UpdateCredentials(ctx, s.TenantID, s.ConnectionID, func(conn connectors.Connection, creds connectors.Credentials) (*connectors.CredentialChange, error) {
		if conn.Kind != Kind || !check(conn) {
			return nil, connectors.ErrInvalid
		}
		p, err := parseCredentials(creds)
		if err != nil || p.Auth != signatureAuth {
			return nil, connectors.ErrInvalid
		}
		certificate, err := readBrowserSignature(pkcs, signDigest([]byte(p.TIN)), p.TIN, c.config.Now())
		if err != nil {
			return nil, connectors.ErrInvalid
		}
		signature, err := c.timestamp(ctx, s, pkcs, certificate.hex, p.Locale, true)
		if err != nil {
			return nil, err
		}
		result, err := c.login(ctx, s.ConnectionID, p, signature)
		if err != nil {
			var failure *loginError
			if errors.As(err, &failure) && conn.Status != connectors.StatusDisabled {
				refused = err
				delete(creds, userKey)
				delete(creds, expiresAt)
				return &connectors.CredentialChange{Credentials: creds, Status: failure.status, StatusReason: failure.reason, SecretFields: didoxSecret}, nil
			}
			return nil, err
		}
		c.setLogin(creds, result)
		return &connectors.CredentialChange{Credentials: creds, SecretFields: didoxSecret}, nil
	})
	if err != nil {
		return nil, err
	}
	return creds, refused
}
