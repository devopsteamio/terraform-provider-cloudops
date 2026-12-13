---
page_title: "cloudops_servers Data Source - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  Lists all servers in the tenant, optionally filtered by type.
---

# cloudops_servers (Data Source)

Lists all servers in the tenant, optionally filtered by type. Pagination is
handled transparently (the provider pages through the API until the full set
is returned). For full details of one server use `data.cloudops_server`.

## Example Usage

```hcl
# Every server in the tenant
data "cloudops_servers" "all" {}

# Only the bare-metal fleet
data "cloudops_servers" "baremetal" {
  type = "baremetal"
}

output "baremetal_names" {
  value = [for s in data.cloudops_servers.baremetal.servers : s.name]
}

# Look up one host from the list, then use it for VM placement
locals {
  hv1 = one([for s in data.cloudops_servers.baremetal.servers : s if s.name == "hv1"])
}
```

## Argument Reference

- `type` (String, Optional) Server-side filter: `baremetal` or `virtual`.
  Any other value is rejected at plan time.

## Attribute Reference

- `servers` (List) All matching servers. Each element exports:
  - `id` (String) Server UUID.
  - `name` (String) Server name.
  - `user` (String) SSH login user.
  - `ipv4` (String) IPv4 address.
  - `fqdn` (String) Fully qualified domain name.
  - `server_type` (String) `baremetal` or `virtual`.
  - `status` (String) Lifecycle status.
  - `management_level` (String) Management ladder rung.
  - `host_server_id` (String) Host bare-metal ID (VMs only).
  - `nebula_ip` (String) Overlay (Nebula mesh) IP.

The list entries are a summary view; per-server details (SSH key, VM specs,
discovered capacity, timestamps) are available through `data.cloudops_server`.
