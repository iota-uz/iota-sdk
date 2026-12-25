package controllers

import (
	"encoding/base64"
	"net/http"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// POST and redirect targets can have different default cookie paths.
type factorFlash string

const (
	setupFlash  factorFlash = "/login/2fa/setup"
	verifyFlash factorFlash = "/login/2fa/verify"
)

func (f factorFlash) cookie(r *http.Request, kind string) (*http.Cookie, error) {
	sess, err := composables.UseSession(r.Context())
	if err != nil {
		return nil, err
	}
	return &http.Cookie{
		Name: "2fa-" + kind + "-" + session.HashToken(sess.Token()),
		Path: string(f), HttpOnly: true, Secure: r.TLS != nil,
		SameSite: http.SameSiteLaxMode, MaxAge: 120,
	}, nil
}

func (f factorFlash) set(w http.ResponseWriter, r *http.Request, kind string, message []byte) {
	cookie, err := f.cookie(r, kind)
	if err != nil {
		return
	}
	cookie.Value = base64.URLEncoding.EncodeToString(message)
	http.SetCookie(w, cookie)
}

func (f factorFlash) take(w http.ResponseWriter, r *http.Request, kind string) ([]byte, error) {
	cookie, err := f.cookie(r, kind)
	if err != nil {
		return nil, err
	}
	stored, err := r.Cookie(cookie.Name)
	if err == http.ErrNoCookie {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cookie.MaxAge = -1
	http.SetCookie(w, cookie)
	return base64.URLEncoding.DecodeString(stored.Value)
}
