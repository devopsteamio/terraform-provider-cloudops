---
page_title: "cloudops_ssl_certificates Data Source - terraform-provider-cloudops"
subcategory: "Domains and Certificates"
description: |-
  All TLS certificates in the tenant certificate store, newest first (`created_at` descending).
---

# cloudops_ssl_certificates (Data Source)

All TLS certificates in the tenant certificate store, newest first (`created_at`
descending). The API offers no server-side filtering — filter client-side with a `for`
expression.

List items never include PEM material (`cert_pem`/`chain_pem`); use the
`cloudops_ssl_certificate` resource or `GET /api/ssl-certificates/{id}` for the PEMs.

## Example Usage

```hcl
data "cloudops_ssl_certificates" "all" {}

# Client-side filtering: certificates expiring within 30 days
locals {
  expiring = [
    for c in data.cloudops_ssl_certificates.all.certificates : c.name
    if c.is_expiring_soon
  ]
}

output "expiring_certificates" {
  value = local.expiring
}
```

## Attribute Reference

- `certificates` (List of Object) — Every certificate in the tenant. Each object has:
  - `id` (String) — Certificate UUID.
  - `tenant_id` (String) — Owning tenant.
  - `name` (String) — Certificate name (unique per tenant).
  - `domain` (String) — Primary domain (CN).
  - `sans` (List of String) — Subject Alternative Names (null when empty).
  - `cert_type` (String) — Raw API type: `self_signed`, `uploaded`, or `letsencrypt`
    (note: the `cloudops_ssl_certificate` resource calls the second one `upload`).
  - `status` (String) — `active`, `validation_pending`, `error`, ...
  - `status_message` (String) — Human-readable status detail.
  - `issuer` (String) — Certificate issuer.
  - `not_before` / `not_after` (String) — Validity window (RFC 3339).
  - `auto_renew` (Bool) — Whether the certificate auto-renews (Let's Encrypt only).
  - `challenge_type` (String) — `dns-01`/`http-01`, null for non-ACME.
  - `http_challenge_lb_id` (String) — Load balancer serving `http-01` tokens, if any.
  - `contact_email` (String) — ACME account contact email, null for non-ACME.
  - `acme_provider` (String) — `letsencrypt` or `letsencrypt_staging`, null for non-ACME.
  - `days_until_expiry` (Number) — Days until `not_after` (server-computed).
  - `is_expiring_soon` (Bool) — Expires within 30 days.
  - `is_expired` (Bool) — Past `not_after`.
  - `challenges` (List of Object) — ACME validation challenges (empty for non-ACME);
    same shape as on the `cloudops_ssl_certificate` resource.
  - `created_at` / `updated_at` (String) — Timestamps.
