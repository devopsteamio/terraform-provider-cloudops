---
page_title: "cloudops_object_store Resource - terraform-provider-cloudops"
subcategory: "Object Storage"
description: |-
  An S3-compatible object storage cluster (SeaweedFS) provisioned onto managed baremetal servers.
---

# cloudops_object_store (Resource)

An S3-compatible object storage cluster (SeaweedFS) provisioned onto managed baremetal
servers. The first node in `node_configs` becomes the S3 gateway.

Creation is **asynchronous**: the API returns immediately with `status = "provisioning"`
and the provider polls until the cluster reaches `active` (or errors on `failed`,
surfacing the status message). Failed stores cannot be retried — destroy and recreate.

~> The admin credentials (`admin_access_key` / `admin_secret_key`) are returned **only
once**, in the create response. Terraform captures them into state (marked sensitive);
they are unrecoverable afterwards — an imported store has null admin keys. Recover
access by rotating the `admin` credential via the credentials API.

## Example Usage

```hcl
# Single-node tier-S store on a ZFS pool built from two disks
resource "cloudops_object_store" "artifacts" {
  name        = "artifacts"
  description = "CI artifact storage"
  tier        = "S"

  node_configs = [
    {
      server_id    = cloudops_server.storage1.id
      storage_mode = "zfs"
      zfs_disks    = ["/dev/sdb", "/dev/sdc"]
    }
  ]

  quota_bytes        = 2 * 1024 * 1024 * 1024 * 1024 # 2 TiB
  capacity_alert_pct = 85
}

# A bucket and a scoped credential inside the store
resource "cloudops_object_bucket" "assets" {
  object_store_id = cloudops_object_store.artifacts.id
  name            = "assets"
}

output "s3_endpoint" {
  value = cloudops_object_store.artifacts.endpoint_url
}

output "admin_secret_key" {
  value     = cloudops_object_store.artifacts.admin_secret_key
  sensitive = true
}
```

## Argument Reference

- `name` (String, Required) Cluster name (1-255 chars, unique per tenant). Renaming is
  in-place and does not touch the live cluster.
- `description` (String, Optional) Free-form description. Omit it instead of setting
  `""` — the API treats empty and null as equivalent and the provider normalizes to
  null.
- `tier` (String, Optional, **Forces replacement**) Size tier: `S`, `S_PLUS`, `M`, or
  `L`. Node-count rules: S/S_PLUS exactly 1 node, M exactly 3, L at least 5. Defaults
  to `S`.
- `region` (String, Optional, **Forces replacement**) S3 signing region label. Defaults
  to `us-east-1`.
- `data_center` (String, Optional, **Forces replacement**) Optional data-center label.
  Not echoed back by the API — kept in Terraform state only.
- `node_configs` (List of Object, Optional, **Forces replacement**) Per-node storage
  layout. The first node becomes the S3 gateway. Not echoed back by the API — kept in
  Terraform state only. Each node supports:
  - `server_id` (String, Required) Baremetal server UUID (must be `managed`).
  - `storage_mode` (String, Optional) `filesystem` (default), `zfs`, or
    `existing_pool`.
  - `data_dir` (String, Optional) Data directory. API default `/data/seaweed`.
  - `zfs_disks` (List of String, Optional) Device paths for a new ZFS pool (only with
    `storage_mode = "zfs"`).
  - `rack` (String, Optional) Rack label (tier `L` multi-rack replication).
- `quota_bytes` (Number, Optional) Storage quota in bytes. **Cannot be unset**: the
  API treats null as "leave unchanged", so removing it from configuration after it was
  set is rejected by the provider — keep a value or recreate the store.
- `capacity_alert_pct` (Number, Optional) Capacity alert threshold percent (1-100).
  API default `90`.
- `wipe_data_on_destroy` (Bool, Optional) Whether destroy wipes on-disk data on every
  managed node (the API default is destructive). Defaults to `true`.
- `create_timeout_minutes` (Number, Optional) How long to wait for provisioning to
  finish. Defaults to `30`.

## Attribute Reference

- `id` (String) Object store UUID.
- `tenant_id` (String) Owning tenant.
- `status` (String) Lifecycle status: `provisioning` → `active` | `failed`.
- `status_message` (String) Human-readable detail for the current status.
- `endpoint_url` (String) S3 endpoint URL (`http://<gateway>:8333`), confirmed once
  active.
- `replication` (String) SeaweedFS replication policy derived from the tier (e.g.
  `000`, `001`).
- `filer_backend` (String) Filer metadata backend (currently `leveldb`).
- `total_capacity_bytes` (Number) Raw cluster capacity, filled during provisioning.
- `used_bytes` (Number) Bytes currently used.
- `capacity_alert_fired` (Bool) Whether the capacity alert has fired.
- `bucket_count` (Number) Number of buckets.
- `object_count` (Number) Number of objects across all buckets.
- `admin_access_key` (String, **Sensitive**) Cluster admin S3 access key. Only returned
  at create time; null on imported stores.
- `admin_secret_key` (String, **Sensitive**) Cluster admin S3 secret key. **Returned
  only once, at create time** — stored in Terraform state (sensitive) and
  unrecoverable afterwards.
- `created_at`, `updated_at` (String) Timestamps.

## Import

```sh
terraform import cloudops_object_store.artifacts <store-uuid>
```

Import notes:

- `admin_access_key` / `admin_secret_key` are null on imported stores (only ever
  returned at create). Rotate the `admin` credential via the credentials API to regain
  access.
- `node_configs` and `data_center` are state-only (the API does not echo them), so
  they import as unset. Because both force replacement, configuring them on an
  imported store plans a **replacement** — either omit them from the configuration or
  add `lifecycle { ignore_changes = [node_configs, data_center] }`.
- `wipe_data_on_destroy` is normalized to `true` after import; set it to `false`
  explicitly *before* destroying if you want to keep the on-disk data.

## Caveats

- **Async create with early state persistence.** The resource is written to state as
  soon as the API accepts the create, so a timeout or `failed` outcome leaves a
  tracked (tainted) resource rather than an orphan. Failed stores cannot be retried —
  destroy and recreate. This resource uses `create_timeout_minutes` (default 30, polls
  every ~5s) instead of a `timeouts` block.
- **`quota_bytes` and `capacity_alert_pct` are a two-step create.** The create API
  does not accept them, so the provider applies them via a follow-up PATCH right after
  the store is accepted (before waiting for `active`).
- **Destroy wipes data by default.** `wipe_data_on_destroy` defaults to `true`
  (matching the destructive API default): every managed node's on-disk data is
  destroyed with the cluster.
- **Growth is not modeled.** The cluster can only grow via the API's add-node action
  (no Terraform support yet); any `node_configs` change forces replacement.
- **Backend quirk:** only the *first* `zfs`-mode node's `zfs_disks` are honored by the
  provisioner.
- `quota_bytes` can never be cleared back to null once set (the update API treats null
  as "leave unchanged"); the provider rejects the attempt at plan/apply time.
