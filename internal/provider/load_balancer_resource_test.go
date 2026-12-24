package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccLBLoadBalancerResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	f := lbRegisterFake(srv)

	config := func(desc string, statsPort int) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_load_balancer" "test" {
  name        = "web-lb"
  description = %q
  server_id   = %q
  lb_type     = "external"
  stats_port  = %d
}
`, desc, lbTestServerID, statsPort)
	}
	configNoDesc := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_load_balancer" "test" {
  name       = "web-lb"
  server_id  = %q
  lb_type    = "external"
  stats_port = 9404
}
`, lbTestServerID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create: waits out provisioning, then removes the bootstrap pair.
				Config: config("primary web lb", 8404),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_load_balancer.test", "id"),
					resource.TestCheckResourceAttr("cloudops_load_balancer.test", "status", "active"),
					resource.TestCheckResourceAttr("cloudops_load_balancer.test", "bind_address", "192.0.2.10"),
					resource.TestCheckResourceAttr("cloudops_load_balancer.test", "stats_port", "8404"),
					resource.TestCheckResourceAttr("cloudops_load_balancer.test", "tenant_id", "test-tenant"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_load_balancer.test"]
						if !ok {
							return fmt.Errorf("cloudops_load_balancer.test not in state")
						}
						listeners, pools := f.childCounts(rs.Primary.ID)
						if listeners != 0 || pools != 0 {
							return fmt.Errorf("bootstrap listener/pool not cleaned up: %d listeners, %d pools remain",
								listeners, pools)
						}
						return nil
					},
				),
			},
			{ // Import round-trip: every attribute, bootstrap_port included (an
				// import reads it as its default, which is what a config that leaves
				// it out plans).
				ResourceName:      "cloudops_load_balancer.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update of the two updatable fields.
				Config: config("updated description", 9404),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_load_balancer.test", "description", "updated description"),
					resource.TestCheckResourceAttr("cloudops_load_balancer.test", "stats_port", "9404"),
				),
			},
			{ // Removing description clears it (via empty-string workaround).
				Config: configNoDesc,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("cloudops_load_balancer.test", "description"),
				),
			},
		},
	})

	if n := f.lbCount(); n != 0 {
		t.Fatalf("expected destroy to remove all load balancers, %d left", n)
	}
}

func TestAccLBLoadBalancerDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	f := lbRegisterFake(srv)
	id := f.seedActive("seeded-lb", "internal", "seeded for lookup")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Lookup by name (list + filter).
				Config: srv.ProviderConfig() + `
data "cloudops_load_balancer" "byname" {
  name = "seeded-lb"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byname", "id", id),
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byname", "status", "active"),
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byname", "lb_type", "internal"),
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byname", "description", "seeded for lookup"),
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byname", "server_id", lbTestServerID),
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byname", "stats_port", "8404"),
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byname", "listener_count", "0"),
				),
			},
			{ // Lookup by id.
				Config: srv.ProviderConfig() + fmt.Sprintf(`
data "cloudops_load_balancer" "byid" {
  id = %q
}
`, id),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byid", "name", "seeded-lb"),
					resource.TestCheckResourceAttr("data.cloudops_load_balancer.byid", "bind_address", "192.0.2.10"),
				),
			},
		},
	})
}
