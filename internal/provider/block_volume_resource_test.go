package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// blockstoreVolumeConfig renders a pool + volume config (child-of-parent
// flow: the volume references the pool's id, so Terraform orders the creates
// and the volume only applies once the pool reached "active").
func blockstoreVolumeConfig(srv *fake.Server, volumeExtra string) string {
	return srv.ProviderConfig() + fmt.Sprintf(`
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
%s
}
`, blockstoreTestServerID, volumeExtra)
}

func TestAccBlockstoreBlockVolumeResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	blockstoreRegisterFake(srv)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create — async: waits creating -> available
				Config: blockstoreVolumeConfig(srv, `
  size_gb = 10
  tags    = { env = "test" }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_block_volume.test", "id"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "name", "vol1"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "status", "available"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "size_gb", "10"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "size_bytes", "10737418240"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "backing_type", "zfs_zvol"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "backing_ref", "tank/vms/vol1"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "encryption_enabled", "false"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "tags.env", "test"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "transport", "local"),
					resource.TestCheckResourceAttrSet("cloudops_block_volume.test", "host_server_id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_block_volume.test", "pool_id",
						"cloudops_storage_pool.test", "id"),
				),
			},
			{ // Import round-trip
				ResourceName:      "cloudops_block_volume.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update: grow (resize action) + PATCH metadata + QoS
				Config: blockstoreVolumeConfig(srv, `
  size_gb     = 20
  description = "grown"
  tags        = { env = "test", tier = "gold" }
  iops_limit  = 500
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "size_gb", "20"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "size_bytes", "21474836480"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "description", "grown"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "tags.tier", "gold"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "iops_limit", "500"),
				),
			},
			{ // Clear the optional fields again (0-normalization path)
				Config: blockstoreVolumeConfig(srv, `
  size_gb = 20
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("cloudops_block_volume.test", "description"),
					resource.TestCheckNoResourceAttr("cloudops_block_volume.test", "iops_limit"),
					resource.TestCheckNoResourceAttr("cloudops_block_volume.test", "tags.env"),
					resource.TestCheckResourceAttr("cloudops_block_volume.test", "size_gb", "20"),
				),
			},
			{ // Shrink must fail at plan time
				Config: blockstoreVolumeConfig(srv, `
  size_gb = 5
`),
				ExpectError: regexp.MustCompile(`Volume shrink not supported`),
			},
		},
	})

	if n := srv.Len(blockstoreVolumesPath); n != 0 {
		t.Fatalf("expected destroy to remove all volumes, %d left", n)
	}
	if n := srv.Len(blockstorePoolsPath); n != 0 {
		t.Fatalf("expected destroy to remove all pools, %d left", n)
	}
}

func TestAccBlockstoreBlockVolumeDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	blockstoreRegisterFake(srv)
	srv.Seed(blockstoreVolumesPath, fake.Item{
		"name":               "seeded-vol",
		"pool_id":            "cccccccc-9999-0000-1111-222222222222",
		"host_server_id":     blockstoreTestServerID,
		"size_bytes":         int64(10737418240),
		"backing_type":       "zfs_zvol",
		"backing_ref":        "tank/vms/seeded-vol",
		"status":             "available",
		"encryption_enabled": false,
		"transport":          "local",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_block_volume" "byname" {
  name = "seeded-vol"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.cloudops_block_volume.byname", "id"),
					resource.TestCheckResourceAttr("data.cloudops_block_volume.byname", "size_gb", "10"),
					resource.TestCheckResourceAttr("data.cloudops_block_volume.byname", "status", "available"),
					resource.TestCheckResourceAttr("data.cloudops_block_volume.byname", "backing_ref", "tank/vms/seeded-vol"),
					resource.TestCheckResourceAttr("data.cloudops_block_volume.byname", "host_server_id", blockstoreTestServerID),
				),
			},
		},
	})
}
