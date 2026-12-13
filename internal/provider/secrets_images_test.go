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

// ---------------------------------------------------------------------------
// Secrets test fake — the generic fake echoes the whole stored item on every
// response, but the real /api/secrets endpoints omit the decrypted value from
// list/create/update responses and return it ONLY on the single-secret GET.
// Faithfully reproducing that here proves the resource never depends on a
// value echo it won't get in production.
// ---------------------------------------------------------------------------

type secretsImagesSecretStore struct {
	mu    sync.Mutex
	items map[string]map[string]any
}

func (st *secretsImagesSecretStore) len() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.items)
}

func (st *secretsImagesSecretStore) get(id string) map[string]any {
	st.mu.Lock()
	defer st.mu.Unlock()
	it, ok := st.items[id]
	if !ok {
		return nil
	}
	cp := make(map[string]any, len(it))
	for k, v := range it {
		cp[k] = v
	}
	return cp
}

// secretsImagesSecretMeta strips the value, like every metadata response does.
func secretsImagesSecretMeta(it map[string]any) map[string]any {
	cp := make(map[string]any, len(it))
	for k, v := range it {
		if k == "value" {
			continue
		}
		cp[k] = v
	}
	return cp
}

func secretsImagesWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func secretsImagesWriteErr(w http.ResponseWriter, code int, detail string) {
	secretsImagesWriteJSON(w, code, map[string]string{"detail": detail})
}

func secretsImagesRegisterSecrets(srv *fake.Server) *secretsImagesSecretStore {
	st := &secretsImagesSecretStore{items: map[string]map[string]any{}}
	srv.Handle("/api/secrets/", func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()

		rest := strings.TrimPrefix(r.URL.Path, "/api/secrets/")
		if rest == "" { // collection
			switch r.Method {
			case http.MethodGet: // list — metadata only
				items := []map[string]any{}
				for _, it := range st.items {
					items = append(items, secretsImagesSecretMeta(it))
				}
				secretsImagesWriteJSON(w, http.StatusOK, map[string]any{"secrets": items})
			case http.MethodPost:
				var in map[string]any
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					secretsImagesWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
					return
				}
				key, _ := in["key"].(string)
				value, _ := in["value"].(string)
				if strings.TrimSpace(key) == "" {
					secretsImagesWriteErr(w, http.StatusBadRequest, "Secret key cannot be empty")
					return
				}
				if value == "" {
					secretsImagesWriteErr(w, http.StatusBadRequest, "Secret value cannot be empty")
					return
				}
				for _, it := range st.items {
					if it["key"] == key {
						secretsImagesWriteErr(w, http.StatusBadRequest,
							fmt.Sprintf("Secret with key '%s' already exists", key))
						return
					}
				}
				id := uuid.NewString()
				item := map[string]any{
					"id":          id,
					"key":         strings.TrimSpace(key),
					"value":       value,
					"description": in["description"], // may be nil -> null
					"created_at":  "2026-01-01T00:00:00Z",
					"updated_at":  "2026-01-01T00:00:00Z",
				}
				st.items[id] = item
				secretsImagesWriteJSON(w, http.StatusCreated, secretsImagesSecretMeta(item))
			default:
				secretsImagesWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
			}
			return
		}

		// Item routes.
		id := rest
		item, exists := st.items[id]
		if !exists {
			secretsImagesWriteErr(w, http.StatusNotFound, "Secret not found")
			return
		}
		switch r.Method {
		case http.MethodGet: // the ONLY response that includes the value
			secretsImagesWriteJSON(w, http.StatusOK, item)
		case http.MethodPut:
			var in map[string]any
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
				secretsImagesWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
				return
			}
			if v, ok := in["value"]; ok && v != nil {
				item["value"] = v
			}
			if d, ok := in["description"]; ok && d != nil {
				item["description"] = d
			}
			item["updated_at"] = "2026-01-02T00:00:00Z"
			secretsImagesWriteJSON(w, http.StatusOK, secretsImagesSecretMeta(item))
		case http.MethodDelete:
			delete(st.items, id)
			secretsImagesWriteJSON(w, http.StatusOK, map[string]any{"message": "Secret deleted"})
		default:
			secretsImagesWriteErr(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})
	return st
}

func secretsImagesRegisterImages(srv *fake.Server) {
	srv.Register(fake.Collection{
		Path:         "/api/images",
		ListEnvelope: "images",
	})
	// PUT /api/images/{id} — faithful exclude_unset merge.
	//
	// The real backend does `data.model_dump(exclude_unset=True)` then
	// `setattr(image, field, value)` (backend/app/modules/os_image/service.py:58-60,
	// schema ImageUpdate at backend/app/modules/os_image/schemas.py:20-29 with
	// `min_disk_gb: int | None = None`). A key PRESENT in the body is applied —
	// including an explicit `null`, which clears the column — while an ABSENT key
	// is untouched. OSImageUpdate sends min_disk_gb/min_ram_mb WITHOUT omitempty
	// (client/secrets-images.go:114-115), so the provider marshals a nil pointer as
	// JSON null to clear them. The shared CRUD merge skips nulls, which would leave
	// that clear path untested. This per-family override models the backend
	// correctly without touching the shared crud(); GET/DELETE still fall through
	// to the generic CRUD.
	srv.Handle("PUT /api/images/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/images/")
		item := srv.Get("/api/images", id)
		if item == nil {
			secretsImagesWriteErr(w, http.StatusNotFound, "Image not found")
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			secretsImagesWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		for k, v := range in {
			// Present key wins, INCLUDING an explicit null (clears the field).
			item[k] = v
		}
		item["updated_at"] = "2026-01-02T00:00:00Z"
		srv.Seed("/api/images", item)
		secretsImagesWriteJSON(w, http.StatusOK, item)
	})
}

// ---------------------------------------------------------------------------
// cloudops_secret
// ---------------------------------------------------------------------------

func TestAccSecretsImagesSecretResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	st := secretsImagesRegisterSecrets(srv)

	config := func(key, value, description string) string {
		descLine := ""
		if description != "" {
			descLine = fmt.Sprintf("  description = %q\n", description)
		}
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_secret" "test" {
  key   = %q
  value = %q
%s}
`, key, value, descLine)
	}

	var firstID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("db-password", "hunter2", "primary DB password"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_secret.test", "key", "db-password"),
					resource.TestCheckResourceAttr("cloudops_secret.test", "value", "hunter2"),
					resource.TestCheckResourceAttr("cloudops_secret.test", "description", "primary DB password"),
					resource.TestCheckResourceAttrSet("cloudops_secret.test", "id"),
					resource.TestCheckResourceAttrSet("cloudops_secret.test", "created_at"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_secret.test"]
						if !ok {
							return fmt.Errorf("cloudops_secret.test not in state")
						}
						firstID = rs.Primary.ID
						return nil
					},
				),
			},
			{ // Import round-trip — Read returns the decrypted value, so full verify.
				ResourceName:      "cloudops_secret.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update of value + description (no replacement).
				Config: config("db-password", "correct-horse", "rotated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_secret.test", "value", "correct-horse"),
					resource.TestCheckResourceAttr("cloudops_secret.test", "description", "rotated"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_secret.test"]
						if !ok {
							return fmt.Errorf("cloudops_secret.test not in state")
						}
						if firstID != "" && rs.Primary.ID != firstID {
							return fmt.Errorf("secret was replaced (id %s -> %s), expected in-place update",
								firstID, rs.Primary.ID)
						}
						// Server-side stored value must be the new one.
						it := st.get(rs.Primary.ID)
						if it == nil {
							return fmt.Errorf("secret %s missing from fake store", rs.Primary.ID)
						}
						if it["value"] != "correct-horse" {
							return fmt.Errorf("stored value = %v, want correct-horse", it["value"])
						}
						return nil
					},
				),
			},
			{ // Changing the key forces replacement (key is immutable server-side).
				Config: config("db-password-v2", "correct-horse", "rotated"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_secret.test", "key", "db-password-v2"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources["cloudops_secret.test"]
						if rs.Primary.ID == firstID {
							return fmt.Errorf("expected key change to replace the secret, id unchanged")
						}
						return nil
					},
				),
			},
		},
	})

	if n := st.len(); n != 0 {
		t.Fatalf("expected destroy to remove all secrets, %d left", n)
	}
}

// ---------------------------------------------------------------------------
// cloudops_os_image
// ---------------------------------------------------------------------------

func TestAccSecretsImagesOSImageResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	secretsImagesRegisterImages(srv)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create — defaults resolve for os_type/os_variant/format.
				Config: srv.ProviderConfig() + `
resource "cloudops_os_image" "test" {
  name         = "ubuntu-24.04-minimal"
  display_name = "Ubuntu 24.04 Minimal"
  version      = "24.04"
  min_disk_gb  = 10
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_os_image.test", "name", "ubuntu-24.04-minimal"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "display_name", "Ubuntu 24.04 Minimal"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "os_type", "linux"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "os_variant", "ubuntu"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "version", "24.04"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "format", "qcow2"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "min_disk_gb", "10"),
					resource.TestCheckNoResourceAttr("cloudops_os_image.test", "min_ram_mb"),
					resource.TestCheckResourceAttrSet("cloudops_os_image.test", "id"),
					resource.TestCheckResourceAttrSet("cloudops_os_image.test", "created_at"),
				),
			},
			{ // Import round-trip.
				ResourceName:      "cloudops_os_image.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // In-place update — every field is mutable server-side.
				Config: srv.ProviderConfig() + `
resource "cloudops_os_image" "test" {
  name         = "ubuntu-24.04-minimal"
  display_name = "Ubuntu 24.04 LTS"
  os_variant   = "ubuntu"
  version      = "24.04.1"
  format       = "raw"
  min_disk_gb  = 20
  min_ram_mb   = 2048
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_os_image.test", "display_name", "Ubuntu 24.04 LTS"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "version", "24.04.1"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "format", "raw"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "min_disk_gb", "20"),
					resource.TestCheckResourceAttr("cloudops_os_image.test", "min_ram_mb", "2048"),
				),
			},
			{ // Clear the nullable minima — dropping min_disk_gb/min_ram_mb from
				// config makes the provider send explicit JSON nulls, which the
				// backend's exclude_unset update writes as NULL. Proves the
				// field-clearing path end to end (see the PUT override in
				// secretsImagesRegisterImages).
				Config: srv.ProviderConfig() + `
resource "cloudops_os_image" "test" {
  name         = "ubuntu-24.04-minimal"
  display_name = "Ubuntu 24.04 LTS"
  os_variant   = "ubuntu"
  version      = "24.04.1"
  format       = "raw"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_os_image.test", "display_name", "Ubuntu 24.04 LTS"),
					resource.TestCheckNoResourceAttr("cloudops_os_image.test", "min_disk_gb"),
					resource.TestCheckNoResourceAttr("cloudops_os_image.test", "min_ram_mb"),
					// The fake actually cleared the columns (not merely echoed a
					// null the provider ignores): the stored row carries null.
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_os_image.test"]
						if !ok {
							return fmt.Errorf("cloudops_os_image.test not in state")
						}
						it := srv.Get("/api/images", rs.Primary.ID)
						if it == nil {
							return fmt.Errorf("image %s missing from fake store", rs.Primary.ID)
						}
						if it["min_disk_gb"] != nil {
							return fmt.Errorf("stored min_disk_gb = %v, want cleared (nil)", it["min_disk_gb"])
						}
						if it["min_ram_mb"] != nil {
							return fmt.Errorf("stored min_ram_mb = %v, want cleared (nil)", it["min_ram_mb"])
						}
						return nil
					},
				),
			},
		},
	})

	if n := srv.Len("/api/images"); n != 0 {
		t.Fatalf("expected destroy to remove all images, %d left", n)
	}
}

// ---------------------------------------------------------------------------
// data.cloudops_ssh_keys
// ---------------------------------------------------------------------------

func TestAccSecretsImagesSSHKeysDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	srv.Register(fake.Collection{
		Path:         "/api/ssh-keys",
		ListEnvelope: "keys",
	})
	srv.Seed("/api/ssh-keys", fake.Item{
		"key_name":        "seeded-key",
		"public_key":      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPLACEHOLDERKEYDATAAAAAAAAAAAAAAAAAAAAAAAAA3 tf-test",
		"fingerprint":     "SHA256:seededfp",
		"has_private_key": true,
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_ssh_keys" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_ssh_keys.all", "keys.#", "1"),
					resource.TestCheckResourceAttr("data.cloudops_ssh_keys.all", "keys.0.key_name", "seeded-key"),
					resource.TestCheckResourceAttr("data.cloudops_ssh_keys.all", "keys.0.fingerprint", "SHA256:seededfp"),
					resource.TestCheckResourceAttr("data.cloudops_ssh_keys.all", "keys.0.has_private_key", "true"),
					resource.TestCheckResourceAttrSet("data.cloudops_ssh_keys.all", "keys.0.id"),
				),
			},
		},
	})
}

// ---------------------------------------------------------------------------
// data.cloudops_os_images
// ---------------------------------------------------------------------------

func TestAccSecretsImagesOSImagesDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	secretsImagesRegisterImages(srv)
	srv.Seed("/api/images", fake.Item{
		"name":         "debian-12",
		"display_name": "Debian 12",
		"os_type":      "linux",
		"os_variant":   "debian",
		"version":      "12",
		"format":       "qcow2",
		"min_disk_gb":  8,
		"created_at":   "2026-01-01T00:00:00Z",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_os_images" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_os_images.all", "images.#", "1"),
					resource.TestCheckResourceAttr("data.cloudops_os_images.all", "images.0.name", "debian-12"),
					resource.TestCheckResourceAttr("data.cloudops_os_images.all", "images.0.os_variant", "debian"),
					resource.TestCheckResourceAttr("data.cloudops_os_images.all", "images.0.min_disk_gb", "8"),
					resource.TestCheckNoResourceAttr("data.cloudops_os_images.all", "images.0.min_ram_mb"),
					resource.TestCheckResourceAttrSet("data.cloudops_os_images.all", "images.0.id"),
				),
			},
		},
	})
}
