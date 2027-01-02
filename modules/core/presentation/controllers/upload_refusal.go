package controllers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/99designs/gqlgen/graphql"
	"github.com/iota-uz/go-i18n/v2/i18n"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// UploadRefusalStatus is the status a refused upload or field assignment gets.
const UploadRefusalStatus = http.StatusUnprocessableEntity

// writeUploadRefusalText answers a refused upload with its translated message
// as a short plain-text body, which the upload widget shows as is. It reports
// false when err is not a refusal.
func writeUploadRefusalText(w http.ResponseWriter, r *http.Request, err error) bool {
	rejection, ok := upload.AsRejection(err)
	if !ok {
		return false
	}
	writeUploadText(w, UploadRefusalStatus, rejection.Message(r.Context()))
	return true
}

func writeUploadText(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, message)
}

// writeUploadDenialText tells a person who may not upload why, with the
// translation of key. Without one it writes the text of the status.
func writeUploadDenialText(w http.ResponseWriter, r *http.Request, status int, key string) {
	message := http.StatusText(status)
	if localizer, ok := intl.UseLocalizer(r.Context()); ok {
		if text, err := localizer.Localize(&i18n.LocalizeConfig{MessageID: key}); err == nil && text != "" {
			message = text
		}
	}
	writeUploadText(w, status, message)
}

// uploadsAuthorizerContext lets the HTTP routes ask a types.UploadsAuthorizer
// written for GraphQL: graphql.AddError panics without a response context.
func uploadsAuthorizerContext(ctx context.Context) context.Context {
	return graphql.WithResponseContext(ctx, graphql.DefaultErrorPresenter, graphql.DefaultRecover)
}

// UploadRefusalResponse is the JSON body of a refused upload.
type UploadRefusalResponse struct {
	Error  string `json:"error"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// writeUploadRefusalJSON answers a refused upload with UploadRefusalResponse.
// It reports false when err is not a refusal.
func writeUploadRefusalJSON(w http.ResponseWriter, r *http.Request, err error) bool {
	rejection, ok := upload.AsRejection(err)
	if !ok {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(UploadRefusalStatus)
	if err := json.NewEncoder(w).Encode(UploadRefusalResponse{
		Error:  rejection.Message(r.Context()),
		Code:   upload.RejectionCode,
		Reason: string(rejection.Reason),
	}); err != nil {
		composables.UseLogger(r.Context()).WithError(err).Warn("upload refusal not written")
	}
	return true
}
