---
page_title: "cloudops_server_group Resource - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  A server group — a typed collection of servers used for automation inventory grouping and group-wide job runs, with an attached JSON configuration blob.
---

# cloudops_server_group (Resource)

A server group — a typed collection of servers used for automation inventory
grouping and group-wide job runs, with an attached JSON configuration blob.

Manage membership with `cloudops_server_group_membership` (this resource does
not track which servers belong to the group).

## Example Usage

```hcl
resource "cloudops_server_group" "web" {
  group_name  = "web-tier"
  group_type  = "web"
  description = "Public-facing web servers"

  configuration = jsonencode({
    nginx_worker_processes = 4
    tls_min_version        = "1.2"
  })
}

resource "cloudops_server_group_membership" "web_db1" {
  group_id  = cloudops_server_group.web.id
  server_id = cloudops_server.web1.id
}
```

## Argument Reference

- `group_name` (String, Required) Group name. (API asymmetry: sent as
  `group_name`, returned as `name` — the provider maps this transparently.)
- `group_type` (String, Required, **Forces replacement**) Group type — one of
  `firewall`, `k8s`, `database`, `monitoring`, `loadbalancer`, `web`, `app`,
  `custom`. Cannot be changed after creation.
- `description` (String, Optional) Free-form description. Defaults to an empty
  string.
- `configuration` (String, Optional) Arbitrary JSON object with group
  configuration (stored as JSONB). Use `jsonencode(...)`. Defaults to `{}`.
  Must be a JSON *object* — arrays or scalars are rejected at plan time.

## Attribute Reference

- `id` (String) Group identifier (UUID).
- `tenant_id` (String) Owning tenant.
- `server_count` (Number) Number of member servers.
- `created_at` (String) Creation timestamp.
- `updated_at` (String) Last update timestamp.

## Import

```sh
terraform import cloudops_server_group.web <group-uuid>
```

## Caveats

- **Update errors can masquerade as 404.** Backend quirk: the group update
  route surfaces every service validation failure as HTTP 404, even when the
  group exists — a "not found" error on update may actually be a rejected
  value.
- **`configuration` formatting is preserved, not normalized.** JSONB
  round-trips lose key order and whitespace, so the provider keeps your
  configured string as long as it is semantically equal to the API value; only
  a real content change (e.g. edited in the console) updates the attribute.
- `group_type` is immutable — changing it plans a replacement, which also
  drops all memberships (recreate them via
  `cloudops_server_group_membership`).
