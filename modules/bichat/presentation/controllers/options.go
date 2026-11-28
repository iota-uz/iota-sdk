// Package controllers provides this package.
package controllers

import (
	"context"
	"strings"

	"github.com/iota-uz/iota-sdk/modules/bichat/permissions"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/sirupsen/logrus"
)

type ControllerOptions struct {
	BasePath                string
	RequireAccessPermission permission.Permission
	ReadAllPermission       permission.Permission
	Logger                  *logrus.Logger
	// DebugModeAuthorizer decides whether the caller may enable debug mode.
	// Nil means debug mode is never enabled from a request.
	DebugModeAuthorizer func(ctx context.Context) bool
}

type ControllerOption func(*ControllerOptions)

func WithBasePath(path string) ControllerOption {
	return func(o *ControllerOptions) { o.BasePath = path }
}

func WithRequireAccessPermission(p permission.Permission) ControllerOption {
	return func(o *ControllerOptions) { o.RequireAccessPermission = p }
}

func WithReadAllPermission(p permission.Permission) ControllerOption {
	return func(o *ControllerOptions) { o.ReadAllPermission = p }
}

func WithLogger(logger *logrus.Logger) ControllerOption {
	return func(o *ControllerOptions) { o.Logger = logger }
}

// WithDebugModeAuthorizer lets callers for whom authorize returns true turn on
// debug mode from the stream request. Debug mode tells the model to disclose
// implementation details (tool calls, SQL), so it is off unless authorized; a
// refused request is served without it rather than rejected.
func WithDebugModeAuthorizer(authorize func(ctx context.Context) bool) ControllerOption {
	return func(o *ControllerOptions) { o.DebugModeAuthorizer = authorize }
}

func defaultControllerOptions() ControllerOptions {
	return ControllerOptions{
		BasePath:          "/bi-chat",
		ReadAllPermission: permissions.BiChatReadAll,
	}
}

func applyControllerOptions(opts ...ControllerOption) ControllerOptions {
	o := defaultControllerOptions()
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	o.BasePath = normalizeBasePath(o.BasePath)
	if o.ReadAllPermission == nil {
		o.ReadAllPermission = permissions.BiChatReadAll
	}
	return o
}

func normalizeBasePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return "/bi-chat"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if p != "/" {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}
