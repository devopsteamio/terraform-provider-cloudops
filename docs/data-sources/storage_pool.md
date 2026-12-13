---
page_title: "cloudops_storage_pool Data Source - terraform-provider-cloudops"
subcategory: "Block Storage"
description: |-
  Look up an existing ZFS storage pool by `id` or `name`.
---

# cloudops_storage_pool (Data Source)

Look up an existing ZFS storage pool by `id` or `name`. The name lookup lists all
pools and filters client-side; pool names are unique **per server**, so across
servers the first match wins — prefer `id` when the same name exists on multiple
servers.

## Example Usage

```hcl
data "cloudops_storage_pool" "tank" {
  name = "tank"
}

resource "cloudops_block_volume" "data" {
  name    = "app-data"
  pool_id = data.cloudops_storage_pool.tank.id
  size_gb = 100
}

output "tank_free_bytes" {
  value = data.cloudops_storage_pool.tank.usable_capacity_bytes - data.cloudops_storage_pool.tank.used_bytes
}
```

## Argument Reference

Exactly one of:

- `id` (String, Optional) Pool UUID.
- `name` (String, Optional) Pool name (first match wins across servers).

## Attribute Reference

- `server_id` (String) Bare-metal server hosting the pool.
- `tier` (String) Pool tier (`B_S`, `B_M`, `B_L`, `B_XL`).
- `pool_type` (String) Pool technology (currently always `zfs`).
- `status` (String) Lifecycle status (`provisioning`, `active`, `failed`).
- `status_message` (String) Human-readable detail for the current status.
- `raw_capacity_bytes` (Number) Raw capacity reported by the host.
- `usable_capacity_bytes` (Number) Usable capacity after RAID overhead.
- `used_bytes` (Number) Bytes currently used.
- `quota_bytes` (Number) Pool quota (null when unset).
- `capacity_alert_pct` (Number) Used-capacity percentage that fires the capacity
  alert.
- `scrub_schedule` (String) Automatic scrub schedule (`weekly`, `monthly`,
  `quarterly`, or null when disabled).
