package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccComputeServerGroupMembershipResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerComputeFake(srv)

	// Child-of-parent flow: the membership references both parents' ids.
	config := srv.ProviderConfig() + `
resource "cloudops_server" "member" {
  name = "app01"
  user = "root"
  ipv4 = "10.10.1.30"
}

resource "cloudops_server_group" "grp" {
  group_name = "app-tier"
  group_type = "app"
}

resource "cloudops_server_group_membership" "test" {
  group_id  = cloudops_server_group.grp.id
  server_id = cloudops_server.member.id
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"cloudops_server_group_membership.test", "group_id",
						"cloudops_server_group.grp", "id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_server_group_membership.test", "server_id",
						"cloudops_server.member", "id"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_server_group_membership.test"]
						if !ok {
							return fmt.Errorf("membership resource not in state")
						}
						want := rs.Primary.Attributes["group_id"] + ":" + rs.Primary.Attributes["server_id"]
						if rs.Primary.ID != want {
							return fmt.Errorf("composite id = %q, want %q", rs.Primary.ID, want)
						}
						return nil
					},
				),
			},
			{ // Import round-trip via the composite "group_id:server_id" id
				ResourceName:      "cloudops_server_group_membership.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["cloudops_server_group_membership.test"]
					if !ok {
						return "", fmt.Errorf("membership resource not in state")
					}
					return rs.Primary.Attributes["group_id"] + ":" + rs.Primary.Attributes["server_id"], nil
				},
			},
		},
	})

	if n := srv.Len("/api/servers"); n != 0 {
		t.Fatalf("expected destroy to remove all servers, %d left", n)
	}
	if n := srv.Len("/api/groups"); n != 0 {
		t.Fatalf("expected destroy to remove all groups, %d left", n)
	}
}
