---
page_title: "cloudops_security_group_rule Resource - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  A firewall rule inside a security group.
---

# cloudops_security_group_rule (Resource)

A firewall rule inside a security group.

~> **Push-after-write is best-effort.** Every rule change triggers a fleet-wide
re-push of the compiled ruleset (nftables + OVS flows); enforcement completes
asynchronously on hosts with no status to poll. The API reports success for the
database write only.

-> **Two-gate semantics.** Inter-VM traffic is evaluated AWS-style: the
source's outbound rules AND the destination's inbound rules must both allow it.
A server or VM in zero security groups is deny-all.

There is no single-rule GET endpoint — the provider reads rules through the
parent group's rule list.

## Example Usage

```hcl
resource "cloudops_security_group_rule" "ssh_internal" {
  security_group_id = cloudops_security_group.web.id
  direction         = "inbound"
  protocol          = "tcp"
  port_range        = "22"
  source            = "10.0.0.0/8"
  action            = "allow"
  position          = 10
  description       = "ssh from internal"
}
```

## Argument Reference

- `security_group_id` (String, Required) Parent security group id. Changing it
  **forces replacement**.
- `direction` (String, Required) `inbound` or `outbound`.
- `protocol` (String, Required) `tcp`, `udp`, `icmp`, or `any`.
- `port_range` (String, Optional) Port or range, e.g. `80` or `8000-9000`.
  Omit for all ports; do not set an empty string.
- `source` (String, Optional) Source CIDR, IP, or `any`. Defaults to `0.0.0.0/0`.
- `destination` (String, Optional) Destination CIDR, IP, or `any`. Defaults to
  `0.0.0.0/0`.
- `action` (String, Optional) `allow` (default) or `deny`.
- `position` (Number, Optional) Evaluation position (default `0`). Order
  matters — deny-before-allow precedence is honored in the compiled output.
- `description` (String, Optional) No quotes, backslashes, or newlines; max 256
  characters (the value is rendered into an nftables comment).

## Attribute Reference

- `id` (String) Composite identifier `security_group_id:rule_id`.
- `rule_id` (String) Rule UUID assigned by the platform.

## Import

Import uses the composite id:

```sh
terraform import cloudops_security_group_rule.ssh_internal <security-group-uuid>:<rule-uuid>
```
