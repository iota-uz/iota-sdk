package controllers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/account"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/templates/pages/twofactorsetup"
	"github.com/iota-uz/iota-sdk/modules/core/services/twofactor"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors/serrorhttp"
	tf "github.com/iota-uz/iota-sdk/pkg/twofactor"
)

func factorRequests() mux.MiddlewareFunc {
	limited := middleware.RateLimitPeriod(15, time.Minute, func(r *http.Request) string {
		sess, err := composables.UseSession(r.Context())
		if err != nil {
			return r.RemoteAddr
		}
		return fmt.Sprintf("%s:%d", sess.TenantID(), sess.UserID())
	})
	return func(next http.Handler) http.Handler {
		handler := limited(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			handler.ServeHTTP(w, r)
		})
	}
}

func maskedContact(u user.User, method tf.Method) string {
	if method == tf.MethodEmail && u.Email() != nil {
		return maskedDestination(u.Email().Value(), method)
	}
	if method == tf.MethodSMS && u.Phone() != nil {
		return maskedDestination(u.Phone().Value(), method)
	}
	return ""
}

func maskedDestination(destination string, method tf.Method) string {
	if method == tf.MethodEmail {
		name, domain, ok := strings.Cut(destination, "@")
		if ok && name != "" {
			prefix := ""
			if runes := []rune(name); len(runes) > 1 {
				prefix = string(runes[0])
			}
			return prefix + "•••@" + domain
		}
	}
	if method == tf.MethodSMS {
		number := []rune(destination)
		if len(number) > 4 {
			return "••• •• " + string(number[len(number)-4:])
		}
	}
	return ""
}

func methodChoices(s *twofactor.TwoFactorService, u user.User, next, proof string) *twofactorsetup.MethodChoiceProps {
	p := &twofactorsetup.MethodChoiceProps{NextURL: next, Proof: proof}
	for _, m := range []tf.Method{tf.MethodTOTP, tf.MethodSMS, tf.MethodEmail} {
		current := u.TwoFactorMethod() == m
		available := !current && s.Available(u, m)
		p.Methods = append(p.Methods, twofactorsetup.Method{Value: string(m), Current: current, Available: available, Destination: maskedContact(u, m)})
		if available && p.Selected == "" {
			p.Selected = string(m)
		}
	}
	return p
}

func (c *AccountController) manageFactor(w http.ResponseWriter, r *http.Request, s *twofactor.TwoFactorService) {
	ctx := r.Context()
	u, err := c.userService.SessionUser(ctx)
	if err != nil || !u.Has2FAEnabled() {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	action := twofactor.Action(mux.Vars(r)["action"])
	if action == twofactor.ChangeMethod && !s.CanChange(u) {
		http.Error(w, intl.MustT(ctx, "Account.Security.Unavailable"), http.StatusForbidden)
		return
	}
	if action == twofactor.DisableMethod {
		required, err := s.Required(ctx, u)
		if err != nil || required {
			http.Error(w, intl.MustT(ctx, "Account.Security.Required"), http.StatusForbidden)
			return
		}
	}
	p := twofactorsetup.ConfirmProps{
		Action:      string(action),
		Method:      string(u.TwoFactorMethod()),
		Destination: maskedContact(u, u.TwoFactorMethod()),
		Digits:      s.CodeLength(u.TwoFactorMethod()),
		Recovery:    r.PostFormValue("Recovery") == "true",
	}
	if action == twofactor.ReplaceCodes && p.Recovery {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	if r.PostFormValue("Confirm") == "" {
		if !p.Recovery {
			if _, err := s.BeginVerification(ctx, u.ID()); err != nil {
				p.Error = intl.MustT(ctx, "TwoFactor.Setup.ResendFailed")
			}
		}
		templ.Handler(twofactorsetup.Confirm(p)).ServeHTTP(w, r)
		return
	}
	result, err := s.Manage(ctx, u.ID(), action, strings.TrimSpace(r.PostFormValue("Code")), p.Recovery)
	if err != nil {
		p.Error = intl.MustT(ctx, "TwoFactor.Verify.InvalidCode")
		templ.Handler(twofactorsetup.Confirm(p)).ServeHTTP(w, r)
		return
	}
	switch action {
	case twofactor.ChangeMethod:
		templ.Handler(twofactorsetup.MethodChoice(methodChoices(s, u, account.PasswordPath, result.Proof))).ServeHTTP(w, r)
	case twofactor.ReplaceCodes:
		templ.Handler(twofactorsetup.SetupComplete(&twofactorsetup.SetupCompleteProps{RecoveryCodes: result.Codes, NextURL: account.PasswordPath, Reissued: true})).ServeHTTP(w, r)
	case twofactor.DisableMethod:
		http.Redirect(w, r, account.PasswordPath, http.StatusSeeOther)
	default:
		serrorhttp.WriteTextContext(ctx, w, composables.ErrForbidden, http.StatusForbidden, nil)
	}
}
