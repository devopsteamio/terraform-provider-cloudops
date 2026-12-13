---
page_title: "cloudops_custom_domain Resource - terraform-provider-cloudops"
subcategory: "Domains and Certificates"
description: |-
  A custom domain attached to the tenant.
---

# cloudops_custom_domain (Resource)

A custom domain attached to the tenant. Creating the resource registers the domain in
`pending_verification` and returns the CNAME target to publish (`target_cname`).

**Verification is not automatic.** Publish a CNAME record from your domain to
`target_cname`, then trigger verification out-of-band via the tenant console or
`POST /api/custom-domains/{id}/verify`. A background loop re-verifies periodically and
flips the domain to `dns_failed` after 3 consecutive failures; the verify action recovers
it back to `verified`.

## Example Usage

```hcl
resource "cloudops_custom_domain" "app" {
  domain = "app.example.com"
}

# Publish the ownership CNAME with your DNS provider, e.g. Cloudflare:
resource "cloudflare_record" "app_cname" {
  zone_id = var.zone_id
  name    = "app"
  content = cloudops_custom_domain.app.target_cname
  type    = "CNAME"
}
```

## Argument Reference

- `domain` (String, Required, **forces replacement**) — Fully-qualified domain name,
  **lowercase**, 4-255 chars (letters, digits, hyphens, at least one dot).
  `*.cloud-ops.io` subdomains are rejected. The API normalizes input to lowercase, so
  the provider rejects uppercase configuration up front to keep state consistent.
  A duplicate domain fails with HTTP 409.

## Attribute Reference

- `id` (String) — Custom domain UUID.
- `tenant_id` (String) — Owning tenant.
- `verification_type` (String) — How ownership is verified (always `cname` today).
- `verification_value` (String) — The CNAME target to publish (same as `target_cname`).
- `target_cname` (String) — Publish a CNAME from `domain` to this value
  (`{tenant_id}.cloud-ops.io`).
- `status` (String) — `pending_verification` → `verified` (via the verify action) →
  `active`; `dns_failed` after repeated background re-verification failures.
- `status_message` (String) — Human-readable DNS failure reason, if any.
- `ssl_status` (String) — TLS provisioning status for the domain (starts `none`).
- `dns_check_failures` (Number) — Consecutive background re-verification failures.
- `last_verified_at` (String) — When ownership was last verified (RFC 3339), null if never.
- `created_at` / `updated_at` (String) — Timestamps.

## Caveats

- **No update endpoint.** The API cannot modify a custom domain — changing `domain`
  forces replacement (destroy + create), which resets verification.
- **`status`, `ssl_status`, and related fields transition out-of-band** (verify action,
  background re-verification, TLS automation). They are computed attributes: Terraform
  refreshes them silently and never reports drift on them. Do not gate other resources on
  `status` from the plan — read it after verification has actually happened.
- **Deletion is unguarded.** Destroying the resource hard-deletes the domain (HTTP 204)
  even if it is verified/active and serving traffic.

## Import

```shell
terraform import cloudops_custom_domain.app 4f1c2a9e-...-uuid
```

All attributes are readable, so imports round-trip completely.
