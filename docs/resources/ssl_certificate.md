---
page_title: "cloudops_ssl_certificate Resource - terraform-provider-cloudops"
subcategory: "Domains and Certificates"
description: |-
  A TLS certificate in the tenant certificate store, usable by load balancer listeners.
---

# cloudops_ssl_certificate (Resource)

A TLS certificate in the tenant certificate store, usable by load balancer listeners.
The required `type` attribute selects how the certificate is obtained:

- `self_signed` — an RSA-2048 certificate generated server-side (active immediately).
- `upload` — bring your own certificate and private key; metadata (`domain`, `sans`,
  `issuer`, validity) is parsed from `cert_pem` server-side.
- `letsencrypt` — an ACME order against Let's Encrypt; created in `validation_pending`
  with the challenges you must publish.

The private key is sealed server-side and **never returned by the API** — this resource
cannot export it (unlike `hashicorp/tls`).

## Example Usage

### Self-signed

```hcl
resource "cloudops_ssl_certificate" "internal" {
  type   = "self_signed"
  name   = "internal-web"
  domain = "web.internal.example.com"
  sans   = ["api.internal.example.com", "10.0.0.10"]
  days   = 730
}
```

### Upload (bring your own)

```hcl
resource "cloudops_ssl_certificate" "byo" {
  type      = "upload"
  name      = "corp-wildcard"
  cert_pem  = file("${path.module}/certs/wildcard.crt")
  key_pem   = file("${path.module}/certs/wildcard.key") # write-only, sensitive
  chain_pem = file("${path.module}/certs/intermediate.crt")
}
```

### Let's Encrypt (DNS-01)

```hcl
resource "cloudops_ssl_certificate" "le" {
  type           = "letsencrypt"
  name           = "public-web"
  domain         = "www.example.com"
  contact_email  = "ops@example.com"
  challenge_type = "dns-01"
}

# Publish the ACME TXT record with your DNS provider, e.g. Cloudflare:
resource "cloudflare_record" "acme" {
  count   = length(cloudops_ssl_certificate.le.challenges)
  zone_id = var.zone_id
  name    = cloudops_ssl_certificate.le.challenges[count.index].dns_record_name
  content = cloudops_ssl_certificate.le.challenges[count.index].dns_record_value
  type    = "TXT"
}
```

## Argument Reference

- `type` (String, Required, **forces replacement**) — `self_signed`, `upload`, or `letsencrypt`.
- `name` (String, Required, **forces replacement**) — Certificate name, unique per tenant
  (1-255 chars, `^[a-zA-Z0-9_.-]+$`). A duplicate name fails with an API error.
- `domain` (String, Optional/Computed, **forces replacement**) — Primary domain (CN).
  **Required** for `self_signed` and `letsencrypt`; must **not** be set for `upload`
  (it is parsed from `cert_pem`).
- `sans` (List of String, Optional/Computed, **forces replacement**) — Subject Alternative
  Names. Input for `self_signed` (IP entries become IPAddress SANs) and `letsencrypt`
  (IP entries are silently dropped from the ACME order); parsed from the certificate for
  `upload`. The API stores an empty list as null.
- `days` (Number, Optional, **forces replacement**) — Validity in days for `self_signed`
  (1-3650, API default 365). Create-only: never echoed by the API, so the configured value
  is kept in state and the attribute is empty after import.
- `cert_pem` (String, Optional/Computed, **forces replacement**) — Certificate PEM.
  **Required** for `upload`; computed for the other types (null for `letsencrypt` until
  validation completes).
- `key_pem` (String, Optional, Sensitive, **forces replacement**) — Private key PEM for
  `upload`; must match `cert_pem`'s public key. **Write-only**: sealed server-side and never
  returned by any endpoint. See the caveats below.
- `chain_pem` (String, Optional/Computed, **forces replacement**) — Intermediate chain PEM.
  Optional input for `upload`; computed for `letsencrypt` after finalization.
- `contact_email` (String, Optional/Computed, **forces replacement**) — ACME account email.
  **Required** for `letsencrypt`; must not be set otherwise.
- `challenge_type` (String, Optional/Computed, **forces replacement**) — `dns-01` or
  `http-01`. **Required** for `letsencrypt`; must not be set otherwise.
- `http_challenge_lb_id` (String, Optional/Computed, **forces replacement**) — Load balancer
  UUID that serves `http-01` challenge tokens (only meaningful with
  `challenge_type = "http-01"`).
- `use_staging` (Bool, Optional, **forces replacement**) — Use the Let's Encrypt staging
  directory (API default `false`). Create-only: not echoed by the API (reflected via
  `acme_provider`), empty after import.
- `auto_renew` (Bool, Optional/Computed, **forces replacement**) — Auto-renew before expiry
  (`letsencrypt` only; API default `true`, always `false` for other types). There is no API
  to toggle it after creation, so changing it replaces the certificate. Only `http-01`
  certificates renew unattended; `dns-01` renewal requires manual DNS changes.

## Attribute Reference

- `id` (String) — Certificate UUID.
- `tenant_id` (String) — Owning tenant.
- `status` (String) — `active` immediately for `self_signed`/`upload`;
  `validation_pending` → `active`/`error` for `letsencrypt`.
- `status_message` (String) — Human-readable status detail (e.g. ACME failure reason).
- `issuer` (String) — Certificate issuer.
- `not_before` / `not_after` (String) — Validity window (RFC 3339); null for `letsencrypt`
  until finalized.
- `acme_provider` (String) — `letsencrypt` or `letsencrypt_staging`; null for non-ACME.
- `days_until_expiry` (Number) — Days until `not_after` (server-computed, changes over time).
- `is_expiring_soon` (Bool) — Expires within 30 days.
- `is_expired` (Bool) — Past `not_after`.
- `challenges` (List of Object) — ACME validation challenges (`letsencrypt` only). Each has:
  `id`, `certificate_id`, `challenge_type`, `identifier`, `status` (`pending`/`valid`/`invalid`),
  `dns_record_name`, `dns_record_value` (publish as a TXT record for `dns-01`), `http_path`,
  `http_content` (for `http-01`), `verified_at`, `created_at`, `updated_at`.
- `created_at` / `updated_at` (String) — Timestamps.

## Caveats

- **No update endpoint.** The API cannot modify a certificate — every input change forces
  replacement (destroy + create). Rotating an uploaded certificate means creating a new one,
  repointing listeners, and destroying the old one.
- **Let's Encrypt verify/renew are not modeled.** Creating a `letsencrypt` certificate only
  places the ACME order; the resource completes with `status = "validation_pending"`. After
  publishing the challenge records from `challenges`, complete validation out-of-band via the
  tenant console or `POST /api/ssl-certificates/{id}/verify` (the platform then finalizes the
  certificate). Renewal (`POST /api/ssl-certificates/{id}/renew`) issues a fresh order with new
  challenges under the same id. Both mutate `status`, `cert_pem`, `chain_pem`, `not_before`,
  `not_after` outside Terraform — these are computed attributes and refresh silently without
  drift errors.
- **`key_pem` is write-only.** Terraform keeps the configured value in state (marked
  sensitive) but cannot detect server-side drift on the key.
- **Deletion is guarded.** Deleting a certificate attached to a load balancer listener fails
  with `400 ... Detach first.` — remove or repoint the listener before destroying.
- **Duplicate names return HTTP 400** (not 409).

## Import

```shell
terraform import cloudops_ssl_certificate.byo 4f1c2a9e-...-uuid
```

After import, `days` (self-signed), `use_staging` (Let's Encrypt), and `key_pem` (upload)
are empty because the API never returns them. If your configuration sets them, the next plan
proposes a **replacement** (they force replacement and cannot be reconciled). For imported
`upload` certificates, either accept the one-time replacement or add
`lifecycle { ignore_changes = [key_pem] }` (which also suppresses future key rotations via
configuration).
