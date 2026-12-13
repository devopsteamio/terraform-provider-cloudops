package provider

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// monitoringActiveAlertsPayload mirrors GET /api/alerts/active: raw
// Alertmanager v2 alerts plus an availability flag. One tenant alert (raised
// by a Cloud-Ops rule) and one infra Watchdog alert, to exercise tenant_only.
var monitoringActiveAlertsPayload = map[string]any{
	"available": true,
	"alerts": []map[string]any{
		{
			"fingerprint": "abcdef0123456789",
			"labels": map[string]string{
				"alertname":  "cloudops_cpu_usage",
				"alert_type": "cpu_usage",
				"severity":   "warning",
				"rule_id":    "6a1f74e2-0000-0000-0000-000000000001",
				"instance":   "10.0.0.5:9100",
				"source":     "prometheus",
			},
			"annotations": map[string]string{
				"summary":   "CPU usage above 90%",
				"server_id": "11111111-2222-3333-4444-555555555555",
				"value":     "95.2",
			},
			"status":   map[string]any{"state": "active"},
			"startsAt": "2026-07-15T09:00:00Z",
			"endsAt":   "2026-07-15T12:00:00Z",
		},
		{
			"fingerprint": "watchdog000000",
			"labels": map[string]string{
				"alertname": "Watchdog",
				"severity":  "none",
			},
			"annotations": map[string]string{},
			"status":      map[string]any{"state": "active"},
			"startsAt":    "2026-07-01T00:00:00Z",
			"endsAt":      "2026-07-16T00:00:00Z",
		},
	},
}

func TestAccMonitoringActiveAlertsDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	srv.Handle("/api/alerts/active", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(map[string]string{"detail": "method not allowed"})
			return
		}
		_ = json.NewEncoder(w).Encode(monitoringActiveAlertsPayload)
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_active_alerts" "all" {}

data "cloudops_active_alerts" "mine" {
  tenant_only = true
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					// Unfiltered feed: everything Alertmanager fires, Watchdog included.
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.all", "available", "true"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.all", "alerts.#", "2"),
					// tenant_only keeps just the Cloud-Ops rule alert.
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.mine", "alerts.#", "1"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.mine", "alerts.0.labels.alertname", "cloudops_cpu_usage"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.mine", "alerts.0.labels.rule_id", "6a1f74e2-0000-0000-0000-000000000001"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.mine", "alerts.0.annotations.summary", "CPU usage above 90%"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.mine", "alerts.0.state", "active"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.mine", "alerts.0.starts_at", "2026-07-15T09:00:00Z"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.mine", "alerts.0.fingerprint", "abcdef0123456789"),
				),
			},
		},
	})
}

// TestAccMonitoringActiveAlertsUnavailable covers the graceful-degradation
// path: Alertmanager unconfigured returns {alerts: [], available: false}
// instead of an error.
func TestAccMonitoringActiveAlertsUnavailable(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	srv.Handle("/api/alerts/active", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"alerts": []any{}, "available": false})
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_active_alerts" "none" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.none", "available", "false"),
					resource.TestCheckResourceAttr("data.cloudops_active_alerts.none", "alerts.#", "0"),
				),
			},
		},
	})
}
