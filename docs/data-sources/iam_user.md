---
page_title: "cloudops_iam_user Data Source - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  Look up a tenant IAM user by `id` or `email` — typically to feed `cloudops_iam_user_role_assignment` or `cloudops_iam_group_membership`.
---

# cloudops_iam_user (Data Source)

Look up a tenant IAM user by `id` or `email` — typically to feed
`cloudops_iam_user_role_assignment` or `cloudops_iam_group_membership`.

-> **Users are data-source-only.** Tenant users materialize when they first
authenticate (synced from the control-plane JWT) and cannot be created or deleted via
the API — only their `status` is durably writable, and `org_role` is overwritten from
the JWT on every login. Hence no `cloudops_iam_user` resource exists. Someone invited
to the organization who has never opened the tenant will not be found here.

## Example Usage

```hcl
data "cloudops_iam_user" "alice" {
  email = "alice@example.com"
}

output "alice_roles" {
  value = data.cloudops_iam_user.alice.roles
}
```

## Argument Reference

Exactly one of:

- `id` (String, Optional) User UUID (tenant-local).
- `email` (String, Optional) User email, matched case-insensitively. Lookup by email
  scans the user list (there is no lookup-by-email endpoint). Emails are not
  guaranteed unique (a recreated identity-provider account leaves multiple rows) —
  if more than one user matches, the lookup errors and you must use `id` instead.

## Attribute Reference

- `external_id` (String) Control-plane user id (JWT `sub`).
- `name` (String) Display name (synced from the identity provider).
- `org_role` (String) Organization role: `viewer`, `billing`, `member`, `admin`, or
  `owner`. Re-synced from the JWT on every login.
- `status` (String) Account status (e.g. `active`, `suspended`).
- `last_seen_at` (String) Last authenticated activity (RFC 3339), or null.
- `created_at` (String) Creation timestamp.
- `updated_at` (String) Last update timestamp.
- `roles` (List of String) Names of directly assigned roles.
- `groups` (List of String) Names of groups the user belongs to.
- `tenant_id` (String) Owning tenant.
