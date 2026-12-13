package provider

// Shared fake-API wiring for the compute family tests (servers, VMs, groups,
// membership, BMC). The generic fake collections cover plain CRUD; custom
// Handle routes cover the PXE BMC endpoints, VM provisioning, and group
// membership — all without touching the shared fake package.

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// computeBMCStore holds the write-only BMC credentials the fake accepts,
// keyed by server id — mirroring the backend's sealed-at-rest storage.
type computeBMCStore struct {
	mu   sync.Mutex
	byID map[string]map[string]any // server id -> {bmc_address, bmc_username, bmc_protocol, has_password}
}

func computeWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func computeWriteErr(w http.ResponseWriter, code int, detail string) {
	computeWriteJSON(w, code, map[string]string{"detail": detail})
}

// registerComputeFake wires all compute-family collections and action routes
// into the fake server. Returns the BMC store for direct assertions.
func registerComputeFake(s *fake.Server) *computeBMCStore {
	bmc, _ := registerComputeFakeWithAsync(s)
	return bmc
}

// registerComputeFakeWithAsync is registerComputeFake plus a handle on the
// async-lifecycle store, so a test can force a VM/wipe destroy down the
// terminal "error" path or make provisioning end in "failed".
func registerComputeFakeWithAsync(s *fake.Server) (*computeBMCStore, *computeAsyncStore) {
	async := newComputeAsyncStore()
	s.Register(fake.Collection{
		Path:         "/api/servers",
		ListEnvelope: "servers",
		OnCreate: func(item fake.Item) {
			item["management_level"] = "managed"
			if _, ok := item["probe_enabled"]; !ok {
				item["probe_enabled"] = true
			}
			item["nebula_enrolled"] = false
			item["monitoring_enabled"] = false
			item["provisioned_via_pxe"] = false
			if item["server_type"] == "virtual" {
				// Mirrors the backend when the provision template is
				// configured: the create response is already 'provisioning'.
				item["status"] = "provisioning"
				if _, ok := item["boot_order"]; !ok {
					item["boot_order"] = "hd,network"
				}
			} else {
				item["server_type"] = "baremetal"
				item["validation_status"] = "pending"
			}
		},
		OnRead: func(item fake.Item) {
			// Async provisioning completes on the first poll.
			if item["status"] == "provisioning" {
				item["status"] = "running"
			}
		},
	})

	s.Register(fake.Collection{
		Path:         "/api/groups",
		ListEnvelope: "groups",
		OnCreate: func(item fake.Item) {
			item["name"] = item["group_name"]
			if _, ok := item["description"]; !ok {
				item["description"] = ""
			}
			if _, ok := item["configuration"]; !ok {
				item["configuration"] = map[string]any{}
			}
			item["server_count"] = 0
			item["servers"] = []any{}
		},
		OnUpdate: func(item fake.Item) {
			if gn, ok := item["group_name"]; ok {
				item["name"] = gn
			}
			if members, ok := item["servers"].([]any); ok {
				item["server_count"] = len(members)
			}
		},
	})

	bmc := &computeBMCStore{byID: map[string]map[string]any{}}

	bmcStatus := func(id string) map[string]any {
		bmc.mu.Lock()
		defer bmc.mu.Unlock()
		st, ok := bmc.byID[id]
		if !ok {
			return map[string]any{
				"server_id": id, "configured": false,
				"bmc_address": nil, "bmc_username": nil, "bmc_protocol": nil,
			}
		}
		return map[string]any{
			"server_id":    id,
			"configured":   st["has_password"] == true && st["bmc_address"] != nil,
			"bmc_address":  st["bmc_address"],
			"bmc_username": st["bmc_username"],
			"bmc_protocol": st["bmc_protocol"],
		}
	}

	s.Handle("GET /api/pxe/bmc/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/pxe/bmc/")
		if s.Get("/api/servers", id) == nil {
			computeWriteErr(w, http.StatusNotFound, "Server not found")
			return
		}
		computeWriteJSON(w, http.StatusOK, bmcStatus(id))
	})
	s.Handle("PUT /api/pxe/bmc/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/pxe/bmc/")
		srv := s.Get("/api/servers", id)
		if srv == nil {
			computeWriteErr(w, http.StatusBadRequest, "Server not found")
			return
		}
		if srv["server_type"] != "baremetal" {
			computeWriteErr(w, http.StatusBadRequest, "BMC power control applies only to bare-metal servers")
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			computeWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		proto, _ := in["bmc_protocol"].(string)
		if proto != "ipmi" && proto != "redfish" {
			computeWriteErr(w, http.StatusBadRequest, "bmc_protocol must be one of ['ipmi', 'redfish']")
			return
		}
		bmc.mu.Lock()
		st := bmc.byID[id]
		hadPassword := st != nil && st["has_password"] == true
		if pw, _ := in["bmc_password"].(string); pw == "" && !hadPassword {
			bmc.mu.Unlock()
			computeWriteErr(w, http.StatusBadRequest, "bmc_password is required when none is stored yet")
			return
		}
		next := map[string]any{
			"bmc_address":  in["bmc_address"],
			"bmc_username": in["bmc_username"],
			"bmc_protocol": proto,
			"has_password": true,
		}
		bmc.byID[id] = next
		bmc.mu.Unlock()
		computeWriteJSON(w, http.StatusOK, bmcStatus(id))
	})
	s.Handle("DELETE /api/pxe/bmc/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/pxe/bmc/")
		if s.Get("/api/servers", id) == nil {
			computeWriteErr(w, http.StatusNotFound, "Server not found")
			return
		}
		bmc.mu.Lock()
		delete(bmc.byID, id)
		bmc.mu.Unlock()
		computeWriteJSON(w, http.StatusOK, bmcStatus(id))
	})

	// PUT /api/servers/{id} — faithful exclude_unset merge.
	//
	// The real backend does `data.model_dump(exclude_unset=True)` then
	// `setattr(server, field, value)` (backend/app/modules/server/crud.py:499-501,
	// schema ServerUpdate at backend/app/modules/server/schemas.py:314-331 with
	// e.g. `notes: str | None = None`). So a key that is PRESENT in the JSON body
	// is applied — including an explicit `null`, which clears the column — while an
	// ABSENT key is left untouched. The shared fake's generic CRUD instead SKIPS
	// explicit nulls, so the provider's field-clearing path (notes/ipv4/ipv6 via
	// computeDiffString emitting a nil map value) would go completely untested.
	// This per-family override models the backend correctly without changing the
	// shared crud() (which every other family depends on). GET/DELETE on this
	// path are handled by registerComputeAsyncServerRoutes (async teardown), not
	// the generic CRUD — this handler owns PUT only.
	s.Handle("PUT /api/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/servers/")
		srv := s.Get("/api/servers", id)
		if srv == nil {
			computeWriteErr(w, http.StatusNotFound, "Not found")
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			computeWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		for k, v := range in {
			// Present key wins, INCLUDING an explicit null (clears the field).
			srv[k] = v
		}
		srv["updated_at"] = "2026-01-02T00:00:00Z"
		s.Seed("/api/servers", srv)
		computeWriteJSON(w, http.StatusOK, srv)
	})

	// VM provisioning re-trigger.
	s.Handle("POST /api/servers/{id}/provision", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		// api / servers / {id} / provision
		id := parts[2]
		srv := s.Get("/api/servers", id)
		if srv == nil {
			computeWriteErr(w, http.StatusNotFound, "Server not found")
			return
		}
		if srv["server_type"] != "virtual" {
			computeWriteErr(w, http.StatusBadRequest, "Provisioning is only for virtual machines")
			return
		}
		if srv["status"] == "provisioning" {
			computeWriteErr(w, http.StatusConflict, "Provisioning is already in progress")
			return
		}
		srv["status"] = "provisioning"
		s.Seed("/api/servers", srv)
		computeWriteJSON(w, http.StatusOK, srv)
	})

	// Group membership junction routes (backend maps all errors to 400 here).
	s.Handle("POST /api/groups/{gid}/servers", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		gid := parts[2]
		group := s.Get("/api/groups", gid)
		if group == nil {
			computeWriteErr(w, http.StatusBadRequest, "Group not found")
			return
		}
		var in struct {
			ServerID string `json:"server_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ServerID == "" {
			computeWriteErr(w, http.StatusUnprocessableEntity, "invalid body")
			return
		}
		srv := s.Get("/api/servers", in.ServerID)
		if srv == nil {
			computeWriteErr(w, http.StatusBadRequest, "Server not found")
			return
		}
		members, _ := group["servers"].([]any)
		for _, m := range members {
			if mm, ok := m.(map[string]any); ok && mm["id"] == in.ServerID {
				computeWriteErr(w, http.StatusBadRequest, "Server already in this group")
				return
			}
		}
		members = append(members, map[string]any{
			"id": in.ServerID, "name": srv["name"], "ipv4": srv["ipv4"], "fqdn": srv["fqdn"],
		})
		group["servers"] = members
		group["server_count"] = len(members)
		s.Seed("/api/groups", group)
		computeWriteJSON(w, http.StatusOK, map[string]any{
			"message": "Server added to group successfully",
			"server": map[string]any{
				"id": in.ServerID, "name": srv["name"],
				"groups": []any{map[string]any{"group_id": gid, "group_name": group["name"]}},
			},
		})
	})
	s.Handle("DELETE /api/groups/{gid}/servers/{sid}", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		gid, sid := parts[2], parts[4]
		group := s.Get("/api/groups", gid)
		if group == nil {
			computeWriteErr(w, http.StatusBadRequest, "Group not found")
			return
		}
		members, _ := group["servers"].([]any)
		kept := make([]any, 0, len(members))
		found := false
		for _, m := range members {
			if mm, ok := m.(map[string]any); ok && mm["id"] == sid {
				found = true
				continue
			}
			kept = append(kept, m)
		}
		if !found {
			computeWriteErr(w, http.StatusBadRequest, "Server not in this group")
			return
		}
		group["servers"] = kept
		group["server_count"] = len(kept)
		s.Seed("/api/groups", group)
		computeWriteJSON(w, http.StatusOK, map[string]any{
			"message": "Server removed from group successfully",
			"server":  map[string]any{"id": sid, "groups": []any{}},
		})
	})

	registerComputeAsyncServerRoutes(s, async)
	return bmc, async
}

// --- async server lifecycle (destroy + provisioning) ------------------------
//
// The real tenant API does NOT delete VM/wipe servers synchronously. DELETE
// flips the row to status "destroying" and enqueues a durable teardown task
// (backend/app/modules/server/api.py:198-231 returns 200 with a "started"
// message, not 204). The task either removes the row when it finishes — a
// later GET then 404s — or, on failure, sets status="error" +
// decommission_status="failed" (backend/app/modules/server/lifecycle.py:73,
// 79, 151-152). The provider's computeWaitServerGone polls GET until that
// 404, and surfaces a terminal "error"/"failed" as a destroy failure. The
// generic fake's synchronous 204-delete never exercised either path; these
// routes model the real asynchronous behaviour.

// computeAsyncState tracks one in-flight async destroy.
type computeAsyncState struct {
	remaining int    // number of GET polls that still report "destroying"
	outcome   string // terminal state once remaining hits 0: "gone" | "error"
}

// computeAsyncStore models asynchronous server teardown/provisioning so tests
// can steer the outcome. Zero forced flags = the happy path (destroy polls
// through "destroying" then 404s; provisioning settles to "running").
type computeAsyncStore struct {
	mu sync.Mutex
	// destroying tracks servers whose DELETE has been accepted, by id.
	destroying map[string]*computeAsyncState
	// polls is how many GETs report "destroying" before the terminal state.
	// >=1 guarantees the provider's wait loop actually observes "destroying".
	polls int
	// forceDestroyError makes the NEXT accepted async DELETE end in "error"
	// instead of "gone" (one-shot, so the test's final cleanup can still
	// succeed). Mirrors lifecycle.delete_server_background's failure branch.
	forceDestroyError bool
	// provisionFail makes provisioning settle to "failed" instead of
	// "running" — exercises the VM create waiter's terminal-failure branch.
	provisionFail bool
	// destroyingObserved counts how many GETs actually returned "destroying",
	// proving the provider polled the pending state rather than short-circuiting.
	destroyingObserved int
}

func newComputeAsyncStore() *computeAsyncStore {
	return &computeAsyncStore{destroying: map[string]*computeAsyncState{}, polls: 1}
}

// begin records that an async DELETE was accepted for id, consuming a pending
// forced-error request.
func (a *computeAsyncStore) begin(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	outcome := "gone"
	if a.forceDestroyError {
		outcome = "error"
		a.forceDestroyError = false
	}
	a.destroying[id] = &computeAsyncState{remaining: a.polls, outcome: outcome}
}

// advance returns the status a GET should report for a destroying server:
// ("destroying", true) while polls remain, then (outcome, true) — "gone" (the
// caller should 404) or "error". (", false) if id is not being destroyed.
func (a *computeAsyncStore) advance(id string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, ok := a.destroying[id]
	if !ok {
		return "", false
	}
	if st.remaining > 0 {
		st.remaining--
		a.destroyingObserved++
		return "destroying", true
	}
	return st.outcome, true
}

// forceNextDestroyError arms the next async destroy to end in "error"/"failed".
func (a *computeAsyncStore) forceNextDestroyError() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.forceDestroyError = true
}

// setProvisionFail makes provisioning settle to "failed".
func (a *computeAsyncStore) setProvisionFail() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.provisionFail = true
}

// observedDestroying reports how many GETs returned "destroying" across the run.
func (a *computeAsyncStore) observedDestroying() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.destroyingObserved
}

func (a *computeAsyncStore) provisioningTarget() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.provisionFail {
		return "failed"
	}
	return "running"
}

// registerComputeAsyncServerRoutes overrides the generic item-level GET/DELETE
// for /api/servers/{id} to model async teardown. PUT is owned by the
// clear-on-null override above; PATCH/LIST fall through to the generic CRUD
// (Go's method-aware ServeMux only routes methods with a registered handler).
func registerComputeAsyncServerRoutes(s *fake.Server, async *computeAsyncStore) {
	s.Handle("DELETE /api/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/servers/")
		srv := s.Get("/api/servers", id)
		if srv == nil {
			computeWriteErr(w, http.StatusNotFound, "Server not found")
			return
		}
		wipe := r.URL.Query().Get("wipe") == "true"
		// Real API: VMs and baremetal-with-wipe are asynchronous; baremetal
		// without wipe is deleted immediately.
		if srv["server_type"] != "virtual" && !wipe {
			s.Delete("/api/servers", id)
			computeWriteJSON(w, http.StatusOK, map[string]any{
				"message": "Server deleted successfully", "server_id": id,
			})
			return
		}
		srv["status"] = "destroying"
		s.Seed("/api/servers", srv) // persist the status flip (id is set -> overwrite)
		async.begin(id)
		msg := "Decommission + delete started"
		if srv["server_type"] == "virtual" {
			msg = "VM destruction started"
		}
		computeWriteJSON(w, http.StatusOK, map[string]any{"message": msg, "server_id": id})
	})

	s.Handle("GET /api/servers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/servers/")
		if status, ok := async.advance(id); ok {
			switch status {
			case "gone":
				s.Delete("/api/servers", id)
				computeWriteErr(w, http.StatusNotFound, "Server not found")
				return
			case "error":
				srv := s.Get("/api/servers", id)
				if srv == nil { // already reaped by a prior poll
					computeWriteErr(w, http.StatusNotFound, "Server not found")
					return
				}
				srv["status"] = "error"
				srv["decommission_status"] = "failed"
				s.Seed("/api/servers", srv)
				computeWriteJSON(w, http.StatusOK, srv)
				return
			default: // "destroying"
				srv := s.Get("/api/servers", id)
				if srv == nil {
					computeWriteErr(w, http.StatusNotFound, "Server not found")
					return
				}
				computeWriteJSON(w, http.StatusOK, srv)
				return
			}
		}
		// Not being destroyed: reproduce the generic item GET + the collection
		// OnRead (provisioning advances on first poll), steerable to "failed".
		srv := s.Get("/api/servers", id)
		if srv == nil {
			computeWriteErr(w, http.StatusNotFound, "Server not found")
			return
		}
		if srv["status"] == "provisioning" {
			srv["status"] = async.provisioningTarget()
			s.Seed("/api/servers", srv)
		}
		computeWriteJSON(w, http.StatusOK, srv)
	})
}
