package provider

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	fwdatasource "github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// clearTenantEnv makes sure a listing-only test really runs without a tenant
// endpoint/token, whatever the developer's shell exports.
func clearTenantEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"CLOUDOPS_ENDPOINT", "CLOUDOPS_API_TOKEN", "CLOUDOPS_CP_ENDPOINT", "CLOUDOPS_CP_TOKEN"} {
		t.Setenv(k, "")
	}
}

type listingCfg struct {
	title, sshHost, extra string
	price                 int
	published             bool
}

func marketplaceConfig(cp *fake.ControlPlane, token string, l listingCfg) string {
	return cp.ProviderConfig(token) + fmt.Sprintf(`
resource "cloudops_marketplace_ssh_key" "k" {
  name = "qa-tf-key"
}

resource "cloudops_marketplace_listing" "l" {
  title               = %q
  location_country    = "DE"
  location_city       = "Frankfurt"
  price_per_day_cents = %d
  ssh_host            = %q
  ssh_user            = "root"
  ssh_key_id          = cloudops_marketplace_ssh_key.k.id
  published           = %t
%s
}
`, l.title, l.price, l.sshHost, l.published, l.extra)
}

func captureID(dst *string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith("cloudops_marketplace_listing.l", "id", func(v string) error {
		*dst = v
		return nil
	})
}

func checkNothingLeft(cp *fake.ControlPlane) resource.TestCheckFunc {
	return func(*terraform.State) error {
		// A listing with rental history is delisted, not erased: that is gone too.
		for _, id := range cp.ListingIDs() {
			if st := cp.Listing(id)["status"]; st != "delisted" {
				return fmt.Errorf("listing %s left after destroy (status %v)", id, st)
			}
		}
		if n := cp.KeyCount(); n != 0 {
			return fmt.Errorf("%d SSH keys left after destroy", n)
		}
		return nil
	}
}

func TestAccMarketplaceListing_lifecycle(t *testing.T) {
	clearTenantEnv(t)
	cp := fake.NewControlPlane()
	defer cp.Close()
	var id string
	const res = "cloudops_marketplace_listing.l"
	base := listingCfg{title: "qa-tf box", sshHost: "qa-tf-1.example.test", price: 1200}
	repriced := base
	repriced.title, repriced.price, repriced.published = "qa-tf box (repriced)", 1500, true
	repriced.extra = `  description = "Two NVMe disks"
  currency    = "EUR"
  spot        = true`
	paused := repriced
	paused.published = false

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		CheckDestroy:             checkNothingLeft(cp),
		Steps: []resource.TestStep{
			{ // Create a draft, with no tenant endpoint/token anywhere.
				Config: marketplaceConfig(cp, fake.CPWriteToken, base),
				Check: resource.ComposeAggregateTestCheckFunc(
					captureID(&id),
					resource.TestCheckResourceAttr(res, "status", "draft"),
					resource.TestCheckResourceAttr(res, "published", "false"),
					resource.TestCheckResourceAttr(res, "price_per_day_cents", "1200"),
					resource.TestCheckResourceAttr(res, "currency", "USD"),
					resource.TestCheckResourceAttr(res, "ssh_port", "22"),
					resource.TestCheckResourceAttr(res, "host_kind", "bare_metal"),
					resource.TestCheckResourceAttr(res, "ssh_validation_state", "ok"),
					resource.TestCheckNoResourceAttr(res, "published_at"),
					resource.TestCheckResourceAttrSet("cloudops_marketplace_ssh_key.k", "public_key"),
					resource.TestCheckResourceAttrSet("cloudops_marketplace_ssh_key.k", "fingerprint"),
				),
			},
			{ // Reprice, retitle, set currency and terms, publish (runs the hardware check first).
				Config: marketplaceConfig(cp, fake.CPWriteToken, repriced),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPtr(res, "id", &id), // in place, not replaced
					resource.TestCheckResourceAttr(res, "status", "active"),
					resource.TestCheckResourceAttr(res, "published", "true"),
					resource.TestCheckResourceAttr(res, "title", "qa-tf box (repriced)"),
					resource.TestCheckResourceAttr(res, "price_per_day_cents", "1500"),
					resource.TestCheckResourceAttr(res, "currency", "EUR"),
					resource.TestCheckResourceAttr(res, "spot", "true"),
					resource.TestCheckResourceAttrSet(res, "published_at"),
					resource.TestCheckResourceAttr(res, "cpu_cores", "16"),
					resource.TestCheckResourceAttr(res, "storage.#", "1"),
					func(*terraform.State) error {
						if n := cp.CallCount("POST listings.verify"); n != 1 {
							return fmt.Errorf("verify called %d times, want 1", n)
						}
						return nil
					},
				),
			},
			{ // Import round-trip. ssh_key_id is an input the API never returns.
				ResourceName:            res,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"ssh_key_id"},
			},
			{ // published = false pauses it.
				Config: marketplaceConfig(cp, fake.CPWriteToken, paused),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "status", "paused"),
					resource.TestCheckResourceAttr(res, "pause_reason", "manual"),
					resource.TestCheckResourceAttr(res, "published", "false"),
				),
			},
			{ // ...and true resumes it, without a second hardware check.
				Config: marketplaceConfig(cp, fake.CPWriteToken, repriced),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "status", "active"),
					func(*terraform.State) error {
						if n := cp.CallCount("POST listings.verify"); n != 1 {
							return fmt.Errorf("verify called %d times, want 1", n)
						}
						return nil
					},
				),
			},
			{ // The platform pauses it (host unreachable): the plan stays empty, no publish loop.
				PreConfig: func() { cp.SetStatus(id, "paused", "unreachable") },
				Config:    marketplaceConfig(cp, fake.CPWriteToken, repriced),
				PlanOnly:  true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "published", "true"),
				),
			},
			{ // An apply in that state changes nothing and calls no publish.
				Config: marketplaceConfig(cp, fake.CPWriteToken, repriced),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "status", "paused"),
					resource.TestCheckResourceAttr(res, "pause_reason", "unreachable"),
					func(*terraform.State) error {
						if n := cp.CallCount("POST listings.publish"); n != 2 {
							return fmt.Errorf("publish called %d times, want 2", n)
						}
						return nil
					},
				),
			},
		},
	})
	// Never rented: destroy erases it (no delisted record left behind).
	if ids := cp.ListingIDs(); len(ids) != 0 {
		t.Fatalf("expected a hard delete, still stored: %v", ids)
	}
}

func TestAccMarketplaceListing_rentedIsProtected(t *testing.T) {
	clearTenantEnv(t)
	cp := fake.NewControlPlane()
	defer cp.Close()
	var id string
	const res = "cloudops_marketplace_listing.l"
	live := listingCfg{title: "qa-tf rented", sshHost: "qa-tf-2.example.test", price: 1000, published: true}
	delist := live
	delist.extra = "  delist_after_rental = true"
	repriced := delist
	repriced.price = 2000
	moved := delist
	moved.sshHost = "qa-tf-3.example.test"
	unpublish := delist
	unpublish.published = false

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		CheckDestroy:             checkNothingLeft(cp),
		Steps: []resource.TestStep{
			{
				Config: marketplaceConfig(cp, fake.CPWriteToken, live),
				Check:  resource.ComposeAggregateTestCheckFunc(captureID(&id), resource.TestCheckResourceAttr(res, "status", "active")),
			},
			{ // Booked. delist_after_rental is the one thing that may change.
				PreConfig: func() { cp.SetStatus(id, "rented", "") },
				Config:    marketplaceConfig(cp, fake.CPWriteToken, delist),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "status", "rented"),
					resource.TestCheckResourceAttr(res, "delist_after_rental", "true"),
				),
			},
			{ // Repricing under a renter is refused at plan time.
				Config:      marketplaceConfig(cp, fake.CPWriteToken, repriced),
				ExpectError: regexp.MustCompile(`only\s+.delist_after_rental.\s+can\s+change`),
			},
			{ // A replacement would delete it under the renter: refused at plan time.
				Config:      marketplaceConfig(cp, fake.CPWriteToken, moved),
				ExpectError: regexp.MustCompile(`Refusing to replace a rented listing`),
			},
			{ // So is destroying it.
				Config:      marketplaceConfig(cp, fake.CPWriteToken, delist),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Refusing to delete a rented listing`),
			},
			{ // published = false while rented: recorded, nothing called, no error.
				Config: marketplaceConfig(cp, fake.CPWriteToken, unpublish),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "status", "rented"),
					resource.TestCheckResourceAttr(res, "published", "false"),
					func(*terraform.State) error {
						if n := cp.CallCount("POST listings.pause"); n != 0 {
							return fmt.Errorf("pause called %d times while rented", n)
						}
						return nil
					},
				),
			},
			{ // The rental ends and the listing is back on the market: now it is paused.
				PreConfig: func() { cp.SetStatus(id, "active", "") },
				Config:    marketplaceConfig(cp, fake.CPWriteToken, unpublish),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "status", "paused"),
					resource.TestCheckResourceAttr(res, "pause_reason", "manual"),
				),
			},
		},
	})
	// It had a rental, so the platform delisted it rather than erasing it.
	if ids := cp.ListingIDs(); len(ids) != 1 || cp.Listing(ids[0])["status"] != "delisted" {
		t.Fatalf("expected the rented-before listing to be delisted, got %v", ids)
	}
}

func TestAccMarketplaceListing_publishFailureIsTracked(t *testing.T) {
	clearTenantEnv(t)
	cp := fake.NewControlPlane()
	defer cp.Close()
	cp.PayoutsEnabled = false

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		CheckDestroy:             checkNothingLeft(cp),
		Steps: []resource.TestStep{
			{
				Config: marketplaceConfig(cp, fake.CPWriteToken,
					listingCfg{title: "qa-tf nopay", sshHost: "qa-tf-4.example.test", price: 500, published: true}),
				ExpectError: regexp.MustCompile(`PAYOUTS_NOT_ENABLED`),
			},
		},
	})
}

func TestAccMarketplace_readOnlyToken(t *testing.T) {
	clearTenantEnv(t)
	cp := fake.NewControlPlane()
	defer cp.Close()

	// Seed one listing with the write token, through the real client.
	m, err := client.NewMarketplace(client.MarketplaceConfig{Endpoint: cp.URL, Token: fake.CPWriteToken})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	key, err := m.CreateSSHKey(ctx, client.MarketplaceSSHKeyCreate{Name: "qa-tf-seed"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.CreateListing(ctx, client.ListingCreate{
		Title: "qa-tf seeded", LocationCountry: "NL", PricePerDayCents: 900,
		SSHHost: "qa-tf-5.example.test", SSHUser: "root", SSHKeyID: key.ID,
	}); err != nil {
		t.Fatal(err)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Reading works with listings:read.
				Config: cp.ProviderConfig(fake.CPReadToken) + `
data "cloudops_marketplace_listings" "all" {}
data "cloudops_marketplace_listings" "live" {
  status = "active"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_marketplace_listings.all", "listings.#", "1"),
					resource.TestCheckResourceAttr("data.cloudops_marketplace_listings.all", "listings.0.title", "qa-tf seeded"),
					resource.TestCheckResourceAttr("data.cloudops_marketplace_listings.all", "listings.0.status", "draft"),
					resource.TestCheckResourceAttr("data.cloudops_marketplace_listings.live", "listings.#", "0"),
				),
			},
			{ // Writing is refused with the scope error, named in the diagnostic.
				Config: cp.ProviderConfig(fake.CPReadToken) + `
resource "cloudops_marketplace_ssh_key" "k" {
  name = "qa-tf-ro"
}
`,
				ExpectError: regexp.MustCompile(`INSUFFICIENT_SCOPE[\s\S]*read-only`),
			},
		},
	})
	if n := cp.KeyCount(); n != 1 {
		t.Fatalf("read-only token must not create keys: %d keys", n)
	}
}

func TestAccMarketplaceSSHKey_import(t *testing.T) {
	clearTenantEnv(t)
	cp := fake.NewControlPlane()
	defer cp.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		CheckDestroy:             checkNothingLeft(cp),
		Steps: []resource.TestStep{
			{ // Import a private key through the write-only argument: it never reaches state.
				Config: cp.ProviderConfig(fake.CPWriteToken) + `
resource "cloudops_marketplace_ssh_key" "k" {
  name                   = "qa-tf-imported"
  private_key_wo         = "fake-private-key-material"
  private_key_wo_version = 1
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("cloudops_marketplace_ssh_key.k", "public_key", regexp.MustCompile(`IMPORTED`)),
					resource.TestCheckNoResourceAttr("cloudops_marketplace_ssh_key.k", "private_key_wo"),
				),
			},
			{
				ResourceName:            "cloudops_marketplace_ssh_key.k",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"private_key_wo_version"},
			},
		},
	})
}

// ssh_key_id is never returned by the API, so it is optional: an imported
// listing (a configuration export) may leave it out and plan no change. Only
// creating a listing, which a replacement does too, needs it.
func TestAccMarketplaceListing_sshKeyIDOnlyToCreate(t *testing.T) {
	clearTenantEnv(t)
	cp := fake.NewControlPlane()
	defer cp.Close()
	cp.SeedKey(map[string]any{"id": "qakeyseeded", "name": "qa-tf seeded key",
		"publicKey": "ssh-ed25519 AAAAqaseeded qa", "fingerprint": "SHA256:qa"})
	cp.SeedListing(map[string]any{"id": "qalistingseeded", "status": "active", "title": "qa-tf seeded",
		"locationCountry": "DE", "pricePerDayCents": 1200.0, "sshHost": "qa-tf-9.example.test", "sshUser": "root",
		"publishedAt": "2026-12-01T00:00:00.000Z", "lastVerifiedAt": "2026-12-01T00:00:00.000Z"})
	listing := func(host, keyLine string) string {
		return fmt.Sprintf(`
resource "cloudops_marketplace_listing" "l" {
  title               = "qa-tf seeded"
  location_country    = "DE"
  price_per_day_cents = 1200
  ssh_host            = %q
  ssh_user            = "root"
  published           = true
%s}
`, host, keyLine)
	}
	adopt := `
import {
  to = cloudops_marketplace_listing.l
  id = "qalistingseeded"
}
`
	cfg := cp.ProviderConfig(fake.CPWriteToken)
	const res = "cloudops_marketplace_listing.l"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // A new listing without a key is refused at plan time.
				Config:      cfg + strings.Replace(listing("qa-tf-10.example.test", ""), `"l"`, `"new"`, 1),
				ExpectError: regexp.MustCompile(`Missing ssh_key_id`),
			},
			{ // An existing one is adopted without it: nothing to change.
				Config: cfg + adopt + listing("qa-tf-9.example.test", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionNoop)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", "qalistingseeded"),
					resource.TestCheckNoResourceAttr(res, "ssh_key_id"),
				),
			},
			{ // Replacing it creates it again, which needs a key: refused, nothing deleted.
				Config:      cfg + listing("qa-tf-11.example.test", ""),
				ExpectError: regexp.MustCompile(`Missing ssh_key_id`),
			},
			{ // Recording the key afterwards is an update of state only, not a replacement.
				Config: cfg + listing("qa-tf-9.example.test", "  ssh_key_id          = \"qakeyseeded\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", "qalistingseeded"),
					resource.TestCheckResourceAttr(res, "ssh_key_id", "qakeyseeded"),
					func(*terraform.State) error {
						if n := cp.WriteCount(); n != 0 {
							return fmt.Errorf("recording ssh_key_id sent %d writes: %v", n, cp.Calls)
						}
						return nil
					},
				),
			},
			{ // ...and dropping it again only forgets it.
				Config: cfg + listing("qa-tf-9.example.test", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(res, "id", "qalistingseeded"),
			},
		},
	})
}

func TestAccMarketplace_missingControlPlaneToken(t *testing.T) {
	clearTenantEnv(t)
	srv := fake.New()
	defer srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
resource "cloudops_marketplace_ssh_key" "k" {
  name = "qa-tf-nocp"
}
`,
				ExpectError: regexp.MustCompile("control_plane_token"),
			},
		},
	})
}

func TestAccMarketplace_tenantResourceWithoutTenantConfig(t *testing.T) {
	clearTenantEnv(t)
	cp := fake.NewControlPlane()
	defer cp.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cp.ProviderConfig(fake.CPWriteToken) + `
resource "cloudops_ssh_key" "k" {
  key_name   = "qa-tf"
  public_key = "` + testPubKey1 + `"
}
`,
				ExpectError: regexp.MustCompile(`tenant API is not configured`),
			},
		},
	})
}

// The marketplace schemas are published on the Terraform Registry and kept in
// state: they hold exactly this curated list. Adding an attribute means adding
// it here on purpose, after checking it is not internal (credentials, owning
// org, turnover, stability, disk scans, link probes, job logs, host internals).
func TestMarketplaceSchemasAreCurated(t *testing.T) {
	ctx := context.Background()
	resourceAttrs := func(r fwresource.Resource) map[string]rschema.Attribute {
		var resp fwresource.SchemaResponse
		r.Schema(ctx, fwresource.SchemaRequest{}, &resp)
		return resp.Schema.Attributes
	}
	names := func(m map[string]rschema.Attribute) []string {
		var out []string
		for k, a := range m {
			out = append(out, k)
			if n, ok := a.(rschema.ListNestedAttribute); ok {
				for sub := range n.NestedObject.Attributes {
					out = append(out, k+"."+sub)
				}
			}
		}
		sort.Strings(out)
		return out
	}
	var dresp fwdatasource.SchemaResponse
	NewMarketplaceListingsDataSource().Schema(ctx, fwdatasource.SchemaRequest{}, &dresp)
	var dnames []string
	for k, a := range dresp.Schema.Attributes {
		dnames = append(dnames, k)
		if n, ok := a.(dschema.ListNestedAttribute); ok {
			for sub := range n.NestedObject.Attributes {
				dnames = append(dnames, k+"."+sub)
			}
		}
	}
	sort.Strings(dnames)

	cases := map[string]struct {
		got, want []string
	}{
		"cloudops_marketplace_listing": {names(resourceAttrs(NewMarketplaceListingResource())), []string{
			"allow_disk_wipe", "allow_reimage", "bandwidth_cap_gb_month", "cpu_cores", "cpu_ghz", "cpu_model",
			"created_at", "crypto_mining_allowed", "currency", "delist_after_rental", "description", "downlink_mbps",
			"gpu", "gpu.model", "gpu.vram_gb", "host_kind", "id", "last_verified_at", "location_city",
			"location_country", "max_term_days", "nested_virtualization", "one_time_only", "pause_reason",
			"price_per_day_cents", "published", "published_at", "ram_gb", "ram_type", "spot", "ssh_host",
			"ssh_key_id", "ssh_port", "ssh_user", "ssh_validation_error", "ssh_validation_state", "status",
			"storage", "storage.model", "storage.size_gb", "storage.type", "title", "updated_at", "uplink_mbps",
			"virtualization_platform",
		}},
		"cloudops_marketplace_ssh_key": {names(resourceAttrs(NewMarketplaceSSHKeyResource())), []string{
			"created_at", "fingerprint", "id", "name", "private_key_wo", "private_key_wo_version", "public_key",
		}},
		"cloudops_marketplace_listings": {dnames, []string{
			"listings", "listings.cpu_cores", "listings.cpu_model", "listings.created_at", "listings.currency",
			"listings.id", "listings.last_verified_at", "listings.location_city", "listings.location_country",
			"listings.pause_reason", "listings.price_per_day_cents", "listings.published_at", "listings.ram_gb",
			"listings.status", "listings.title", "listings.uplink_mbps", "status",
		}},
	}
	forbidden := regexp.MustCompile(`cred|plaintext|secret|password|org|turnover|stability|disk_scan|scan|probe|link_speed|link_interface|job|log|ipmi|internal|note`)
	for name, c := range cases {
		if strings.Join(c.got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s schema changed:\n got  %v\n want %v", name, c.got, c.want)
		}
		for _, a := range c.got {
			if forbidden.MatchString(a) {
				t.Errorf("%s exposes %q, which looks internal", name, a)
			}
		}
	}

	// The only private-key input is write-only: never in plan or state.
	pk := resourceAttrs(NewMarketplaceSSHKeyResource())["private_key_wo"].(rschema.StringAttribute)
	if !pk.WriteOnly || !pk.Sensitive {
		t.Error("private_key_wo must be WriteOnly and Sensitive")
	}
}
