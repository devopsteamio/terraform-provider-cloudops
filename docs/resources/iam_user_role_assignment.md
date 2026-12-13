---
page_title: "cloudops_iam_user_role_assignment Resource - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  Deprecated. An IAM user-role assignment; IAM writes are refused for API tokens, so this resource cannot be applied.
---

# cloudops_iam_user_role_assignment (Resource)

> **Deprecated — will be removed in the next minor release of the provider.**
> IAM writes refuse API tokens: since a platform authorization hardening every IAM write
> route answers **403** to an API token (`cop_…`), and a token is the only way the
> provider authenticates, so `terraform apply` on this resource always fails.
> Terraform prints a deprecation warning for any configuration that uses it.
> Manage IAM in the tenant console, and remove this resource from your
> configuration (`terraform state rm` drops it from state without touching the
> tenant). The IAM data sources (`cloudops_iam_user`, `cloudops_iam_users`,
> `cloudops_iam_permissions`) are not affected.



A direct assignment of an IAM role to a tenant user. Both sides are identifiers;
changing either forces a replacement. Creation is idempotent server-side (re-assigning
an existing pair is a no-op).

-> **How the assignment is read back.** There is no list-assignments endpoint; the
provider reads the user (whose response carries role *names*) plus the role, and
checks the role's current name is present. If the user or role is gone, or the name
is absent, the resource is planned for re-creation.

~> **First-login auto-assignments.** The platform automatically assigns a default
role (Admin/Editor/Viewer, mapped from the user's org role) when a user first logs
in. Those assignments are unmanaged by Terraform unless you import them.

~> **Cascade deletes.** The assignment disappears implicitly if the user or the role
is deleted (FK cascade). Terraform will notice on refresh and plan a re-create.

## Example Usage

```hcl
data "cloudops_iam_user" "alice" {
  email = "alice@example.com"
}

resource "cloudops_iam_role" "operator" {
  name        = "operator"
  permissions = ["compute:write", "compute:read"]
}

resource "cloudops_iam_user_role_assignment" "alice_operator" {
  user_id = data.cloudops_iam_user.alice.id
  role_id = cloudops_iam_role.operator.id
}
```

## Argument Reference

- `user_id` (String, Required) Tenant user UUID. Changing it forces a new resource.
- `role_id` (String, Required) Role UUID. Changing it forces a new resource.

## Attribute Reference

- `id` (String) Composite identifier `user_id:role_id` (the junction row's own UUID
  is never exposed by the API).

## Import

```sh
terraform import cloudops_iam_user_role_assignment.alice_operator <user-uuid>:<role-uuid>
```
