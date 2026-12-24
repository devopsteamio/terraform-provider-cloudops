---
page_title: "cloudops_lb_listener Resource - terraform-provider-cloudops"
subcategory: "Load Balancing"
description: |-
  A frontend listener (port + protocol) on a `cloudops_load_balancer`.
---

# cloudops_lb_listener (Resource)

A frontend listener (port + protocol) on a `cloudops_load_balancer`. Traffic that no
`cloudops_lb_rule` matches is sent to the listener's `default_pool_id`.

Changes are staged in the platform database and reach the running HAProxy on the next
config apply (see the `cloudops_load_balancer` caveats). There is no per-listener GET
endpoint — the provider reads listeners through the parent load balancer.

## Example Usage

```hcl
resource "cloudops_lb_listener" "http" {
  lb_id           = cloudops_load_balancer.web.id
  name            = "http"
  port            = 80
  protocol        = "HTTP"
  default_pool_id = cloudops_lb_backend_pool.web.id
}

# HTTPS terminating TLS with a managed certificate
resource "cloudops_lb_listener" "https" {
  lb_id              = cloudops_load_balancer.web.id
  name               = "https"
  port               = 443
  protocol           = "HTTPS"
  ssl_certificate_id = cloudops_ssl_certificate.web.id
  default_pool_id    = cloudops_lb_backend_pool.web.id

  max_connections = 20000
  rate_limit_rps  = 500
  rate_limit_burst = 1000
}
```

## Argument Reference

- `lb_id` (String, Required, **Forces replacement**) UUID of the parent load balancer.
- `name` (String, Required) Listener name (rendered into the HAProxy frontend name).
- `port` (Number, Required, **Forces replacement**) Bind port (1-65535, unique per
  load balancer). The API cannot change a listener's port, so changing it replaces
  the listener.
- `protocol` (String, Required, **Forces replacement**) `HTTP`, `HTTPS`, or `TCP`.
  Not updatable. `HTTPS` requires either `ssl_certificate_id` or `ssl_cert` +
  `ssl_key`.
- `default_pool_id` (String, Required) UUID of the backend pool that receives traffic
  not matched by any rule.
- `ssl_certificate_id` (String, Optional) UUID of a managed SSL certificate
  (preferred over inline `ssl_cert`/`ssl_key`). See the create-quirk caveat below.
- `ssl_cert` (String, Optional, **Sensitive**) Inline PEM certificate (chain) for
  HTTPS. Write-only: the API seals it at rest and never returns it, so Terraform
  cannot detect out-of-band changes to it.
- `ssl_key` (String, Optional, **Sensitive**) Inline PEM private key for HTTPS.
  Write-only and sealed at rest — never returned by the API.
- `max_connections` (Number, Optional) Maximum concurrent connections (1-1000000).
- `rate_limit_rps` (Number, Optional) Requests-per-second rate limit (HTTP/HTTPS
  only).
- `rate_limit_burst` (Number, Optional) Burst allowance for the rate limit.

## Attribute Reference

- `id` (String) Listener UUID.
- `has_tls` (Bool) Whether the listener terminates TLS (protocol == `HTTPS`).

## Import

Import uses the composite id `<lb_id>:<listener_id>`:

```sh
terraform import cloudops_lb_listener.https <lb-uuid>:<listener-uuid>
```

`ssl_cert` and `ssl_key` are write-only and cannot be imported; if the configuration
sets them, the first apply after import re-sends them (an in-place update). A
configuration that leaves them out imports a listener with inline TLS with no change
(its certificate and key stay as they are): that is how the CloudOps console's
configuration export writes such a listener, with a comment saying so.

## Caveats

- **`ssl_certificate_id` at create is a two-step apply.** The backend's add-listener
  endpoint silently drops `ssl_certificate_id` (it does accept inline
  `ssl_cert`/`ssl_key`), so the provider creates the listener and attaches the managed
  certificate with an immediate follow-up update. If that follow-up fails, the
  listener is kept in state (without the certificate) and the apply errors, so the
  next apply converges.
- **Optional fields cannot be unset.** The API's partial update skips null fields, so
  `ssl_cert`, `ssl_key`, `ssl_certificate_id`, `max_connections`, `rate_limit_rps`,
  and `rate_limit_burst` can never be cleared back to null in place. The provider
  fails the plan with an explicit error instead of silently keeping the old value —
  set a different value, or replace the resource
  (`terraform apply -replace=...`).
- **Write-only TLS material.** `ssl_cert`/`ssl_key` are never returned by the API;
  state keeps the last values Terraform applied. Rotating them out-of-band is
  invisible to Terraform until the config changes.
- **Changes are staged.** Like all LB sub-resources, listener changes are DB-only
  until the load balancer's configuration is applied.
