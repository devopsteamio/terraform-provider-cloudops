---
page_title: "cloudops_iam_role Resource - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  Deprecated. A custom IAM role; IAM writes are refused for API tokens, so this resource cannot be applied.
---

# cloudops_iam_role (Resource)

> **Deprecated — will be removed in the next minor release of the provider.**
> IAM writes refuse API tokens: since a platform authorization hardening every IAM write
> route answers **403** to an API token (`cop_…`), and a token is the only way the
> provider authenticates, so `terraform apply` on this resource always fails.
> Terraform prints a deprecation warning for any configuration that uses it.
> Manage IAM in the tenant console, and remove this resource from your
> configuration (`terraform state rm` drops it from state without touching the
> tenant). The IAM data sources (`cloudops_iam_user`, `cloudops_iam_users`,
> `cloudops_iam_permissions`) are not affected.



A custom tenant IAM role: a named bundle of `resource:action` permission strings that
can be assigned directly to users (`cloudops_iam_user_role_assignment`) or bound to
groups (`cloudops_iam_group.role_ids`).

The seeded system roles (Admin, Editor, Viewer) are immutable — the API rejects any
modification or deletion with `400 Cannot modify/delete system roles` — so they cannot
be managed by this resource.

~> **Permissions are declarative only (today).** The platform's fine-grained
`resource:action` permission layer is defined but not yet enforced on API endpoints;
real authorization is organization-role based (`viewer < billing < member < admin <
owner`). Roles you manage here are data the platform will enforce once the permission
layer is wired up.

~> **Deleting a role cascades.** Removing a role silently deletes every user and group
assignment referencing it — there is no server-side protection flag.

## Example Usage

```hcl
resource "cloudops_iam_role" "auditor" {
  name        = "auditor"
  description = "Read-only access for compliance"
  permissions = [
    "monitoring:read",
    "storage:read",
    "compute:read",
  ]
}
```

## Argument Reference

- `name` (String, Required) Role name, 1-100 characters, unique per tenant.
- `description` (String, Optional) Free-form description. Defaults to `""`.
- `permissions` (List of String, Optional) Permission strings in `resource:action`
  form. Valid resources: `compute`, `storage`, `networking`, `security`, `monitoring`,
  `settings`, `databases`, `*`; valid actions: `read`, `write`, `admin`, `*`. Invalid
  entries are rejected by the API with a 422. See the `cloudops_iam_permissions` data
  source for the live catalog. Defaults to `[]`.

## Attribute Reference

- `id` (String) Role UUID.
- `is_system` (Boolean) Always `false` for roles created via Terraform.
- `user_count` (Number) Users directly assigned this role (read-only aggregate).
- `group_count` (Number) Groups bound to this role (read-only aggregate).
- `tenant_id` (String) Owning tenant.

## Import

```sh
terraform import cloudops_iam_role.auditor <role-uuid>
```

The API has no lookup-by-name endpoint; find the UUID via
`data.cloudops_iam_users`/the console, or `GET /api/iam/roles`.
