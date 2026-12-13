---
page_title: "cloudops_volume_snapshot Resource - terraform-provider-cloudops"
subcategory: "Block Storage"
description: |-
  A point-in-time ZFS snapshot of a `cloudops_block_volume`.
---

# cloudops_volume_snapshot (Resource)

A point-in-time ZFS snapshot of a `cloudops_block_volume`.

Creation is **asynchronous**: the API returns immediately with
`status = "creating"` and the provider polls until the snapshot reaches `local`
(or errors on `error`, surfacing `status_message`). Snapshots have **no update
endpoint** — every configurable attribute (including `description`) forces a new
snapshot.

## Example Usage

```hcl
resource "cloudops_block_volume" "data" {
  name    = "app-data"
  pool_id = cloudops_storage_pool.tank.id
  size_gb = 100
}

resource "cloudops_volume_snapshot" "pre_upgrade" {
  volume_id   = cloudops_block_volume.data.id
  name        = "pre-upgrade-2026-07"
  description = "Before the v2 schema migration"
}
```

## Argument Reference

- `volume_id` (String, Required, **forces replacement**) UUID of the parent
  volume. It must be `available` or `attached`.
- `name` (String, Required, **forces replacement**) Snapshot name (1-255 chars,
  `^[a-zA-Z0-9_.-]+$`, unique within the volume).
- `description` (String, Optional, **forces replacement**) Free-form description.
  The API has no snapshot update endpoint, so even this forces a new snapshot.
- `create_timeout_minutes` (Number, Optional) How long to wait for the snapshot to
  reach `local` after create. Default `30`.

## Attribute Reference

- `id` (String) Snapshot UUID.
- `parent_snapshot_id` (String) Previous snapshot in the incremental chain (null
  for the first snapshot of a volume).
- `status` (String) Lifecycle status: `creating` -> `local` -> (`backing_up` ->
  `backed_up`), or `error`.
- `status_message` (String) Human-readable detail for the current status.
- `size_bytes` (Number) Referenced size reported by ZFS after creation.
- `used_bytes` (Number) Space uniquely held by this snapshot.
- `backing_ref` (String) ZFS snapshot reference (`<volume_ref>@<name>`).
- `is_image` (Bool) Whether the snapshot has been promoted to a reusable image.

## Import

The API has no single-snapshot GET — the provider reads snapshots through the
parent volume's snapshot list — so the import id is composite: volume UUID and
snapshot UUID joined by a colon.

```shell
terraform import cloudops_volume_snapshot.pre_upgrade <volume-uuid>:<snapshot-uuid>
```

After import, the resource's `id` attribute holds just the snapshot UUID; the
volume half of the composite id lands in `volume_id`.

## Caveats

- **Async create with a safety net.** The provider persists the resource to state
  *before* polling, so a wait timeout leaves a tainted (but destroyable) resource
  instead of an orphan.
- **The wait also accepts `backing_up`/`backed_up`.** If a snapshot backup policy
  races the provider and starts uploading before the poll observes `local`, the
  create still succeeds with the later status.
- **Deleting a parent snapshot breaks incremental restore chains.** Deletion NULLs
  the `parent_snapshot_id` of any child snapshots, silently disconnecting their
  incremental-backup lineage. Deletion itself is synchronous (204, no status
  guard) with the host-side `zfs destroy` running best-effort afterwards.
- **Reads go through the parent volume.** If the parent volume is deleted, its
  snapshots read as gone too — refresh removes them from state.
- Timeouts: this resource uses `create_timeout_minutes` instead of a `timeouts`
  block.
