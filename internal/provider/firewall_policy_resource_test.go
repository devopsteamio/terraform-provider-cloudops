package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccSecfwFirewallPolicyResource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	config := func(name, description string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_firewall_policy" "test" {
  name        = %q
  description = %q
}
`, name, description)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("baseline", "ssh + icmp"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_firewall_policy.test", "name", "baseline"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy.test", "description", "ssh + icmp"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy.test", "is_system", "false"),
					resource.TestCheckResourceAttrSet("cloudops_firewall_policy.test", "id"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip
				ResourceName:      "cloudops_firewall_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update
				Config: config("baseline-v2", "ssh only"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_firewall_policy.test", "name", "baseline-v2"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy.test", "description", "ssh only"),
				),
			},
		},
	})

	if n := srv.Len("/api/firewall/policies"); n != 0 {
		t.Fatalf("expected destroy to remove all policies, %d left", n)
	}
}

func TestAccSecfwFirewallPolicyRuleResource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	base := srv.ProviderConfig() + `
resource "cloudops_firewall_policy" "parent" {
  name = "rule-parent"
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create child-of-parent with API defaults
				Config: base + `
resource "cloudops_firewall_policy_rule" "test" {
  policy_id  = cloudops_firewall_policy.parent.id
  direction  = "inbound"
  protocol   = "tcp"
  port_range = "22"
  source     = "10.10.0.0/16"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "direction", "inbound"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "protocol", "tcp"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "port_range", "22"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "source", "10.10.0.0/16"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "destination", "0.0.0.0/0"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "action", "allow"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "position", "0"),
					resource.TestCheckResourceAttrSet("cloudops_firewall_policy_rule.test", "rule_id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_firewall_policy_rule.test", "policy_id",
						"cloudops_firewall_policy.parent", "id"),
				),
			},
			{ // Import round-trip via composite id policy_id:rule_id
				ResourceName:      "cloudops_firewall_policy_rule.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update
				Config: base + `
resource "cloudops_firewall_policy_rule" "test" {
  policy_id   = cloudops_firewall_policy.parent.id
  direction   = "inbound"
  protocol    = "tcp"
  port_range  = "2222"
  source      = "10.10.0.0/16"
  position    = 3
  description = "moved ssh"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "port_range", "2222"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "position", "3"),
					resource.TestCheckResourceAttr("cloudops_firewall_policy_rule.test", "description", "moved ssh"),
				),
			},
		},
	})

	if n := srv.Len("/api/firewall/policies"); n != 0 {
		t.Fatalf("expected destroy to remove the parent policy, %d left", n)
	}
}

func TestAccSecfwFirewallPolicyAttachmentResource(t *testing.T) {
	srv := newSecfwFake()
	defer srv.Close()

	config := func(serverID string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_firewall_policy" "pol" {
  name = "attach-policy"
}

resource "cloudops_firewall_policy_attachment" "test" {
  server_id = %q
  policy_id = cloudops_firewall_policy.pol.id
}
`, serverID)
	}

	otherServerID := "33333333-3333-3333-3333-333333333333"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Assign
				Config: config(secfwTestServerID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_firewall_policy_attachment.test", "server_id", secfwTestServerID),
					resource.TestCheckResourceAttrSet("cloudops_firewall_policy_attachment.test", "id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_firewall_policy_attachment.test", "policy_id",
						"cloudops_firewall_policy.pol", "id"),
				),
			},
			{ // Import round-trip via composite id server_id:policy_id
				ResourceName:      "cloudops_firewall_policy_attachment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // Changing server_id forces replacement (attachments have no in-place update)
				Config: config(otherServerID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_firewall_policy_attachment.test", "server_id", otherServerID),
				),
			},
		},
	})

	if n := srv.serverPolicyCount(secfwTestServerID); n != 0 {
		t.Fatalf("expected replacement to unassign the old server, %d policies left", n)
	}
	if n := srv.serverPolicyCount(otherServerID); n != 0 {
		t.Fatalf("expected destroy to unassign all policies, %d left", n)
	}
}
