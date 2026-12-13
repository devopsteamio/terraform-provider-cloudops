package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccBlockstoreVolumeAttachmentResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	blockstoreRegisterFake(srv)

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

resource "cloudops_volume_attachment" "test" {
  volume_id = cloudops_block_volume.test.id
  server_id = %q
}
`, blockstoreTestServerID, blockstoreTestTargetID)

	// checkFakeVolumeStatus asserts the fake's stored volume row, proving the
	// attach/detach action endpoints really flipped server-side state.
	checkFakeVolumeStatus := func(want string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			rs, ok := s.RootModule().Resources["cloudops_block_volume.test"]
			if !ok {
				return fmt.Errorf("cloudops_block_volume.test not in state")
			}
			vol := srv.Get(blockstoreVolumesPath, rs.Primary.ID)
			if vol == nil {
				return fmt.Errorf("volume %s missing from fake store", rs.Primary.ID)
			}
			if got := vol["status"]; got != want {
				return fmt.Errorf("fake volume status = %v, want %s", got, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Attach (parent pool -> volume -> attachment chain)
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_volume_attachment.test", "id"),
					resource.TestCheckResourceAttr("cloudops_volume_attachment.test", "server_id", blockstoreTestTargetID),
					resource.TestCheckResourceAttr("cloudops_volume_attachment.test", "attachment_device", "vdb"),
					resource.TestCheckResourceAttr("cloudops_volume_attachment.test", "transport", "iscsi"),
					resource.TestCheckResourceAttr("cloudops_volume_attachment.test", "export_portal", "192.0.2.10:3260"),
					resource.TestCheckResourceAttrSet("cloudops_volume_attachment.test", "export_iqn"),
					resource.TestCheckResourceAttrPair(
						"cloudops_volume_attachment.test", "volume_id",
						"cloudops_block_volume.test", "id"),
					checkFakeVolumeStatus("attached"),
				),
			},
			{ // Import round-trip via the composite <volume_id>:<server_id> id
				ResourceName:      "cloudops_volume_attachment.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})

	// Destroy detached the volume before deleting it, and removed everything.
	if n := srv.Len(blockstoreVolumesPath); n != 0 {
		t.Fatalf("expected destroy to remove all volumes, %d left", n)
	}
	if n := srv.Len(blockstorePoolsPath); n != 0 {
		t.Fatalf("expected destroy to remove all pools, %d left", n)
	}
}
