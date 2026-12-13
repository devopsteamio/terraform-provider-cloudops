package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccComputeServerDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerComputeFake(srv)

	id := srv.Seed("/api/servers", fake.Item{
		"name": "seeded-db01", "user": "root", "ipv4": "10.10.1.40",
		"server_type": "baremetal", "management_level": "managed", "status": "online",
		"nebula_ip":  "10.42.0.5",
		"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Lookup by name (client-side filter over the list endpoint)
				Config: srv.ProviderConfig() + `
data "cloudops_server" "byname" {
  name = "seeded-db01"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_server.byname", "id", id),
					resource.TestCheckResourceAttr("data.cloudops_server.byname", "ipv4", "10.10.1.40"),
					resource.TestCheckResourceAttr("data.cloudops_server.byname", "server_type", "baremetal"),
					resource.TestCheckResourceAttr("data.cloudops_server.byname", "nebula_ip", "10.42.0.5"),
				),
			},
			{ // Lookup by id
				Config: srv.ProviderConfig() + `
data "cloudops_server" "byid" {
  id = "` + id + `"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_server.byid", "name", "seeded-db01"),
					resource.TestCheckResourceAttr("data.cloudops_server.byid", "user", "root"),
				),
			},
		},
	})
}
