package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// iamFake is the shared fake server with the IAM routes the data sources read.
type iamFake struct {
	srv *fake.Server
}

func newIAMFake() *iamFake {
	f := &iamFake{srv: fake.New()}

	f.srv.Register(fake.Collection{
		Path:         "/api/iam/users",
		ListEnvelope: "users",
	})

	// GET /permissions — static catalog.
	f.srv.Handle("GET /api/iam/permissions", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resources": []string{"compute", "databases", "monitoring", "networking", "security", "settings", "storage"},
			"actions":   []string{"admin", "read", "write"},
			"wildcards": []string{"*:*", "resource:*", "*:action"},
			"format":    "resource:action",
		})
	})

	return f
}

func (f *iamFake) close() { f.srv.Close() }

// seedUser inserts a tenant user (users are login-synced in the real API, so
// tests seed them directly).
func (f *iamFake) seedUser(email, name string) string {
	return f.srv.Seed("/api/iam/users", fake.Item{
		"external_id":  "ext-" + email,
		"email":        email,
		"name":         name,
		"org_role":     "member",
		"status":       "active",
		"last_seen_at": nil,
		"created_at":   "2026-01-01T00:00:00Z",
		"updated_at":   "2026-01-01T00:00:00Z",
		"roles":        []string{},
		"groups":       []string{},
	})
}

func TestAccIAMUserDataSource(t *testing.T) {
	f := newIAMFake()
	defer f.close()

	uid := f.seedUser("erin@example.com", "Erin")
	f.seedUser("frank@example.com", "Frank")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.srv.ProviderConfig() + fmt.Sprintf(`
data "cloudops_iam_user" "by_email" {
  email = "Erin@Example.com" # case-insensitive
}

data "cloudops_iam_user" "by_id" {
  id = %q
}
`, uid),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_email", "id", uid),
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_email", "email", "erin@example.com"),
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_email", "name", "Erin"),
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_email", "org_role", "member"),
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_email", "status", "active"),
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_email", "roles.#", "0"),
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_id", "email", "erin@example.com"),
					resource.TestCheckResourceAttr("data.cloudops_iam_user.by_id", "external_id", "ext-erin@example.com"),
				),
			},
		},
	})
}

func TestAccIAMUsersDataSource(t *testing.T) {
	f := newIAMFake()
	defer f.close()

	f.seedUser("zoe@example.com", "Zoe")
	f.seedUser("adam@example.com", "Adam")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.srv.ProviderConfig() + `
data "cloudops_iam_users" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_iam_users.all", "users.#", "2"),
					// Sorted by email: adam before zoe.
					resource.TestCheckResourceAttr("data.cloudops_iam_users.all", "users.0.email", "adam@example.com"),
					resource.TestCheckResourceAttr("data.cloudops_iam_users.all", "users.1.email", "zoe@example.com"),
					resource.TestCheckResourceAttrSet("data.cloudops_iam_users.all", "users.0.id"),
				),
			},
		},
	})
}

func TestAccIAMPermissionsDataSource(t *testing.T) {
	f := newIAMFake()
	defer f.close()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: f.srv.ProviderConfig() + `
data "cloudops_iam_permissions" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_iam_permissions.all", "resources.#", "7"),
					resource.TestCheckResourceAttr("data.cloudops_iam_permissions.all", "resources.0", "compute"),
					resource.TestCheckResourceAttr("data.cloudops_iam_permissions.all", "actions.#", "3"),
					resource.TestCheckResourceAttr("data.cloudops_iam_permissions.all", "wildcards.#", "3"),
					resource.TestCheckResourceAttr("data.cloudops_iam_permissions.all", "format", "resource:action"),
				),
			},
		},
	})
}
