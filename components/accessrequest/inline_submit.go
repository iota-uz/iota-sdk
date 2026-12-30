package accessrequest

import (
	"context"

	"github.com/a-h/templ"

	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
)

const fieldVariant = "variant"

// inlineFieldNames is the hx-params of an inline request: htmx adds the fields
// of the surrounding form to a POST, and a request must not carry them.
const inlineFieldNames = pkgaccess.FieldAction + "," + pkgaccess.FieldScope + "," + pkgaccess.FieldSubject + "," +
	pkgaccess.FieldSeen + "," + pkgaccess.FieldNext + "," + fieldVariant

// inlineIsolationAttrs stops htmx from taking the request settings of the
// surrounding form: its encoding would lose the fields, its hx-select would
// drop the returned control, its confirmation and address belong to the form.
// hx-headers stays inherited: a page may set a CSRF or tenant header there.
var inlineIsolationAttrs = templ.Attributes{
	"hx-encoding":    "unset",
	"hx-include":     "unset",
	"hx-select":      "unset",
	"hx-select-oob":  "unset",
	"hx-confirm":     "unset",
	"hx-prompt":      "unset",
	"hx-push-url":    "false",
	"hx-replace-url": "false",
}

func inlineFields(ctx context.Context, props ControlProps) map[string]string {
	return map[string]string{
		pkgaccess.FieldAction:  props.Target.Action,
		pkgaccess.FieldScope:   props.Target.Scope,
		pkgaccess.FieldSubject: Subject(ctx),
		pkgaccess.FieldSeen:    props.State.Seen(),
		pkgaccess.FieldNext:    props.Next,
		fieldVariant:           string(props.Variant),
	}
}
