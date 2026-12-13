package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccLBTargetResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	f := lbRegisterFake(srv)

	base := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_load_balancer" "test" {
  name      = "target-lb"
  server_id = %q
  lb_type   = "external"
}

resource "cloudops_lb_backend_pool" "web" {
  lb_id = cloudops_load_balancer.test.id
  name  = "web"
}
`, lbTestServerID)

	config := func(weight int, ipEnabled, srvEnabled bool) string {
		return base + fmt.Sprintf(`
resource "cloudops_lb_target" "by_ip" {
  lb_id      = cloudops_load_balancer.test.id
  pool_id    = cloudops_lb_backend_pool.web.id
  ip_address = "10.1.2.3"
  port       = 8080
  weight     = %d
  enabled    = %t
}

resource "cloudops_lb_target" "by_server" {
  lb_id     = cloudops_load_balancer.test.id
  pool_id   = cloudops_lb_backend_pool.web.id
  server_id = %q
  port      = 9090
  enabled   = %t
}
`, weight, ipEnabled, lbTestServerID, srvEnabled)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create: explicit IP target (defaults) + server-resolved target
				// created disabled (exercises the create-then-toggle path).
				Config: config(100, true, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_lb_target.by_ip", "id"),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_ip", "ip_address", "10.1.2.3"),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_ip", "port", "8080"),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_ip", "weight", "100"),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_ip", "enabled", "true"),
					// ip resolved from server_id by the platform
					resource.TestCheckResourceAttr("cloudops_lb_target.by_server", "ip_address", "10.0.0.77"),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_server", "server_id", lbTestServerID),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_server", "enabled", "false"),
				),
			},
			{ // Import round-trip via "<lb_id>:<pool_id>:<target_id>".
				ResourceName:      "cloudops_lb_target.by_ip",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["cloudops_lb_target.by_ip"]
					if !ok {
						return "", fmt.Errorf("cloudops_lb_target.by_ip not in state")
					}
					return rs.Primary.Attributes["lb_id"] + ":" +
						rs.Primary.Attributes["pool_id"] + ":" + rs.Primary.ID, nil
				},
			},
			{ // In-place update: drain one target, re-enable the other.
				Config: config(50, false, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_lb_target.by_ip", "weight", "50"),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_ip", "enabled", "false"),
					resource.TestCheckResourceAttr("cloudops_lb_target.by_server", "enabled", "true"),
				),
			},
		},
	})

	if n := f.lbCount(); n != 0 {
		t.Fatalf("expected destroy to remove the load balancer, %d left", n)
	}
}
