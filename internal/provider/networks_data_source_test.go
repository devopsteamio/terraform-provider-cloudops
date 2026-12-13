package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccSecfwNetworksDataSource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	// Seeded out of alphabetical order to prove the data source sorts.
	srv.Seed("/api/networks", fake.Item{
		"name": "zeta-net", "cidr": "10.9.0.0/24", "bridge_name": "virbr0",
		"network_type": "bridge", "available_ips": 250, "used_ips": 4,
		"gateway": "10.9.0.1", "dns_servers": nil, "parent_network_id": nil, "notes": nil,
	})
	srv.Seed("/api/networks", fake.Item{
		"name": "alpha-net", "cidr": "10.1.0.0/24", "bridge_name": "virbr0",
		"network_type": "bridge", "available_ips": 200, "used_ips": 54,
		"gateway": nil, "dns_servers": "1.1.1.1,8.8.8.8", "parent_network_id": nil, "notes": "primary",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `data "cloudops_networks" "all" {}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.#", "2"),
					// Sorted by name: alpha-net first.
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.0.name", "alpha-net"),
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.0.cidr", "10.1.0.0/24"),
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.0.dns_servers", "1.1.1.1,8.8.8.8"),
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.0.used_ips", "54"),
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.0.notes", "primary"),
					// Nullable API fields surface as null, not "".
					resource.TestCheckNoResourceAttr("data.cloudops_networks.all", "networks.0.gateway"),
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.1.name", "zeta-net"),
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.1.gateway", "10.9.0.1"),
					resource.TestCheckNoResourceAttr("data.cloudops_networks.all", "networks.1.notes"),
					resource.TestCheckResourceAttrSet("data.cloudops_networks.all", "networks.0.id"),
					resource.TestCheckResourceAttr("data.cloudops_networks.all", "networks.0.tenant_id", "test-tenant"),
				),
			},
		},
	})
}

func TestAccSecfwNetworksDataSourceEmpty(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `data "cloudops_networks" "all" {}`,
				Check: resource.TestCheckResourceAttr(
					"data.cloudops_networks.all", "networks.#", "0"),
			},
		},
	})
}
