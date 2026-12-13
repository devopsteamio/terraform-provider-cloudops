package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccComputeServerGroupResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerComputeFake(srv)

	config := func(name, description, tier string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_server_group" "test" {
  group_name  = %q
  group_type  = "web"
  description = %q
  configuration = jsonencode({
    replicas = 3
    tier     = %q
  })
}
`, name, description, tier)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("web-tier", "frontend fleet", "frontend"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_server_group.test", "group_name", "web-tier"),
					resource.TestCheckResourceAttr("cloudops_server_group.test", "group_type", "web"),
					resource.TestCheckResourceAttr("cloudops_server_group.test", "description", "frontend fleet"),
					resource.TestCheckResourceAttr("cloudops_server_group.test", "server_count", "0"),
					resource.TestCheckResourceAttr("cloudops_server_group.test", "tenant_id", "test-tenant"),
					resource.TestCheckResourceAttrSet("cloudops_server_group.test", "id"),
				),
			},
			{ // Import round-trip (configuration JSON formatting is normalized)
				ResourceName:      "cloudops_server_group.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update: rename + description + configuration change
				Config: config("web-tier-v2", "frontend fleet v2", "edge"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_server_group.test", "group_name", "web-tier-v2"),
					resource.TestCheckResourceAttr("cloudops_server_group.test", "description", "frontend fleet v2"),
					resource.TestCheckResourceAttr("cloudops_server_group.test", "configuration",
						`{"replicas":3,"tier":"edge"}`),
				),
			},
		},
	})

	if n := srv.Len("/api/groups"); n != 0 {
		t.Fatalf("expected destroy to remove all groups, %d left", n)
	}
}
