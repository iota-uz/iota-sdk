package didoxform

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/automations/presentation/graphs"
	"github.com/iota-uz/iota-sdk/modules/automations/tasks"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/didox"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

type Form struct {
	Connector       *didox.Connector
	Sealer          connectors.Sealer
	Path, TasksPath string
}

func (f *Form) Kind() string { return didox.SignKind }

func taskDocument(v tasks.TaskView, tenant uuid.UUID) (didox.Session, string, bool) {
	if v.NodeType != didox.SignKind || v.FormKind != didox.SignKind || v.Subject == nil || v.Subject.Entity != didox.SubjectEntity {
		return didox.Session{}, "", false
	}
	connection, id, ok := strings.Cut(v.Subject.Key, ":")
	conn, err := uuid.Parse(connection)
	return didox.Session{TenantID: tenant, ConnectionID: conn}, id, ok && err == nil && didox.ValidDocumentID(id)
}

func allowed(v tasks.TaskView, action string) bool {
	outcome := didox.Outcome(action)
	for _, option := range v.Outcomes {
		if option.Value == outcome && outcome != "" {
			return true
		}
	}
	return false
}

func requestOf(ctx context.Context) *http.Request {
	p, _ := composables.UseParams(ctx)
	if p == nil || p.Request == nil {
		return nil
	}
	return p.Request.WithContext(ctx)
}

func (f *Form) renderFor(r *http.Request, p widgetProps) templ.Component {
	settings := f.Connector.BrowserSettings()
	p.Origin, p.Host, p.APIKey = settings.Origin, settings.Host, settings.APIKey
	switch {
	case settings.Host != "" && !strings.EqualFold(settings.Host, r.Host):
		p.Redirect = settings.Origin + r.URL.RequestURI()
	case !settings.Configured():
		p.Unconfigured = true
	default:
		p.Script = f.Path + "/eimzo.js"
	}
	return widget(p)
}

func (f *Form) Render(ctx context.Context, v tasks.TaskView) templ.Component {
	r := requestOf(ctx)
	if r == nil || graphs.SessionOrigin(r) != engine.OriginHuman || v.NodeType != didox.SignKind || !v.CanDecide {
		return templ.NopComponent
	}
	page := f.Path + "/tasks/" + v.ID.String()
	return f.renderFor(r, widgetProps{ReadURL: page, PrepareURL: page + "/prepare", DecideURL: page + "/decide", BackURL: f.TasksPath})
}

type submitted struct {
	Action    string `json:"action"`
	Comment   string `json:"comment"`
	PKCS7     string `json:"pkcs7"`
	Proof     string `json:"proof"`
	Confirmed bool   `json:"confirmed"`
	Revision  string `json:"revision,omitempty"`
	Reconcile bool   `json:"reconcile,omitempty"`
}

const maxSubmissionBytes = didox.MaxSignedForm + 8192 + tasks.MaxCommentLength*6 + 512

func decodeSubmit(raw json.RawMessage) (submitted, error) {
	var in submitted
	if len(raw) > maxSubmissionBytes {
		return in, tasks.ErrInvalidDecision
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || len(in.PKCS7) > didox.MaxSignedForm || utf8.RuneCountInString(in.Comment) > tasks.MaxCommentLength || didox.Outcome(in.Action) == "" {
		return submitted{}, tasks.ErrInvalidDecision
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if (in.Reconcile && in.Comment != "") || (!in.Reconcile && in.Action == "reject" && (!in.Confirmed || in.Comment == "")) {
		return submitted{}, tasks.ErrInvalidDecision
	}
	return in, nil
}

func (f *Form) Intent(_ context.Context, v tasks.TaskView, raw json.RawMessage) (string, error) {
	in, err := decodeSubmit(raw)
	if err != nil || v.NodeType != didox.SignKind || !allowed(v, in.Action) {
		return "", tasks.ErrInvalidDecision
	}
	return didox.Outcome(in.Action), nil
}

type proof struct {
	Task          uuid.UUID         `json:"Task"`
	Actor         uint              `json:"Actor"`
	Session       didox.Session     `json:"Session"`
	Document      string            `json:"Document"`
	Action        string            `json:"Action"`
	CommentDigest [sha256.Size]byte `json:"CommentDigest"`
	Reconcile     bool              `json:"Reconcile,omitempty"`
	Digest        string            `json:"Digest"`
	Revision      string            `json:"Revision"`
	Expires       time.Time         `json:"Expires"`
}

const proofPurpose = "didox-task-signature"

func (f *Form) Decide(ctx context.Context, v tasks.TaskView, actor user.User, raw json.RawMessage) (tasks.FormDecision, error) {
	r := requestOf(ctx)
	if actor == nil || !v.CanDecide || v.AssignedVia == "" || v.State != tasks.StateOpen || v.PastDeadline ||
		tasks.OriginFrom(ctx) != engine.OriginHuman || !f.canSign(r) {
		return tasks.FormDecision{}, tasks.ErrTaskNotFound
	}
	session, id, ok := taskDocument(v, actor.TenantID())
	in, err := decodeSubmit(raw)
	if err != nil || !ok || !allowed(v, in.Action) {
		return tasks.FormDecision{}, tasks.ErrInvalidDecision
	}
	if len(in.Proof) > 8192 || f.Sealer == nil {
		return tasks.FormDecision{}, tasks.ErrInvalidDecision
	}
	rawProof, err := f.Sealer.Unseal(proofPurpose, in.Proof)
	var p proof
	if err != nil || json.Unmarshal(rawProof, &p) != nil || p.Task != v.ID || p.Actor != actor.ID() ||
		p.Session != session || p.Document != id || p.Action != in.Action || p.CommentDigest != sha256.Sum256([]byte(in.Comment)) || p.Reconcile != in.Reconcile || time.Now().After(p.Expires) {
		return tasks.FormDecision{}, &tasks.FormError{Message: tr(ctx, "ExpiredProof", "Подготовьте подпись заново.")}
	}
	if (p.Digest == "") != (in.PKCS7 == "") {
		return tasks.FormDecision{}, tasks.ErrInvalidDecision
	}
	fields, err := f.Connector.SubmitSignature(ctx, session, id, didox.SignatureInput{
		Action: in.Action, Comment: in.Comment, PKCS7: in.PKCS7, Digest: p.Digest, Revision: p.Revision, Reconcile: p.Reconcile,
	})
	if err != nil {
		return tasks.FormDecision{}, &tasks.FormError{Message: displayError(ctx, err), Err: err}
	}
	data, err := json.Marshal(fields)
	return tasks.FormDecision{Outcome: didox.Outcome(in.Action), Fields: data}, err
}

func (f *Form) canSign(r *http.Request) bool {
	if r == nil || graphs.SessionOrigin(r) != engine.OriginHuman {
		return false
	}
	settings := f.Connector.BrowserSettings()
	return settings.Configured() && strings.EqualFold(settings.Host, r.Host) &&
		r.Header.Get("Origin") == settings.Origin
}

func tr(ctx context.Context, key, ru string) string {
	return intl.TWithDefault(ctx, "Automations.Didox."+key, ru)
}

func displayError(ctx context.Context, err error) string {
	var visible *tasks.FormError
	if errors.As(err, &visible) {
		return visible.Message
	}
	var failure *catalog.CallError
	if errors.As(err, &failure) {
		switch failure.Code {
		case catalog.CallUnauthorized:
			if failure.Message == "The Didox account is locked. Contact Didox support" {
				return tr(ctx, "Locked", "Учётная запись Didox заблокирована. Обратитесь в поддержку Didox.")
			}
			return tr(ctx, "Reconnect", "Попросите администратора переподключить компанию в разделе «Интеграции».")
		case catalog.CallOutcomeUnknown:
			return tr(ctx, "TryAgain", "Didox не подтвердил действие. Повторите, чтобы сверить статус документа.")
		case catalog.CallRejected:
			return tr(ctx, "Offer", "Подпишите оферту в Didox и повторите.")
		case catalog.CallRateLimited:
			return tr(ctx, "RateLimit", "Didox ограничил запросы. Повторите позже.")
		case catalog.CallUnavailable:
			if failure.Message == "The tax service or roaming provider is unavailable" {
				return tr(ctx, "TaxUnavailable", "Сервис налоговой недоступен. Повторите позже.")
			}
			return tr(ctx, "Unavailable", "Didox сейчас недоступен. Повторите позже.")
		case catalog.CallInvalidRequest:
			if failure.Message == didox.DocumentChangedMessage {
				return tr(ctx, "ReviewAgain", "Документ изменился. Проверьте обновлённые данные и подтвердите действие снова.")
			}
			return tr(ctx, "InvalidSignature", "Перепроверьте статус документа и выберите действующий ключ нужной компании.")
		}
	}
	switch {
	case errors.Is(err, tasks.ErrInvalidDecision):
		return tr(ctx, "InvalidDecision", "Выберите доступное действие. Для отклонения укажите причину и подтвердите его.")
	case errors.Is(err, tasks.ErrTaskClosed), errors.Is(err, tasks.ErrAlreadyDecided):
		return tr(ctx, "TaskClosed", "Задача уже закрыта. Обновите страницу.")
	case errors.Is(err, tasks.ErrTaskNotFound):
		return tr(ctx, "TaskUnavailable", "Задача недоступна. Откройте её из списка задач.")
	default:
		return tr(ctx, "Unavailable", "Didox сейчас недоступен. Повторите позже.")
	}
}

var (
	_ tasks.TaskForm   = (*Form)(nil)
	_ tasks.FormIntent = (*Form)(nil)
)
