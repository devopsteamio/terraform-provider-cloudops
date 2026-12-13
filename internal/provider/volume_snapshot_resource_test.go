package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccBlockstoreVolumeSnapshotResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	snaps := blockstoreRegisterFake(srv)

	config := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_storage_pool" "test" {
  name      = "tank"
  server_id = %q
  tier      = "B_S"
  disks = [
    { device_path = "/dev/sdb" },
  ]
}

resource "cloudops_block_volume" "test" {
  name    = "vol1"
  pool_id = cloudops_storage_pool.test.id
  size_gb = 10
}

resource "cloudops_volume_snapshot" "test" {
  volume_id   = cloudops_block_volume.test.id
  name        = "snap1"
  description = "first snapshot"
}
`, blockstoreTestServerID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create (pool -> volume -> snapshot chain) — waits creating -> local
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_volume_snapshot.test", "id"),
					resource.TestCheckResourceAttr("cloudops_volume_snapshot.test", "name", "snap1"),
					resource.TestCheckResourceAttr("cloudops_volume_snapshot.test", "description", "first snapshot"),
					resource.TestCheckResourceAttr("cloudops_volume_snapshot.test", "status", "local"),
					resource.TestCheckResourceAttr("cloudops_volume_snapshot.test", "backing_ref", "tank/vms/vol1@snap1"),
					resource.TestCheckResourceAttr("cloudops_volume_snapshot.test", "is_image", "false"),
					resource.TestCheckResourceAttrSet("cloudops_volume_snapshot.test", "size_bytes"),
					resource.TestCheckResourceAttrPair(
						"cloudops_volume_snapshot.test", "volume_id",
						"cloudops_block_volume.test", "id"),
				),
			},
			{ // Import round-trip via the composite <volume_id>:<snapshot_id> id
				// (there is no single-snapshot GET, so import needs the parent too).
				ResourceName:      "cloudops_volume_snapshot.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["cloudops_volume_snapshot.test"]
					if !ok {
						return "", fmt.Errorf("cloudops_volume_snapshot.test not in state")
					}
					return rs.Primary.Attributes["volume_id"] + ":" + rs.Primary.ID, nil
				},
			},
		},
	})

	if n := snaps.len(); n != 0 {
		t.Fatalf("expected destroy to remove all snapshots, %d left", n)
	}
	if n := srv.Len(blockstoreVolumesPath); n != 0 {
		t.Fatalf("expected destroy to remove all volumes, %d left", n)
	}
}
