---
page_title: "cloudops_load_balancer Data Source - terraform-provider-cloudops"
subcategory: "Load Balancing"
description: |-
  Looks up an existing load balancer by `id` or by `name`.
---

# cloudops_load_balancer (Data Source)

Looks up an existing load balancer by `id` or by `name`. There is no lookup-by-name
API endpoint, so name lookups list all load balancers and filter client-side; names
are unique per tenant among non-deleted load balancers, so the match is unambiguous.

Use this to reference a load balancer created outside this configuration — for
example to attach additional `cloudops_lb_listener`/`cloudops_lb_backend_pool`
sub-resources to it.

## Example Usage

```hcl
data "cloudops_load_balancer" "web" {
  name = "web-lb"
}

resource "cloudops_lb_backend_pool" "extra" {
  lb_id = data.cloudops_load_balancer.web.id
  name  = "extra-pool"
}

output "web_lb_address" {
  value = data.cloudops_load_balancer.web.bind_address
}
```

## Argument Reference

Exactly one of:

- `id` (String, Optional) Load balancer UUID.
- `name` (String, Optional) Load balancer name.

## Attribute Reference

- `id` (String) Load balancer UUID.
- `name` (String) Load balancer name.
- `description` (String) Free-form description.
- `server_id` (String) UUID of the hosting bare-metal server.
- `lb_type` (String) `external` or `internal`.
- `status` (String) Lifecycle status (`active`, `error`, `provisioning`, ...).
- `bind_address` (String) Address the listeners bind to.
- `stats_port` (Number) HAProxy stats/metrics port.
- `tenant_id` (String) Owning tenant.
- `listener_count` (Number) Number of listeners.
- `pool_count` (Number) Number of backend pools.
- `total_targets` (Number) Total targets across all pools.

Listeners, pools, targets, and rules are not enumerated here — they are only exposed
through their resources (`cloudops_lb_listener`, `cloudops_lb_backend_pool`,
`cloudops_lb_target`, `cloudops_lb_rule`).
