package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccSecfwNetworkResource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	config := func(name, notes string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_network" "test" {
  name        = %q
  cidr        = "10.42.0.0/24"
  gateway     = "10.42.0.1"
  dns_servers = "1.1.1.1,8.8.8.8"
  notes       = %q
}
`, name, notes)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("lab-net", "lab segment"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_network.test", "name", "lab-net"),
					resource.TestCheckResourceAttr("cloudops_network.test", "cidr", "10.42.0.0/24"),
					resource.TestCheckResourceAttr("cloudops_network.test", "gateway", "10.42.0.1"),
					resource.TestCheckResourceAttr("cloudops_network.test", "dns_servers", "1.1.1.1,8.8.8.8"),
					resource.TestCheckResourceAttr("cloudops_network.test", "bridge_name", "virbr0"),
					resource.TestCheckResourceAttr("cloudops_network.test", "network_type", "bridge"),
					resource.TestCheckResourceAttr("cloudops_network.test", "notes", "lab segment"),
					resource.TestCheckResourceAttrSet("cloudops_network.test", "id"),
					resource.TestCheckResourceAttrSet("cloudops_network.test", "available_ips"),
					resource.TestCheckResourceAttrSet("cloudops_network.test", "used_ips"),
					resource.TestCheckResourceAttr("cloudops_network.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip
				ResourceName:      "cloudops_network.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update (name + notes; cidr/network_type would force replacement)
				Config: config("lab-net-renamed", "lab segment v2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_network.test", "name", "lab-net-renamed"),
					resource.TestCheckResourceAttr("cloudops_network.test", "notes", "lab segment v2"),
					resource.TestCheckResourceAttr("cloudops_network.test", "cidr", "10.42.0.0/24"),
				),
			},
		},
	})

	if n := srv.Len("/api/networks"); n != 0 {
		t.Fatalf("expected destroy to remove all networks, %d left", n)
	}
}
