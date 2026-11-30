package oidc

import (
	"context"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/zitadel/oidc/v3/pkg/oidc"
)

type requestedResourcesKey struct{}

// WithRequestedResources attaches RFC 8707 resource indicators to ctx for
// Storage methods handling authorize, token, and refresh requests.
func WithRequestedResources(ctx context.Context, resources ...string) context.Context {
	clean := make([]string, 0, len(resources))
	for _, r := range resources {
		if s := strings.TrimSpace(r); s != "" && !slices.Contains(clean, s) {
			clean = append(clean, s)
		}
	}
	if len(clean) == 0 {
		return ctx
	}
	return context.WithValue(ctx, requestedResourcesKey{}, clean)
}

// RequestedResourcesFrom returns any RFC 8707 resource indicators carried in ctx.
func RequestedResourcesFrom(ctx context.Context) []string {
	v, _ := ctx.Value(requestedResourcesKey{}).([]string)
	return slices.Clone(v)
}

// ValidateResourceIndicator validates a single RFC 8707 resource URI.
// It requires an absolute URI with no fragment or userinfo, using https (or
// http strictly for loopback hosts). When allowed is non-empty, the canonical
// URI must also match an entry in allowed.
func ValidateResourceIndicator(raw string, allowed []string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.Contains(s, "#") {
		return "", oidc.ErrInvalidTarget().WithDescription("resource must be an absolute URI without a fragment")
	}
	u, err := url.Parse(s)
	if err != nil || !u.IsAbs() || u.Host == "" || u.User != nil || u.Fragment != "" {
		return "", oidc.ErrInvalidTarget().WithDescription("resource must be a valid absolute URI")
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
	case "http":
		if !IsLoopbackHost(u.Hostname()) {
			return "", oidc.ErrInvalidTarget().WithDescription("http resource URI is only allowed for loopback hosts")
		}
	default:
		return "", oidc.ErrInvalidTarget().WithDescription("resource URI must use https or loopback http")
	}
	canonical := canonicalResourceURI(u)
	if len(allowed) > 0 {
		matched := false
		for _, a := range allowed {
			au, err := url.Parse(strings.TrimSpace(a))
			if err == nil && canonicalResourceURI(au) == canonical {
				matched = true
				break
			}
		}
		if !matched {
			return "", oidc.ErrInvalidTarget().WithDescription("requested resource is not permitted")
		}
	}
	return canonical, nil
}

// ValidateResourceIndicators validates and deduplicates a slice of RFC 8707
// resource parameters.
func ValidateResourceIndicators(resources []string, allowed []string) ([]string, error) {
	out := make([]string, 0, len(resources))
	for _, r := range resources {
		canonical, err := ValidateResourceIndicator(r, allowed)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, canonical) {
			out = append(out, canonical)
		}
	}
	return out, nil
}

// MergeAudience merges base audiences (e.g. client_id) with valid resource URIs,
// preserving order and deduplicating entries.
func MergeAudience(base, resources []string) []string {
	out := make([]string, 0, len(base)+len(resources))
	for _, a := range base {
		if s := strings.TrimSpace(a); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, r := range resources {
		if s := strings.TrimSpace(r); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// IsLoopbackHost reports whether host is localhost or a loopback IP address
// (127.0.0.1, ::1, etc.).
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(h)
	return err == nil && addr.IsLoopback()
}

func canonicalResourceURI(u *url.URL) string {
	copyURL := *u
	copyURL.Scheme = strings.ToLower(copyURL.Scheme)
	copyURL.Host = strings.ToLower(copyURL.Host)
	copyURL.Fragment = ""
	if copyURL.Path == "/" {
		copyURL.Path = ""
	} else {
		copyURL.Path = strings.TrimRight(copyURL.Path, "/")
	}
	return copyURL.String()
}
