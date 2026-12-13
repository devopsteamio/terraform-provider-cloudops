package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const (
	objectstoreTestVolID1 = "aaaa1111-1111-1111-1111-111111111111"
	objectstoreTestVolID2 = "bbbb2222-2222-2222-2222-222222222222"
)

// objectstoreRegisterPoliciesFake registers /api/storage/policies. The real
// API responds with volumes:[{id,name}] refs derived from volume_ids.
func objectstoreRegisterPoliciesFake(s *fake.Server) {
	volumesFromIDs := func(item fake.Item) {
		ids, _ := item["volume_ids"].([]any)
		volumes := []any{}
		for i, id := range ids {
			volumes = append(volumes, map[string]any{"id": id, "name": fmt.Sprintf("vol-%d", i)})
		}
		item["volumes"] = volumes
	}
	s.Register(fake.Collection{
		Path:         "/api/storage/policies",
		ListEnvelope: "policies",
		OnCreate:     volumesFromIDs,
		OnUpdate:     volumesFromIDs,
	})
}

func TestAccSnapshotPolicyResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	objectstoreRegisterPoliciesFake(srv)

	createConfig := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_snapshot_policy" "test" {
  name                   = "nightly"
  description            = "nightly snapshots"
  schedule               = "hourly"
  retention_local        = 3
  retention_remote       = 2
  remote_object_store_id = %q
  volume_ids             = [%q, %q]
}
`, objectstoreTestStoreID, objectstoreTestVolID1, objectstoreTestVolID2)

	updateConfig := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_snapshot_policy" "test" {
  name                   = "nightly-renamed"
  schedule               = "daily"
  retention_local        = 14
  retention_remote       = 2
  remote_object_store_id = %q
  enabled                = false
  volume_ids             = [%q]
}
`, objectstoreTestStoreID, objectstoreTestVolID2)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create.
				Config: createConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_snapshot_policy.test", "id"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "name", "nightly"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "schedule", "hourly"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "retention_local", "3"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "retention_remote", "2"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "volume_ids.#", "2"),
					resource.TestCheckTypeSetElemAttr("cloudops_snapshot_policy.test", "volume_ids.*", objectstoreTestVolID1),
					resource.TestCheckTypeSetElemAttr("cloudops_snapshot_policy.test", "volume_ids.*", objectstoreTestVolID2),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip (plain id; volume_ids come back via volumes refs).
				ResourceName:      "cloudops_snapshot_policy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update: rename, reschedule, description removed,
				// retention bumped, disabled, volume set shrunk.
				Config: updateConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "name", "nightly-renamed"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "schedule", "daily"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "retention_local", "14"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "enabled", "false"),
					resource.TestCheckNoResourceAttr("cloudops_snapshot_policy.test", "description"),
					resource.TestCheckResourceAttr("cloudops_snapshot_policy.test", "volume_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr("cloudops_snapshot_policy.test", "volume_ids.*", objectstoreTestVolID2),
				),
			},
		},
	})

	if n := srv.Len("/api/storage/policies"); n != 0 {
		t.Fatalf("expected destroy to remove all policies, %d left", n)
	}
}
