package accessrequest

import (
	"context"

	pkgaccess "github.com/iota-uz/iota-sdk/pkg/accessrequest"
)

const fieldVariant = "variant"

// inlineFieldNames is the hx-params of an inline request: htmx adds the fields
// of the surrounding form to a POST, and a request must not carry them.
const inlineFieldNames = pkgaccess.FieldAction + "," + pkgaccess.FieldScope + "," + pkgaccess.FieldSubject + "," +
	pkgaccess.FieldSeen + "," + pkgaccess.FieldNext + "," + fieldVariant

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
