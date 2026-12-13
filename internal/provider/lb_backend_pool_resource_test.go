package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccLBBackendPoolResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	f := lbRegisterFake(srv)

	base := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_load_balancer" "test" {
  name      = "pool-lb"
  server_id = %q
  lb_type   = "internal"
}
`, lbTestServerID)

	minimal := base + `
resource "cloudops_lb_backend_pool" "api" {
  lb_id = cloudops_load_balancer.test.id
  name  = "api"
}
`
	tuned := base + `
resource "cloudops_lb_backend_pool" "api" {
  lb_id                = cloudops_load_balancer.test.id
  name                 = "api-v2"
  algorithm            = "leastconn"
  health_check_type    = "http"
  health_check_path    = "/healthz"
  health_check_interval = 5
  sticky_enabled       = true
  sticky_type          = "cookie"
  sticky_cookie_name   = "SRVID"
  connection_limit     = 2000
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create with API defaults.
				Config: minimal,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_lb_backend_pool.api", "id"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "name", "api"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "algorithm", "roundrobin"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "health_check_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "health_check_type", "tcp"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "health_check_interval", "10"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "health_check_expected_status", "200"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "sticky_enabled", "false"),
					resource.TestCheckResourceAttrPair(
						"cloudops_lb_backend_pool.api", "lb_id",
						"cloudops_load_balancer.test", "id"),
				),
			},
			{ // Import round-trip via composite "<lb_id>:<pool_id>".
				ResourceName:      "cloudops_lb_backend_pool.api",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["cloudops_lb_backend_pool.api"]
					if !ok {
						return "", fmt.Errorf("cloudops_lb_backend_pool.api not in state")
					}
					return rs.Primary.Attributes["lb_id"] + ":" + rs.Primary.ID, nil
				},
			},
			{ // In-place update: rename + algorithm + HTTP health check + stickiness.
				Config: tuned,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "name", "api-v2"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "algorithm", "leastconn"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "health_check_type", "http"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "health_check_path", "/healthz"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "health_check_interval", "5"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "sticky_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "sticky_type", "cookie"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "sticky_cookie_name", "SRVID"),
					resource.TestCheckResourceAttr("cloudops_lb_backend_pool.api", "connection_limit", "2000"),
				),
			},
		},
	})

	if n := f.lbCount(); n != 0 {
		t.Fatalf("expected destroy to remove the load balancer, %d left", n)
	}
}
