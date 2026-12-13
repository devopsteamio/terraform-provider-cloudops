package provider

// Shared fake-API wiring for the block-storage family tests
// (cloudops_storage_pool, cloudops_block_volume, cloudops_volume_attachment,
// cloudops_volume_snapshot). Everything here is blockstore-prefixed to avoid
// clashing with other families' test helpers in this package.

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const (
	blockstorePoolsPath   = "/api/block-storage/pools"
	blockstoreVolumesPath = "/api/block-storage/volumes"

	blockstoreTestServerID = "aaaaaaaa-1111-2222-3333-444444444444"
	blockstoreTestTargetID = "bbbbbbbb-5555-6666-7777-888888888888"
)

// blockstoreSnapStore is the in-memory snapshot store backing the custom
// nested-collection routes (the generic fake CRUD only handles flat
// /collection/{id} shapes).
type blockstoreSnapStore struct {
	mu    sync.Mutex
	items map[string]fake.Item // snapshot id -> item
}

func (st *blockstoreSnapStore) len() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.items)
}

// blockstoreRegisterFake wires the pools/volumes collections plus the
// attach/detach/resize/snapshot action routes into a fake server, mimicking
// the backend's async semantics: rows are created in a transitional status
// and flip to their terminal status on the next read (standing in for the
// server-side reconcile loop).
func blockstoreRegisterFake(srv *fake.Server) *blockstoreSnapStore {
	srv.Register(fake.Collection{
		Path:         blockstorePoolsPath,
		ListEnvelope: "pools",
		OnCreate: func(item fake.Item) {
			item["status"] = "provisioning"
			item["pool_type"] = "zfs"
			if _, ok := item["tier"]; !ok {
				item["tier"] = "B_M"
			}
			if _, ok := item["capacity_alert_pct"]; !ok {
				item["capacity_alert_pct"] = 90
			}
			item["capacity_alert_fired"] = false
			// The real API never echoes allow_destructive.
			delete(item, "allow_destructive")
		},
		OnRead: func(item fake.Item) {
			// Stand-in for the reconcile loop: provisioning -> active.
			if item["status"] == "provisioning" {
				item["status"] = "active"
				item["raw_capacity_bytes"] = int64(2 * 1024 * 1024 * 1024 * 1024)
				item["usable_capacity_bytes"] = int64(1800 * 1024 * 1024 * 1024)
				item["used_bytes"] = int64(0)
			}
		},
	})

	srv.Register(fake.Collection{
		Path:         blockstoreVolumesPath,
		ListEnvelope: "volumes",
		OnCreate: func(item fake.Item) {
			sizeGB, _ := item["size_gb"].(float64)
			delete(item, "size_gb")
			item["size_bytes"] = int64(sizeGB) * 1024 * 1024 * 1024
			item["status"] = "creating"
			item["backing_type"] = "zfs_zvol"
			item["host_server_id"] = blockstoreTestServerID
			item["transport"] = "local"
			if _, ok := item["encryption_enabled"]; !ok {
				item["encryption_enabled"] = false
			}
			if name, ok := item["name"].(string); ok {
				item["backing_ref"] = "tank/vms/" + name
			}
		},
		OnUpdate: func(item fake.Item) {
			// The backend stores 0 QoS limits as null (unlimited).
			for _, k := range []string{"iops_limit", "throughput_limit"} {
				if v, ok := item[k].(float64); ok && v == 0 {
					item[k] = nil
				}
			}
		},
		OnRead: func(item fake.Item) {
			if item["status"] == "creating" {
				item["status"] = "available"
			}
		},
	})

	// --- volume actions -----------------------------------------------------

	srv.Handle("POST /api/block-storage/volumes/{vid}/attach", func(w http.ResponseWriter, r *http.Request) {
		vid := blockstorePathSeg(r, 4)
		vol := srv.Get(blockstoreVolumesPath, vid)
		if vol == nil {
			blockstoreWriteJSON(w, http.StatusNotFound, map[string]string{"detail": "Volume not found"})
			return
		}
		var body struct {
			TargetVMID string `json:"target_vm_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if vol["status"] != "available" {
			blockstoreWriteJSON(w, http.StatusBadRequest, map[string]string{
				"detail": "Volume is not available"})
			return
		}
		vol["status"] = "attached"
		vol["attached_to_server_id"] = body.TargetVMID
		vol["attachment_device"] = "vdb"
		vol["transport"] = "iscsi"
		vol["export_iqn"] = "iqn.2026-01.com.cloudops.tenant:test-tenant:vol"
		vol["export_portal"] = "192.0.2.10:3260"
		srv.Seed(blockstoreVolumesPath, vol)
		blockstoreWriteJSON(w, http.StatusOK, vol)
	})

	srv.Handle("POST /api/block-storage/volumes/{vid}/detach", func(w http.ResponseWriter, r *http.Request) {
		vid := blockstorePathSeg(r, 4)
		vol := srv.Get(blockstoreVolumesPath, vid)
		if vol == nil {
			blockstoreWriteJSON(w, http.StatusNotFound, map[string]string{"detail": "Volume not found"})
			return
		}
		if vol["status"] != "attached" {
			blockstoreWriteJSON(w, http.StatusBadRequest, map[string]string{
				"detail": "Volume is not attached"})
			return
		}
		vol["status"] = "available"
		vol["attached_to_server_id"] = nil
		vol["attachment_device"] = nil
		vol["transport"] = "local"
		vol["export_iqn"] = nil
		vol["export_portal"] = nil
		srv.Seed(blockstoreVolumesPath, vol)
		blockstoreWriteJSON(w, http.StatusOK, vol)
	})

	srv.Handle("POST /api/block-storage/volumes/{vid}/resize", func(w http.ResponseWriter, r *http.Request) {
		vid := blockstorePathSeg(r, 4)
		vol := srv.Get(blockstoreVolumesPath, vid)
		if vol == nil {
			blockstoreWriteJSON(w, http.StatusNotFound, map[string]string{"detail": "Volume not found"})
			return
		}
		var body struct {
			SizeGB int64 `json:"size_gb"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		newSize := body.SizeGB * 1024 * 1024 * 1024
		if cur, ok := vol["size_bytes"].(int64); ok && newSize <= cur {
			blockstoreWriteJSON(w, http.StatusBadRequest, map[string]string{
				"detail": "Shrinking is not supported"})
			return
		}
		vol["size_bytes"] = newSize
		srv.Seed(blockstoreVolumesPath, vol)
		blockstoreWriteJSON(w, http.StatusOK, vol)
	})

	// --- snapshots (nested collection, no single GET — like the real API) ---

	snaps := &blockstoreSnapStore{items: map[string]fake.Item{}}

	srv.Handle("POST /api/block-storage/volumes/{vid}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		vid := blockstorePathSeg(r, 4)
		if srv.Get(blockstoreVolumesPath, vid) == nil {
			blockstoreWriteJSON(w, http.StatusNotFound, map[string]string{"detail": "Volume not found"})
			return
		}
		var in fake.Item
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			blockstoreWriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"detail": "invalid body"})
			return
		}
		in["id"] = uuid.NewString()
		in["volume_id"] = vid
		in["status"] = "creating"
		in["is_image"] = false
		in["created_at"] = "2026-01-01T00:00:00Z"
		in["updated_at"] = "2026-01-01T00:00:00Z"
		snaps.mu.Lock()
		snaps.items[in["id"].(string)] = in
		snaps.mu.Unlock()
		blockstoreWriteJSON(w, http.StatusCreated, in)
	})

	srv.Handle("GET /api/block-storage/volumes/{vid}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		vid := blockstorePathSeg(r, 4)
		if srv.Get(blockstoreVolumesPath, vid) == nil {
			blockstoreWriteJSON(w, http.StatusNotFound, map[string]string{"detail": "Volume not found"})
			return
		}
		snaps.mu.Lock()
		out := []fake.Item{}
		for _, it := range snaps.items {
			if it["volume_id"] != vid {
				continue
			}
			// Stand-in for the reconcile loop: creating -> local.
			if it["status"] == "creating" {
				it["status"] = "local"
				it["size_bytes"] = int64(1024 * 1024)
				it["used_bytes"] = int64(512 * 1024)
				vol := srv.Get(blockstoreVolumesPath, vid)
				if ref, ok := vol["backing_ref"].(string); ok {
					it["backing_ref"] = ref + "@" + it["name"].(string)
				}
			}
			out = append(out, it)
		}
		snaps.mu.Unlock()
		blockstoreWriteJSON(w, http.StatusOK, map[string]any{"snapshots": out})
	})

	srv.Handle("DELETE /api/block-storage/snapshots/{sid}", func(w http.ResponseWriter, r *http.Request) {
		sid := blockstorePathSeg(r, 4)
		snaps.mu.Lock()
		_, ok := snaps.items[sid]
		delete(snaps.items, sid)
		snaps.mu.Unlock()
		if !ok {
			blockstoreWriteJSON(w, http.StatusNotFound, map[string]string{"detail": "Snapshot not found"})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	return snaps
}

// blockstorePathSeg returns the n-th slash-separated segment of the request
// path ("/api/block-storage/volumes/<id>/attach" -> seg 4 is <id>).
func blockstorePathSeg(r *http.Request, n int) string {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// parts[0]="api", [1]="block-storage", [2]=collection, [3]=id, ...
	if n-1 < len(parts) {
		return parts[n-1]
	}
	return ""
}

func blockstoreWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
