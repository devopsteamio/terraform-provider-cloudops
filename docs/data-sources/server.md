---
page_title: "cloudops_server Data Source - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  Looks up a single server — bare metal **or** virtual machine — by `id` or by `name`.
---

# cloudops_server (Data Source)

Looks up a single server — bare metal **or** virtual machine — by `id` or by
`name`. The API has no server-side name filter, so name lookups list all
servers and filter client-side (names are unique per tenant, so the match is
unambiguous).

## Example Usage

```hcl
data "cloudops_server" "hv1" {
  name = "hv1"
}

# Place a VM on a server that Terraform does not manage
resource "cloudops_virtual_machine" "app1" {
  name           = "app1"
  user           = "ubuntu"
  host_server_id = data.cloudops_server.hv1.id
  os_image       = "ubuntu-24.04-minimal"
  ssh_key_id     = cloudops_ssh_key.deploy.id
  network_id     = cloudops_network.lab.id
}

output "hv1_nebula_ip" {
  value = data.cloudops_server.hv1.nebula_ip
}
```

## Argument Reference

Exactly one of:

- `id` (String, Optional) Server UUID.
- `name` (String, Optional) Server name.

## Attribute Reference

- `user` (String) SSH login user.
- `ipv4` (String) IPv4 address.
- `fqdn` (String) Fully qualified domain name.
- `ipv6` (String) IPv6 address.
- `server_type` (String) `baremetal` or `virtual`.
- `status` (String) Lifecycle status.
- `management_level` (String) Management ladder rung
  (`discovered`/`monitored`/`inventoried`/`managed`).
- `ssh_key_id` (String) Associated SSH key ID.
- `host_server_id` (String) Host bare-metal ID (VMs only).
- `vcpus` (Number) Virtual CPUs (VMs only).
- `ram_mb` (Number) RAM in MB (VMs only).
- `disk_gb` (Number) Disk in GB (VMs only).
- `os_image` (String) OS image (VMs only).
- `nebula_ip` (String) Overlay (Nebula mesh) IP.
- `nebula_enrolled` (Bool) Whether the server is enrolled in the Nebula mesh.
- `mac_address` (String) MAC address, when recorded.
- `total_cpu_cores` (Number) Discovered CPU cores.
- `total_ram_mb` (Number) Discovered RAM (MB).
- `total_disk_gb` (Number) Discovered disk (GB).
- `tenant_id` (String) Owning tenant.
- `created_at` (String) Creation timestamp.
- `updated_at` (String) Last update timestamp.

The VM-only attributes (`host_server_id`, `vcpus`, `ram_mb`, `disk_gb`,
`os_image`) are null for bare-metal servers; the discovered `total_*` capacity
attributes are populated by onboarding validation and may be null until it has
run.
