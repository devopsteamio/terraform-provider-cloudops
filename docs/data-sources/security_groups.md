---
page_title: "cloudops_security_groups Data Source - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  Lists all security groups in the tenant, sorted by name.
---

# cloudops_security_groups (Data Source)

Lists all security groups in the tenant, sorted by name.

The list endpoint does not include rules — manage or inspect rules via
`cloudops_security_group_rule`. The API offers no server-side filtering, so
narrow the result with Terraform expressions.

## Example Usage

```terraform
data "cloudops_security_groups" "all" {}

# The tenant's auto-created default group:
locals {
  default_sg_id = one([
    for g in data.cloudops_security_groups.all.security_groups : g.id
    if g.is_default
  ])
}

resource "cloudops_security_group_attachment" "db01_default" {
  security_group_id = local.default_sg_id
  server_id         = cloudops_server.db01.id
}

output "virtual_group_names" {
  value = [
    for g in data.cloudops_security_groups.all.security_groups : g.name
    if g.group_type == "virtual"
  ]
}
```

## Argument Reference

This data source has no arguments.

## Attribute Reference

- `security_groups` (List of Object) — All security groups in the tenant,
  sorted by name. Each object has:
  - `id` (String) — Security group identifier (UUID).
  - `name` (String) — Security group name.
  - `notes` (String) — Free-form notes (null when unset).
  - `group_type` (String) — `baremetal` or `virtual`.
  - `vlan_id` (Number) — Server-allocated VLAN id used for OVS flow isolation
    (may be null).
  - `is_default` (Boolean) — True for the tenant's auto-created default group.
  - `tenant_id` (String) — Owning tenant.

## Notes

- This is a brief representation — it omits the vestigial `awx_*` mirror ids left over from the decommissioned AWX
  controller (always null) and timestamps that the
  `cloudops_security_group` resource exposes.
- Group names are not guaranteed unique for non-default groups (the API does
  not enforce uniqueness), so a by-name lookup with `one([...])` can fail if
  duplicates exist. `is_default` is safe: exactly one group per tenant has it.
