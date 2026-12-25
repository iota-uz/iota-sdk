package layouts

import (
	"context"

	"github.com/a-h/templ"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/mappers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/shellcontext"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
)

type contactEligibilityKey struct{}

// WithContactEligibility applies the profile's contact predicate to its shell.
func WithContactEligibility(ctx context.Context, eligible twofactor.ContactEligibility) context.Context {
	return context.WithValue(ctx, contactEligibilityKey{}, eligible)
}

func accountView(ctx context.Context, u user.User) *viewmodels.User {
	eligible, _ := ctx.Value(contactEligibilityKey{}).(twofactor.ContactEligibility)
	view := mappers.UserToViewModel(u)
	view.Email = eligible.Contact(u, tf.MethodEmail)
	return view
}

func shellView(ctx context.Context) templ.Component {
	eligible, _ := ctx.Value(contactEligibilityKey{}).(twofactor.ContactEligibility)
	shell := shellcontext.FromContext(ctx)
	if shell.User != nil && !eligible.Allows(tf.MethodEmail, shell.User.Email) {
		shell.User.Email = ""
	}
	return shellcontext.Script(shell)
}
