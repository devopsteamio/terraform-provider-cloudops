package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// iamFake wraps the shared fake server with the IAM module's custom routes
// (set-semantics PUTs, user-role junction endpoints, permissions catalog) —
// none of which fit the generic CRUD collections.
type iamFake struct {
	srv *fake.Server

	mu      sync.Mutex
	userIDs []string // ids of seeded users, for membership scans
}

func newIAMFake() *iamFake {
	f := &iamFake{srv: fake.New()}

	f.srv.Register(fake.Collection{
		Path:         "/api/iam/roles",
		ListEnvelope: "roles",
		OnCreate: func(item fake.Item) {
			item["is_system"] = false
			item["user_count"] = 0
			item["group_count"] = 0
			if _, ok := item["description"]; !ok {
				item["description"] = ""
			}
			if _, ok := item["permissions"]; !ok {
				item["permissions"] = []string{}
			}
		},
	})
	f.srv.Register(fake.Collection{
		Path:         "/api/iam/groups",
		ListEnvelope: "groups",
		OnCreate: func(item fake.Item) {
			item["is_system"] = false
			item["member_count"] = 0
			item["role_names"] = []string{}
			if _, ok := item["description"]; !ok {
				item["description"] = ""
			}
		},
	})
	f.srv.Register(fake.Collection{
		Path:         "/api/iam/users",
		ListEnvelope: "users",
	})

	// PUT /groups/{gid}/members — replace-semantics; missing group/user -> 400.
	f.srv.Handle("PUT /api/iam/groups/{gid}/members", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		gid := iamPathPart(r, 3)
		group := f.srv.Get("/api/iam/groups", gid)
		if group == nil {
			iamWriteErr(w, http.StatusBadRequest, "Group not found")
			return
		}
		var body struct {
			UserIDs []string `json:"user_ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			iamWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		members := map[string]bool{}
		for _, uid := range body.UserIDs {
			if f.srv.Get("/api/iam/users", uid) == nil {
				iamWriteErr(w, http.StatusBadRequest, fmt.Sprintf("User %s not found", uid))
				return
			}
			members[uid] = true
		}
		groupName, _ := group["name"].(string)
		for _, uid := range f.userIDs {
			u := f.srv.Get("/api/iam/users", uid)
			if u == nil {
				continue
			}
			groups := []string{}
			for _, g := range iamTestStrings(u["groups"]) {
				if g != groupName {
					groups = append(groups, g)
				}
			}
			if members[uid] {
				groups = append(groups, groupName)
			}
			u["groups"] = groups
			f.srv.Seed("/api/iam/users", u)
		}
		group["member_count"] = len(body.UserIDs)
		f.srv.Seed("/api/iam/groups", group)
		iamWriteJSON(w, http.StatusOK, group)
	})

	// PUT /groups/{gid}/roles — replace-semantics; response carries role NAMES.
	f.srv.Handle("PUT /api/iam/groups/{gid}/roles", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		gid := iamPathPart(r, 3)
		group := f.srv.Get("/api/iam/groups", gid)
		if group == nil {
			iamWriteErr(w, http.StatusBadRequest, "Group not found")
			return
		}
		var body struct {
			RoleIDs []string `json:"role_ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			iamWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		names := []string{}
		for _, rid := range body.RoleIDs {
			role := f.srv.Get("/api/iam/roles", rid)
			if role == nil {
				iamWriteErr(w, http.StatusBadRequest, fmt.Sprintf("Role %s not found", rid))
				return
			}
			names = append(names, role["name"].(string))
		}
		group["role_names"] = names
		f.srv.Seed("/api/iam/groups", group)
		iamWriteJSON(w, http.StatusOK, group)
	})

	// POST/DELETE /users/{uid}/roles/{rid} — the user-role junction.
	f.srv.Handle("POST /api/iam/users/{uid}/roles/{rid}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		u, roleName, ok := f.userAndRole(w, r)
		if !ok {
			return
		}
		roles := iamTestStrings(u["roles"])
		found := false
		for _, n := range roles {
			if n == roleName {
				found = true
				break
			}
		}
		if !found { // idempotent create
			roles = append(roles, roleName)
			u["roles"] = roles
			f.srv.Seed("/api/iam/users", u)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	f.srv.Handle("DELETE /api/iam/users/{uid}/roles/{rid}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		u, roleName, ok := f.userAndRole(w, r)
		if !ok {
			return
		}
		roles := []string{}
		found := false
		for _, n := range iamTestStrings(u["roles"]) {
			if n == roleName {
				found = true
				continue
			}
			roles = append(roles, n)
		}
		if !found {
			iamWriteErr(w, http.StatusNotFound, "Role assignment not found")
			return
		}
		u["roles"] = roles
		f.srv.Seed("/api/iam/users", u)
		w.WriteHeader(http.StatusNoContent)
	})

	// GET /permissions — static catalog.
	f.srv.Handle("GET /api/iam/permissions", func(w http.ResponseWriter, _ *http.Request) {
		iamWriteJSON(w, http.StatusOK, map[string]any{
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
// tests seed them directly) and records its id for membership scans.
func (f *iamFake) seedUser(email, name string) string {
	id := f.srv.Seed("/api/iam/users", fake.Item{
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
	f.mu.Lock()
	f.userIDs = append(f.userIDs, id)
	f.mu.Unlock()
	return id
}

// userAndRole resolves the {uid}/{rid} pair of a junction route, writing the
// API's 404s when either side is missing.
func (f *iamFake) userAndRole(w http.ResponseWriter, r *http.Request) (fake.Item, string, bool) {
	uid, rid := iamPathPart(r, 3), iamPathPart(r, 5)
	u := f.srv.Get("/api/iam/users", uid)
	if u == nil {
		iamWriteErr(w, http.StatusNotFound, "User not found")
		return nil, "", false
	}
	role := f.srv.Get("/api/iam/roles", rid)
	if role == nil {
		iamWriteErr(w, http.StatusNotFound, "Role not found")
		return nil, "", false
	}
	return u, role["name"].(string), true
}

// iamPathPart returns the i-th slash-separated segment of the request path
// (r.PathValue is unavailable because the fake dispatches via mux.Handler,
// which does not populate wildcard matches).
func iamPathPart(r *http.Request, i int) string {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if i >= len(parts) {
		return ""
	}
	return parts[i]
}

func iamTestStrings(v any) []string {
	switch t := v.(type) {
	case []string:
		return append([]string{}, t...)
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func iamWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func iamWriteErr(w http.ResponseWriter, code int, detail string) {
	iamWriteJSON(w, code, map[string]string{"detail": detail})
}

// ---------------------------------------------------------------------------
// cloudops_iam_role
// ---------------------------------------------------------------------------

func TestAccIAMRoleResource(t *testing.T) {
	f := newIAMFake()
	defer f.close()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: f.srv.ProviderConfig() + `
resource "cloudops_iam_role" "test" {
  name        = "auditor"
  description = "Read-only auditing"
  permissions = ["monitoring:read", "storage:*"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_iam_role.test", "id"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "name", "auditor"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "description", "Read-only auditing"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "permissions.#", "2"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "permissions.0", "monitoring:read"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "permissions.1", "storage:*"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "is_system", "false"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "user_count", "0"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip
				ResourceName:      "cloudops_iam_role.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update (rename + permission change)
				Config: f.srv.ProviderConfig() + `
resource "cloudops_iam_role" "test" {
  name        = "auditor-v2"
  permissions = ["*:read"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "name", "auditor-v2"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "description", ""),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "permissions.#", "1"),
					resource.TestCheckResourceAttr("cloudops_iam_role.test", "permissions.0", "*:read"),
				),
			},
		},
	})

	if n := f.srv.Len("/api/iam/roles"); n != 0 {
		t.Fatalf("expected destroy to remove all roles, %d left", n)
	}
}

// ---------------------------------------------------------------------------
// cloudops_iam_group (incl. role_ids child-of-parent flow)
// ---------------------------------------------------------------------------

func TestAccIAMGroupResource(t *testing.T) {
	f := newIAMFake()
	defer f.close()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create group bound to a role created in the same config
				Config: f.srv.ProviderConfig() + `
resource "cloudops_iam_role" "r1" {
  name        = "auditor"
  permissions = ["monitoring:read"]
}

resource "cloudops_iam_group" "team" {
  name        = "platform-team"
  description = "Platform crew"
  role_ids    = [cloudops_iam_role.r1.id]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_iam_group.team", "id"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "name", "platform-team"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "description", "Platform crew"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "role_ids.#", "1"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "role_names.#", "1"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "role_names.0", "auditor"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "is_system", "false"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "member_count", "0"),
					resource.TestCheckTypeSetElemAttrPair(
						"cloudops_iam_group.team", "role_ids.*",
						"cloudops_iam_role.r1", "id",
					),
				),
			},
			{ // Import round-trip (role_ids are re-resolved from role names)
				ResourceName:      "cloudops_iam_group.team",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update: rename + rebind roles
				Config: f.srv.ProviderConfig() + `
resource "cloudops_iam_role" "r1" {
  name        = "auditor"
  permissions = ["monitoring:read"]
}

resource "cloudops_iam_role" "r2" {
  name        = "operator"
  permissions = ["compute:write"]
}

resource "cloudops_iam_group" "team" {
  name     = "platform-team-renamed"
  role_ids = [cloudops_iam_role.r1.id, cloudops_iam_role.r2.id]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "name", "platform-team-renamed"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "description", ""),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "role_ids.#", "2"),
					resource.TestCheckResourceAttr("cloudops_iam_group.team", "role_names.#", "2"),
					resource.TestCheckTypeSetElemAttrPair(
						"cloudops_iam_group.team", "role_ids.*",
						"cloudops_iam_role.r2", "id",
					),
				),
			},
		},
	})

	if n := f.srv.Len("/api/iam/groups"); n != 0 {
		t.Fatalf("expected destroy to remove all groups, %d left", n)
	}
}

// ---------------------------------------------------------------------------
// cloudops_iam_group_membership
// ---------------------------------------------------------------------------

func TestAccIAMGroupMembershipResource(t *testing.T) {
	f := newIAMFake()
	defer f.close()

	u1 := f.seedUser("alice@example.com", "Alice")
	u2 := f.seedUser("bob@example.com", "Bob")
	u3 := f.seedUser("carol@example.com", "Carol")

	config := func(ids ...string) string {
		quoted := make([]string, len(ids))
		for i, id := range ids {
			quoted[i] = fmt.Sprintf("%q", id)
		}
		return f.srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_iam_group" "g" {
  name = "member-test"
}

resource "cloudops_iam_group_membership" "m" {
  group_id = cloudops_iam_group.g.id
  user_ids = [%s]
}
`, strings.Join(quoted, ", "))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create membership under a group from the same config
				Config: config(u1, u2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_iam_group_membership.m", "user_ids.#", "2"),
					resource.TestCheckTypeSetElemAttr("cloudops_iam_group_membership.m", "user_ids.*", u1),
					resource.TestCheckTypeSetElemAttr("cloudops_iam_group_membership.m", "user_ids.*", u2),
					resource.TestCheckResourceAttrPair(
						"cloudops_iam_group_membership.m", "id",
						"cloudops_iam_group.g", "id",
					),
					// The parent group's computed member_count reflects the PUT.
					func(s *terraform.State) error {
						gid := s.RootModule().Resources["cloudops_iam_group.g"].Primary.ID
						g := f.srv.Get("/api/iam/groups", gid)
						if g == nil {
							return fmt.Errorf("group %s missing from fake", gid)
						}
						if n, _ := g["member_count"].(int); n != 2 {
							return fmt.Errorf("expected member_count 2 in fake, got %v", g["member_count"])
						}
						return nil
					},
				),
			},
			{ // Import by group id; user_ids reconstructed from the users scan
				ResourceName:      "cloudops_iam_group_membership.m",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update: swap one member
				Config: config(u1, u3),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_iam_group_membership.m", "user_ids.#", "2"),
					resource.TestCheckTypeSetElemAttr("cloudops_iam_group_membership.m", "user_ids.*", u1),
					resource.TestCheckTypeSetElemAttr("cloudops_iam_group_membership.m", "user_ids.*", u3),
				),
			},
		},
	})

	// Destroy must have emptied membership before the group vanished.
	if n := f.srv.Len("/api/iam/groups"); n != 0 {
		t.Fatalf("expected destroy to remove the group, %d left", n)
	}
	for _, uid := range []string{u1, u2, u3} {
		u := f.srv.Get("/api/iam/users", uid)
		if got := iamTestStrings(u["groups"]); len(got) != 0 {
			t.Fatalf("expected user %s to have no groups after destroy, got %v", uid, got)
		}
	}
}

// ---------------------------------------------------------------------------
// cloudops_iam_user_role_assignment
// ---------------------------------------------------------------------------

func TestAccIAMUserRoleAssignmentResource(t *testing.T) {
	f := newIAMFake()
	defer f.close()

	uid := f.seedUser("dave@example.com", "Dave")

	config := func(roleRef string) string {
		return f.srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_iam_role" "r1" {
  name        = "operator"
  permissions = ["compute:write"]
}

resource "cloudops_iam_role" "r2" {
  name        = "auditor"
  permissions = ["monitoring:read"]
}

resource "cloudops_iam_user_role_assignment" "a" {
  user_id = %q
  role_id = %s.id
}
`, uid, roleRef)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("cloudops_iam_role.r1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_iam_user_role_assignment.a", "user_id", uid),
					resource.TestCheckResourceAttrPair(
						"cloudops_iam_user_role_assignment.a", "role_id",
						"cloudops_iam_role.r1", "id",
					),
					resource.TestCheckResourceAttrSet("cloudops_iam_user_role_assignment.a", "id"),
					func(_ *terraform.State) error {
						u := f.srv.Get("/api/iam/users", uid)
						roles := iamTestStrings(u["roles"])
						if len(roles) != 1 || roles[0] != "operator" {
							return fmt.Errorf("expected fake user roles [operator], got %v", roles)
						}
						return nil
					},
				),
			},
			{ // Import round-trip via composite "user_id:role_id"
				ResourceName: "cloudops_iam_user_role_assignment.a",
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["cloudops_iam_user_role_assignment.a"]
					if !ok {
						return "", fmt.Errorf("assignment not in state")
					}
					return rs.Primary.Attributes["user_id"] + ":" + rs.Primary.Attributes["role_id"], nil
				},
				ImportStateVerify: true,
			},
			{ // Changing role_id forces replacement (delete old, create new)
				Config: config("cloudops_iam_role.r2"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"cloudops_iam_user_role_assignment.a", "role_id",
						"cloudops_iam_role.r2", "id",
					),
					func(_ *terraform.State) error {
						u := f.srv.Get("/api/iam/users", uid)
						roles := iamTestStrings(u["roles"])
						if len(roles) != 1 || roles[0] != "auditor" {
							return fmt.Errorf("expected fake user roles [auditor], got %v", roles)
						}
						return nil
					},
				),
			},
		},
	})

	// Destroy removed the assignment (but never the user).
	u := f.srv.Get("/api/iam/users", uid)
	if u == nil {
		t.Fatal("seeded user vanished")
	}
	if roles := iamTestStrings(u["roles"]); len(roles) != 0 {
		t.Fatalf("expected no roles after destroy, got %v", roles)
	}
}

// ---------------------------------------------------------------------------
// data sources
// ---------------------------------------------------------------------------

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
