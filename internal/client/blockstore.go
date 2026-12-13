package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Block storage (ZFS pools, zvol volumes, attachments, snapshots).
// Collection routes have NO trailing slash (the backend router registers
// "/pools", "/volumes" under the /api/block-storage prefix).
//
// Provisioning is asynchronous: rows are created in a transitional status
// (pool "provisioning", volume "creating", snapshot "creating") and a
// server-side reconcile loop flips them to a terminal status. There is no
// per-operation poll endpoint — callers poll the resource itself via the
// WaitFor* helpers below.

// StoragePoolDiskInput is one disk in a pool create request.
type StoragePoolDiskInput struct {
	DevicePath string `json:"device_path"`
	Role       string `json:"role,omitempty"`
}

// StoragePoolDisk is a disk row embedded in pool responses.
type StoragePoolDisk struct {
	ID         string `json:"id"`
	DevicePath string `json:"device_path"`
	SizeBytes  *int64 `json:"size_bytes"`
	Model      string `json:"model"`
	Status     string `json:"status"`
	Role       string `json:"role"`
}

// StoragePoolVolumeRef is a brief volume row embedded in pool responses.
type StoragePoolVolumeRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Status    string `json:"status"`
}

// StoragePool is the API's pool representation (GET/POST/PATCH
// /api/block-storage/pools). allow_destructive is create-only and never
// echoed back.
type StoragePool struct {
	ID                  string                 `json:"id"`
	TenantID            string                 `json:"tenant_id"`
	ServerID            string                 `json:"server_id"`
	Name                string                 `json:"name"`
	Tier                string                 `json:"tier"`
	PoolType            string                 `json:"pool_type"`
	Status              string                 `json:"status"`
	StatusMessage       *string                `json:"status_message"`
	RawCapacityBytes    *int64                 `json:"raw_capacity_bytes"`
	UsableCapacityBytes *int64                 `json:"usable_capacity_bytes"`
	UsedBytes           *int64                 `json:"used_bytes"`
	QuotaBytes          *int64                 `json:"quota_bytes"`
	CapacityAlertPct    int64                  `json:"capacity_alert_pct"`
	CapacityAlertFired  bool                   `json:"capacity_alert_fired"`
	ScrubSchedule       *string                `json:"scrub_schedule"`
	LastScrubAt         *string                `json:"last_scrub_at"`
	CreatedAt           string                 `json:"created_at"`
	UpdatedAt           string                 `json:"updated_at"`
	Disks               []StoragePoolDisk      `json:"disks"`
	Volumes             []StoragePoolVolumeRef `json:"volumes"`
}

// StoragePoolCreate is the POST body. tier defaults to B_M server-side;
// disk-count rules per tier: B_S>=1, B_M>=2 (even), B_L>=4, B_XL>=4 (even).
type StoragePoolCreate struct {
	Name             string                 `json:"name"`
	ServerID         string                 `json:"server_id"`
	Tier             string                 `json:"tier,omitempty"`
	Disks            []StoragePoolDiskInput `json:"disks"`
	QuotaBytes       *int64                 `json:"quota_bytes,omitempty"`
	AllowDestructive bool                   `json:"allow_destructive"`
}

// StoragePoolUpdate is the PATCH body. null (nil) fields are left unchanged
// server-side — quota_bytes cannot be cleared back to null. An empty-string
// ScrubSchedule clears the schedule.
type StoragePoolUpdate struct {
	QuotaBytes       *int64  `json:"quota_bytes,omitempty"`
	ScrubSchedule    *string `json:"scrub_schedule,omitempty"`
	CapacityAlertPct *int64  `json:"capacity_alert_pct,omitempty"`
}

// CreateStoragePool starts pool provisioning. The 201 response has status
// "provisioning" — poll with WaitForStoragePoolActive. NOTE: an AWX launch
// failure still returns 201 with status "failed" + status_message.
func (c *Client) CreateStoragePool(ctx context.Context, in StoragePoolCreate) (*StoragePool, error) {
	var out StoragePool
	if err := c.Do(ctx, http.MethodPost, "/api/block-storage/pools", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetStoragePool(ctx context.Context, id string) (*StoragePool, error) {
	var out StoragePool
	if err := c.Do(ctx, http.MethodGet, "/api/block-storage/pools/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateStoragePool PATCHes quota_bytes / scrub_schedule / capacity_alert_pct
// (the only mutable pool fields; synchronous, DB-only).
func (c *Client) UpdateStoragePool(ctx context.Context, id string, in StoragePoolUpdate) (*StoragePool, error) {
	var out StoragePool
	if err := c.Do(ctx, http.MethodPatch, "/api/block-storage/pools/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteStoragePool destroys a pool. The row vanishes synchronously (204)
// while the host-side zpool destroy + wipefs playbook runs best-effort in the
// background. Refuses (400) while transitional or when the pool still holds
// volumes and force is false; force=true also deletes the volume rows.
func (c *Client) DeleteStoragePool(ctx context.Context, id string, force bool) error {
	var q url.Values
	if force {
		q = url.Values{"force": []string{"true"}}
	}
	return c.Do(ctx, http.MethodDelete, "/api/block-storage/pools/"+id, q, nil, nil)
}

// ListStoragePools returns every pool (unpaginated).
func (c *Client) ListStoragePools(ctx context.Context) ([]StoragePool, error) {
	var out struct {
		Pools []StoragePool `json:"pools"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/block-storage/pools", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Pools, nil
}

// WaitForStoragePoolActive polls the pool until it leaves "provisioning". It
// returns the final pool on "active" and an error if provisioning failed
// (surfacing status_message) or the timeout elapsed.
func (c *Client) WaitForStoragePoolActive(ctx context.Context, id string, timeout time.Duration) (*StoragePool, error) {
	var last *StoragePool
	err := WaitFor(ctx, timeout, 5*time.Second, "storage pool "+id,
		func(ctx context.Context) (WaitState, error) {
			pool, err := c.GetStoragePool(ctx, id)
			if err != nil {
				return WaitState{}, err
			}
			last = pool
			switch pool.Status {
			case "active":
				return WaitState{Done: true, Status: pool.Status}, nil
			case "failed":
				msg := "no status_message"
				if pool.StatusMessage != nil {
					msg = *pool.StatusMessage
				}
				return WaitState{}, fmt.Errorf("storage pool %s provisioning failed: %s", id, msg)
			default:
				return WaitState{Status: pool.Status}, nil
			}
		})
	if err != nil {
		return nil, err
	}
	return last, nil
}

// ---------------------------------------------------------------------------
// Volumes
// ---------------------------------------------------------------------------

// BlockVolume is the API's volume representation. The response exposes
// size_bytes (not size_gb). Attachment state (attached_to_server_id,
// attachment_device, transport, export_*) lives on the volume row.
type BlockVolume struct {
	ID                 string            `json:"id"`
	TenantID           string            `json:"tenant_id"`
	PoolID             string            `json:"pool_id"`
	HostServerID       string            `json:"host_server_id"`
	Name               string            `json:"name"`
	Description        *string           `json:"description"`
	SizeBytes          int64             `json:"size_bytes"`
	BackingType        string            `json:"backing_type"`
	BackingRef         *string           `json:"backing_ref"`
	EncryptionEnabled  bool              `json:"encryption_enabled"`
	Status             string            `json:"status"`
	StatusMessage      *string           `json:"status_message"`
	AttachedToServerID *string           `json:"attached_to_server_id"`
	AttachmentDevice   *string           `json:"attachment_device"`
	Transport          string            `json:"transport"`
	ExportIQN          *string           `json:"export_iqn"`
	ExportPortal       *string           `json:"export_portal"`
	IopsLimit          *int64            `json:"iops_limit"`
	ThroughputLimit    *int64            `json:"throughput_limit"`
	Tags               map[string]string `json:"tags"`
	CreatedAt          string            `json:"created_at"`
	UpdatedAt          string            `json:"updated_at"`
	Snapshots          []VolumeSnapshot  `json:"snapshots"`
}

// BlockVolumeCreate is the POST body (size 1..65536 GB; pool must be active).
type BlockVolumeCreate struct {
	Name              string            `json:"name"`
	Description       *string           `json:"description,omitempty"`
	PoolID            string            `json:"pool_id"`
	SizeGB            int64             `json:"size_gb"`
	EncryptionEnabled bool              `json:"encryption_enabled"`
	Tags              map[string]string `json:"tags,omitempty"`
}

// BlockVolumeUpdate is the PATCH body. Only description/tags/iops_limit/
// throughput_limit are honored (the schema also declares size_gb but the
// route ignores it — resizes go through ResizeBlockVolume). A 0 limit is
// stored as null (unlimited). QUIRK: the backend maps every validation error
// on this route to HTTP 404.
type BlockVolumeUpdate struct {
	Description     *string            `json:"description,omitempty"`
	Tags            *map[string]string `json:"tags,omitempty"`
	IopsLimit       *int64             `json:"iops_limit,omitempty"`
	ThroughputLimit *int64             `json:"throughput_limit,omitempty"`
}

// CreateBlockVolume starts zvol creation. The 201 response has status
// "creating" — poll with WaitForBlockVolumeAvailable. An AWX launch failure
// still returns 201 with status "error".
func (c *Client) CreateBlockVolume(ctx context.Context, in BlockVolumeCreate) (*BlockVolume, error) {
	var out BlockVolume
	if err := c.Do(ctx, http.MethodPost, "/api/block-storage/volumes", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetBlockVolume(ctx context.Context, id string) (*BlockVolume, error) {
	var out BlockVolume
	if err := c.Do(ctx, http.MethodGet, "/api/block-storage/volumes/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateBlockVolume(ctx context.Context, id string, in BlockVolumeUpdate) (*BlockVolume, error) {
	var out BlockVolume
	if err := c.Do(ctx, http.MethodPatch, "/api/block-storage/volumes/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteBlockVolume deletes synchronously (204). Requires status available or
// error (400 while transitional); auto-detaches first; the host-side zfs
// destroy is launched best-effort in the same request.
func (c *Client) DeleteBlockVolume(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/block-storage/volumes/"+id, nil, nil, nil)
}

// ListBlockVolumes returns volumes, optionally filtered by pool.
func (c *Client) ListBlockVolumes(ctx context.Context, poolID string) ([]BlockVolume, error) {
	// The endpoint defaults to (and caps at) limit=1000 — loop so by-name
	// lookups don't silently miss volumes beyond the first page.
	const pageSize = 1000
	var all []BlockVolume
	for offset := 0; ; offset += pageSize {
		q := url.Values{
			"limit":  []string{strconv.Itoa(pageSize)},
			"offset": []string{strconv.Itoa(offset)},
		}
		if poolID != "" {
			q.Set("pool_id", poolID)
		}
		var out struct {
			Volumes []BlockVolume `json:"volumes"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/block-storage/volumes", q, nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Volumes...)
		if len(out.Volumes) < pageSize {
			return all, nil
		}
	}
}

// ResizeBlockVolume grows a volume (shrinking is refused with 400). The API
// applies the new size optimistically — size_bytes is updated as soon as the
// host job launches, with no failure reconcile.
func (c *Client) ResizeBlockVolume(ctx context.Context, id string, sizeGB int64) (*BlockVolume, error) {
	in := struct {
		SizeGB int64 `json:"size_gb"`
	}{SizeGB: sizeGB}
	var out BlockVolume
	if err := c.Do(ctx, http.MethodPost, "/api/block-storage/volumes/"+id+"/resize", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AttachBlockVolume attaches a volume to a VM or bare-metal server. The call
// is sync-optimistic: the row flips to "attached" as soon as the host job(s)
// launch. Transport (local vs iscsi) is auto-selected; per-attach CHAP
// credentials are generated server-side and never returned.
func (c *Client) AttachBlockVolume(ctx context.Context, volumeID, targetServerID string) (*BlockVolume, error) {
	in := struct {
		TargetVMID string `json:"target_vm_id"`
	}{TargetVMID: targetServerID}
	var out BlockVolume
	if err := c.Do(ctx, http.MethodPost, "/api/block-storage/volumes/"+volumeID+"/attach", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DetachBlockVolume detaches a volume (sync-optimistic; requires status
// "attached"). Disconnect/unexport jobs are launched best-effort.
func (c *Client) DetachBlockVolume(ctx context.Context, volumeID string) (*BlockVolume, error) {
	var out BlockVolume
	if err := c.Do(ctx, http.MethodPost, "/api/block-storage/volumes/"+volumeID+"/detach", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WaitForBlockVolumeAvailable polls the volume until it leaves "creating". It
// returns the final volume on "available" and an error if creation failed
// (status "error", surfacing status_message) or the timeout elapsed.
func (c *Client) WaitForBlockVolumeAvailable(ctx context.Context, id string, timeout time.Duration) (*BlockVolume, error) {
	var last *BlockVolume
	err := WaitFor(ctx, timeout, 5*time.Second, "block volume "+id,
		func(ctx context.Context) (WaitState, error) {
			vol, err := c.GetBlockVolume(ctx, id)
			if err != nil {
				return WaitState{}, err
			}
			last = vol
			switch vol.Status {
			case "available", "attached":
				return WaitState{Done: true, Status: vol.Status}, nil
			case "error":
				msg := "no status_message"
				if vol.StatusMessage != nil {
					msg = *vol.StatusMessage
				}
				return WaitState{}, fmt.Errorf("block volume %s creation failed: %s", id, msg)
			default:
				return WaitState{Status: vol.Status}, nil
			}
		})
	if err != nil {
		return nil, err
	}
	return last, nil
}

// ---------------------------------------------------------------------------
// Snapshots
// ---------------------------------------------------------------------------

// VolumeSnapshot is the API's snapshot representation. Status lifecycle:
// creating -> local -> (backing_up -> backed_up), or error. There is NO
// single-snapshot GET endpoint — read via ListVolumeSnapshots on the parent.
type VolumeSnapshot struct {
	ID               string  `json:"id"`
	VolumeID         string  `json:"volume_id"`
	ParentSnapshotID *string `json:"parent_snapshot_id"`
	Name             string  `json:"name"`
	Description      *string `json:"description"`
	Status           string  `json:"status"`
	StatusMessage    *string `json:"status_message"`
	SizeBytes        *int64  `json:"size_bytes"`
	UsedBytes        *int64  `json:"used_bytes"`
	BackingRef       *string `json:"backing_ref"`
	IsImage          bool    `json:"is_image"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
}

// VolumeSnapshotCreate is the POST body (name unique within the volume; the
// volume must be available or attached). Snapshots have no update endpoint.
type VolumeSnapshotCreate struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

// CreateVolumeSnapshot starts snapshot creation on the parent volume. The
// 201 response has status "creating" — poll with WaitForVolumeSnapshotReady.
func (c *Client) CreateVolumeSnapshot(ctx context.Context, volumeID string, in VolumeSnapshotCreate) (*VolumeSnapshot, error) {
	var out VolumeSnapshot
	if err := c.Do(ctx, http.MethodPost, "/api/block-storage/volumes/"+volumeID+"/snapshots", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListVolumeSnapshots lists a volume's snapshots (404 if the volume is gone).
func (c *Client) ListVolumeSnapshots(ctx context.Context, volumeID string) ([]VolumeSnapshot, error) {
	var out struct {
		Snapshots []VolumeSnapshot `json:"snapshots"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/block-storage/volumes/"+volumeID+"/snapshots", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Snapshots, nil
}

// GetVolumeSnapshot reads one snapshot via the parent volume's list (the API
// has no single-snapshot GET). Returns a 404 APIError if the snapshot (or the
// parent volume) no longer exists, so client.IsNotFound works on the result.
func (c *Client) GetVolumeSnapshot(ctx context.Context, volumeID, snapshotID string) (*VolumeSnapshot, error) {
	snaps, err := c.ListVolumeSnapshots(ctx, volumeID)
	if err != nil {
		return nil, err
	}
	for i := range snaps {
		if snaps[i].ID == snapshotID {
			return &snaps[i], nil
		}
	}
	return nil, &APIError{
		StatusCode: http.StatusNotFound,
		Detail:     "Snapshot not found",
		Method:     http.MethodGet,
		Path:       "/api/block-storage/volumes/" + volumeID + "/snapshots",
	}
}

// DeleteVolumeSnapshot deletes synchronously (204, no status guard); the
// host-side zfs destroy is best-effort. Deleting a parent snapshot NULLs its
// children's parent_snapshot_id (breaking incremental restore chains).
func (c *Client) DeleteVolumeSnapshot(ctx context.Context, snapshotID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/block-storage/snapshots/"+snapshotID, nil, nil, nil)
}

// WaitForVolumeSnapshotReady polls until the snapshot leaves "creating". It
// returns the final snapshot on "local" (or "backed_up"/"backing_up", in case
// a policy raced us to the backup) and an error on status "error" or timeout.
func (c *Client) WaitForVolumeSnapshotReady(ctx context.Context, volumeID, snapshotID string, timeout time.Duration) (*VolumeSnapshot, error) {
	var last *VolumeSnapshot
	err := WaitFor(ctx, timeout, 5*time.Second, "volume snapshot "+snapshotID,
		func(ctx context.Context) (WaitState, error) {
			snap, err := c.GetVolumeSnapshot(ctx, volumeID, snapshotID)
			if err != nil {
				return WaitState{}, err
			}
			last = snap
			switch snap.Status {
			case "local", "backed_up", "backing_up":
				return WaitState{Done: true, Status: snap.Status}, nil
			case "error":
				msg := "no status_message"
				if snap.StatusMessage != nil {
					msg = *snap.StatusMessage
				}
				return WaitState{}, fmt.Errorf("volume snapshot %s creation failed: %s", snapshotID, msg)
			default:
				return WaitState{Status: snap.Status}, nil
			}
		})
	if err != nil {
		return nil, err
	}
	return last, nil
}
