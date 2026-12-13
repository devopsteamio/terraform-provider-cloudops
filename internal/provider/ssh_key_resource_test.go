package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const (
	testPubKey1 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPLACEHOLDERKEYDATAAAAAAAAAAAAAAAAAAAAAAAAA1 tf-test"
	testPubKey2 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPLACEHOLDERKEYDATAAAAAAAAAAAAAAAAAAAAAAAAA2 tf-test"
)

func registerSSHKeys(s *fake.Server) {
	s.Register(fake.Collection{
		Path:         "/api/ssh-keys",
		ListEnvelope: "keys",
		OnCreate: func(item fake.Item) {
			item["fingerprint"] = "SHA256:fake"
			item["has_private_key"] = false
		},
	})
}

func TestAccSSHKeyResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerSSHKeys(srv)

	config := func(name, key string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_ssh_key" "test" {
  key_name   = %q
  public_key = %q
}
`, name, key)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("deploy-key", testPubKey1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_ssh_key.test", "key_name", "deploy-key"),
					resource.TestCheckResourceAttr("cloudops_ssh_key.test", "public_key", testPubKey1),
					resource.TestCheckResourceAttrSet("cloudops_ssh_key.test", "id"),
					resource.TestCheckResourceAttr("cloudops_ssh_key.test", "fingerprint", "SHA256:fake"),
					resource.TestCheckResourceAttr("cloudops_ssh_key.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip
				ResourceName:      "cloudops_ssh_key.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update (no replacement)
				Config: config("deploy-key-renamed", testPubKey2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_ssh_key.test", "key_name", "deploy-key-renamed"),
					resource.TestCheckResourceAttr("cloudops_ssh_key.test", "public_key", testPubKey2),
				),
			},
		},
	})

	if n := srv.Len("/api/ssh-keys"); n != 0 {
		t.Fatalf("expected destroy to remove all keys, %d left", n)
	}
}

func TestAccSSHKeyDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerSSHKeys(srv)
	srv.Seed("/api/ssh-keys", fake.Item{
		"key_name":    "seeded",
		"public_key":  testPubKey1,
		"fingerprint": "SHA256:seeded",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_ssh_key" "byname" {
  key_name = "seeded"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_ssh_key.byname", "public_key", testPubKey1),
					resource.TestCheckResourceAttrSet("data.cloudops_ssh_key.byname", "id"),
				),
			},
		},
	})
}
