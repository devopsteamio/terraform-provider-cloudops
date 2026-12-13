---
page_title: "cloudops_firewall_policy_attachment Resource - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  Assigns a host firewall policy to a server.
---

# cloudops_firewall_policy_attachment (Resource)

Assigns a host firewall policy to a server. Pure assign/unassign — there is
no in-place update; changing either id replaces the attachment.

~> **Assigning flips the server's firewall to `managed`.** The platform
records user consent and marks the server's host firewall managed on the
first assignment; removing the server's *last* policy flips it back to
`unmanaged`.

~> **The rule push to the host is best-effort.** Failures are logged by the
platform, not surfaced here — a successful apply means the assignment was
recorded, not that the host has converged.

The server must be at management level `managed`.

## Example Usage

```hcl
resource "cloudops_firewall_policy" "web" {
  name = "web-hosts"
}

resource "cloudops_firewall_policy_attachment" "web_db01" {
  server_id = cloudops_server.db01.id
  policy_id = cloudops_firewall_policy.web.id
}
```

## Argument Reference

- `server_id` (String, Required) Server id (must be management level
  `managed`). Changing it **forces replacement**.
- `policy_id` (String, Required) Firewall policy id. Changing it **forces
  replacement**.

## Attribute Reference

- `id` (String) Composite identifier `server_id:policy_id`.

## Import

Import uses the composite id (server first, then policy — note this is the
reverse order of `cloudops_security_group_attachment`):

```sh
terraform import cloudops_firewall_policy_attachment.web_db01 <server-uuid>:<policy-uuid>
```

## Caveats

- **No last-policy guard.** Unlike security groups (where the API refuses to
  remove a server's last group), unassigning a server's last firewall policy
  is allowed — it flips the host firewall back to `unmanaged` rather than
  leaving the server locked down.
- **Assign is idempotent API-side**, and unassigning a policy that is not
  attached is not an error, so retried applies converge cleanly.
- **Missing firewall record reads as gone.** The API returns JSON `null` (not
  404) when the server has no firewall record; the provider treats that —
  and a vanished assignment — as the attachment having been removed outside
  Terraform, and plans a re-create.
- **No convergence wait.** The resource does not poll host state; there is no
  status endpoint for the push.
