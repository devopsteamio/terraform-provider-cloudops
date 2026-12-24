---
page_title: "cloudops_iam_permissions Data Source - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  The static catalog of valid IAM permission components: the resources and actions that can be combined as `resource:action` in an IAM role's permissions, plus the accepted wildcard forms.
---

# cloudops_iam_permissions (Data Source)

The static catalog of valid IAM permission components: the resources and actions that
can be combined as `resource:action` in an IAM role's permissions, plus the
accepted wildcard forms. Roles themselves are managed in the tenant console.

-> The permission layer is currently declarative — API access is enforced by
organization role, not by these permission strings (planned platform work).

## Example Usage

```hcl
data "cloudops_iam_permissions" "catalog" {}

output "read_permissions" {
  value = [for r in data.cloudops_iam_permissions.catalog.resources : "${r}:read"]
}
```

## Argument Reference

None.

## Attribute Reference

- `resources` (List of String) Valid permission resources, sorted (`compute`,
  `databases`, `monitoring`, `networking`, `security`, `settings`, `storage`). The
  `*` wildcard is listed in `wildcards`, not here.
- `actions` (List of String) Valid permission actions, sorted (`admin`, `read`,
  `write`).
- `wildcards` (List of String) Accepted wildcard forms: `*:*`, `resource:*`,
  `*:action`.
- `format` (String) Permission string format — always `resource:action`.
