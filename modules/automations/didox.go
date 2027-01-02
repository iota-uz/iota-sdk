package automations

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/modules/automations/presentation/didoxform"
	"github.com/iota-uz/iota-sdk/modules/automations/presentation/graphs"
	"github.com/iota-uz/iota-sdk/modules/automations/presentation/integrations"
	"github.com/iota-uz/iota-sdk/modules/automations/services"
	"github.com/iota-uz/iota-sdk/modules/automations/tasks"
	coreservices "github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/didox"
	"github.com/iota-uz/iota-sdk/pkg/automation/subjects"
	"github.com/iota-uz/iota-sdk/pkg/composition"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/listenconn"
	"github.com/iota-uz/iota-sdk/pkg/extruntime/spi"
)

func (c *component) didoxPath() string {
	path := c.automationsPath
	if path == "" {
		path = graphs.DefaultPath
	}
	return strings.TrimRight(path, "/") + "/didox"
}

func (c *component) newDidox(container *composition.Container, cfg settingsCfg) *didox.Connector {
	state := didoxState{container}
	if cfg.didox.SigningOrigin == "" && cfg.development {
		cfg.didox.SigningOrigin = cfg.origin
	}
	return didox.New(didox.Config{
		Platform: cfg.didox, Connections: state, Sealer: state,
		AuthorizationPath: c.didoxPath() + "/authorize", Development: cfg.development,
		Uploads:       didoxUploads{container: container, privateRoot: cfg.uploads.PrivatePath()},
		DocumentLocks: didoxDocumentLock{container: container, slots: make(chan struct{}, 4)},
	})
}

func (c *component) contributeDidox(b *composition.Builder, origin string) {
	subjects.Contribute(b, didox.SubjectEntity, func(*composition.Container) (subjects.Namer, error) {
		return subjects.NamerFunc(func(_ context.Context, viewer spi.Subject, _ string) (string, string, error) {
			label := localizedLabel(map[string]string{
				"en": "Didox document", "ru": "Документ Didox", "uz": "Didox hujjati",
				"uz-Cyrl": "Didox ҳужжати", "pt-BR": "Documento do Didox", "zh": "Didox 文档",
			}, viewer.Locale)
			return label, "", nil
		}), nil
	})
	formOf := func(container *composition.Container) (didoxform.Form, error) {
		dir, err := composition.Resolve[connectors.Directory](container)
		if err != nil {
			return didoxform.Form{}, err
		}
		conn, _ := dir.Get(didox.Kind)
		linked, ok := conn.(*didox.Connector)
		if !ok {
			return didoxform.Form{}, nil
		}
		return didoxform.Form{Connector: linked, Sealer: didoxState{container}, Path: c.didoxPath(), TasksPath: c.tasksPath()}, nil
	}
	tasks.ContributeTaskForms(b, func(container *composition.Container) ([]tasks.TaskForm, error) {
		f, err := formOf(container)
		if err != nil || f.Connector == nil {
			return nil, err
		}
		return []tasks.TaskForm{&f}, nil
	})
	composition.ContributeControllers(b, func(container *composition.Container) ([]application.Controller, error) {
		f, err := formOf(container)
		if err != nil || f.Connector == nil {
			return nil, err
		}
		svc, err := composition.Resolve[*services.IntegrationsService](container)
		if err != nil {
			return nil, err
		}
		inbox, err := c.inbox(container)
		if err != nil {
			return nil, err
		}
		ctrl := &didoxform.Controller{Form: &f, Integrations: svc, IntegrationsPath: integrations.DefaultPath, IntegrationsOrigin: origin}
		if inbox != nil {
			ctrl.Inbox = inbox
		}
		return []application.Controller{ctrl}, nil
	})
}

type didoxState struct{ container *composition.Container }

func (s didoxState) Get(ctx context.Context, tenant, id uuid.UUID) (connectors.Connection, connectors.Credentials, error) {
	store, err := composition.Resolve[connectors.ConnectionStore](s.container)
	if err != nil {
		return connectors.Connection{}, nil, err
	}
	return store.Get(ctx, tenant, id)
}

func (s didoxState) UpdateCredentials(ctx context.Context, tenant, id uuid.UUID, fn func(connectors.Connection, connectors.Credentials) (*connectors.CredentialChange, error)) (connectors.Connection, connectors.Credentials, error) {
	store, err := composition.Resolve[connectors.ConnectionStore](s.container)
	if err != nil {
		return connectors.Connection{}, nil, err
	}
	locker, ok := store.(connectors.CredentialLocker)
	if !ok {
		return connectors.Connection{}, nil, connectors.ErrNotConfigured
	}
	return locker.UpdateCredentials(ctx, tenant, id, fn)
}

func (s didoxState) sealer() (connectors.Sealer, error) {
	store, err := composition.Resolve[connectors.Store](s.container)
	if err != nil {
		return nil, err
	}
	sealer, ok := store.(connectors.Sealer)
	if !ok {
		return nil, connectors.ErrNotConfigured
	}
	return sealer, nil
}

func (s didoxState) Seal(purpose string, content []byte) (string, error) {
	sealer, err := s.sealer()
	if err != nil {
		return "", err
	}
	return sealer.Seal(purpose, content)
}

func (s didoxState) Unseal(purpose, content string) ([]byte, error) {
	sealer, err := s.sealer()
	if err != nil {
		return nil, err
	}
	return sealer.Unseal(purpose, content)
}

type didoxDocumentLock struct {
	container *composition.Container
	slots     chan struct{}
}

func (l didoxDocumentLock) WithDocumentLock(ctx context.Context, s didox.Session, id string, fn func() error) error {
	select {
	case l.slots <- struct{}{}:
		defer func() { <-l.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	db, err := composition.Resolve[*pgxpool.Pool](l.container)
	if err != nil {
		return err
	}
	// The submission uses the main pool to load and refresh credentials.
	conn, err := listenconn.Connect(ctx, db)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := conn.Close(closeCtx); err != nil {
			slog.WarnContext(ctx, "Could not close Didox document lock connection", "error", err)
		}
	}()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	var locked bool
	key := "didox-sign:" + s.TenantID.String() + ":" + s.ConnectionID.String() + ":" + id
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))`, key).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return &catalog.CallError{Code: catalog.CallOutcomeUnknown, Message: "A Didox decision is being submitted"}
	}
	return fn()
}

type didoxUploads struct {
	container   *composition.Container
	privateRoot string
}

func (u didoxUploads) SavePDF(ctx context.Context, tenant uuid.UUID, name string, data []byte) (uuid.UUID, error) {
	svc, err := composition.Resolve[*coreservices.UploadService](u.container)
	if err != nil {
		return uuid.Nil, err
	}
	pool, err := composition.Resolve[*pgxpool.Pool](u.container)
	if err != nil {
		return uuid.Nil, err
	}
	store := services.NewPrivateAttachments(svc, pool, u.privateRoot, services.DidoxDocumentsNamespace, "didoxdocument")
	stored, err := store.Save(ctx, tenant, name, data)
	if errors.Is(err, services.ErrPrivateAttachmentConflict) {
		return uuid.Nil, &catalog.CallError{Code: catalog.CallRejected, Message: "The PDF already exists outside Didox private storage"}
	}
	if err != nil {
		return uuid.Nil, err
	}
	id, err := strconv.ParseUint(stored, 10, 63)
	if err != nil || id == 0 {
		return uuid.Nil, errors.New("invalid core upload ID")
	}
	return services.DidoxUploadID(id), nil
}
