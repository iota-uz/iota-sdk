package controllers_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSystemInfoResourceCards(t *testing.T) {
	const basePath = "/system/info"
	var metrics viewmodels.SystemInfoMetrics
	suite := itf.NewSuiteBuilder(t).
		WithComponents(core.NewComponent(&core.ModuleOptions{PermissionSchema: &rbac.PermissionSchema{}})).
		Build().
		AsUser(itf.User())
	suite.Register(controllers.NewHealthUIController(map[string]any{
		"options": &controllers.HealthUIControllerOptions{
			BuildViewModel: func(_ context.Context, r *http.Request) (*viewmodels.SystemInfoViewModel, error) {
				return viewmodels.NewSystemInfoViewModel(&metrics, nil, r), nil
			},
		},
	}))

	const mountPath = "/data/<volume>&archive"
	for _, test := range []struct {
		name            string
		language        string
		quota           float64
		mountPath       string
		diskUnavailable bool
		cpuCard         string
		runtimeCPU      string
		diskMessage     string
	}{
		{
			name:       "host defaults",
			language:   "en",
			cpuCard:    "8 cores",
			runtimeCPU: "8",
		},
		{
			name:       "fractional CPU and mounted disk",
			language:   "en",
			quota:      1.25,
			mountPath:  mountPath,
			cpuCard:    "1.25 vCPU",
			runtimeCPU: "1.25 vCPU",
		},
		{
			name:            "small CPU quota and unavailable disk",
			language:        "ru",
			quota:           0.005,
			mountPath:       mountPath,
			diskUnavailable: true,
			cpuCard:         "0.005 vCPU",
			runtimeCPU:      "0.005 vCPU",
			diskMessage:     "Квота диска недоступна",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			metrics = viewmodels.SystemInfoMetrics{
				NumCPU:               8,
				CPUQuotaCores:        test.quota,
				DiskMountPath:        test.mountPath,
				DiskQuotaUnavailable: test.diskUnavailable,
				DiskPercent:          87,
				DiskUsed:             87 << 30,
				DiskTotal:            100 << 30,
			}
			for _, endpoint := range []struct {
				name string
				hx   bool
			}{
				{name: "initial page"},
				{name: "HTMX refresh", hx: true},
			} {
				t.Run(endpoint.name, func(t *testing.T) {
					path := basePath
					if endpoint.hx {
						path += "/metrics"
					}
					req := suite.GET(path).Header("Accept-Language", test.language)
					if endpoint.hx {
						req.Header("HX-Request", "true")
					}
					body := req.Expect(t).Status(http.StatusOK).Body()
					doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
					require.NoError(t, err)
					if !endpoint.hx {
						assert.Equal(t, basePath+"/metrics", doc.Find("#system-metrics-container").AttrOr("hx-get", ""))
					}

					cpu := doc.Find(`[data-testid="system-info-cpu-card"]`)
					require.Equal(t, 1, cpu.Length())
					assert.Contains(t, cpu.Text(), test.cpuCard)
					require.Equal(t, 1, doc.Find(`[data-testid="system-info-memory-card"]`).Length())
					runtimeCPU := doc.Find("span").FilterFunction(func(_ int, sel *goquery.Selection) bool {
						return sel.Text() == "CPUs"
					}).Next()
					assert.Equal(t, test.runtimeCPU, strings.TrimSpace(runtimeCPU.Text()))

					disk := doc.Find(`[data-testid="system-info-disk-card"]`)
					require.Equal(t, 1, disk.Length())
					assert.Equal(t, test.mountPath, disk.Find("p.font-mono").Text())
					assert.Empty(t, disk.Find("volume").Nodes)
					if test.diskUnavailable {
						assert.Contains(t, disk.Text(), test.diskMessage)
						assert.NotContains(t, disk.Text(), "%")
						assert.NotContains(t, disk.Text(), "GB")
						assert.NotContains(t, disk.Text(), "KB")
						assert.Empty(t, disk.Find(`[style*="width"], .bg-pink, .bg-yellow`).Nodes)
					} else {
						assert.Contains(t, disk.Text(), "87%")
						assert.Contains(t, disk.Text(), "87 GB / 100 GB")
						assert.Equal(t, 1, disk.Find(`[style="width: 87%;"]`).Length())
					}
				})
			}
		})
	}
}
