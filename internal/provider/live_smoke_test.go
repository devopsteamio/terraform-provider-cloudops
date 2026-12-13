package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

// TestAccLiveSmoke exercises the provider against a REAL tenant — the nightly
// contract check between the provider and the actual backend. Everything else
// in this package tests against internal/fake, which encodes the API contract
// as of when it was written; this test is what catches the backend evolving
// out from under the provider.
//
// Gated three ways: TF_ACC (the harness), CLOUDOPS_ACC_LIVE=1 (explicit
// opt-in), and real CLOUDOPS_ENDPOINT/CLOUDOPS_API_TOKEN credentials. In CI it
// runs from the nightly schedule against a staging tenant with an
// admin-role token (several exercised APIs — secrets, ssh-key delete, IAM
// roles — are admin-gated).
//
// Scope is deliberately DB-only resources: nothing here provisions hosts,
// launches playbooks, or waits on reconcilers (no servers/VMs/storage/LBs/
// k8s/databases). Cheap, fast, and safe to run against a shared staging
// tenant. Every name carries the tfacc-live- prefix; a sweeper deletes
// leftovers from previous aborted runs before the test starts.
func TestAccLiveSmoke(t *testing.T) {
	if os.Getenv("CLOUDOPS_ACC_LIVE") != "1" {
		t.Skip("live smoke skipped: set CLOUDOPS_ACC_LIVE=1 (plus CLOUDOPS_ENDPOINT and CLOUDOPS_API_TOKEN) to run against a real tenant")
	}
	endpoint := os.Getenv("CLOUDOPS_ENDPOINT")
	token := os.Getenv("CLOUDOPS_API_TOKEN")
	if endpoint == "" || token == "" {
		t.Fatal("CLOUDOPS_ACC_LIVE=1 but CLOUDOPS_ENDPOINT/CLOUDOPS_API_TOKEN are not set")
	}

	c, err := client.New(client.Config{Endpoint: endpoint, Token: token})
	if err != nil {
		t.Fatalf("client config: %v", err)
	}
	liveSweep(t, c)

	// Unique per run so two overlapping runs (manual + scheduled) cannot
	// collide on name-unique resources.
	sfx := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)

	pub1 := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILiveAcceptanceLaneKeyDataAAAAAAAAAAAAAAAAA1 tfacc-live"
	pub2 := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILiveAcceptanceLaneKeyDataAAAAAAAAAAAAAAAAA2 tfacc-live"

	config := func(keyName, secretValue string, alertEnabled bool, pub string) string {
		return fmt.Sprintf(`
provider "cloudops" {} # endpoint/token from env

resource "cloudops_ssh_key" "live" {
  key_name   = %q
  public_key = %q
}

resource "cloudops_secret" "live" {
  key         = "tfacc-live-secret-%s"
  value       = %q
  description = "terraform live acceptance lane"
}

resource "cloudops_security_group" "live" {
  name  = "tfacc-live-sg-%s"
  notes = "terraform live acceptance lane"
  # virtual = the DB-only path, deliberately. With a ready automation runner
  # the baremetal path launches a real job that pushes nftables rules to
  # hosts, and a nightly lane must not do that as a side effect. Widening
  # this needs a decision about side effects on the test tenant's hosts, not
  # just a one-word change.
  group_type = "virtual"
}

resource "cloudops_security_group_rule" "live" {
  security_group_id = cloudops_security_group.live.id
  direction         = "inbound"
  protocol          = "tcp"
  port_range        = "8443"
  source            = "10.99.0.0/24"
  action            = "allow"
}

resource "cloudops_alert_rule" "live" {
  name       = "tfacc-live-alert-%s"
  alert_type = "server_down"
  enabled    = %t
}

data "cloudops_servers" "live" {}
data "cloudops_networks" "live" {}
data "cloudops_security_groups" "live" {}
data "cloudops_iam_permissions" "live" {}
`, keyName, pub, sfx, secretValue, sfx, sfx, alertEnabled)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create everything + prove reads work against the real API.
				Config: config("tfacc-live-key-"+sfx, "initial-value", true, pub1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_ssh_key.live", "id"),
					resource.TestCheckResourceAttrSet("cloudops_ssh_key.live", "fingerprint"),
					resource.TestCheckResourceAttrSet("cloudops_secret.live", "id"),
					resource.TestCheckResourceAttrSet("cloudops_security_group.live", "id"),
					resource.TestCheckResourceAttrSet("cloudops_security_group_rule.live", "id"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.live", "enabled", "true"),
					// The data sources must at least answer; counts are tenant-dependent.
					resource.TestCheckResourceAttrSet("data.cloudops_iam_permissions.live", "resources.#"),
				),
			},
			{ // Import round-trip against the real API.
				ResourceName:      "cloudops_ssh_key.live",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place updates: rename key + rotate key material, rotate secret, disable alert.
				Config: config("tfacc-live-key-renamed-"+sfx, "rotated-value", false, pub2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_ssh_key.live", "key_name", "tfacc-live-key-renamed-"+sfx),
					resource.TestCheckResourceAttr("cloudops_secret.live", "value", "rotated-value"),
					resource.TestCheckResourceAttr("cloudops_alert_rule.live", "enabled", "false"),
				),
			},
		},
		// Destroy runs automatically after the last step; the sweeper above
		// covers aborted runs from prior nights.
	})
}

// liveSweep deletes tfacc-live-* leftovers from previous aborted runs. Best
// effort: a failure to sweep one family must not mask the actual test, but is
// logged so a recurring leak is visible in the nightly output.
func liveSweep(t *testing.T, c *client.Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const prefix = "tfacc-live-"

	if keys, err := c.ListSSHKeys(ctx); err == nil {
		for _, k := range keys {
			if strings.HasPrefix(k.KeyName, prefix) {
				if err := c.DeleteSSHKey(ctx, k.ID); err != nil && !client.IsGone(err) {
					t.Logf("sweep: ssh key %s: %v", k.KeyName, err)
				}
			}
		}
	} else {
		t.Logf("sweep: list ssh keys: %v", err)
	}

	if secrets, err := c.ListSecrets(ctx); err == nil {
		for _, s := range secrets {
			if strings.HasPrefix(s.Key, prefix) {
				if err := c.DeleteSecret(ctx, s.ID); err != nil && !client.IsGone(err) {
					t.Logf("sweep: secret %s: %v", s.Key, err)
				}
			}
		}
	} else {
		t.Logf("sweep: list secrets: %v", err)
	}

	if rules, err := c.ListAlertRules(ctx); err == nil {
		for _, r := range rules {
			if strings.HasPrefix(r.Name, prefix) {
				if err := c.DeleteAlertRule(ctx, r.ID); err != nil && !client.IsGone(err) {
					t.Logf("sweep: alert rule %s: %v", r.Name, err)
				}
			}
		}
	} else {
		t.Logf("sweep: list alert rules: %v", err)
	}

	// Security groups last: rules cascade with the group.
	if groups, err := c.ListSecurityGroups(ctx); err == nil {
		for _, g := range groups {
			if strings.HasPrefix(g.Name, prefix) && !g.IsDefault {
				if err := c.DeleteSecurityGroup(ctx, g.ID); err != nil && !client.IsGone(err) {
					t.Logf("sweep: security group %s: %v", g.Name, err)
				}
			}
		}
	} else {
		t.Logf("sweep: list security groups: %v", err)
	}
}
