package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// monitoringMuteStore emulates the notification-mutes endpoints, which are not
// a standard CRUD collection: POST/DELETE are idempotent, there is no read-one
// endpoint, and the list returns bare strings ({"muted_types": [...]}).
type monitoringMuteStore struct {
	mu    sync.Mutex
	types map[string]bool
}

func (m *monitoringMuteStore) list() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.types))
	for t := range m.types {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func (m *monitoringMuteStore) has(t string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.types[t]
}

func (m *monitoringMuteStore) len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.types)
}

func monitoringRegisterMutes(s *fake.Server) *monitoringMuteStore {
	store := &monitoringMuteStore{types: map[string]bool{}}
	writeJSON := func(w http.ResponseWriter, code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	s.Handle("/api/notifications/mutes", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{"muted_types": store.list()})
		case http.MethodPost:
			var in struct {
				AlertType string `json:"alert_type"`
			}
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.AlertType == "" {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"detail": "invalid body"})
				return
			}
			store.mu.Lock()
			store.types[in.AlertType] = true // idempotent, like the backend
			store.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]string{"message": "Muted " + in.AlertType})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"detail": "method not allowed"})
		}
	})
	s.Handle("/api/notifications/mutes/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"detail": "method not allowed"})
			return
		}
		alertType := strings.TrimPrefix(r.URL.Path, "/api/notifications/mutes/")
		store.mu.Lock()
		delete(store.types, alertType) // idempotent: no 404 for unknown types
		store.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]string{"message": "Unmuted " + alertType})
	})
	return store
}

func TestAccMonitoringNotificationMuteResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	store := monitoringRegisterMutes(srv)

	config := func(alertType string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_notification_mute" "test" {
  alert_type = %q
}
`, alertType)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("server_down"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_notification_mute.test", "alert_type", "server_down"),
					resource.TestCheckResourceAttr("cloudops_notification_mute.test", "id", "server_down"),
					func(s *terraform.State) error {
						if !store.has("server_down") {
							return fmt.Errorf("server_down not muted in fake store")
						}
						return nil
					},
				),
			},
			{ // Import round-trip (import id is the alert type itself)
				ResourceName:      "cloudops_notification_mute.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // Changing alert_type replaces the mute (unmute old, mute new)
				Config: config("config_drift"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_notification_mute.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_notification_mute.test", "alert_type", "config_drift"),
					resource.TestCheckResourceAttr("cloudops_notification_mute.test", "id", "config_drift"),
					func(s *terraform.State) error {
						if store.has("server_down") {
							return fmt.Errorf("old mute server_down was not removed on replace")
						}
						if !store.has("config_drift") {
							return fmt.Errorf("new mute config_drift missing from fake store")
						}
						return nil
					},
				),
			},
		},
	})

	if n := store.len(); n != 0 {
		t.Fatalf("expected destroy to unmute everything, %d mutes left", n)
	}
}
