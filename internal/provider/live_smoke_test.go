package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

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

// liveListingPrefix names everything TestAccLiveMarketplace makes. The sweep
// deletes only what carries it.
const liveListingPrefix = "qa-tfacc-live-"

// TestAccLiveMarketplace runs the marketplace resources against a REAL control
// plane with an org API token (cpt_, "Change listings" ticked): create a draft
// listing, read it back through the data source and an import, reprice it in
// place, delete it, and confirm through the API that nothing is left.
//
// The listing is never published, and its SSH host is a name under .invalid,
// which never resolves: no server is contacted and nobody can see or rent it.
// The platform's own SSH check therefore fails, which a draft survives.
//
// Gated like TestAccLiveSmoke, by its own switch: a reprice and a delete made
// with a token are emailed to the organization's owners, so a scheduler can run
// this less often than the tenant suite.
func TestAccLiveMarketplace(t *testing.T) {
	if os.Getenv("CLOUDOPS_ACC_LIVE_MARKETPLACE") != "1" {
		t.Skip("live marketplace test skipped: set CLOUDOPS_ACC_LIVE_MARKETPLACE=1 (plus CLOUDOPS_CP_ENDPOINT and CLOUDOPS_CP_TOKEN) to run against a real control plane")
	}
	endpoint, token := os.Getenv("CLOUDOPS_CP_ENDPOINT"), os.Getenv("CLOUDOPS_CP_TOKEN")
	if endpoint == "" || token == "" {
		// The endpoint is required, not defaulted: the default is production.
		t.Fatal("CLOUDOPS_ACC_LIVE_MARKETPLACE=1 but CLOUDOPS_CP_ENDPOINT/CLOUDOPS_CP_TOKEN are not set")
	}
	// A listing needs no tenant; prove it whatever the job exports.
	t.Setenv("CLOUDOPS_ENDPOINT", "")
	t.Setenv("CLOUDOPS_API_TOKEN", "")

	c, err := client.NewMarketplace(client.MarketplaceConfig{Endpoint: endpoint, Token: token})
	if err != nil {
		t.Fatalf("control-plane client config: %v", err)
	}
	if err := liveMarketplaceSweep(t, c); err != nil {
		t.Fatalf("sweep before the test: %v", err)
	}
	// Also after a failed step, where the framework's own destroy may not get through.
	t.Cleanup(func() {
		if err := liveMarketplaceSweep(t, c); err != nil {
			t.Errorf("sweep after the test: %v", err)
		}
	})

	name := fmt.Sprintf("%s%d", liveListingPrefix, time.Now().UnixNano()%1_000_000_000)
	config := func(price int) string {
		return fmt.Sprintf(`
provider "cloudops" {} # control plane endpoint/token from env

resource "cloudops_marketplace_ssh_key" "live" {
  name = %[1]q
}

resource "cloudops_marketplace_listing" "live" {
  title               = %[1]q
  description         = "Automated test listing. Never published."
  location_country    = "RO"
  price_per_day_cents = %[2]d
  ssh_host            = "%[1]s.invalid"
  ssh_user            = "root"
  ssh_key_id          = cloudops_marketplace_ssh_key.live.id
  published           = false
}

data "cloudops_marketplace_listings" "drafts" {
  status     = "draft"
  depends_on = [cloudops_marketplace_listing.live]
}
`, name, price)
	}

	const res = "cloudops_marketplace_listing.live"
	var id string
	checkServer := func(price int64) resource.TestCheckFunc {
		return func(*terraform.State) error {
			l, err := c.GetListing(context.Background(), id)
			if err != nil {
				return fmt.Errorf("read listing %s from the API: %w", id, err)
			}
			if l.Status != "draft" || l.PricePerDayCents == nil || *l.PricePerDayCents != price {
				return fmt.Errorf("the API does not have the listing as a draft at %d cents: %+v", price, *l)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			listings, keys, err := liveMarketplaceLeftovers(c)
			if err != nil {
				return err
			}
			if len(listings)+len(keys) > 0 {
				return fmt.Errorf("left after destroy: %d listings, %d SSH keys", len(listings), len(keys))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{ // Create the draft.
				Config: config(1200),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(res, "id", func(v string) error { id = v; return nil }),
					resource.TestCheckResourceAttr(res, "status", "draft"),
					resource.TestCheckResourceAttr(res, "published", "false"),
					resource.TestCheckResourceAttr(res, "price_per_day_cents", "1200"),
					resource.TestCheckResourceAttrSet("cloudops_marketplace_ssh_key.live", "fingerprint"),
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_marketplace_listings.drafts", "listings.*",
						map[string]string{"title": name, "status": "draft"}),
				),
			},
			// Import round-trip. ssh_key_id is an input the API never returns; the others change when the
			// platform's own SSH check, which runs in the background, finds the test host unreachable.
			{
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"ssh_key_id", "ssh_validation_state", "ssh_validation_error", "updated_at"},
			},
			{ // Reprice in place.
				Config: config(1500),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPtr(res, "id", &id),
					resource.TestCheckResourceAttr(res, "price_per_day_cents", "1500"),
					checkServer(1500),
				),
			},
		},
	})
}

// liveMarketplaceLeftovers returns the ids of this test's listings and keys.
func liveMarketplaceLeftovers(c *client.MarketplaceClient) (listings, keys []string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ls, err := c.ListListings(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list listings: %w", err)
	}
	for _, l := range ls {
		if l.Title != nil && strings.HasPrefix(*l.Title, liveListingPrefix) {
			listings = append(listings, l.ID)
		}
	}
	ks, err := c.ListSSHKeys(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list SSH keys: %w", err)
	}
	for _, k := range ks {
		if strings.HasPrefix(k.Name, liveListingPrefix) {
			keys = append(keys, k.ID)
		}
	}
	return listings, keys, nil
}

// liveMarketplaceSweep deletes what an aborted run left, and fails when it
// cannot: a leftover on a real marketplace must not go unnoticed.
func liveMarketplaceSweep(t *testing.T, c *client.MarketplaceClient) error {
	t.Helper()
	listings, keys, err := liveMarketplaceLeftovers(c)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, id := range listings {
		t.Logf("sweep: deleting listing %s", id)
		if _, err := c.DeleteListing(ctx, id); err != nil && !client.IsGone(err) {
			return fmt.Errorf("delete listing %s: %w", id, err)
		}
	}
	for _, id := range keys {
		t.Logf("sweep: deleting SSH key %s", id)
		if err := c.DeleteSSHKey(ctx, id); err != nil && !client.IsGone(err) {
			return fmt.Errorf("delete SSH key %s: %w", id, err)
		}
	}
	return nil
}
