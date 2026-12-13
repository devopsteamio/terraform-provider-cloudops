---
page_title: "cloudops_custom_domains Data Source - terraform-provider-cloudops"
subcategory: "Domains and Certificates"
description: |-
  All custom domains registered for the tenant, newest first (`created_at` descending).
---

# cloudops_custom_domains (Data Source)

All custom domains registered for the tenant, newest first (`created_at` descending).
The API offers no server-side filtering — look a domain up client-side with a `for`
expression.

## Example Usage

```hcl
data "cloudops_custom_domains" "all" {}

# Client-side lookup by name
locals {
  app_domain = one([
    for d in data.cloudops_custom_domains.all.domains : d
    if d.domain == "app.example.com"
  ])
}

output "app_domain_status" {
  value = local.app_domain.status
}
```

## Attribute Reference

- `domains` (List of Object) — Every custom domain in the tenant. Each object has:
  - `id` (String) — Custom domain UUID.
  - `tenant_id` (String) — Owning tenant.
  - `domain` (String) — Fully-qualified domain name (lowercase).
  - `verification_type` (String) — How ownership is verified (always `cname` today).
  - `verification_value` (String) — The CNAME target to publish (same as `target_cname`).
  - `target_cname` (String) — CNAME target proving ownership.
  - `status` (String) — `pending_verification`, `verified`, `active`, or `dns_failed`.
  - `status_message` (String) — Human-readable DNS failure reason, if any.
  - `ssl_status` (String) — TLS provisioning status for the domain.
  - `dns_check_failures` (Number) — Consecutive background re-verification failures.
  - `last_verified_at` (String) — When ownership was last verified (RFC 3339), null if never.
  - `created_at` / `updated_at` (String) — Timestamps.
