---
page_title: "cloudops_iam_group Resource - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  Deprecated. An IAM group; IAM writes are refused for API tokens, so this resource cannot be applied.
---

# cloudops_iam_group (Resource)

> **Deprecated — will be removed in the next minor release of the provider.**
> IAM writes refuse API tokens: since a platform authorization hardening every IAM write
> route answers **403** to an API token (`cop_…`), and a token is the only way the
> provider authenticates, so `terraform apply` on this resource always fails.
> Terraform prints a deprecation warning for any configuration that uses it.
> Manage IAM in the tenant console, and remove this resource from your
> configuration (`terraform state rm` drops it from state without touching the
> tenant). The IAM data sources (`cloudops_iam_user`, `cloudops_iam_users`,
> `cloudops_iam_permissions`) are not affected.



A tenant IAM group. Roles are bound to the group through `role_ids` (authoritative —
each apply replaces the group's complete role list); members are managed separately
with `cloudops_iam_group_membership`.

System groups are immutable (the API rejects modification/deletion with 400) and
cannot be managed by this resource.

-> **Names in, ids out.** The API's group read model returns role *names*
(`role_names`) while the write side takes role *ids*. The provider resolves names back
to ids on every read (via the roles list) so drift in `role_ids` is detected normally.

~> **`role_ids` is authoritative when set.** If you set it (including to `[]`), any
role bound to the group outside Terraform is removed on the next apply. If you omit
it, existing server-side bindings are left untouched and simply tracked. Because the
attribute is Optional+Computed, removing it from config later keeps the last known
set rather than clearing it — set `role_ids = []` to explicitly unbind everything.

## Example Usage

```hcl
resource "cloudops_iam_role" "auditor" {
  name        = "auditor"
  permissions = ["monitoring:read"]
}

resource "cloudops_iam_group" "platform_team" {
  name        = "platform-team"
  description = "Platform engineering crew"
  role_ids    = [cloudops_iam_role.auditor.id]
}
```

## Argument Reference

- `name` (String, Required) Group name, 1-255 characters, unique per tenant.
- `description` (String, Optional) Free-form description. Defaults to `""`.
- `role_ids` (Set of String, Optional) Authoritative set of role UUIDs bound to the
  group. Every id must exist or the whole request is rejected with a 400.

## Attribute Reference

- `id` (String) Group UUID.
- `role_names` (Set of String) Resolved names of the bound roles (unordered — the API returns them in nondeterministic order) (read-only view of
  `role_ids`).
- `is_system` (Boolean) Always `false` for groups created via Terraform.
- `member_count` (Number) Number of member users (manage members with
  `cloudops_iam_group_membership`).
- `tenant_id` (String) Owning tenant.

## Import

```sh
terraform import cloudops_iam_group.platform_team <group-uuid>
```

On import, `role_ids` is populated from the group's current server-side bindings.
