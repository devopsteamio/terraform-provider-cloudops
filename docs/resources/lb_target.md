---
page_title: "cloudops_lb_target Resource - terraform-provider-cloudops"
subcategory: "Load Balancing"
description: |-
  A backend target (member) in a `cloudops_lb_backend_pool`.
---

# cloudops_lb_target (Resource)

A backend target (member) in a `cloudops_lb_backend_pool`. Provide either `server_id`
— the platform resolves the address from the server (public IPv4 for `external` load
balancers, Nebula mesh IP for `internal`) — or an explicit `ip_address`.

Changes are staged in the platform database and reach the running HAProxy on the next
config apply (see the `cloudops_load_balancer` caveats). There is no per-target GET
endpoint — the provider reads targets through the parent load balancer.

## Example Usage

```hcl
# Target a platform-managed server; the address is resolved from the LB type
resource "cloudops_lb_target" "web1" {
  lb_id     = cloudops_load_balancer.web.id
  pool_id   = cloudops_lb_backend_pool.web.id
  server_id = cloudops_server.web1.id
  port      = 8080
}

# Explicit address, custom weight, drained out of rotation
resource "cloudops_lb_target" "canary" {
  lb_id      = cloudops_load_balancer.web.id
  pool_id    = cloudops_lb_backend_pool.web.id
  ip_address = "10.20.0.15"
  port       = 8080
  weight     = 10
  enabled    = false
}
```

## Argument Reference

- `lb_id` (String, Required, **Forces replacement**) UUID of the load balancer that
  owns the pool.
- `pool_id` (String, Required, **Forces replacement**) UUID of the parent backend
  pool.
- `server_id` (String, Optional, **Forces replacement**) UUID of a tenant server
  to target. One of `server_id` or `ip_address` is required. Changing it forces
  a new target: the API only resolves a server's IP when a target is added, so
  an in-place swap would silently keep routing to the old server's address.
- `ip_address` (String, Optional) Target IP address. Computed from `server_id` when
  omitted.
- `port` (Number, Required) Target port (1-65535).
- `weight` (Number, Optional) Load-balancing weight (0-256, default `100`).
- `enabled` (Bool, Optional) Whether the target receives traffic. Defaults to
  `true`. Disabled targets are omitted from the rendered HAProxy config.

## Attribute Reference

- `id` (String) Target UUID.

## Import

Import uses the composite id `<lb_id>:<pool_id>:<target_id>`:

```sh
terraform import cloudops_lb_target.web1 <lb-uuid>:<pool-uuid>:<target-uuid>
```

## Caveats

- **Server-resolved addresses are frozen at create.** When only `server_id` is given,
  the backend resolves the IP once; it does not track later changes to the server's
  IP. If the server re-addresses, update or replace the target.
- **`enabled = false` is a two-step create.** The create API has no enabled flag
  (targets always start enabled), so the provider creates the target and immediately
  disables it with a follow-up update. There is a brief window where the target is in
  rotation. If the follow-up fails, the target is kept in state (still enabled) and
  the apply errors, so the next apply converges.
- **`server_id` cannot be unset.** The API's partial update skips null fields, so a
  target cannot be detached from its server in place. The provider fails the plan
  with an explicit error — replace the resource (`terraform apply -replace=...`) to
  switch to a bare `ip_address`.
- **Changes are staged.** Like all LB sub-resources, target changes are DB-only until
  the load balancer's configuration is applied.
