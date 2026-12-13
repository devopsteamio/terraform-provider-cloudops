---
page_title: "cloudops_security_group_attachment Resource - terraform-provider-cloudops"
subcategory: "Networking and Firewalls"
description: |-
  Attaches a server to a security group.
---

# cloudops_security_group_attachment (Resource)

Attaches a server to a security group. Pure attach/detach — there is no
in-place update; changing either id replaces the attachment.

~> **A server must always stay in at least one group.** The API refuses (HTTP
400) to remove a server's LAST security group, because a server in zero groups
compiles to deny-all and becomes unreachable. When swapping a server's only
group, use `lifecycle { create_before_destroy = true }` so the replacement is
attached first — or rely on the tenant default group membership that servers
receive at provision time.

~> **Enforcement may lag or be absent.** The attach triggers a best-effort
fleet re-push. If the enforcement host has no firewall backend configured, the
API records the membership but cannot enforce it — the provider surfaces that
as a Terraform warning.

The server must be at management level `managed` (403 otherwise).

## Example Usage

```hcl
resource "cloudops_security_group_attachment" "web_db01" {
  security_group_id = cloudops_security_group.web.id
  server_id         = cloudops_server.db01.id

  lifecycle {
    create_before_destroy = true
  }
}
```

## Argument Reference

- `security_group_id` (String, Required) Security group id. Changing it
  **forces replacement**.
- `server_id` (String, Required) Server id (must be management level
  `managed`). Changing it **forces replacement**.

## Attribute Reference

- `id` (String) Composite identifier `security_group_id:server_id`.

## Import

Import uses the composite id:

```sh
terraform import cloudops_security_group_attachment.web_db01 <security-group-uuid>:<server-uuid>
```
