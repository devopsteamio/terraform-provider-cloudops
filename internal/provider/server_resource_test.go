package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccComputeServerResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	bmc := registerComputeFake(srv)

	config := func(name, notes, password, probe string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_server" "test" {
  name  = %q
  user  = "root"
  ipv4  = "10.10.1.20"
  notes = %q

  bmc_address  = "10.99.0.20"
  bmc_username = "admin"
  bmc_password = %q
  bmc_protocol = "ipmi"

  probe_enabled   = %s
  wipe_on_destroy = true
}
`, name, notes, password, probe)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("db01", "primary database", "secret1", "true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_server.test", "name", "db01"),
					resource.TestCheckResourceAttr("cloudops_server.test", "user", "root"),
					resource.TestCheckResourceAttr("cloudops_server.test", "ipv4", "10.10.1.20"),
					resource.TestCheckResourceAttr("cloudops_server.test", "notes", "primary database"),
					resource.TestCheckResourceAttrSet("cloudops_server.test", "id"),
					resource.TestCheckResourceAttr("cloudops_server.test", "tenant_id", "test-tenant"),
					resource.TestCheckResourceAttr("cloudops_server.test", "management_level", "managed"),
					resource.TestCheckResourceAttr("cloudops_server.test", "validation_status", "pending"),
					resource.TestCheckResourceAttr("cloudops_server.test", "probe_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_server.test", "bmc_address", "10.99.0.20"),
					resource.TestCheckResourceAttr("cloudops_server.test", "bmc_username", "admin"),
					resource.TestCheckResourceAttr("cloudops_server.test", "bmc_protocol", "ipmi"),
					func(_ *terraform.State) error {
						bmc.mu.Lock()
						defer bmc.mu.Unlock()
						if len(bmc.byID) != 1 {
							return fmt.Errorf("expected 1 BMC credential set in fake, got %d", len(bmc.byID))
						}
						return nil
					},
				),
			},
			{ // Import round-trip (write-only + provider-local fields can't be read back)
				ResourceName:      "cloudops_server.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"bmc_password",    // write-only: the API never returns it
					"wipe_on_destroy", // provider-local destroy flag
				},
			},
			{ // In-place update: rename + notes + probe toggle + BMC password rotate
				Config: config("db01-renamed", "primary database (renamed)", "secret2", "false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_server.test", "name", "db01-renamed"),
					resource.TestCheckResourceAttr("cloudops_server.test", "notes", "primary database (renamed)"),
					resource.TestCheckResourceAttr("cloudops_server.test", "probe_enabled", "false"),
					resource.TestCheckResourceAttr("cloudops_server.test", "bmc_address", "10.99.0.20"),
				),
			},
		},
	})

	if n := srv.Len("/api/servers"); n != 0 {
		t.Fatalf("expected destroy to remove all servers, %d left", n)
	}
}

// TestAccComputeServerClearOptionalFields proves the provider can CLEAR an
// optional string column in place. Dropping `notes`/`ipv6` from config makes
// computeDiffString emit a nil map value, which the client marshals as an
// explicit JSON null; the backend's exclude_unset update then writes NULL
// (backend/app/modules/server/crud.py:499-501). The shared fake's generic CRUD
// skips nulls, so this path is only exercised thanks to the PUT override in
// registerComputeFake.
func TestAccComputeServerClearOptionalFields(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerComputeFake(srv)

	const withFields = `
resource "cloudops_server" "clr" {
  name  = "edge01"
  user  = "root"
  ipv4  = "10.10.1.40"
  ipv6  = "2001:db8::40"
  notes = "temporary onboarding note"
}
`
	const cleared = `
resource "cloudops_server" "clr" {
  name = "edge01"
  user = "root"
  ipv4 = "10.10.1.40"
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create with the optional fields populated.
				Config: srv.ProviderConfig() + withFields,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_server.clr", "notes", "temporary onboarding note"),
					resource.TestCheckResourceAttr("cloudops_server.clr", "ipv6", "2001:db8::40"),
					resource.TestCheckResourceAttr("cloudops_server.clr", "ipv4", "10.10.1.40"),
				),
			},
			{ // Drop notes + ipv6 -> the provider sends explicit nulls -> cleared.
				Config: srv.ProviderConfig() + cleared,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_server.clr", "ipv4", "10.10.1.40"),
					resource.TestCheckNoResourceAttr("cloudops_server.clr", "notes"),
					resource.TestCheckNoResourceAttr("cloudops_server.clr", "ipv6"),
					// The fake row was actually cleared, not just echoed back.
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_server.clr"]
						if !ok {
							return fmt.Errorf("cloudops_server.clr not in state")
						}
						it := srv.Get("/api/servers", rs.Primary.ID)
						if it == nil {
							return fmt.Errorf("server %s missing from fake store", rs.Primary.ID)
						}
						if it["notes"] != nil {
							return fmt.Errorf("stored notes = %v, want cleared (nil)", it["notes"])
						}
						if it["ipv6"] != nil {
							return fmt.Errorf("stored ipv6 = %v, want cleared (nil)", it["ipv6"])
						}
						return nil
					},
				),
			},
		},
	})

	if n := srv.Len("/api/servers"); n != 0 {
		t.Fatalf("expected destroy to remove all servers, %d left", n)
	}
}
