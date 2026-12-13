---
page_title: "cloudops_firewall_policy Resource - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  A host firewall policy: a named set of host-level rules assignable to servers.
---

# cloudops_firewall_policy (Resource)

A host firewall policy: a named set of host-level rules assignable to servers.
Rules are managed with `cloudops_firewall_policy_rule`; server assignment with
`cloudops_firewall_policy_attachment`.

~> **Rule pushes to assigned hosts are best-effort.** After a change the
platform pushes the policy to all assigned servers fire-and-forget — the API
reports success for the database write, not for host convergence.

Seeded system policies (`is_system = true`) cannot be updated or deleted;
Terraform-created policies always have `is_system = false`.

## Example Usage

```hcl
resource "cloudops_firewall_policy" "web" {
  name        = "web-hosts"
  description = "baseline host firewall for public web servers"
}

resource "cloudops_firewall_policy_rule" "web_http" {
  policy_id  = cloudops_firewall_policy.web.id
  direction  = "inbound"
  protocol   = "tcp"
  port_range = "80"
}

resource "cloudops_firewall_policy_attachment" "web_db01" {
  server_id = cloudops_server.db01.id
  policy_id = cloudops_firewall_policy.web.id
}
```

## Argument Reference

- `name` (String, Required) Policy name.
- `description` (String, Optional) Policy description. Omit rather than
  setting an empty string.

## Attribute Reference

- `id` (String) Policy UUID.
- `is_system` (Boolean) True for platform-seeded policies, which block update
  and delete. Always false for Terraform-created policies.
- `tenant_id` (String) Owning tenant.

## Import

```sh
terraform import cloudops_firewall_policy.web <policy-uuid>
```

## Caveats

- **Host firewall policies are distinct from security groups.** Security
  groups (`cloudops_security_group`) compile to the fleet-wide nftables/OVS
  enforcement layer; firewall policies are per-host rulesets assigned through
  `cloudops_firewall_policy_attachment`.
- **Enforcement is asynchronous and unreported.** There is no convergence
  status to poll; a successful apply means the policy was recorded, not that
  every assigned host has the rules.
- **Do not import system policies.** A policy with `is_system = true` can be
  imported, but any subsequent update or destroy will fail — the API rejects
  both for seeded policies.
- **Removing `description` clears it in place** (the provider sends the API's
  empty-string clear sentinel); no replacement is planned. Just never set it
  to `""` yourself — omit the attribute instead.
