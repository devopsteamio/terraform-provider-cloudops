---
page_title: "cloudops_security_group Resource - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  A security group: a named set of firewall rules that can be attached to servers.
---

# cloudops_security_group (Resource)

A security group: a named set of firewall rules that can be attached to servers.
Rules are managed with `cloudops_security_group_rule`; server membership with
`cloudops_security_group_attachment`.

~> **Enforcement is best-effort.** After every change the platform re-pushes the
compiled ruleset to all host backends (nftables/OVS) fire-and-forget. The API
reports success for the database write, not for host convergence. Use the
console's *apply* action (`POST /api/security-groups/{id}/apply`) to force a
re-push if a host missed one.

Creating a group is a database write. It does **not** contact any execution
backend, so it does not fail or 503 when a host is unreachable.

## Example Usage

```hcl
resource "cloudops_security_group" "web" {
  name       = "web-tier"
  notes      = "public web servers"
  group_type = "virtual"
}

resource "cloudops_security_group_rule" "http" {
  security_group_id = cloudops_security_group.web.id
  direction         = "inbound"
  protocol          = "tcp"
  port_range        = "80"
}
```

## Argument Reference

- `name` (String, Required) Security group name. Uniqueness is not enforced by
  the API for non-default groups.
- `notes` (String, Optional) Free-form notes. Omit rather than setting an empty
  string.
- `group_type` (String, Optional) `baremetal` (default) or `virtual`. Changing
  it **forces replacement**.

## Attribute Reference

- `id` (String) Security group UUID.
- `vlan_id` (Number) Server-allocated VLAN id used for OVS flow isolation.
- `is_default` (Boolean) True only for the tenant's auto-created default group.
  The default group cannot be created or deleted via Terraform.
- `awx_inventory_id` (Number) Vestigial — a leftover of the decommissioned AWX controller. Always null; do not depend on it.
- `awx_group_id` (Number) Vestigial — a leftover of the decommissioned AWX controller. Always null; do not depend on it.
- `tenant_id` (String) Owning tenant.

## Import

```sh
terraform import cloudops_security_group.web <security-group-uuid>
```
