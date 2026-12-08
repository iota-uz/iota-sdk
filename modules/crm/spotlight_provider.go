// Package crm provides this package.
package crm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/spotlight"
	"github.com/jackc/pgx/v5"
)

type spotlightProvider struct {
	spotlight.StaticProvider
	db spotlight.Queryer
}

var _ spotlight.SearchProvider = &spotlightProvider{}

func newSpotlightProvider(db spotlight.Queryer) *spotlightProvider {
	return &spotlightProvider{
		StaticProvider: spotlight.StaticProvider{
			ID:         "crm.clients",
			EntityType: "client",
		},
		db: db,
	}
}

func (p *spotlightProvider) StreamDocuments(ctx context.Context, scope spotlight.ProviderScope, emit spotlight.DocumentBatchEmitter) error {
	const op serrors.Op = "crm.spotlightProvider.ListDocuments"

	query := `
SELECT id, first_name, last_name, middle_name, updated_at
FROM clients
WHERE tenant_id = $1
ORDER BY id ASC`

	return spotlight.StreamRows(ctx, p.db, op, scope, spotlight.ProviderStreamBatchSize, emit, p.mapRow, query, scope.TenantID)
}

func (p *spotlightProvider) mapRow(rows pgx.Rows, scope spotlight.ProviderScope) (spotlight.SearchDocument, error) {
	var id int64
	var firstName string
	var lastName *string
	var middleName *string
	var updatedAt time.Time
	if err := rows.Scan(&id, &firstName, &lastName, &middleName, &updatedAt); err != nil {
		return spotlight.SearchDocument{}, err
	}
	nameParts := []string{firstName}
	if middleName != nil {
		nameParts = append(nameParts, *middleName)
	}
	if lastName != nil {
		nameParts = append(nameParts, *lastName)
	}
	title := strings.TrimSpace(strings.Join(nameParts, " "))
	if title == "" {
		title = fmt.Sprintf("Client %d", id)
	}
	return spotlight.SearchDocument{
		ID:          fmt.Sprintf("crm:client:%d", id),
		TenantID:    scope.TenantID,
		Provider:    p.ProviderID(),
		EntityType:  p.EntityType,
		Domain:      spotlight.ResultDomainLookup,
		Title:       title,
		Description: title,
		Body:        title,
		SearchText:  title,
		ExactTerms:  spotlight.ExpandExactTerms(fmt.Sprintf("%d", id), title),
		URL:         fmt.Sprintf("/crm/clients?tab=profile&view=%d", id),
		Language:    scope.Language,
		Metadata: map[string]string{
			"source":          "crm.clients",
			"group_key":       "people",
			"group_title_key": "Spotlight.Group.People",
		},
		Access:    spotlight.AccessPolicy{Visibility: spotlight.VisibilityPublic},
		UpdatedAt: updatedAt,
	}, nil
}
