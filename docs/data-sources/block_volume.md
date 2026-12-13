---
page_title: "cloudops_block_volume Data Source - terraform-provider-cloudops"
subcategory: "Block Storage"
description: |-
  Look up an existing block volume by `id` or `name`.
---

# cloudops_block_volume (Data Source)

Look up an existing block volume by `id` or `name`. The name lookup lists all
volumes and filters client-side (the API has no name filter); volume names are
unique per tenant, so the match is unambiguous.

## Example Usage

```hcl
data "cloudops_block_volume" "data" {
  name = "app-data"
}

# Snapshot a volume that was created outside this configuration
resource "cloudops_volume_snapshot" "adhoc" {
  volume_id = data.cloudops_block_volume.data.id
  name      = "adhoc-2026-07"
}

output "data_volume_status" {
  value = data.cloudops_block_volume.data.status
}
```

## Argument Reference

Exactly one of:

- `id` (String, Optional) Volume UUID.
- `name` (String, Optional) Volume name (unique per tenant).

## Attribute Reference

- `pool_id` (String) Parent storage pool.
- `host_server_id` (String) Bare-metal host the volume lives on.
- `size_gb` (Number) Size in GiB.
- `size_bytes` (Number) Size in bytes.
- `description` (String) Free-form description.
- `encryption_enabled` (Bool) Whether the zvol is encrypted at rest.
- `status` (String) Lifecycle status (`creating`, `available`, `attached`,
  `error`, ...).
- `backing_ref` (String) ZFS dataset reference (`<pool>/vms/<name>`).
- `attached_to_server_id` (String) Server the volume is attached to (null when
  detached).
- `attachment_device` (String) Guest device name assigned on attach (e.g. `vdb`).
- `transport` (String) Attachment transport (`local` or `iscsi`).
- `tags` (Map of String) Key/value tags.
