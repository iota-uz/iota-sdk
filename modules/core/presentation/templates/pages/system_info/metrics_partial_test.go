//nolint:staticcheck // ST1003 package name follows directory naming
package system_info

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/health"
	"github.com/stretchr/testify/require"
)

func TestMetricsPartialGitCommitLink(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		metrics  *viewmodels.SystemInfoMetrics
		wantHref string
		wantLink bool
		wantText string
	}{
		{
			name: "renders eai commit link when url is provided",
			metrics: &viewmodels.SystemInfoMetrics{
				GitCommit:    "a460c4a9",
				GitCommitURL: "https://github.com/iota-uz/eai/commit/a460c4a9",
			},
			wantHref: "https://github.com/iota-uz/eai/commit/a460c4a9",
			wantLink: true,
			wantText: "a460c4a9",
		},
		{
			name: "renders plain text when commit url is missing",
			metrics: &viewmodels.SystemInfoMetrics{
				GitCommit: "a460c4a9",
			},
			wantLink: false,
			wantText: "a460c4a9",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			vm := &viewmodels.SystemInfoViewModel{
				Metrics: tt.metrics,
			}

			var builder strings.Builder
			err := MetricsPartial(vm).Render(context.Background(), &builder)
			if err != nil {
				t.Fatalf("render metrics partial: %v", err)
			}

			doc, err := goquery.NewDocumentFromReader(strings.NewReader(builder.String()))
			if err != nil {
				t.Fatalf("parse html: %v", err)
			}

			buildCard := doc.Find("span").FilterFunction(func(_ int, sel *goquery.Selection) bool {
				return strings.TrimSpace(sel.Text()) == "Git Commit"
			}).First().Parent()
			if buildCard.Length() == 0 {
				t.Fatal("git commit row not found")
			}

			link := buildCard.Find("a")
			if tt.wantLink {
				if link.Length() != 1 {
					t.Fatalf("expected one link, got %d", link.Length())
				}

				href, ok := link.Attr("href")
				if !ok {
					t.Fatal("expected href attribute")
				}
				if href != tt.wantHref {
					t.Fatalf("href = %q, want %q", href, tt.wantHref)
				}

				if strings.TrimSpace(link.Text()) != tt.wantText {
					t.Fatalf("link text = %q, want %q", strings.TrimSpace(link.Text()), tt.wantText)
				}

				return
			}

			if link.Length() != 0 {
				t.Fatalf("expected no link, got %d", link.Length())
			}

			text := strings.TrimSpace(buildCard.Find("span.font-mono").Last().Text())
			if text != tt.wantText {
				t.Fatalf("text = %q, want %q", text, tt.wantText)
			}
		})
	}
}

func TestMetricsPartialRuntimeSettingOverrides(t *testing.T) {
	t.Parallel()

	updatedAt := time.Date(2026, 12, 9, 18, 30, 0, 0, time.UTC)
	vm := &viewmodels.SystemInfoViewModel{
		Metrics: &viewmodels.SystemInfoMetrics{},
		RuntimeSettingOverrides: []viewmodels.RuntimeSettingOverrideSummary{
			{
				Key:           "insurance.brv",
				Group:         "Insurance",
				Label:         "Base Calculated Value",
				Type:          "int64",
				Value:         "412000 UZS",
				DefaultValue:  "375000 UZS",
				Revision:      3,
				UpdatedByName: "Alice Admin",
				UpdatedAt:     &updatedAt,
			},
		},
	}

	var builder strings.Builder
	if err := MetricsPartial(vm).Render(context.Background(), &builder); err != nil {
		t.Fatalf("render metrics partial: %v", err)
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(builder.String()))
	if err != nil {
		t.Fatalf("parse html: %v", err)
	}

	row := doc.Find(`tr[data-runtime-setting-override="insurance.brv"]`)
	if row.Length() != 1 {
		t.Fatalf("expected 1 override row, got %d", row.Length())
	}
	if got := strings.TrimSpace(row.Find(`[data-override-value]`).Text()); got != "412000 UZS" {
		t.Fatalf("override value = %q, want %q", got, "412000 UZS")
	}
	if got := strings.TrimSpace(row.Find(`[data-default-value]`).Text()); got != "375000 UZS" {
		t.Fatalf("default value = %q, want %q", got, "375000 UZS")
	}
	if !strings.Contains(row.Text(), "Alice Admin") {
		t.Fatalf("expected row to include updated_by_name, got %q", row.Text())
	}
}

func TestMetricsPartialEntitlements(t *testing.T) {
	t.Parallel()

	vm := &viewmodels.SystemInfoViewModel{
		Metrics: &viewmodels.SystemInfoMetrics{},
		Capabilities: []health.Capability{
			{Key: "entitlement.profile", Name: "Build profile", Source: "starter", Status: health.StatusPermittedByPolicy},
			{Key: "entitlement.feature.paused", Name: "paused", Status: health.StatusPermittedByPolicy},
			{Key: "entitlement.feature.claims", Name: "claims", Status: health.StatusDisabledByBuild},
			{Key: "entitlement.feature.edo", Name: "edo", Status: health.StatusDisabledByLicense},
		},
	}
	var body strings.Builder
	require.NoError(t, MetricsPartial(vm).Render(t.Context(), &body))
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body.String()))
	require.NoError(t, err)
	require.Equal(t, "starter", doc.Find(`[data-capability="entitlement.profile"] [data-capability-source]`).Text())
	permitted := doc.Find(`[data-capability="entitlement.feature.paused"]`).Text()
	require.Contains(t, permitted, "permitted by policy")
	require.NotContains(t, permitted, "enabled")
	require.NotContains(t, permitted, "healthy")
	require.NotContains(t, permitted, "disabled")
	for _, capability := range vm.Capabilities[2:] {
		card := doc.Find(`[data-capability="` + capability.Key + `"]`)
		require.Contains(t, card.Text(), string(capability.Status))
		require.NotContains(t, card.Text(), "unknown")
		require.Zero(t, card.Find("button, input, select").Length())
	}
}
