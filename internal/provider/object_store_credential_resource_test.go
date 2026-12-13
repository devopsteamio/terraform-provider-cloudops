package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func objectstoreCredentialsPath() string {
	return "/api/object-stores/" + objectstoreTestStoreID + "/credentials"
}

// objectstoreRegisterCredsFake registers the credentials sub-collection,
// faithfully modelling the one-time secret contract of the real API:
//
//   - create (POST) responds with CredentialCreateResponse, which is the base
//     CredentialResponse PLUS secret_key (backend schemas.py:220,237-239;
//     api.py:406-408, secret minted in service.py:908/933).
//   - rotate (POST .../rotate) likewise responds with CredentialCreateResponse
//     including a freshly minted secret_key (api.py:412-431, service.py:950-962).
//   - list (GET) responds with CredentialListResponse → {"credentials":
//     [CredentialResponse]}, which has NO secret_key (api.py:371-380). There is
//     no single-credential GET endpoint at all.
//
// So secret_key must appear ONLY in the create/rotate response. secret_key is
// minted in OnCreate (which runs on the create path, before the POST body is
// echoed), and OnRead strips it from every list/get copy (OnRead is not applied
// on the create path). The provider only ever reads via LIST, so a regression
// that copied secret_key out of a list/read response would now surface an empty
// value instead of the create-time secret.
func objectstoreRegisterCredsFake(s *fake.Server) {
	n := 0
	s.Register(fake.Collection{
		Path:         objectstoreCredentialsPath(),
		ListEnvelope: "credentials",
		OnCreate: func(item fake.Item) {
			n++
			item["object_store_id"] = objectstoreTestStoreID
			item["access_key"] = fmt.Sprintf("AKIAFAKE%08d", n)
			item["secret_key"] = fmt.Sprintf("fake-secret-%08d", n)
			item["owner"] = "alice@test"
			item["status"] = "active"
		},
		OnRead: func(item fake.Item) {
			// The list/get models (CredentialResponse) never carry the secret;
			// only the create/rotate response does. Strip it from every
			// read-path copy so the fake cannot mask a provider regression that
			// repopulates secret_key from a non-create response.
			delete(item, "secret_key")
		},
	})
}

func TestAccObjectStoreCredentialResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	objectstoreRegisterCredsFake(srv)

	config := func(name string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_object_store_credential" "test" {
  object_store_id = %q
  name            = %q
  service_account = true
  scope = [{
    bucket      = "assets"
    permissions = ["read", "list"]
  }]
  expires_at = "2027-01-01T00:00:00Z"
}
`, objectstoreTestStoreID, name)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create: one-time secret captured into state.
				Config: config("ci-uploader"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_object_store_credential.test", "id"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "name", "ci-uploader"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "service_account", "true"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "access_key", "AKIAFAKE00000001"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "secret_key", "fake-secret-00000001"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "status", "active"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "scope.0.bucket", "assets"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "scope.0.permissions.#", "2"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "expires_at", "2027-01-01T00:00:00Z"),
				),
			},
			{ // Refresh: Read must PRESERVE the create-time secret. The fake's
				// list/get responses omit secret_key (as the real API does), so a
				// Read that repopulated secret_key from the list response would
				// blank it here and fail this check. This is the guard the leaky
				// fake used to defeat (list echoed the same secret, hiding it).
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "secret_key", "fake-secret-00000001"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "access_key", "AKIAFAKE00000001"),
				),
			},
			{ // Import round-trip; the secret is unrecoverable on import.
				ResourceName:            "cloudops_object_store_credential.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       objectstoreCompositeImportID("cloudops_object_store_credential.test", "object_store_id"),
				ImportStateVerifyIgnore: []string{"secret_key"},
			},
			{ // Every attribute is immutable: a name change forces replacement
				// and mints a fresh key pair.
				Config: config("ci-uploader-v2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "name", "ci-uploader-v2"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "access_key", "AKIAFAKE00000002"),
					resource.TestCheckResourceAttr("cloudops_object_store_credential.test", "secret_key", "fake-secret-00000002"),
				),
			},
		},
	})

	if n := srv.Len(objectstoreCredentialsPath()); n != 0 {
		t.Fatalf("expected destroy to remove all credentials, %d left", n)
	}
}
