---
page_title: "cloudops_firewall_policy_rule Resource - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  A host firewall rule inside a firewall policy (`cloudops_firewall_policy`).
---

# cloudops_firewall_policy_rule (Resource)

A host firewall rule inside a firewall policy (`cloudops_firewall_policy`).
Rules are applied top-down by `position`.

~> **Push-after-write is best-effort.** After every change the platform pushes
the whole policy to all assigned servers best-effort — skipped *silently* when
the automation backend is unavailable. The API reports success for the
database write, not for host convergence.

There is no single-rule GET endpoint — the provider reads rules through the
parent policy's rule list.

## Example Usage

```hcl
resource "cloudops_firewall_policy" "web" {
  name = "web-hosts"
}

resource "cloudops_firewall_policy_rule" "ssh_internal" {
  policy_id   = cloudops_firewall_policy.web.id
  direction   = "inbound"
  protocol    = "tcp"
  port_range  = "22"
  source      = "10.0.0.0/8"
  action      = "allow"
  position    = 10
  description = "ssh from internal"
}

resource "cloudops_firewall_policy_rule" "deny_other_ssh" {
  policy_id  = cloudops_firewall_policy.web.id
  direction  = "inbound"
  protocol   = "tcp"
  port_range = "22"
  action     = "deny"
  position   = 20
}
```

## Argument Reference

- `policy_id` (String, Required) Parent firewall policy id. Changing it
  **forces replacement**.
- `direction` (String, Required) `inbound` or `outbound`.
- `protocol` (String, Required) `tcp`, `udp`, `icmp`, or `any`.
- `port_range` (String, Optional) Port or range, e.g. `80` or `8000-9000`.
  Omit for all ports; do not set an empty string.
- `source` (String, Optional) Source CIDR, IP, or `any`. Defaults to
  `0.0.0.0/0`.
- `destination` (String, Optional) Destination CIDR, IP, or `any`. Defaults to
  `0.0.0.0/0`.
- `action` (String, Optional) `allow` (default) or `deny`.
- `position` (Number, Optional) Evaluation position (default `0`); rules are
  applied top-down.
- `description` (String, Optional) No quotes, backslashes, or newlines; max
  256 characters.

## Attribute Reference

- `id` (String) Composite identifier `policy_id:rule_id`.
- `rule_id` (String) Rule UUID assigned by the platform.

## Import

Import uses the composite id:

```sh
terraform import cloudops_firewall_policy_rule.ssh_internal <policy-uuid>:<rule-uuid>
```

## Caveats

- **Silent no-op when the automation backend is down.** The post-change push
  is skipped without error if the backend is unavailable; the rule exists in
  the database but assigned hosts keep their old ruleset until the next
  successful push. There is no convergence status to poll.
- **Deleting the parent policy removes the rule.** The provider detects a
  vanished parent (404 on the rule list) or a vanished rule on refresh and
  removes the resource from state, planning a re-create if still configured.
- **Removing `port_range` or `description` clears them in place** (the
  provider sends the API's empty-string clear sentinel); no replacement is
  planned. Never set either to `""` in configuration — omit the attribute.
