package accessrequest

import (
	"context"

	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// fallbackText is the English text of the access request and 403 messages,
// used when the localizer of the request does not carry them, so the denial
// screen never fails to render.
var fallbackText = map[string]string{
	"AccessRequest.Locked":                 "No access",
	"AccessRequest.Request":                "Request access",
	"AccessRequest.RequestAgain":           "Request again",
	"AccessRequest.Retry":                  "Try again",
	"AccessRequest.Pending":                "Request sent",
	"AccessRequest.PendingTitle":           "Request pending",
	"AccessRequest.PendingHint":            "Your request is waiting for a decision.",
	"AccessRequest.Approved":               "Access granted",
	"AccessRequest.ApprovedHint":           "Reload the page to continue.",
	"AccessRequest.Reload":                 "Reload",
	"AccessRequest.Rejected":               "Request declined",
	"AccessRequest.RejectedHint":           "The access was not granted.",
	"AccessRequest.Failed":                 "Could not send the request",
	"AccessRequest.FailedHint":             "Check your connection and try again.",
	"ErrorPages.Forbidden.Title":           "403",
	"ErrorPages.Forbidden.Message":         "Access Denied",
	"ErrorPages.Forbidden._Description":    "You don't have permission to access this resource.",
	"ErrorPages.Forbidden.Home":            "Home",
	"ErrorPages.Forbidden.GoBack":          "Go back",
	"ErrorPages.Forbidden.Eyebrow":         "Error 403",
	"ErrorPages.Forbidden.Heading":         "You don't have access to this page",
	"ErrorPages.Forbidden.FragmentHeading": "You don't have access to this section",
	"ErrorPages.Forbidden.Reason":          "Your account lacks the permission this action needs, so its content is hidden.",
	"ErrorPages.Forbidden.RequestTitle":    "You can request access",
	"ErrorPages.Forbidden.RequestHint":     "Your request goes to the people who can grant this permission. Its status appears here.",
	"ErrorPages.Forbidden.NoRequestHint":   "If you need this access for your work, contact your administrator.",
}

// Text translates an AccessRequest or ErrorPages.Forbidden message, falling
// back to English.
func Text(ctx context.Context, key string) string {
	if text, ok := intl.T(ctx, key); ok && text != "" {
		return text
	}
	if text, ok := fallbackText[key]; ok {
		return text
	}
	return key
}
