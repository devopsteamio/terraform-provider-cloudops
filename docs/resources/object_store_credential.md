---
page_title: "cloudops_object_store_credential Resource - terraform-provider-cloudops"
subcategory: "Object Storage"
description: |-
  An S3 access key pair for a `cloudops_object_store`.
---

# cloudops_object_store_credential (Resource)

An S3 access key pair for a `cloudops_object_store`.

~> `secret_key` is **returned only once**, at create time. Terraform captures it into
state (marked sensitive); it is not recoverable afterwards — an imported credential has
a null `secret_key`.

Every attribute is immutable — **any change forces replacement**, and a replacement
mints a *new* access key. To keep the access key while replacing the secret, use the
API's rotate action out-of-band, then re-import.

## Example Usage

```hcl
resource "cloudops_object_store_credential" "ci" {
  object_store_id = cloudops_object_store.artifacts.id
  name            = "ci-uploader"
  service_account = true

  scope = [
    {
      bucket      = cloudops_object_bucket.assets.name
      permissions = ["read", "write", "list"]
    }
  ]

  expires_at = "2027-01-01T00:00:00Z"
}

output "ci_access_key" {
  value = cloudops_object_store_credential.ci.access_key
}

output "ci_secret_key" {
  value     = cloudops_object_store_credential.ci.secret_key
  sensitive = true
}
```

## Argument Reference

All arguments are immutable (**force replacement**):

- `object_store_id` (String, Required, **Forces replacement**) Parent object store
  UUID.
- `name` (String, Required, **Forces replacement**) Credential name (1-255 chars; the
  API does not enforce uniqueness).
- `service_account` (Bool, Optional, **Forces replacement**) Mark as a service account
  key. Defaults to `false`.
- `scope` (List of Object, Optional, **Forces replacement**) Bucket/permission
  restrictions. Omit for full access. Each entry supports:
  - `bucket` (String, Required) Bucket name the scope applies to (`*` for all).
  - `permissions` (List of String, Required) Granted permissions for that bucket.
    Free-form strings (typically `read`, `write`, `list`, `delete`); the API does not
    validate them.
- `expires_at` (String, Optional, **Forces replacement**) RFC 3339 expiry timestamp.

## Attribute Reference

- `id` (String) Credential UUID.
- `access_key` (String) Generated S3 access key id (`AKIA...`).
- `secret_key` (String, **Sensitive**) Generated S3 secret key. **Returned only once,
  at create time** — stored in Terraform state (sensitive); null on imported
  credentials.
- `owner` (String) Creator's email.
- `status` (String) Credential status (`active`).
- `last_used_at` (String) Last time the key authenticated.
- `created_at`, `updated_at` (String) Timestamps.

## Import

Credentials use a composite import id: `<object_store_id>:<credential_id>`.

```sh
terraform import cloudops_object_store_credential.ci <store-uuid>:<credential-uuid>
```

The `secret_key` cannot be read back and is null after import.

## Caveats

- **New keys may not be live immediately (Phase 1).** The SeaweedFS identities config
  is only regenerated on the next provisioning run, so a freshly created credential
  may not authenticate on the live S3 endpoint right away.
- **Rotation is not modeled.** Changing any argument replaces the credential and mints
  a new access key. To rotate only the secret (keeping the access key), call the API's
  rotate action directly, then re-import the credential.
- **Timestamp normalization.** The API may echo `expires_at` with a different UTC
  offset spelling than configured; the provider treats values denoting the same
  instant as equal, so no spurious diff appears.
- Credential names are not unique-enforced by the API; scope permissions are free-form
  and unvalidated.
