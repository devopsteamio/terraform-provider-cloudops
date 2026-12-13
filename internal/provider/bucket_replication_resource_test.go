package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// The replication API splits its routes across two prefixes
// (create/list under /buckets/{id}/replication, patch/delete under
// /replication/{id}), which the generic fake collection can't model —
// so this test installs custom handlers with its own store.
type objectstoreReplStore struct {
	mu    sync.Mutex
	items map[string]map[string]any
}

func (st *objectstoreReplStore) len() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.items)
}

func (st *objectstoreReplStore) secretOf(id string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if it, ok := st.items[id]; ok {
		s, _ := it["remote_secret_key"].(string)
		return s
	}
	return ""
}

// objectstoreReplPublic strips the write-only secret, like the real API.
func objectstoreReplPublic(it map[string]any) map[string]any {
	out := make(map[string]any, len(it))
	for k, v := range it {
		if k != "remote_secret_key" {
			out[k] = v
		}
	}
	return out
}

func objectstoreReplWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func objectstoreReplWriteErr(w http.ResponseWriter, code int, detail string) {
	objectstoreReplWriteJSON(w, code, map[string]string{"detail": detail})
}

func objectstoreInstallReplFake(s *fake.Server) *objectstoreReplStore {
	st := &objectstoreReplStore{items: map[string]map[string]any{}}

	// POST + GET list: /api/object-stores/buckets/{bucket_id}/replication
	s.Handle("/api/object-stores/buckets/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) != 5 || parts[4] != "replication" {
			objectstoreReplWriteErr(w, http.StatusNotFound, "Not found")
			return
		}
		bucketID := parts[3]
		st.mu.Lock()
		defer st.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			targets := []map[string]any{}
			for _, it := range st.items {
				if it["bucket_id"] == bucketID {
					targets = append(targets, objectstoreReplPublic(it))
				}
			}
			objectstoreReplWriteJSON(w, http.StatusOK, map[string]any{"targets": targets})
		case http.MethodPost:
			var in map[string]any
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				objectstoreReplWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
				return
			}
			id := uuid.NewString()
			in["id"] = id
			in["tenant_id"] = "test-tenant"
			in["bucket_id"] = bucketID
			in["created_at"] = "2026-01-01T00:00:00Z"
			in["updated_at"] = "2026-01-01T00:00:00Z"
			st.items[id] = in
			objectstoreReplWriteJSON(w, http.StatusCreated, objectstoreReplPublic(in))
		default:
			objectstoreReplWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	// PATCH + DELETE: /api/object-stores/replication/{target_id}
	s.Handle("/api/object-stores/replication/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) != 4 {
			objectstoreReplWriteErr(w, http.StatusNotFound, "Not found")
			return
		}
		targetID := parts[3]
		st.mu.Lock()
		defer st.mu.Unlock()
		it, ok := st.items[targetID]
		if !ok {
			objectstoreReplWriteErr(w, http.StatusNotFound, "Not found")
			return
		}
		switch r.Method {
		case http.MethodPatch:
			var in map[string]any
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				objectstoreReplWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
				return
			}
			for k, v := range in {
				if v != nil {
					it[k] = v
				}
			}
			it["updated_at"] = "2026-01-02T00:00:00Z"
			objectstoreReplWriteJSON(w, http.StatusOK, objectstoreReplPublic(it))
		case http.MethodDelete:
			delete(st.items, targetID)
			w.WriteHeader(http.StatusNoContent)
		default:
			objectstoreReplWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	return st
}

func TestAccBucketReplicationResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	objectstoreRegisterBucketsFake(srv)
	repl := objectstoreInstallReplFake(srv)

	// Child-of-parent flow: the replication target hangs off a managed bucket.
	config := func(schedule, enabled, secret string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_object_bucket" "src" {
  object_store_id = %q
  name            = "src-bucket"
}

resource "cloudops_bucket_replication" "test" {
  bucket_id         = cloudops_object_bucket.src.id
  name              = "offsite"
  remote_endpoint   = "https://s3.example.com"
  remote_bucket     = "mirror"
  remote_access_key = "AKIAREMOTE01"
  remote_secret_key = %q
  schedule          = %q
  enabled           = %s
}
`, objectstoreTestStoreID, secret, schedule, enabled)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create child-of-parent.
				Config: config("daily", "true", "s3cr3t-1"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_bucket_replication.test", "id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_bucket_replication.test", "bucket_id",
						"cloudops_object_bucket.src", "id"),
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "name", "offsite"),
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "remote_region", "us-east-1"),
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "schedule", "daily"),
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "remote_secret_key", "s3cr3t-1"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources["cloudops_bucket_replication.test"]
						if got := repl.secretOf(rs.Primary.ID); got != "s3cr3t-1" {
							return fmt.Errorf("fake stored secret %q, want s3cr3t-1", got)
						}
						return nil
					},
				),
			},
			{ // Import via "<bucket_id>:<target_id>"; the write-only secret
				// can't be read back.
				ResourceName:            "cloudops_bucket_replication.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateIdFunc:       objectstoreCompositeImportID("cloudops_bucket_replication.test", "bucket_id"),
				ImportStateVerifyIgnore: []string{"remote_secret_key"},
			},
			{ // In-place update: schedule, enabled, and secret rotation.
				Config: config("weekly", "false", "s3cr3t-rotated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "schedule", "weekly"),
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "enabled", "false"),
					resource.TestCheckResourceAttr("cloudops_bucket_replication.test", "remote_secret_key", "s3cr3t-rotated"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources["cloudops_bucket_replication.test"]
						if got := repl.secretOf(rs.Primary.ID); got != "s3cr3t-rotated" {
							return fmt.Errorf("fake stored secret %q, want s3cr3t-rotated (rotate did not reach the API)", got)
						}
						return nil
					},
				),
			},
		},
	})

	if n := repl.len(); n != 0 {
		t.Fatalf("expected destroy to remove all replication targets, %d left", n)
	}
	if n := srv.Len(objectstoreBucketsPath()); n != 0 {
		t.Fatalf("expected destroy to remove all buckets, %d left", n)
	}
}
