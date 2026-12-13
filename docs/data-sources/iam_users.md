---
page_title: "cloudops_iam_users Data Source - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  All IAM users of the tenant, sorted by email.
---

# cloudops_iam_users (Data Source)

All IAM users of the tenant, sorted by email. Useful for bulk group memberships or
auditing role coverage.

-> Users materialize on their first login — invited-but-never-logged-in people do not
appear. The list is fetched in pages of 1000 server-side; the provider aggregates all
pages.

## Example Usage

```hcl
data "cloudops_iam_users" "all" {}

# Put every current user into a group
resource "cloudops_iam_group_membership" "everyone" {
  group_id = cloudops_iam_group.everyone.id
  user_ids = [for u in data.cloudops_iam_users.all.users : u.id]
}
```

## Argument Reference

None.

## Attribute Reference

- `users` (List of Object) Tenant users, sorted by email. Each object has the same
  attributes as the `cloudops_iam_user` data source:
  - `id` (String) User UUID.
  - `external_id` (String) Control-plane user id (JWT `sub`).
  - `email` (String)
  - `name` (String)
  - `org_role` (String) `viewer` / `billing` / `member` / `admin` / `owner`.
  - `status` (String)
  - `last_seen_at` (String, nullable)
  - `created_at` (String)
  - `updated_at` (String)
  - `roles` (List of String) Directly assigned role names.
  - `groups` (List of String) Group names.
  - `tenant_id` (String)
