---
page_title: "cloudops_server Resource - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  A bare-metal server registered with the tenant.
---

# cloudops_server (Resource)

A bare-metal server registered with the tenant. Creating one kicks off background
onboarding (validation, Nebula mesh enrollment, package scan) — the resource is
usable immediately; onboarding results surface in the computed
`status`/`validation_status` fields on later refreshes.

For virtual machines use `cloudops_virtual_machine` instead — reading a server
that turns out to be `server_type = virtual` through this resource is an error.

## Example Usage

```hcl
resource "cloudops_ssh_key" "deploy" {
  key_name   = "terraform-deploy"
  public_key = file("~/.ssh/id_ed25519.pub")
}

resource "cloudops_server" "db1" {
  name       = "db1"
  user       = "ubuntu"
  ipv4       = "10.10.10.21"
  ssh_key_id = cloudops_ssh_key.deploy.id
  notes      = "primary database host"
}

# With out-of-band power control and a full wipe on destroy
resource "cloudops_server" "worker1" {
  name = "worker1"
  user = "ubuntu"
  fqdn = "worker1.dc1.example.com"

  ssh_key_id           = cloudops_ssh_key.deploy.id
  cleanup_after_create = true
  wipe_on_destroy      = true

  bmc_address  = "10.0.99.21"
  bmc_username = "admin"
  bmc_password = var.bmc_password # sensitive, write-only
  bmc_protocol = "redfish"
}
```

## Argument Reference

- `name` (String, Required) Server name — a single-label RFC1123 hostname (1-63
  chars, letters/digits/hyphens, no dots). Unique per tenant. Renaming
  propagates to automation inventories.
- `user` (String, Required) SSH login user the platform connects as (Linux
  username).
- `ipv4` (String, Optional) IPv4 address. One of `ipv4` or `fqdn` is required.
- `fqdn` (String, Optional) Fully qualified domain name. One of `ipv4` or
  `fqdn` is required.
- `ipv6` (String, Optional) IPv6 address.
- `notes` (String, Optional) Free-form notes.
- `ssh_key_id` (String, Optional) ID of a `cloudops_ssh_key` used to access the
  server. Changing it applies in place; **removing it forces replacement** — the
  API can only swap the key, never detach it.
- `group_ids` (List of String, Optional, **Forces replacement**) Server group
  IDs to join **at creation only** — the API does not support changing them in
  place, so any change forces replacement. Prefer
  `cloudops_server_group_membership` for group management; membership drift is
  NOT tracked through this attribute.
- `security_group_ids` (List of String, Optional, **Forces replacement**)
  Security group IDs assigned **at creation only** (changes force replacement).
  Reassignment after creation lives in the firewall/security-groups API; drift
  is NOT tracked through this attribute.
- `cleanup_after_create` (Bool, Optional) Opt into the onboarding cleanup scan
  right after creation. Creation-time flag only — changing it later has no
  effect on an existing server.
- `wipe_on_destroy` (Bool, Optional) When `true`, destroy runs the
  decommission-wipe playbook on the machine (removes all CloudOps components)
  before deleting the record; the delete is then asynchronous and Terraform
  waits for it. Default `false`: the record is deleted synchronously and the
  machine is left untouched. Provider-local setting — never sent to the API.
- `delete_timeout_minutes` (Number, Optional) How long to wait for an
  asynchronous (wipe) destroy, in minutes. Defaults to `15`. Ignored when
  `wipe_on_destroy` is not set.
- `bmc_address` (String, Optional) BMC (IPMI/Redfish) address for out-of-band
  power control. Requires `bmc_protocol` (and `bmc_password` on first
  configuration).
- `bmc_username` (String, Optional) BMC username. Requires `bmc_address`.
- `bmc_password` (String, Optional, **Sensitive**) BMC password. **Write-only**:
  the API seals it at rest and never returns it, so Terraform cannot detect
  out-of-band changes to it. Required the first time BMC credentials are
  configured; omitting it on later updates keeps the stored secret.
- `bmc_protocol` (String, Optional) BMC protocol — `ipmi` or `redfish`.
  Required whenever `bmc_address` is set.
- `probe_enabled` (Bool, Optional) Whether the platform's TCP-22 reachability
  probe is enabled. Defaults to `true` for created servers.
- `firewall_backend` (String, Optional) Firewall backend on the host: `ovs`,
  `nftables` or `iptables`. Usually auto-detected; set to override.
- `storage_encrypted` (Bool, Optional) Whether host storage is encrypted.
  Auto-detected by validation; set to override.

## Attribute Reference

- `id` (String) Server identifier (UUID).
- `tenant_id` (String) Owning tenant.
- `status` (String) Lifecycle status (`provisioning`, `running`, `online`,
  `offline`, `unknown`, `destroying`, `error`, `failed`). Server-driven;
  eventually consistent.
- `management_level` (String) Management ladder rung: `discovered` <
  `monitored` < `inventoried` < `managed`. Servers created through Terraform
  are `managed`.
- `validation_status` (String) Onboarding validation: `pending`, `validating`,
  `passed`, `failed` or `not_applicable`. Written by the background onboarding
  pipeline.
- `nebula_ip` (String) Overlay (Nebula mesh) IP, once enrolled.
- `nebula_enrolled` (Bool) Whether the server is enrolled in the Nebula mesh.
- `mac_address` (String) MAC address (set by PXE flows or import manifests —
  read-only here).
- `total_cpu_cores` (Number) CPU cores discovered by validation.
- `total_ram_mb` (Number) RAM (MB) discovered by validation.
- `total_disk_gb` (Number) Disk (GB) discovered by validation.
- `created_at` (String) Creation timestamp.
- `updated_at` (String) Last update timestamp.

## Import

```sh
terraform import cloudops_server.db1 <server-uuid>
```

Config-only attributes are not populated by import: `group_ids`,
`security_group_ids`, `cleanup_after_create`, `wipe_on_destroy`,
`delete_timeout_minutes`, and the write-only `bmc_password`. If BMC
credentials are configured server-side, `bmc_address`/`bmc_username`/
`bmc_protocol` are imported but a configured `bmc_password` will plan a
credentials re-set on the first apply.

## Caveats

- **Onboarding is asynchronous.** Create returns as soon as the record exists;
  validation, Nebula enrollment, and the package scan run in the background.
  `status`, `validation_status`, and the discovered `total_*` capacity fields
  converge on later refreshes — the provider does not wait for them.
- **Wipe destroys are asynchronous.** With `wipe_on_destroy = true` the row
  lingers in status `destroying` until the decommission task finishes, then
  404s; the provider polls until it is gone (up to `delete_timeout_minutes`,
  default 15). A terminal `error`/`failed` status fails the destroy — inspect
  the server in the console. Plain (non-wipe) deletes are synchronous and leave
  the machine untouched.
- **`bmc_password` is write-only.** The API never returns it, so out-of-band
  password changes are undetectable by Terraform. It is required the first time
  BMC credentials are configured; on later updates an omitted password keeps
  the stored secret. Clearing `bmc_address` from configuration removes the BMC
  credentials entirely.
- **`probe_enabled`, `firewall_backend`, and `storage_encrypted` are
  update-only API inputs.** When set at create, the provider applies them with
  a follow-up update right after the server record is created.
- **`group_ids`/`security_group_ids` are create-only and drift-blind.**
  Membership added or removed outside Terraform is not detected through these
  attributes; use `cloudops_server_group_membership` for tracked group
  membership.
- If a create fails partway (e.g. the BMC call errors after the record
  exists), the server is kept in state as tainted rather than leaked.
- Timeouts: this resource uses `delete_timeout_minutes` instead of a
  `timeouts` block.
