package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccBlockstoreStoragePoolResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	blockstoreRegisterFake(srv)

	base := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_storage_pool" "test" {
  name      = "tank"
  server_id = %q
  tier      = "B_S"
  disks = [
    { device_path = "/dev/sdb" },
  ]
}
`, blockstoreTestServerID)

	updated := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_storage_pool" "test" {
  name      = "tank"
  server_id = %q
  tier      = "B_S"
  disks = [
    { device_path = "/dev/sdb" },
  ]
  quota_bytes        = 53687091200
  scrub_schedule     = "weekly"
  capacity_alert_pct = 85
}
`, blockstoreTestServerID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create — async: waits provisioning -> active
				Config: base,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_storage_pool.test", "id"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "name", "tank"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "server_id", blockstoreTestServerID),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "tier", "B_S"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "pool_type", "zfs"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "status", "active"),
					resource.TestCheckResourceAttrSet("cloudops_storage_pool.test", "raw_capacity_bytes"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "capacity_alert_pct", "90"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "disks.#", "1"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "disks.0.device_path", "/dev/sdb"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "disks.0.role", "data"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip (allow_destructive is never echoed by the API)
				ResourceName:            "cloudops_storage_pool.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"allow_destructive"},
			},
			{ // In-place update of the PATCH-able trio
				Config: updated,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "quota_bytes", "53687091200"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "scrub_schedule", "weekly"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "capacity_alert_pct", "85"),
					resource.TestCheckResourceAttr("cloudops_storage_pool.test", "status", "active"),
				),
			},
		},
	})

	if n := srv.Len(blockstorePoolsPath); n != 0 {
		t.Fatalf("expected destroy to remove all pools, %d left", n)
	}
}

func TestAccBlockstoreStoragePoolDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	blockstoreRegisterFake(srv)
	srv.Seed(blockstorePoolsPath, fake.Item{
		"name":                  "seeded-pool",
		"server_id":             blockstoreTestServerID,
		"tier":                  "B_M",
		"pool_type":             "zfs",
		"status":                "active",
		"capacity_alert_pct":    90,
		"raw_capacity_bytes":    int64(2199023255552),
		"usable_capacity_bytes": int64(1932735283200),
		"used_bytes":            int64(1073741824),
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_storage_pool" "byname" {
  name = "seeded-pool"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.cloudops_storage_pool.byname", "id"),
					resource.TestCheckResourceAttr("data.cloudops_storage_pool.byname", "server_id", blockstoreTestServerID),
					resource.TestCheckResourceAttr("data.cloudops_storage_pool.byname", "tier", "B_M"),
					resource.TestCheckResourceAttr("data.cloudops_storage_pool.byname", "status", "active"),
					resource.TestCheckResourceAttr("data.cloudops_storage_pool.byname", "usable_capacity_bytes", "1932735283200"),
				),
			},
		},
	})
}
