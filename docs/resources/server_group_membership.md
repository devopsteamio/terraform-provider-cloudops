---
page_title: "cloudops_server_group_membership Resource - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  Attaches one server to one server group (a pure junction — one resource per group/server pair).
---

# cloudops_server_group_membership (Resource)

Attaches one server to one server group (a pure junction — one resource per
group/server pair).

~> The API has no idempotent upsert: adding a server that is already a member
**fails**, so don't mix this resource with the create-time `group_ids` list on
`cloudops_server` for the same group — pick one mechanism per group.

## Example Usage

```hcl
resource "cloudops_server_group" "db" {
  group_name = "db-tier"
  group_type = "database"
}

resource "cloudops_server" "db1" {
  name = "db1"
  user = "ubuntu"
  ipv4 = "10.10.10.21"
}

resource "cloudops_server_group_membership" "db_db1" {
  group_id  = cloudops_server_group.db.id
  server_id = cloudops_server.db1.id
}
```

## Argument Reference

- `group_id` (String, Required, **Forces replacement**) Server group ID.
- `server_id` (String, Required, **Forces replacement**) Server ID.

There are no updatable attributes — any change replaces the membership.

## Attribute Reference

- `id` (String) Synthetic identifier `<group_id>:<server_id>`.

## Import

The import ID is the composite `<group_id>:<server_id>`:

```sh
terraform import cloudops_server_group_membership.db_db1 \
  1f9d1f6e-...group-uuid...:8a3c2b70-...server-uuid...
```

## Caveats

- **Creates are not idempotent.** The backend maps both "server/group not
  found" and "already a member" to HTTP 400 on this route, so adding an
  existing member fails the apply instead of converging.
- **No single-membership endpoint.** Refresh reads the group's detail response
  and looks for the server in its members list; if the group is gone or the
  server is no longer a member, the resource is removed from state and planned
  for re-create.
- **Destroy tolerates "already gone".** The membership routes report gone
  conditions as 400 `ValueError`s (e.g. "Server not in this group"); the
  provider treats those — and plain 404s — as already deleted rather than
  failing the destroy.
