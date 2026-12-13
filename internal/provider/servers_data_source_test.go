package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccComputeServersDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerComputeFake(srv)

	srv.Seed("/api/servers", fake.Item{
		"name": "metal-1", "user": "root", "ipv4": "10.10.1.50",
		"server_type": "baremetal", "management_level": "managed", "status": "online",
	})
	srv.Seed("/api/servers", fake.Item{
		"name": "vm-1", "user": "ubuntu", "ipv4": "10.10.122.60",
		"server_type": "virtual", "management_level": "managed", "status": "running",
		"host_server_id": "00000000-0000-0000-0000-000000000001",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_servers" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_servers.all", "servers.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_servers.all", "servers.*",
						map[string]string{"name": "metal-1", "server_type": "baremetal"}),
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_servers.all", "servers.*",
						map[string]string{"name": "vm-1", "server_type": "virtual"}),
				),
			},
		},
	})
}
