package didox

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
)

type Reference string

const (
	Banks    Reference = "banks"
	Measures Reference = "measures"
	Regions  Reference = "regions"
)

type catalogKey struct {
	reference Reference
	locale    string
}

type catalogEntry struct {
	loadedAt time.Time
	body     json.RawMessage
}

// ReferenceData returns the public Didox catalog for assembling a document.
// Each catalog and language is shared across connections for 24 hours.
func (c *Connector) ReferenceData(ctx context.Context, session Session, reference Reference) (json.RawMessage, error) {
	switch reference {
	case Banks, Measures, Regions:
	default:
		return nil, callError(catalog.CallInvalidRequest, "Unknown Didox reference catalog")
	}
	creds, err := c.token(ctx, session.TenantID, session.ConnectionID, "", false)
	if err != nil {
		return nil, err
	}
	p, _ := parseCredentials(creds)
	key := catalogKey{reference, p.Locale}
	find := func() (catalogEntry, bool) {
		if v, ok := c.catalogs.Load(key); ok {
			entry := v.(catalogEntry)
			return entry, c.config.Now().Before(entry.loadedAt.Add(24 * time.Hour))
		}
		return catalogEntry{}, false
	}
	if entry, ok := find(); ok {
		return append(json.RawMessage(nil), entry.body...), nil
	}
	result := c.catalogLoads.DoChan(string(reference)+":"+p.Locale, func() (any, error) {
		if entry, ok := find(); ok {
			return entry, nil
		}
		res, used, err := c.authorized(ctx, session.TenantID, session.ConnectionID, request{
			method: http.MethodGet, path: "/v1/" + string(reference) + "/all", retry: true,
		})
		if err != nil {
			return nil, err
		}
		body := c.safeJSON(res.body, used["password"], used[userKey], used[expiresAt])
		if body == nil {
			return nil, callError(catalog.CallUnavailable, "Invalid Didox catalog response")
		}
		entry := catalogEntry{loadedAt: c.config.Now(), body: body}
		c.catalogs.Store(key, entry)
		return entry, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case loaded := <-result:
		if loaded.Err != nil {
			return nil, loaded.Err
		}
		return append(json.RawMessage(nil), loaded.Val.(catalogEntry).body...), nil
	}
}
