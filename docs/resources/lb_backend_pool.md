---
page_title: "cloudops_lb_backend_pool Resource - terraform-provider-cloudops"
subcategory: "Load Balancing"
description: |-
  A backend pool (target group) on a `cloudops_load_balancer`.
---

# cloudops_lb_backend_pool (Resource)

A backend pool (target group) on a `cloudops_load_balancer`. Add members with
`cloudops_lb_target` — the API silently ignores inline targets on this endpoint.
Point traffic at the pool via a listener's `default_pool_id` or a
`cloudops_lb_rule`.

Changes are staged in the platform database and reach the running HAProxy on the next
config apply (see the `cloudops_load_balancer` caveats). There is no per-pool GET
endpoint — the provider reads pools through the parent load balancer.

## Example Usage

```hcl
# Minimal pool: roundrobin with TCP health checks (the defaults)
resource "cloudops_lb_backend_pool" "web" {
  lb_id = cloudops_load_balancer.web.id
  name  = "web-servers"
}

# HTTP health checks plus cookie stickiness
resource "cloudops_lb_backend_pool" "api" {
  lb_id     = cloudops_load_balancer.web.id
  name      = "api-servers"
  algorithm = "leastconn"

  health_check_type            = "http"
  health_check_path            = "/healthz"
  health_check_expected_status = "200-299"
  health_check_interval        = 5

  sticky_enabled     = true
  sticky_type        = "cookie"
  sticky_cookie_name = "SRVID"
  sticky_ttl         = 3600

  connection_limit = 10000
}
```

## Argument Reference

- `lb_id` (String, Required, **Forces replacement**) UUID of the parent load balancer.
- `name` (String, Required) Pool name (`^[a-zA-Z0-9_-]+$`, rendered into the HAProxy
  backend name).
- `algorithm` (String, Optional) Balancing algorithm: `roundrobin` (default),
  `leastconn`, or `source`.
- `health_check_enabled` (Bool, Optional) Whether to health-check targets. Defaults
  to `true`.
- `health_check_type` (String, Optional) `tcp` (default) or `http`. `http` requires
  `health_check_path`.
- `health_check_path` (String, Optional) Absolute request path for HTTP health checks
  (no whitespace). Can be cleared by removing it from configuration.
- `health_check_interval` (Number, Optional) Seconds between checks (2-300, default
  `10`).
- `health_check_timeout` (Number, Optional) Check timeout in seconds (1-60, default
  `5`).
- `health_check_healthy_threshold` (Number, Optional) Consecutive successes before a
  target is healthy (1-20, default `3`).
- `health_check_unhealthy_threshold` (Number, Optional) Consecutive failures before a
  target is unhealthy (1-20, default `3`).
- `health_check_expected_status` (String, Optional) Expected HTTP status codes:
  digits, ranges, or commas (e.g. `200`, `200-299`, `200,204`). Default `200`.
- `sticky_enabled` (Bool, Optional) Enable session stickiness. Defaults to `false`.
  Requires `sticky_type` when `true`.
- `sticky_type` (String, Optional) `cookie` or `source_ip`. See the clearing caveat
  below.
- `sticky_cookie_name` (String, Optional) Cookie name for `cookie` stickiness
  (`[a-zA-Z0-9_.-]`, max 100 chars). Can be cleared by removing it from
  configuration.
- `sticky_ttl` (Number, Optional) Stickiness TTL in seconds (0-86400). See the
  clearing caveat below.
- `connection_limit` (Number, Optional) Maximum concurrent connections to the pool
  (1-1000000). See the clearing caveat below.

## Attribute Reference

- `id` (String) Pool UUID.

## Import

Import uses the composite id `<lb_id>:<pool_id>`:

```sh
terraform import cloudops_lb_backend_pool.web <lb-uuid>:<pool-uuid>
```

## Caveats

- **Inline targets are ignored.** The pool create endpoint does not honor nested
  targets; manage members exclusively with `cloudops_lb_target`.
- **`sticky_type`, `sticky_ttl`, and `connection_limit` cannot be unset.** The API's
  partial update skips null fields (and `sticky_type` rejects an empty string), so
  once set these can never be cleared back to null in place. The provider fails the
  plan with an explicit error instead of silently keeping the old value — set a
  different value, or replace the resource (`terraform apply -replace=...`). Note
  that to *disable* stickiness it is enough to set `sticky_enabled = false`.
  `health_check_path` and `sticky_cookie_name` accept an empty string server-side, so
  the provider *can* clear those two when they are removed from configuration.
- **Referenced pools cannot be deleted.** A pool used as a listener's
  `default_pool_id` or as a rule's `target_pool_id` is rejected at delete — repoint
  or remove the referrers first (Terraform's dependency order handles this when the
  references are expressed in configuration).
- **Changes are staged.** Like all LB sub-resources, pool changes are DB-only until
  the load balancer's configuration is applied.
