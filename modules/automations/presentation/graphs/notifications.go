package graphs

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/automations/notifygraphs"
	"github.com/iota-uz/iota-sdk/modules/automations/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/notification"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/notifications"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/automation/builtin/notify"
	"github.com/iota-uz/iota-sdk/pkg/automation/engine"
	"github.com/iota-uz/iota-sdk/pkg/clienthost/solid"
	"github.com/iota-uz/iota-sdk/pkg/listext"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// RouteNotifications is the section «Notifications» of automations (#1351).
const RouteNotifications = "automations.notifications"

// NotificationsPath is the section's path under the list path.
const NotificationsPath = "/notifications"

// RPC methods of the section «Notifications».
const (
	MethodNotifications       = "automations.notifications"
	MethodNotificationsAdd    = "automations.notifications_add"
	MethodNotificationsCreate = "automations.notifications_create"
	MethodNotificationsTest   = "automations.notifications_test"
	MethodNotificationsOwn    = "automations.notifications_own"
	MethodRecipients          = "automations.recipients"
)

// RecipientDirectory is who a delivery node may name and on which channels: the people, groups and roles of
// the tenant in ctx (the core notification routing service).
type RecipientDirectory interface {
	Users(ctx context.Context, query string, offset int) (items []RecipientOption, more bool, err error)
	UsersByIDs(ctx context.Context, ids []uint) ([]RecipientOption, error)
	Groups(ctx context.Context) ([]RecipientOption, error)
	Roles(ctx context.Context) ([]RecipientOption, error)
	Channels(ctx context.Context, language string) ([]ChannelOption, error)
}

// Notifications configures the section «Notifications»; nil in Config: the section is not offered.
type Notifications struct {
	Catalog    notifygraphs.NotificationCatalog
	Recipients RecipientDirectory
	// Manage manages notification graphs without Automations.Author (NotificationRules.Manage).
	Manage permission.Permission
	// Read reads the section (NotificationRules.Read).
	Read permission.Permission
	// ChannelsPath is the page of the channels and the delivery queue (default /settings/notifications/channels).
	ChannelsPath string
}

func (c *Controller) notifPerms() (string, string) {
	n := c.cfg.Notifications
	if n == nil {
		return "", ""
	}
	manage, read := "", ""
	if n.Manage != nil {
		manage = n.Manage.Name()
	}
	if n.Read != nil {
		read = n.Read.Name()
	}
	return manage, read
}

// readPolicy opens a page to readers of automations and of notification graphs.
func (c *Controller) readPolicy() application.RouteOption {
	perms := []permission.Permission{permissions.AutomationsRead}
	if n := c.cfg.Notifications; n != nil {
		for _, p := range []permission.Permission{n.Read, n.Manage} {
			if p != nil {
				perms = append(perms, p)
			}
		}
	}
	return application.RequireAny(perms...)
}

// actorAny is the engine actor of the session's user when it holds every permission of one of the sets; an
// empty permission name never matches.
func actorAny(ctx context.Context, sets ...[]string) (engine.Actor, error) {
	sub, err := listext.SubjectFromContext(ctx)
	if err != nil {
		return engine.Actor{}, solid.NewRPCError(solid.CodeUnauthenticated, "sign in required", nil)
	}
	wanted := make([]string, 0, len(sets))
	for _, set := range sets {
		ok := len(set) > 0
		for _, p := range set {
			if p == "" || !sub.Has(p) {
				ok = false
				break
			}
		}
		if ok {
			return engine.Actor{TenantID: sub.TenantID, UserID: sub.UserID, Origin: originFrom(ctx), Subject: sub}, nil
		}
		wanted = append(wanted, strings.Join(set, " and "))
	}
	return engine.Actor{}, forbidden("permission " + strings.Join(wanted, " or ") + " is required")
}

// readActor admits a reader of automations or of notification graphs; the engine judges each graph.
func (c *Controller) readActor(ctx context.Context) (engine.Actor, error) {
	manage, read := c.notifPerms()
	return actorAny(ctx, []string{permRead}, []string{read}, []string{manage})
}

// authorActor admits an author of automations or a manager of notification graphs; the engine refuses the
// latter any graph that is not a notification graph (S5).
func (c *Controller) authorActor(ctx context.Context) (engine.Actor, error) {
	manage, _ := c.notifPerms()
	return actorAny(ctx, []string{permAuthor}, []string{manage})
}

// enableActor admits who enables automations or manages notification graphs.
func (c *Controller) enableActor(ctx context.Context) (engine.Actor, error) {
	manage, _ := c.notifPerms()
	return actorAny(ctx, []string{permEnable}, []string{manage})
}

// canOn is what the caller may do with a graph of the scope: a manager of notifications authors and
// enables a notification graph.
func (c *Controller) canOn(a engine.Actor, scope string) Can {
	can := canOf(a.Subject, a.Origin != engine.OriginHuman)
	manage, _ := c.notifPerms()
	if scope == notify.ScopeName && manage != "" && a.Subject.Has(manage) {
		can.Author = true
		can.Enable = a.Origin == engine.OriginHuman
	}
	return can
}

func (c *Controller) notifications(ctx context.Context, _ NotificationsRequest) (NotificationsResponse, error) {
	if c.cfg.Notifications == nil {
		return NotificationsResponse{}, rpcError(ErrUnavailable, "the notifications section is not configured", nil)
	}
	a, err := c.readActor(ctx)
	if err != nil {
		return NotificationsResponse{}, err
	}
	lang := listext.LangFromContext(ctx)
	cat := c.cfg.Notifications.Catalog
	// One read of the graphs serves the catalog, the Configure choices and «Needs attention».
	ctx = notifygraphs.WithGraphCache(ctx)
	events, err := cat.List(ctx, a, lang)
	if err != nil {
		return NotificationsResponse{}, mapNotifErr(err)
	}
	graphs, err := cat.Graphs(ctx, a)
	if err != nil {
		return NotificationsResponse{}, mapNotifErr(err)
	}
	attention, err := cat.Attention(ctx, a)
	if err != nil {
		return NotificationsResponse{}, mapNotifErr(err)
	}
	manage, _ := c.notifPerms()
	human := a.Origin == engine.OriginHuman
	out := NotificationsResponse{
		Events: make([]NotificationEvent, 0, len(events)), Graphs: make([]NotificationGraph, 0, len(graphs)),
		Attention: make([]NotificationAttention, 0, len(attention)), Channels: []ChannelOption{},
		Can: NotificationsCan{
			Manage: a.Subject.Has(manage) || a.Subject.Has(permAuthor),
			Enable: human && (a.Subject.Has(manage) || a.Subject.Has(permEnable)),
			Test:   a.Subject.Has(manage),
		},
		ChannelsPath: c.cfg.Notifications.ChannelsPath,
	}
	for _, e := range events {
		ev := NotificationEvent{
			Key: e.EventKey, Module: e.Module, Title: e.Title, Description: e.Description, Native: e.Native,
			Graphs: make([]NotificationGraphRef, 0, len(e.Graphs)), RecipientKeys: make([]RecipientKeyOption, 0, len(e.RecipientKeys)),
		}
		for _, g := range e.Graphs {
			ev.Graphs = append(ev.Graphs, NotificationGraphRef{ID: g.ID.String(), Name: g.Name, Enabled: g.Enabled, Delivers: g.Delivers})
		}
		for _, k := range e.RecipientKeys {
			ev.RecipientKeys = append(ev.RecipientKeys, RecipientKeyOption{Key: k.Key, Name: k.Name})
		}
		if e.Legacy != nil {
			l := NotificationLegacy{Enabled: e.Legacy.Enabled, Users: e.Legacy.Users, Groups: e.Legacy.Groups, Roles: e.Legacy.Roles, RecipientKeys: e.Legacy.RecipientKeys, Channels: []string{}}
			for _, ch := range e.Legacy.Channels {
				l.Channels = append(l.Channels, string(ch))
			}
			l.Params = legacyParams(e.Legacy.Rule, l.Channels)
			ev.Legacy = &l
		}
		out.Events = append(out.Events, ev)
	}
	for _, g := range graphs {
		ng := NotificationGraph{ID: g.ID.String(), Name: g.Name, Enabled: g.Enabled, Version: g.LatestVersion, Nodes: make([]NotificationDeliverNode, 0, len(g.Nodes))}
		for _, n := range g.Nodes {
			ng.Nodes = append(ng.Nodes, NotificationDeliverNode{ID: n.ID, Events: n.Events, RecipientKeys: n.RecipientKeys})
		}
		out.Graphs = append(out.Graphs, ng)
	}
	for _, item := range attention {
		out.Attention = append(out.Attention, NotificationAttention{ID: item.ID.String(), Name: item.Name, Reason: string(item.Reason), Owner: item.Owner})
	}
	if c.cfg.Notifications.Recipients != nil {
		if out.Channels, err = c.cfg.Notifications.Recipients.Channels(ctx, lang); err != nil {
			return NotificationsResponse{}, err
		}
	}
	return out, nil
}

// notifSaveResult turns a refusal of add or create into the section's result; other errors are RPC errors.
func (c *Controller) notifSaveResult(ctx context.Context, a engine.Actor, id uuid.UUID, err error) (NotificationsSaveResult, error) {
	var (
		verr     *engine.ValidationError
		conflict *engine.ConflictError
		scope    *engine.ScopeError
	)
	switch {
	case errors.As(err, &verr):
		return NotificationsSaveResult{Errors: graphErrors(verr.Errors)}, nil
	case errors.As(err, &conflict):
		names := c.names(ctx, a.TenantID, conflict.By)
		out := &Conflict{By: nameOf(names, conflict.By), Version: conflict.Latest}
		if v, err := c.cfg.Engine.Service.GetVersion(ctx, a, id, conflict.Latest); err == nil {
			out.At = v.CreatedAt.UTC().Format(time.RFC3339)
		}
		return NotificationsSaveResult{Conflict: out}, nil
	case errors.As(err, &scope):
		return NotificationsSaveResult{Errors: []GraphError{{Path: "graph", Code: engine.CodeOutsideScope, Message: scope.Message()}}}, nil
	}
	return NotificationsSaveResult{}, mapNotifErr(err)
}

func (c *Controller) notificationsAdd(ctx context.Context, req NotificationsAddRequest) (NotificationsSaveResult, error) {
	if c.cfg.Notifications == nil {
		return NotificationsSaveResult{}, rpcError(ErrUnavailable, "the notifications section is not configured", nil)
	}
	a, err := c.authorActor(ctx)
	if err != nil {
		return NotificationsSaveResult{}, err
	}
	id, err := parseID(req.AutomationID)
	if err != nil {
		return NotificationsSaveResult{}, err
	}
	err = c.cfg.Notifications.Catalog.AddToGraph(ctx, a, req.EventKey, id, req.DeliverNodeID, req.ExpectedVersion)
	if err != nil {
		return c.notifSaveResult(ctx, a, id, err)
	}
	return NotificationsSaveResult{OK: true, ID: id.String()}, nil
}

func (c *Controller) notificationsCreate(ctx context.Context, req NotificationsCreateRequest) (NotificationsSaveResult, error) {
	if c.cfg.Notifications == nil {
		return NotificationsSaveResult{}, rpcError(ErrUnavailable, "the notifications section is not configured", nil)
	}
	a, err := c.authorActor(ctx)
	if err != nil {
		return NotificationsSaveResult{}, err
	}
	p, err := deliverParams(req.Params)
	if err != nil {
		return NotificationsSaveResult{}, rpcError(ErrInvalidInput, err.Error(), nil)
	}
	id, err := c.cfg.Notifications.Catalog.CreateGraph(ctx, a, req.Name, req.EventKeys, p)
	if err != nil && id == uuid.Nil {
		return c.notifSaveResult(ctx, a, id, err)
	}
	out := NotificationsSaveResult{OK: true, ID: id.String()}
	if err != nil {
		// Created, not enabled: the graph opens and says why.
		out.EnableFailed = true
	}
	return out, nil
}

// legacyParams is the rule as the params of a delivery node.
func legacyParams(rule notifications.Rule, channels []string) DeliverParams {
	p := DeliverParams{Users: []int64{}, Groups: []string{}, Roles: []int64{}, RecipientKeys: append([]string{}, rule.RecipientKeys...), Channels: channels}
	for _, id := range rule.UserIDs {
		p.Users = append(p.Users, int64(id))
	}
	for _, id := range rule.GroupIDs {
		p.Groups = append(p.Groups, id.String())
	}
	for _, id := range rule.RoleIDs {
		p.Roles = append(p.Roles, int64(id))
	}
	return p
}

func deliverParams(in DeliverParams) (notify.DeliverRuleParams, error) {
	var p notify.DeliverRuleParams
	for _, id := range in.Users {
		if id <= 0 || id > 1<<32-1 {
			return p, errors.New("invalid user")
		}
		p.UserIDs = append(p.UserIDs, uint(id))
	}
	for _, s := range in.Groups {
		id, err := uuid.Parse(s)
		if err != nil {
			return p, errors.New("invalid group")
		}
		p.GroupIDs = append(p.GroupIDs, id)
	}
	for _, id := range in.Roles {
		if id <= 0 || id > 1<<32-1 {
			return p, errors.New("invalid role")
		}
		p.RoleIDs = append(p.RoleIDs, uint(id))
	}
	p.RecipientKeys = in.RecipientKeys
	for _, ch := range in.Channels {
		p.Channels = append(p.Channels, notifications.Channel(ch))
	}
	if in.Level != "" {
		l := notification.Level(in.Level)
		if !l.Valid() {
			return p, errors.New("invalid level")
		}
		p.Level = &l
	}
	return p, nil
}

func (c *Controller) notificationsTest(ctx context.Context, req NotificationsTestRequest) (NotificationsTestResponse, error) {
	if c.cfg.Notifications == nil {
		return NotificationsTestResponse{}, rpcError(ErrUnavailable, "the notifications section is not configured", nil)
	}
	manage, _ := c.notifPerms()
	a, err := actorAny(ctx, []string{manage})
	if err != nil {
		return NotificationsTestResponse{}, err
	}
	res, err := c.cfg.Notifications.Catalog.TestSend(ctx, a, req.EventKey)
	if err != nil {
		return NotificationsTestResponse{}, mapNotifErr(err)
	}
	return NotificationsTestResponse{Recipients: res.Recipients, ToSelf: res.ToSelf, SkippedKeys: res.SkippedKeys}, nil
}

func (c *Controller) notificationsOwn(ctx context.Context, req IDRequest) (EnableResponse, error) {
	if c.cfg.Notifications == nil {
		return EnableResponse{}, rpcError(ErrUnavailable, "the notifications section is not configured", nil)
	}
	a, err := c.enableActor(ctx)
	if err != nil {
		return EnableResponse{Error: ErrForbidden}, nil //nolint:nilerr // the refusal is a result of the contract
	}
	id, err := parseID(req.ID)
	if err != nil {
		return EnableResponse{}, err
	}
	err = c.cfg.Notifications.Catalog.TakeOwnership(ctx, a, id)
	var verr *engine.ValidationError
	switch {
	case err == nil:
		am, err := c.cfg.Engine.Service.Get(ctx, a, id)
		if err != nil {
			return EnableResponse{}, mapErr(err)
		}
		ev := 0
		if am.EnabledVersion != nil {
			ev = *am.EnabledVersion
		}
		return EnableResponse{OK: true, EnabledVersion: ev}, nil
	case errors.Is(err, engine.ErrHumanRequired):
		return EnableResponse{Error: ErrHumanRequired}, nil
	case errors.As(err, &verr):
		return EnableResponse{Error: ErrValidationFailed, Errors: graphErrors(verr.Errors)}, nil
	case errors.Is(err, engine.ErrForbidden):
		return EnableResponse{Error: ErrForbidden}, nil
	}
	return EnableResponse{}, mapErr(err)
}

// maxRecipientIDs bounds the ids one recipients call names.
const maxRecipientIDs = 200

func (c *Controller) recipients(ctx context.Context, req RecipientsRequest) (RecipientsResponse, error) {
	if c.cfg.Notifications == nil || c.cfg.Notifications.Recipients == nil {
		return RecipientsResponse{}, rpcError(ErrUnavailable, "the recipient directory is not configured", nil)
	}
	if _, err := c.readActor(ctx); err != nil {
		return RecipientsResponse{}, err
	}
	dir := c.cfg.Notifications.Recipients
	out := RecipientsResponse{Items: []RecipientOption{}}
	var err error
	switch req.Kind {
	case "users":
		if len(req.IDs) > 0 {
			if len(req.IDs) > maxRecipientIDs {
				return RecipientsResponse{}, rpcError(ErrInvalidInput, "too many ids", nil)
			}
			ids := make([]uint, 0, len(req.IDs))
			for _, s := range req.IDs {
				if id, err := strconv.ParseUint(s, 10, 32); err == nil && id > 0 {
					ids = append(ids, uint(id))
				}
			}
			out.Items, err = dir.UsersByIDs(ctx, ids)
		} else {
			out.Items, out.HasMore, err = dir.Users(ctx, req.Query, max(req.Offset, 0))
		}
	case "groups":
		out.Items, err = dir.Groups(ctx)
	case "roles":
		out.Items, err = dir.Roles(ctx)
	default:
		return RecipientsResponse{}, rpcError(ErrInvalidInput, "kind is users, groups or roles", nil)
	}
	if err != nil {
		return RecipientsResponse{}, err
	}
	if out.Items == nil {
		out.Items = []RecipientOption{}
	}
	if req.Kind != "users" && strings.TrimSpace(req.Query) != "" {
		q := strings.ToLower(strings.TrimSpace(req.Query))
		kept := out.Items[:0]
		for _, item := range out.Items {
			if strings.Contains(strings.ToLower(item.Label), q) {
				kept = append(kept, item)
			}
		}
		out.Items = kept
	}
	return out, nil
}

func mapNotifErr(err error) error {
	switch {
	case errors.Is(err, notifygraphs.ErrNotNative):
		return rpcError(ErrInvalidInput, "the event is delivered by its rule", map[string]any{"reason": "not_native"})
	case errors.Is(err, notifygraphs.ErrUnknownEvent):
		return rpcError(ErrInvalidInput, "unknown event", map[string]any{"reason": "unknown_event"})
	case errors.Is(err, notifygraphs.ErrNoDeliverNode):
		return rpcError(ErrInvalidInput, "the graph has no such delivery node", map[string]any{"reason": "no_deliver_node"})
	case errors.Is(err, notifygraphs.ErrTriggerHasPath):
		return rpcError(ErrInvalidInput, "the event already has its own path in the graph: change it in the editor", map[string]any{"reason": "trigger_has_path"})
	case errors.Is(err, notifygraphs.ErrAlreadyDelivered):
		return rpcError(ErrInvalidInput, "the delivery step already delivers the event", map[string]any{"reason": "already_delivered"})
	}
	if code := serrors.CodeOf(err); code == serrors.FailedPrecondition || code == serrors.Unavailable {
		return rpcError(ErrUnavailable, err.Error(), nil)
	} else if code == serrors.Invalid {
		return rpcError(ErrInvalidInput, err.Error(), nil)
	}
	return mapErr(err)
}
