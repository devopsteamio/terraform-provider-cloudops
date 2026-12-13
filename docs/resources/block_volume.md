---
page_title: "cloudops_block_volume Resource - terraform-provider-cloudops"
subcategory: "Block Storage"
description: |-
  A block volume (ZFS zvol) carved out of a `cloudops_storage_pool`.
---

# cloudops_block_volume (Resource)

A block volume (ZFS zvol) carved out of a `cloudops_storage_pool`. Attach it to a
VM or bare-metal server with `cloudops_volume_attachment`; snapshot it with
`cloudops_volume_snapshot`.

Creation is **asynchronous**: the API returns immediately with
`status = "creating"` and the provider polls until the volume reaches `available`
(or errors on `error`, surfacing `status_message`). `size_gb` is **grow-only** —
increases resize in place, decreases are rejected at plan time.

## Example Usage

```hcl
resource "cloudops_block_volume" "data" {
  name    = "app-data"
  pool_id = cloudops_storage_pool.tank.id
  size_gb = 100
}

# Encrypted volume with QoS limits and tags
resource "cloudops_block_volume" "db" {
  name        = "db-data"
  pool_id     = cloudops_storage_pool.tank.id
  size_gb     = 500
  description = "PostgreSQL data volume"

  encryption_enabled = true

  iops_limit       = 4000
  throughput_limit = 200

  tags = {
    role = "database"
    env  = "prod"
  }
}

resource "cloudops_volume_attachment" "db" {
  volume_id = cloudops_block_volume.db.id
  server_id = cloudops_virtual_machine.db1.id
}
```

## Argument Reference

- `name` (String, Required, **forces replacement**) Volume name (1-255 chars,
  `^[a-zA-Z0-9_-]+$`, unique per tenant).
- `pool_id` (String, Required, **forces replacement**) UUID of the parent storage
  pool. The pool must be `active`. Changing it forces a new volume — the API's
  migrate action creates a *new* volume id, so cross-pool moves cannot be modeled
  as an in-place update.
- `size_gb` (Number, Required) Volume size in GiB (1-65536). **Grow-only**:
  increasing it resizes in place via the resize action; decreasing it is a
  plan-time error (replace the volume to shrink).
- `description` (String, Optional) Free-form description.
- `encryption_enabled` (Bool, Optional) Encrypt the zvol at rest. Defaults to
  `false`. **Create-only** — changing it forces a new volume.
- `tags` (Map of String, Optional) Key/value tags.
- `iops_limit` (Number, Optional) IOPS cap (>= 1). Unset means unlimited. Do not
  use `0` — the API stores 0 as null, which would drift forever; the provider
  rejects it at plan time.
- `throughput_limit` (Number, Optional) Throughput cap (>= 1). Unset means
  unlimited (same `0`-is-null rule as `iops_limit`).
- `create_timeout_minutes` (Number, Optional) How long to wait for the volume to
  become `available` after create. Default `30`.

## Attribute Reference

- `id` (String) Volume UUID.
- `tenant_id` (String) Owning tenant.
- `host_server_id` (String) Bare-metal host the volume lives on (inherited from
  the pool).
- `size_bytes` (Number) Size in bytes as reported by the API (`size_gb * 2^30`).
- `backing_type` (String) Backing technology (currently always `zfs_zvol`).
- `backing_ref` (String) ZFS dataset reference (`<pool>/vms/<name>`).
- `status` (String) Lifecycle status: `creating` -> `available` | `error`;
  `attached` while attached to a server.
- `status_message` (String) Human-readable detail for the current status.
- `attached_to_server_id` (String) Server the volume is currently attached to
  (null when detached). Manage attachments with `cloudops_volume_attachment`.
- `attachment_device` (String) Guest device name assigned on attach (e.g. `vdb`).
- `transport` (String) Attachment transport: `local` (same host) or `iscsi`
  (cross-host).
- `export_iqn` (String) iSCSI target IQN (set only for `iscsi` transport).
- `export_portal` (String) iSCSI portal `<pool_host_ip>:3260` (set only for
  `iscsi` transport).

## Import

```shell
terraform import cloudops_block_volume.data <volume-uuid>
```

`create_timeout_minutes` is Terraform-only and imports as null. All other
arguments (including `encryption_enabled` and the QoS limits) are read back from
the API.

## Caveats

- **Async create with a safety net.** The provider persists the resource to state
  *before* polling, so a wait timeout leaves a tainted (but destroyable) resource
  instead of an orphan. A creation-job launch failure still returns HTTP 201 with
  `status = "error"` — the provider surfaces this immediately via
  `status_message`.
- **Resize is optimistic.** The grow action updates `size_bytes` as soon as the
  host job launches, with **no failure reconcile** server-side — verify the guest
  actually sees the new size before depending on it.
- **QoS limits are applied by a follow-up PATCH** right after create (they are not
  part of the create API). If the follow-up fails, the apply errors and the next
  apply converges.
- **The update API maps every validation error to HTTP 404.** The provider
  validates `size_gb` (1-65536) and the QoS limits (>= 1) at plan time so you see
  a real error message instead of a confusing "not found" at apply.
- **Clearing `description` reads back as null.** The API cannot store a null
  description directly, so the provider clears it by sending an empty string,
  which the API normalizes back to null. Never set `description = ""` yourself —
  omit the attribute instead.
- **Delete is synchronous but guarded.** Deletion requires the volume to be in
  `available` or `error` status (400 while transitional). An attached volume is
  auto-detached first, and the host-side `zfs destroy` is launched best-effort in
  the same request — the row is gone (204) before the zvol necessarily is.
- Timeouts: this resource uses `create_timeout_minutes` instead of a `timeouts`
  block.
