package provider

// Async server teardown/provisioning coverage (GAP 2 "async-destroy").
//
// The real tenant API does not delete VM/wipe servers synchronously: DELETE
// flips the row to status "destroying" and enqueues a durable teardown task,
// returning 200 (not 204). The task removes the row on success (a later GET
// 404s) or sets status="error"/decommission_status="failed" on failure. See
// backend/app/modules/server/api.py:198-231 and
// backend/app/modules/server/lifecycle.py:71-83,151-152.
//
// Before the fake modeled this, DELETE was a synchronous 204 delete, so
// computeWaitServerGone's polling loop, its terminal error/failed handling,
// and the VM-create waiter's failed branch were never executed. These tests
// drive all three through registerComputeFakeWithAsync.

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// TestAccComputeServerWipeAsyncDestroy covers the happy async-destroy path:
// DELETE?wipe=true leaves the row "destroying"; the provider must poll GET
// until it 404s rather than treating the accepted DELETE as terminal.
func TestAccComputeServerWipeAsyncDestroy(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	_, async := registerComputeFakeWithAsync(srv)

	config := srv.ProviderConfig() + `
resource "cloudops_server" "test" {
  name            = "wipe-async-01"
  user            = "root"
  ipv4            = "10.10.1.71"
  wipe_on_destroy = true
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("cloudops_server.test", "id"),
			},
		},
	})

	// The teardown must have actually reaped the row (not left it "destroying"),
	// and the provider must have observed the pending status at least once —
	// proving computeWaitServerGone polled instead of short-circuiting.
	if n := srv.Len("/api/servers"); n != 0 {
		t.Fatalf("async wipe destroy should poll status=destroying until the row 404s; %d server(s) left", n)
	}
	if got := async.observedDestroying(); got < 1 {
		t.Fatalf("expected the destroy waiter to observe status=destroying at least once, got %d", got)
	}
}

// TestAccComputeServerWipeDestroyError proves the provider surfaces a terminal
// decommission failure as an error, not a silent success. The async teardown
// flips the row to status="error"/decommission_status="failed"
// (lifecycle.delete_server_background), and computeWaitServerGone must fail.
//
// Negative control: delete the `s.Status == "error"` branch in
// computeWaitServerGone (server_resource.go) and this test fails — the waiter
// then polls "error" until the 1-minute timeout and the surfaced message is a
// timeout, not `decommission of server ... failed`, so ExpectError no longer
// matches.
func TestAccComputeServerWipeDestroyError(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	_, async := registerComputeFakeWithAsync(srv)
	// One-shot: only the destroy under test fails; the post-test cleanup destroy
	// then succeeds so no rows dangle.
	async.forceNextDestroyError()

	config := srv.ProviderConfig() + `
resource "cloudops_server" "test" {
  name                   = "wipe-fail-01"
  user                   = "root"
  ipv4                   = "10.10.1.72"
  wipe_on_destroy        = true
  delete_timeout_minutes = 1
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("cloudops_server.test", "id"),
			},
			{
				Config:      config,
				Destroy:     true,
				ExpectError: regexp.MustCompile(`(?s)decommission of server.*failed`),
			},
		},
	})
}

// TestAccComputeVirtualMachineProvisionFailure exercises the VM create waiter's
// terminal-failure branch: provisioning settles to "failed", so Create must
// error instead of reporting the VM running. The specific `finished in status
// "failed"` message (not the generic "did not become running") is asserted so
// that removing the waiter's failed/error case — which would fall through to a
// timeout — fails this test.
func TestAccComputeVirtualMachineProvisionFailure(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	_, async := registerComputeFakeWithAsync(srv)
	async.setProvisionFail()

	hostID := srv.Seed("/api/servers", fake.Item{
		"name": "host-fail", "user": "root", "ipv4": "10.10.1.11",
		"server_type": "baremetal", "management_level": "managed",
		"created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
	})

	config := srv.ProviderConfig() + `
resource "cloudops_virtual_machine" "test" {
  name           = "vm-fail"
  user           = "ubuntu"
  host_server_id = "` + hostID + `"
  os_image       = "ubuntu-24.04.iso"
  ssh_key_id     = "6f9619ff-8b86-4d01-b42d-00cf4fc964ff"
  ipv4           = "10.10.122.90"

  vcpus   = 2
  ram_mb  = 2048
  disk_gb = 20

  create_timeout_minutes = 1
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`finished\s+in\s+status\s+"failed"`),
			},
		},
	})
}
