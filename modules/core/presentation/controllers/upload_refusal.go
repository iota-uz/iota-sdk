package controllers

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/pkg/composables"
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
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(UploadRefusalStatus)
	_, _ = io.WriteString(w, rejection.Message(r.Context()))
	return true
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
