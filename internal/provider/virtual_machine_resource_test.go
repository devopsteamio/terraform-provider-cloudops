package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccComputeVirtualMachineResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerComputeFake(srv)

	hostID := srv.Seed("/api/servers", fake.Item{
		"name": "host01", "user": "root", "ipv4": "10.10.1.10",
		"server_type": "baremetal", "management_level": "managed",
		"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
	})
	const sshKeyID = "6f9619ff-8b86-4d01-b42d-00cf4fc964ff"

	config := func(name string, vcpus int) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_virtual_machine" "test" {
  name           = %q
  user           = "ubuntu"
  host_server_id = %q
  os_image       = "ubuntu-24.04.iso"
  ssh_key_id     = %q
  ipv4           = "10.10.122.50"

  vcpus   = %d
  ram_mb  = 2048
  disk_gb = 20

  create_timeout_minutes = 5
}
`, name, hostID, sshKeyID, vcpus)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create — async provisioning must settle to running
				Config: config("vm01", 2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "name", "vm01"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "status", "running"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "host_server_id", hostID),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "vcpus", "2"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "ram_mb", "2048"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "disk_gb", "20"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "boot_order", "hd,network"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "ipv4", "10.10.122.50"),
					resource.TestCheckResourceAttrSet("cloudops_virtual_machine.test", "id"),
				),
			},
			{ // Import round-trip (timeouts are provider-local config)
				ResourceName:      "cloudops_virtual_machine.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"create_timeout_minutes",
					"delete_timeout_minutes",
				},
			},
			{ // In-place update: rename + spec bump (DB-only resize)
				Config: config("vm01-renamed", 4),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "name", "vm01-renamed"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "vcpus", "4"),
					resource.TestCheckResourceAttr("cloudops_virtual_machine.test", "status", "running"),
				),
			},
		},
	})

	// Destroy removes the VM (async wait until 404); the seeded host remains.
	if n := srv.Len("/api/servers"); n != 1 {
		t.Fatalf("expected only the seeded host to remain, got %d servers", n)
	}
}
