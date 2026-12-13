package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const secfwTestServerID = "11111111-1111-1111-1111-111111111111"

func TestAccSecfwSecurityGroupResource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	config := func(name, notes string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_security_group" "test" {
  name       = %q
  notes      = %q
  group_type = "virtual"
}
`, name, notes)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("web-tier", "allows http"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_security_group.test", "name", "web-tier"),
					resource.TestCheckResourceAttr("cloudops_security_group.test", "notes", "allows http"),
					resource.TestCheckResourceAttr("cloudops_security_group.test", "group_type", "virtual"),
					resource.TestCheckResourceAttr("cloudops_security_group.test", "is_default", "false"),
					resource.TestCheckResourceAttrSet("cloudops_security_group.test", "id"),
					resource.TestCheckResourceAttrSet("cloudops_security_group.test", "vlan_id"),
					resource.TestCheckResourceAttr("cloudops_security_group.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip
				ResourceName:      "cloudops_security_group.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update (name + notes only; group_type would force replacement)
				Config: config("web-tier-renamed", "allows http+https"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_security_group.test", "name", "web-tier-renamed"),
					resource.TestCheckResourceAttr("cloudops_security_group.test", "notes", "allows http+https"),
				),
			},
		},
	})

	if n := srv.Len("/api/security-groups"); n != 0 {
		t.Fatalf("expected destroy to remove all security groups, %d left", n)
	}
}

func TestAccSecfwSecurityGroupRuleResource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	base := srv.ProviderConfig() + `
resource "cloudops_security_group" "parent" {
  name = "rule-parent"
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create child-of-parent with API defaults
				Config: base + `
resource "cloudops_security_group_rule" "test" {
  security_group_id = cloudops_security_group.parent.id
  direction         = "inbound"
  protocol          = "tcp"
  port_range        = "80"
  description       = "allow http"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "direction", "inbound"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "protocol", "tcp"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "port_range", "80"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "source", "0.0.0.0/0"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "destination", "0.0.0.0/0"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "action", "allow"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "position", "0"),
					resource.TestCheckResourceAttrSet("cloudops_security_group_rule.test", "rule_id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_security_group_rule.test", "security_group_id",
						"cloudops_security_group.parent", "id"),
				),
			},
			{ // Import round-trip via composite id sg_id:rule_id
				ResourceName:      "cloudops_security_group_rule.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update: change fields and clear port_range entirely
				Config: base + `
resource "cloudops_security_group_rule" "test" {
  security_group_id = cloudops_security_group.parent.id
  direction         = "inbound"
  protocol          = "tcp"
  source            = "10.0.0.0/8"
  action            = "deny"
  position          = 5
  description       = "deny internal"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "source", "10.0.0.0/8"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "action", "deny"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "position", "5"),
					resource.TestCheckResourceAttr("cloudops_security_group_rule.test", "description", "deny internal"),
					resource.TestCheckNoResourceAttr("cloudops_security_group_rule.test", "port_range"),
				),
			},
		},
	})

	if n := srv.Len("/api/security-groups"); n != 0 {
		t.Fatalf("expected destroy to remove the parent security group, %d left", n)
	}
}

func TestAccSecfwSecurityGroupAttachmentResource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	config := func(serverID string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_security_group" "grp" {
  name = "attach-target"
}

resource "cloudops_security_group_attachment" "test" {
  security_group_id = cloudops_security_group.grp.id
  server_id         = %q
}
`, serverID)
	}

	otherServerID := "22222222-2222-2222-2222-222222222222"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Attach
				Config: config(secfwTestServerID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_security_group_attachment.test", "server_id", secfwTestServerID),
					resource.TestCheckResourceAttrSet("cloudops_security_group_attachment.test", "id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_security_group_attachment.test", "security_group_id",
						"cloudops_security_group.grp", "id"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_security_group.grp"]
						if !ok {
							return fmt.Errorf("cloudops_security_group.grp not in state")
						}
						if !srv.serverMemberOf(secfwTestServerID, rs.Primary.ID) {
							return fmt.Errorf("fake: server %s not recorded as member of %s", secfwTestServerID, rs.Primary.ID)
						}
						return nil
					},
				),
			},
			{ // Import round-trip via composite id sg_id:server_id
				ResourceName:      "cloudops_security_group_attachment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // Changing server_id forces replacement (attachments have no in-place update)
				Config: config(otherServerID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_security_group_attachment.test", "server_id", otherServerID),
				),
			},
		},
	})

	if n := srv.serverNonDefaultSGCount(otherServerID); n != 0 {
		t.Fatalf("expected destroy to remove the attachment, %d non-default memberships left", n)
	}
}

func TestAccSecfwSecurityGroupsDataSource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()
	srv.Seed("/api/security-groups", map[string]any{
		"name":       "alpha",
		"notes":      "first",
		"group_type": "baremetal",
		"vlan_id":    100,
		"is_default": true,
	})
	srv.Seed("/api/security-groups", map[string]any{
		"name":       "beta",
		"group_type": "virtual",
		"vlan_id":    101,
		"is_default": false,
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_security_groups" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_security_groups.all", "security_groups.#", "2"),
					resource.TestCheckResourceAttr("data.cloudops_security_groups.all", "security_groups.0.name", "alpha"),
					resource.TestCheckResourceAttr("data.cloudops_security_groups.all", "security_groups.0.notes", "first"),
					resource.TestCheckResourceAttr("data.cloudops_security_groups.all", "security_groups.0.is_default", "true"),
					resource.TestCheckResourceAttr("data.cloudops_security_groups.all", "security_groups.1.name", "beta"),
					resource.TestCheckResourceAttr("data.cloudops_security_groups.all", "security_groups.1.group_type", "virtual"),
					resource.TestCheckResourceAttrSet("data.cloudops_security_groups.all", "security_groups.0.id"),
				),
			},
		},
	})
}
