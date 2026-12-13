package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccLBRuleResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	f := lbRegisterFake(srv)

	base := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_load_balancer" "test" {
  name      = "rule-lb"
  server_id = %q
  lb_type   = "external"
}

resource "cloudops_lb_backend_pool" "web" {
  lb_id = cloudops_load_balancer.test.id
  name  = "web"
}

resource "cloudops_lb_backend_pool" "api" {
  lb_id = cloudops_load_balancer.test.id
  name  = "api"
}

resource "cloudops_lb_listener" "http" {
  lb_id           = cloudops_load_balancer.test.id
  name            = "http"
  port            = 80
  protocol        = "HTTP"
  default_pool_id = cloudops_lb_backend_pool.web.id
}
`, lbTestServerID)

	rule := func(priority int, value string) string {
		return base + fmt.Sprintf(`
resource "cloudops_lb_rule" "api" {
  lb_id           = cloudops_load_balancer.test.id
  listener_id     = cloudops_lb_listener.http.id
  name            = "route-api"
  priority        = %d
  condition_type  = "path_prefix"
  condition_value = %q
  target_pool_id  = cloudops_lb_backend_pool.api.id
}
`, priority, value)
	}
	conflicting := rule(20, "/v2") + `
resource "cloudops_lb_rule" "clash" {
  lb_id           = cloudops_load_balancer.test.id
  listener_id     = cloudops_lb_listener.http.id
  name            = "clash"
  priority        = 20
  condition_type  = "path_exact"
  condition_value = "/status"
  target_pool_id  = cloudops_lb_backend_pool.api.id
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Child-of-parent create (LB -> listener -> rule, pools referenced).
				Config: rule(10, "/api"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_lb_rule.api", "id"),
					resource.TestCheckResourceAttr("cloudops_lb_rule.api", "priority", "10"),
					resource.TestCheckResourceAttr("cloudops_lb_rule.api", "condition_type", "path_prefix"),
					resource.TestCheckResourceAttr("cloudops_lb_rule.api", "condition_value", "/api"),
					resource.TestCheckResourceAttrPair(
						"cloudops_lb_rule.api", "target_pool_id",
						"cloudops_lb_backend_pool.api", "id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_lb_rule.api", "listener_id",
						"cloudops_lb_listener.http", "id"),
				),
			},
			{ // Import round-trip via "<lb_id>:<listener_id>:<rule_id>".
				ResourceName:      "cloudops_lb_rule.api",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["cloudops_lb_rule.api"]
					if !ok {
						return "", fmt.Errorf("cloudops_lb_rule.api not in state")
					}
					return rs.Primary.Attributes["lb_id"] + ":" +
						rs.Primary.Attributes["listener_id"] + ":" + rs.Primary.ID, nil
				},
			},
			{ // In-place update.
				Config: rule(20, "/v2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_lb_rule.api", "priority", "20"),
					resource.TestCheckResourceAttr("cloudops_lb_rule.api", "condition_value", "/v2"),
				),
			},
			{ // Priority collision: the API 500s (DB unique constraint) — the
				// provider must translate that into an actionable diagnostic.
				Config: conflicting,
				// \s+ instead of a space: the CLI wraps diagnostics at arbitrary points.
				ExpectError: regexp.MustCompile(`priorities must be unique\s+per\s+listener`),
			},
		},
	})

	if n := f.lbCount(); n != 0 {
		t.Fatalf("expected destroy to remove the load balancer, %d left", n)
	}
}
