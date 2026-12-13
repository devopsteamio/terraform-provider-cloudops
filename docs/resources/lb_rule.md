---
page_title: "cloudops_lb_rule Resource - terraform-provider-cloudops"
subcategory: "Load Balancing"
description: |-
  An ACL routing rule on a `cloudops_lb_listener`: requests matching the condition are sent to `target_pool_id` instead of the listener's default pool.
---

# cloudops_lb_rule (Resource)

An ACL routing rule on a `cloudops_lb_listener`: requests matching the condition are
sent to `target_pool_id` instead of the listener's default pool. Rules are evaluated
by ascending `priority`, which must be unique per listener.

Changes are staged in the platform database and reach the running HAProxy on the next
config apply (see the `cloudops_load_balancer` caveats). There is no per-rule GET
endpoint — the provider reads rules through the parent load balancer.

## Example Usage

```hcl
# Route /api/* to the API pool
resource "cloudops_lb_rule" "api" {
  lb_id          = cloudops_load_balancer.web.id
  listener_id    = cloudops_lb_listener.https.id
  name           = "api-traffic"
  priority       = 10
  condition_type = "path_prefix"
  condition_value = "/api"
  target_pool_id = cloudops_lb_backend_pool.api.id
}

# Route a vanity host to a dedicated pool
resource "cloudops_lb_rule" "admin_host" {
  lb_id          = cloudops_load_balancer.web.id
  listener_id    = cloudops_lb_listener.https.id
  name           = "admin-host"
  priority       = 20
  condition_type = "host"
  condition_value = "admin.example.com"
  target_pool_id = cloudops_lb_backend_pool.admin.id
}
```

## Argument Reference

- `lb_id` (String, Required, **Forces replacement**) UUID of the load balancer that
  owns the listener.
- `listener_id` (String, Required, **Forces replacement**) UUID of the parent
  listener.
- `name` (String, Required) Rule name (rendered into the HAProxy ACL name).
- `priority` (Number, Required) Evaluation priority (1-10000, ascending, unique per
  listener). See the collision caveat below.
- `condition_type` (String, Required) `path_prefix`, `path_exact`, `header`, or
  `host`.
- `condition_value` (String, Required) Match value (1-500 chars, no control
  characters). For `header`, use the form `Header-Name: value`.
- `target_pool_id` (String, Required) UUID of the backend pool that receives matching
  traffic.

## Attribute Reference

- `id` (String) Rule UUID.

## Import

Import uses the composite id `<lb_id>:<listener_id>:<rule_id>`:

```sh
terraform import cloudops_lb_rule.api <lb-uuid>:<listener-uuid>:<rule-uuid>
```

## Caveats

- **Priority collisions surface as a 500.** The API has no clean 400/409 for a
  duplicate `(listener, priority)` pair — the database unique constraint bubbles up
  as an internal server error. The provider recognizes this case and reports an
  actionable message telling you to pick a different priority; be aware of it when
  renumbering rules across applies (swapping two priorities can transiently collide —
  move one rule to a free priority first).
- **Cascade deletion.** Deleting the target pool or the parent listener cascades onto
  the rule server-side. The provider detects the missing rule on refresh and plans a
  re-create.
- **Changes are staged.** Like all LB sub-resources, rule changes are DB-only until
  the load balancer's configuration is applied.
