---
page_title: "cloudops_network Resource - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  A tenant network definition (host bridge or Nebula overlay supernet).
---

# cloudops_network (Resource)

A tenant network definition (host bridge or Nebula overlay supernet). Creation
is database-only: bridges are materialized on hosts at VM provision time, and
custom bridges must already exist on the hosts.

A network cannot be deleted while servers are still assigned to it (HTTP 400
with the count of blocking servers).

## Example Usage

```hcl
resource "cloudops_network" "lab" {
  name        = "lab-net"
  cidr        = "10.42.0.0/24"
  gateway     = "10.42.0.1"
  dns_servers = "1.1.1.1,8.8.8.8"
  notes       = "lab segment"
}
```

## Argument Reference

- `name` (String, Required) Network name (uniqueness is not enforced; overlap
  between networks is not validated).
- `cidr` (String, Required) Network CIDR. **Must be the canonical network
  address** (`10.0.0.0/24`, not `10.0.0.5/24`) — the API normalizes host bits
  and Terraform would report an inconsistent result otherwise. Changing it
  **forces replacement**.
- `gateway` (String, Optional) Gateway IP; validated to be inside `cidr` at
  create. Removing a configured gateway **forces replacement** (the API cannot
  unset it in place).
- `dns_servers` (String, Optional) Comma-separated DNS server IPs **without
  spaces** (e.g. `1.1.1.1,8.8.8.8`); the API canonicalizes each address.
  Removing it **forces replacement**.
- `bridge_name` (String, Optional) Host bridge interface (default `virbr0`).
  Custom bridges are validated only at VM provision time.
- `network_type` (String, Optional) `bridge` (default) or `nebula` (per-tenant
  overlay supernet). Changing it **forces replacement**.
- `parent_network_id` (String, Optional) Parent network id. Changing it
  **forces replacement**.
- `notes` (String, Optional) Free-form notes. Omit rather than setting an
  empty string.

## Attribute Reference

- `id` (String) Network UUID.
- `available_ips` (Number) Usable addresses remaining (computed per read;
  volatile — excluded from planning).
- `used_ips` (Number) Addresses currently allocated (computed per read).
- `tenant_id` (String) Owning tenant.

## Import

```sh
terraform import cloudops_network.lab <network-uuid>
```
