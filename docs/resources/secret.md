---
page_title: "cloudops_secret Resource - terraform-provider-cloudops"
subcategory: "Secrets"
description: |-
  Manages an encrypted key-value secret in the tenant secret store.
---

# cloudops_secret (Resource)

Manages an encrypted key-value secret in the tenant secret store. Values are
encrypted at rest server-side (Fernet, domain-separated field key) and are
returned decrypted only on single-secret reads, which the provider uses for
full drift detection on the value.

~> **All secret operations require the org `admin` role** — including reads.
The API token used by the provider must belong to an org admin (or owner), or
every plan/apply touching a `cloudops_secret` fails with 403.

~> **The secret value is stored in the Terraform state** (marked sensitive).
Protect your state backend accordingly.

## Example Usage

```terraform
resource "cloudops_secret" "db_password" {
  key         = "db-password"
  value       = var.db_password
  description = "Primary PostgreSQL password"
}
```

## Argument Reference

- `key` (String, Required) — Secret key. Unique per tenant (enforced by the
  API and a DB constraint); a duplicate key fails with 400. **Changing `key`
  forces replacement** — the API cannot rename a secret. Leading/trailing
  whitespace is rejected at plan time (the API would silently trim it).
- `value` (String, Required, Sensitive) — The secret value. Must be non-empty.
  Updatable in place.
- `description` (String, Optional) — Free-form description. See the caveat
  below about clearing it.

## Attribute Reference

- `id` (String) — Secret identifier (UUID).
- `created_at` (String) — Creation timestamp (ISO 8601).

## Import

Secrets are imported by UUID (the API has no lookup-by-key endpoint; find the
UUID via `GET /api/secrets/` or the console):

```shell
terraform import cloudops_secret.db_password 4f6c0f0e-6f3a-4a19-9d0e-2f9d3f2b1c11
```

The import reads the decrypted value from the API, so the imported state is
complete — no follow-up apply is needed.

## Caveats

- **Description cannot be cleared.** The API treats a null `description` as
  "no change", so removing the attribute from configuration keeps the last
  value on the server (and in state) rather than unsetting it. To effectively
  clear it, set `description = ""`.
- The list endpoint never returns values; the provider always reads the
  single-secret endpoint (`GET /api/secrets/{id}`), which returns the
  decrypted value — out-of-band value changes are detected as drift.
- Deletes are immediate hard deletes with no soft-delete or recovery.
