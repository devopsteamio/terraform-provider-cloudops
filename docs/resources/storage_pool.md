---
page_title: "cloudops_storage_pool Resource - terraform-provider-cloudops"
subcategory: "Block Storage"
description: |-
  A ZFS storage pool built from whole disks on a managed bare-metal server.
---

# cloudops_storage_pool (Resource)

A ZFS storage pool built from whole disks on a managed bare-metal server. Pools are
the placement unit for `cloudops_block_volume` zvols.

Provisioning is **asynchronous**: the API returns immediately with
`status = "provisioning"` and the provider polls until the pool reaches `active`
(or errors on `failed`, surfacing `status_message`).

## Example Usage

```hcl
# Mirrored default-tier (B_M) pool on two disks
resource "cloudops_storage_pool" "tank" {
  name      = "tank"
  server_id = cloudops_server.storage1.id

  disks = [
    { device_path = "/dev/sdb" },
    { device_path = "/dev/sdc" },
  ]
}

# Larger tier with a quota, scheduled scrubs, and an earlier capacity alert
resource "cloudops_storage_pool" "bulk" {
  name      = "bulk"
  server_id = cloudops_server.storage1.id
  tier      = "B_L"

  disks = [
    { device_path = "/dev/sdd" },
    { device_path = "/dev/sde" },
    { device_path = "/dev/sdf" },
    { device_path = "/dev/sdg" },
  ]

  quota_bytes        = 2 * 1024 * 1024 * 1024 * 1024 # 2 TiB
  scrub_schedule     = "weekly"
  capacity_alert_pct = 80

  # Repurposing disks that already carry a filesystem/partition table
  allow_destructive = true

  # Allow `terraform destroy` even while volumes still exist in the pool
  force_destroy = true
}
```

## Argument Reference

- `name` (String, Required, **forces replacement**) Pool name (1-255 chars,
  `^[a-zA-Z0-9_-]+$`, unique per server).
- `server_id` (String, Required, **forces replacement**) UUID of the bare-metal
  server that hosts the pool. The server must be `management_level = managed`.
- `tier` (String, Optional, **forces replacement**) Pool tier: `B_S`, `B_M`
  (default), `B_L`, or `B_XL`. Disk-count rules per tier: `B_S` >= 1, `B_M` >= 2
  (even), `B_L` >= 4, `B_XL` >= 4 (even).
- `disks` (List of Object, Required, **forces replacement**) Disks the pool is
  built from (at least one). Disks already marked in-use by discovery are rejected.
  There is **no API to add or remove disks later** — any change to this list forces
  a new pool.
  - `device_path` (String, Required) Host device path, e.g. `/dev/sdb`.
  - `role` (String, Optional) Disk role. Defaults to `data`.
- `quota_bytes` (Number, Optional) Pool quota in bytes. Can be raised or lowered in
  place, but the API **cannot clear it back to unset** — removing it from
  configuration after it was set is an error (see Caveats).
- `allow_destructive` (Bool, Optional) Opt in to wiping disks that already carry a
  filesystem or partition table (the `zpool -f` guard). Defaults to `false`.
  **Create-only and never echoed back by the API** — the value lives only in
  Terraform state (imports leave it null).
- `scrub_schedule` (String, Optional) Automatic `zpool scrub` schedule: `weekly`,
  `monthly`, or `quarterly`. Unset to disable scheduled scrubs.
- `capacity_alert_pct` (Number, Optional) Used-capacity percentage (1-100) that
  fires the capacity alert. Server default is `90`.
- `force_destroy` (Bool, Optional) When `true`, `terraform destroy` passes
  `force=true`, deleting the pool even if it still holds volumes (their records are
  removed too). Terraform-only flag, never sent on create.
- `create_timeout_minutes` (Number, Optional) How long to wait for the pool to
  become `active` after create. Default `30`.

## Attribute Reference

- `id` (String) Pool UUID.
- `tenant_id` (String) Owning tenant.
- `pool_type` (String) Pool technology (currently always `zfs`).
- `status` (String) Lifecycle status: `provisioning` -> `active` | `failed`.
- `status_message` (String) Human-readable detail for the current status (carries
  the provisioning failure reason on `failed`).
- `raw_capacity_bytes` (Number) Raw capacity reported by the host after
  provisioning.
- `usable_capacity_bytes` (Number) Usable capacity after RAID overhead.

## Import

```shell
terraform import cloudops_storage_pool.tank <pool-uuid>
```

`allow_destructive` is write-only (never returned by the API), so it imports as
null; `force_destroy` and `create_timeout_minutes` are Terraform-only and also
start null. Setting them in configuration after import updates state without
touching the pool.

## Caveats

- **Async create with a safety net.** The provider persists the resource to state
  *before* polling, so a wait timeout leaves a tainted (but destroyable) resource
  instead of an orphan. A provisioning-job launch failure still returns HTTP 201
  with `status = "failed"` — the provider surfaces this immediately via
  `status_message`.
- **Failed pools cannot be retried.** A pool in `status = "failed"` has no retry
  action — delete and recreate it.
- **Destroy returns before the disks are cleaned.** Deletion is synchronous *row
  removal*: the API deletes the pool record immediately (204) while the host-side
  `zpool destroy` + disk-wipe playbook runs best-effort in the background. Do not
  immediately reuse the same disks in a new pool.
- **Deletion is refused (400) while the pool is transitional** or while it still
  holds volumes and `force_destroy` is not set.
- **`quota_bytes` cannot be unset.** The PATCH API treats null as "leave
  unchanged", so once a quota is set it can only be changed, never cleared.
  Removing the attribute from configuration is an apply-time error — keep an
  explicit quota or recreate the pool.
- **`scrub_schedule` and `capacity_alert_pct` are applied by a follow-up PATCH**
  right after create (they are not part of the create API). There is a brief
  window where the pool exists without them; if the follow-up fails the apply
  errors and the next apply converges.
- Timeouts: this resource uses `create_timeout_minutes` instead of a `timeouts`
  block.
