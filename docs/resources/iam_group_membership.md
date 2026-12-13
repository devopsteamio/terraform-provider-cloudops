---
page_title: "cloudops_iam_group_membership Resource - terraform-provider-cloudops"
subcategory: "IAM"
description: |-
  Deprecated. An IAM group membership; IAM writes are refused for API tokens, so this resource cannot be applied.
---

# cloudops_iam_group_membership (Resource)

> **Deprecated — will be removed in the next minor release of the provider.**
> IAM writes refuse API tokens: since a platform authorization hardening every IAM write
> route answers **403** to an API token (`cop_…`), and a token is the only way the
> provider authenticates, so `terraform apply` on this resource always fails.
> Terraform prints a deprecation warning for any configuration that uses it.
> Manage IAM in the tenant console, and remove this resource from your
> configuration (`terraform state rm` drops it from state without touching the
> tenant). The IAM data sources (`cloudops_iam_user`, `cloudops_iam_users`,
> `cloudops_iam_permissions`) are not affected.



The authoritative member list of an IAM group. The underlying API
(`PUT /api/iam/groups/{id}/members`) has replace semantics: each apply sets the
group's *complete* membership, and destroying the resource empties the group.

~> **One per group, Terraform-owned.** Declare at most one
`cloudops_iam_group_membership` per group, and do not add or remove members outside
Terraform — out-of-band members are removed on the next apply (and out-of-band
removals are re-added). Two writers last-write-win.

-> **How membership is read back.** The API exposes no per-group member-list endpoint
(the group object only carries `member_count`), so the provider reconstructs the
member set on refresh by listing all tenant users and matching the group's name in
each user's `groups`. Drift *is* detected; the cost is a full user-list scan per
refresh. If either read path disappears, state would become optimistic — see the
group's audit trail (`iam.group.members_set`) for the historical id lists.

## Example Usage

```hcl
data "cloudops_iam_user" "alice" {
  email = "alice@example.com"
}

data "cloudops_iam_user" "bob" {
  email = "bob@example.com"
}

resource "cloudops_iam_group" "platform_team" {
  name = "platform-team"
}

resource "cloudops_iam_group_membership" "platform_team" {
  group_id = cloudops_iam_group.platform_team.id
  user_ids = [
    data.cloudops_iam_user.alice.id,
    data.cloudops_iam_user.bob.id,
  ]
}
```

## Argument Reference

- `group_id` (String, Required) Group UUID. Changing it forces a new resource.
- `user_ids` (Set of String, Required) Complete set of member user UUIDs. Every id is
  validated server-side — one unknown id rejects the whole request (400
  `User <uuid> not found`). An empty set clears the group.

## Attribute Reference

- `id` (String) Same as `group_id` (there is one membership set per group).

## Import

Import by the group's UUID; the current members are read back on the first refresh:

```sh
terraform import cloudops_iam_group_membership.platform_team <group-uuid>
```

## Caveats

- Users must exist before they can be members — tenant users materialize on their
  first login and cannot be created via the API.
- A missing group surfaces from this endpoint as `400 Group not found` (not 404); the
  provider treats that as "group gone" during destroy.
- Deleting the group itself cascades the membership rows, so destroy is a no-op if
  the group vanished first.
