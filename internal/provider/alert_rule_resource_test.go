package provider

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// monitoringRegisterAlertRules wires /api/alerts/rules into the fake with the
// backend's quirks: rules are always created enabled (the create schema has no
// enabled field), threshold defaults to 90, and server_name is resolved from
// server_id. GET .../webhook-secret answers a stable per-rule secret, or 404
// when the rule has no webhook, as the API does.
func monitoringRegisterAlertRules(s *fake.Server) {
	s.Handle("GET /api/alerts/rules/{id}/webhook-secret", func(w http.ResponseWriter, r *http.Request) {
		// The fake dispatches via mux.Handler, so PathValue is not populated.
		id := strings.Split(r.URL.Path, "/")[4]
		item := s.Get("/api/alerts/rules", id)
		w.Header().Set("Content-Type", "application/json")
		if item == nil || item["webhook_url"] == nil || item["webhook_url"] == "" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"This rule has no webhook URL"}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"webhook_secret":"whsec_fake_%s"}`, id)
	})
	fill := func(item fake.Item) {
		if v, ok := item["server_id"].(string); ok && v != "" {
			item["server_name"] = "fake-server"
		}
	}
	s.Register(fake.Collection{
		Path:         "/api/alerts/rules",
		ListEnvelope: "rules",
		OnCreate: func(item fake.Item) {
			// Backend ignores any enabled value on create — always true.
			item["enabled"] = true
			if _, ok := item["threshold"]; !ok {
				item["threshold"] = 90
			}
			fill(item)
		},
		OnUpdate: fill,
	})
}

func TestAccMonitoringAlertRuleResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	monitoringRegisterAlertRules(srv)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create with server defaults (threshold 90, enabled true)
				Config: srv.ProviderConfig() + `
resource "cloudops_alert_rule" "test" {
  name       = "cpu-high"
  alert_type = "cpu_usage"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_alert_rule.test", "id"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "name", "cpu-high"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "alert_type", "cpu_usage"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "threshold", "90"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "enabled", "true"),
					resource.TestCheckNoResourceAttr("cloudops_alert_rule.test", "server_id"),
					resource.TestCheckNoResourceAttr("cloudops_alert_rule.test", "webhook_secret"),
					resource.TestCheckResourceAttrSet("cloudops_alert_rule.test", "created_at"),
				),
			},
			{ // Import round-trip
				ResourceName:      "cloudops_alert_rule.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update: rename, retune, disable, add description
				Config: srv.ProviderConfig() + `
resource "cloudops_alert_rule" "test" {
  name        = "cpu-high-renamed"
  alert_type  = "cpu_usage"
  threshold   = 95
  enabled     = false
  description = "warn ops"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_alert_rule.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "name", "cpu-high-renamed"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "threshold", "95"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "enabled", "false"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "description", "warn ops"),
				),
			},
			{ // alert_type change forces replacement
				Config: srv.ProviderConfig() + `
resource "cloudops_alert_rule" "test" {
  name        = "cpu-high-renamed"
  alert_type  = "memory_usage"
  threshold   = 95
  enabled     = false
  description = "warn ops"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_alert_rule.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "alert_type", "memory_usage"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.test", "enabled", "false"),
					func(s *terraform.State) error {
						if n := srv.Len("/api/alerts/rules"); n != 1 {
							return fmt.Errorf("expected 1 rule after replacement, got %d", n)
						}
						return nil
					},
				),
			},
		},
	})

	if n := srv.Len("/api/alerts/rules"); n != 0 {
		t.Fatalf("expected destroy to remove all alert rules, %d left", n)
	}
}

// TestAccMonitoringAlertRuleDisabledOnCreate proves the create-then-update
// dance: the API always creates rules enabled, so enabled=false in config must
// result in a follow-up PUT. The fake forces enabled=true on create, so only
// the second call can make the stored value false.
func TestAccMonitoringAlertRuleDisabledOnCreate(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	monitoringRegisterAlertRules(srv)

	const webhook = "https://hooks.example.com/T000/B000/secrettoken"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create disabled, with a sensitive webhook and a server scope
				Config: srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_alert_rule" "dis" {
  name        = "disk-alert"
  alert_type  = "disk_usage"
  threshold   = 80
  enabled     = false
  webhook_url = %q
  server_id   = "11111111-2222-3333-4444-555555555555"
}
`, webhook),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_alert_rule.dis", "enabled", "false"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.dis", "webhook_url", webhook),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources["cloudops_alert_rule.dis"]
						want := "whsec_fake_" + rs.Primary.ID
						if got := rs.Primary.Attributes["webhook_secret"]; got != want {
							return fmt.Errorf("webhook_secret = %q, want %q", got, want)
						}
						return nil
					},
					resource.TestCheckResourceAttr("cloudops_alert_rule.dis", "server_id", "11111111-2222-3333-4444-555555555555"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.dis", "server_name", "fake-server"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_alert_rule.dis"]
						if !ok {
							return fmt.Errorf("cloudops_alert_rule.dis not in state")
						}
						item := srv.Get("/api/alerts/rules", rs.Primary.ID)
						if item == nil {
							return fmt.Errorf("rule %s not stored in fake", rs.Primary.ID)
						}
						if enabled, _ := item["enabled"].(bool); enabled {
							return fmt.Errorf("rule is still enabled server-side: create-then-update dance did not run")
						}
						return nil
					},
				),
			},
			{ // Import round-trip (all fields, including sensitive ones, come back from the API)
				ResourceName:      "cloudops_alert_rule.dis",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // Removing webhook_url can't be PUT away — must replace the rule
				Config: srv.ProviderConfig() + `
resource "cloudops_alert_rule" "dis" {
  name       = "disk-alert"
  alert_type = "disk_usage"
  threshold  = 80
  enabled    = false
  server_id  = "11111111-2222-3333-4444-555555555555"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_alert_rule.dis", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("cloudops_alert_rule.dis", "webhook_url"),
					resource.TestCheckNoResourceAttr("cloudops_alert_rule.dis", "webhook_secret"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.dis", "enabled", "false"),
				),
			},
		},
	})

	if n := srv.Len("/api/alerts/rules"); n != 0 {
		t.Fatalf("expected destroy to remove all alert rules, %d left", n)
	}
}

// TestAccMonitoringAlertRuleWebhookSecretForbidden: a token below `member`
// cannot read the signing secret (403). The rule is still managed; the secret
// stays unset and the apply only warns.
func TestAccMonitoringAlertRuleWebhookSecretForbidden(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	srv.Handle("GET /api/alerts/rules/{id}/webhook-secret", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"Requires 'member' role or higher"}`))
	})
	monitoringRegisterAlertRulesNoSecret(srv)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
resource "cloudops_alert_rule" "hook" {
  name        = "down-hook"
  alert_type  = "server_down"
  webhook_url = "https://hooks.example.com/x"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_alert_rule.hook", "id"),
					resource.TestCheckNoResourceAttr("cloudops_alert_rule.hook", "webhook_secret"),
				),
			},
		},
	})
}

// monitoringRegisterAlertRulesNoSecret is the CRUD half of
// monitoringRegisterAlertRules, for tests that install their own
// webhook-secret handler.
func monitoringRegisterAlertRulesNoSecret(s *fake.Server) {
	s.Register(fake.Collection{
		Path:         "/api/alerts/rules",
		ListEnvelope: "rules",
		OnCreate: func(item fake.Item) {
			item["enabled"] = true
			if _, ok := item["threshold"]; !ok {
				item["threshold"] = 90
			}
		},
	})
}
