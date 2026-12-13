---
page_title: "cloudops_networks Data Source - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  Lists all networks in the tenant, sorted by name.
---

# cloudops_networks (Data Source)

Lists all networks in the tenant, sorted by name. Use it to look up an existing
network's id — for example to place a `cloudops_virtual_machine` on a network that
was created outside Terraform.

## Example Usage

```hcl
data "cloudops_networks" "all" {}

locals {
  mgmt = one([for n in data.cloudops_networks.all.networks : n if n.name == "mgmt"])
}

resource "cloudops_virtual_machine" "worker" {
  name           = "worker-1"
  user           = "ubuntu"
  host_server_id = cloudops_server.host.id
  os_image       = "ubuntu-24.04"
  ssh_key_id     = cloudops_ssh_key.ops.id
  network_id     = local.mgmt.id # IP auto-allocated from the network's range
  vcpus          = 2
  ram_mb         = 4096
  disk_gb        = 40
}
```

## Argument Reference

None — the data source always returns every network in the tenant.

## Attribute Reference

- `networks` (List of Object) All networks, sorted by `name`:
  - `id` (String) Network UUID.
  - `name` (String) Network name.
  - `cidr` (String) Range in CIDR notation (normalized server-side, so it may differ
    in form from what was originally submitted).
  - `gateway` (String) Gateway IP, or null when unset.
  - `dns_servers` (String) Comma-separated DNS server IPs, or null when unset.
  - `bridge_name` (String) Host bridge interface backing the network.
  - `network_type` (String) Network type (e.g. `bridge`).
  - `parent_network_id` (String) Parent network UUID for derived networks, else null.
  - `notes` (String) Free-form notes, or null.
  - `available_ips` (Number) Addresses still allocatable from the range.
  - `used_ips` (Number) Addresses currently allocated.
  - `tenant_id` (String) Owning tenant.

## Caveats

- `available_ips`/`used_ips` are point-in-time counts; they change as VMs are created
  and destroyed, so avoid using them in resource arguments that would then perpetually
  diff.
- The API applies no server-side name filter, so the whole list is fetched and filtered
  in Terraform (all pages are read — no silent truncation).
