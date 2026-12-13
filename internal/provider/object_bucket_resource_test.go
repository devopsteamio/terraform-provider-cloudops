package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// objectstoreBucketsPath is the bucket collection under the fixed test store.
func objectstoreBucketsPath() string {
	return "/api/object-stores/" + objectstoreTestStoreID + "/buckets"
}

// objectstoreRegisterBucketsFake registers the bucket sub-collection of the
// fixed test store.
func objectstoreRegisterBucketsFake(s *fake.Server) {
	s.Register(fake.Collection{
		Path:         objectstoreBucketsPath(),
		ListEnvelope: "buckets",
		OnCreate: func(item fake.Item) {
			item["object_store_id"] = objectstoreTestStoreID
			item["owner"] = "alice@test"
			item["size_bytes"] = 0
			item["object_count"] = 0
		},
	})
}

// objectstoreCompositeImportID builds "attr:id" import ids from state.
func objectstoreCompositeImportID(resourceName, parentAttr string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return "", fmt.Errorf("resource %s not found in state", resourceName)
		}
		return rs.Primary.Attributes[parentAttr] + ":" + rs.Primary.ID, nil
	}
}

func TestAccObjectBucketResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	objectstoreRegisterBucketsFake(srv)

	createConfig := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_object_bucket" "test" {
  object_store_id    = %q
  name               = "assets"
  versioning_enabled = true
  quota_bytes        = 5368709120
  tags = {
    team = "media"
  }
  lifecycle_rules = jsonencode([{ days = 30, prefix = "logs/" }])
}
`, objectstoreTestStoreID)

	updateConfig := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_object_bucket" "test" {
  object_store_id    = %q
  name               = "assets"
  versioning_enabled = false
  storage_class      = "cold"
  quota_bytes        = 5368709120
  tags = {
    team = "media"
    env  = "prod"
  }
  lifecycle_rules = jsonencode([{ days = 7, prefix = "tmp/" }])
}
`, objectstoreTestStoreID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create (lifecycle rules applied via the follow-up PATCH).
				Config: createConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_object_bucket.test", "id"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "name", "assets"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "versioning_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "encryption_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "public_read", "false"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "storage_class", "standard"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "quota_bytes", "5368709120"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "tags.team", "media"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "lifecycle_rules", `[{"days":30,"prefix":"logs/"}]`),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "owner", "alice@test"),
				),
			},
			{ // Import round-trip via composite "<store>:<bucket>" id.
				ResourceName:      "cloudops_object_bucket.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: objectstoreCompositeImportID("cloudops_object_bucket.test", "object_store_id"),
			},
			{ // In-place update: flags, tags, storage class, lifecycle rules.
				Config: updateConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "versioning_enabled", "false"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "storage_class", "cold"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "tags.env", "prod"),
					resource.TestCheckResourceAttr("cloudops_object_bucket.test", "lifecycle_rules", `[{"days":7,"prefix":"tmp/"}]`),
				),
			},
		},
	})

	if n := srv.Len(objectstoreBucketsPath()); n != 0 {
		t.Fatalf("expected destroy to remove all buckets, %d left", n)
	}
}
