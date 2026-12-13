---
page_title: "cloudops_iam_permissions Data Source - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  The static catalog of valid IAM permission components: the resources and actions that can be combined as `resource:action` in `cloudops_iam_role.permissions`, plus the accepted wildcard forms.
---

# cloudops_iam_permissions (Data Source)

The static catalog of valid IAM permission components: the resources and actions that
can be combined as `resource:action` in `cloudops_iam_role.permissions`, plus the
accepted wildcard forms. Useful for validating or generating role permissions.

-> The permission layer is currently declarative — API access is enforced by
organization role, not by these permission strings (planned platform work).

## Example Usage

```hcl
data "cloudops_iam_permissions" "catalog" {}

# A role that can read everything
resource "cloudops_iam_role" "global_reader" {
  name        = "global-reader"
  permissions = [for r in data.cloudops_iam_permissions.catalog.resources : "${r}:read"]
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
