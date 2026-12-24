---
page_title: "cloudops_object_bucket Resource - terraform-provider-cloudops"
subcategory: "Object Storage"
description: |-
  An S3 bucket inside a `cloudops_object_store`.
---

# cloudops_object_bucket (Resource)

An S3 bucket inside a `cloudops_object_store`. The parent store must be `active`.

~> `versioning_enabled` and `public_read` are **declarative intent** recorded in
the platform's metadata: they are not yet enforced on the SeaweedFS data plane
(Phase 1). The live S3 bucket create/delete calls are best-effort — a data-plane
outage does not fail the API call. `lifecycle_rules` ARE applied on the store (see
below).

## Example Usage

```hcl
resource "cloudops_object_bucket" "assets" {
  object_store_id = cloudops_object_store.artifacts.id
  name            = "assets"

  versioning_enabled = true
  storage_class      = "standard"
  quota_bytes        = 100 * 1024 * 1024 * 1024 # 100 GiB

  tags = {
    team = "web"
  }

  lifecycle_rules = jsonencode([
    {
      id              = "expire-tmp"
      prefix          = "tmp/"
      expiration_days = 7
    }
  ])
}
```

## Argument Reference

- `object_store_id` (String, Required, **Forces replacement**) Parent object store
  UUID.
- `name` (String, Required, **Forces replacement**) Bucket name (3-63 chars,
  `^[a-z0-9][a-z0-9.-]*[a-z0-9]$`, unique per store).
- `versioning_enabled` (Bool, Optional) Object versioning intent (see Phase-1 note
  above). Defaults to `false`.
- `encryption_enabled` (Bool, Optional, **Forces replacement**) Encryption at rest.
  Defaults to `true`.
- `public_read` (Bool, Optional) Anonymous read intent (see Phase-1 note above).
  Defaults to `false`.
- `storage_class` (String, Optional) `standard` or `cold`. Defaults to `standard`.
- `quota_bytes` (Number, Optional) Bucket quota in bytes. **Cannot be unset**: the API
  treats null as "leave unchanged", so removing it from configuration after it was set
  is rejected by the provider — keep a value or recreate the bucket.
- `tags` (Map of String, Optional) Free-form string tags. Omit the attribute instead
  of passing an empty map (null and empty are equivalent on the API side).
- `lifecycle_rules` (String, Optional) Lifecycle rules as a JSON array of objects —
  use `jsonencode([...])`. Each object is `{id?, prefix?, expiration_days}` with
  `expiration_days` from 1 to 255; anything else (multipart abort, transitions,
  dates, unknown keys) is refused with a 422. The rules are applied on the object
  store before they are saved, and expire objects **written after** the rule is
  set — objects already in the bucket are not expired. `[]` clears them.

## Attribute Reference

- `id` (String) Bucket UUID.
- `owner` (String) Creator's email.
- `size_bytes` (Number) Bytes stored (synced by the metrics collector).
- `object_count` (Number) Object count (synced by the metrics collector). Deletion is
  refused while this is non-zero.
- `created_at`, `updated_at` (String) Timestamps.

## Import

Buckets use a composite import id: `<object_store_id>:<bucket_id>`.

```sh
terraform import cloudops_object_bucket.assets <store-uuid>:<bucket-uuid>
```

An import reads `lifecycle_rules` as the JSON the API answers, keys sorted. To import with
no change, write the rules with `jsonencode([...])` naming exactly the keys each stored rule
has (for example `{ id = "expire-30d", expiration_days = 30 }` for a rule with no prefix),
which is what the CloudOps console's configuration export writes.

## Caveats

- **`lifecycle_rules` is a two-step create.** The create API does not accept them, so
  the provider creates the bucket and applies the rules with an immediate follow-up
  update. If the follow-up fails (for example the store has not created the bucket
  yet, or is unreachable — the API answers 503 and saves nothing), the bucket is kept
  in state (without rules) and the apply errors, so the next apply converges.
- **Buckets must be emptied before deletion.** The API refuses to delete a bucket
  while `object_count` is non-zero; `terraform destroy` fails until the objects are
  removed out-of-band.
- **Intent vs. enforcement (Phase 1).** `versioning_enabled` and `public_read` are
  recorded but not enforced on the SeaweedFS data plane yet, and the live S3-bucket
  create/delete calls are best-effort. `lifecycle_rules` are enforced (filer TTL on
  SeaweedFS 3.71, stamped on each object at write time).
- `quota_bytes` can never be cleared back to null once set; the provider rejects the
  attempt.
- An update that leaves `lifecycle_rules` as they are (a tag or quota change) does not
  fail when the object store is down or not active; only a change to the rules needs
  the store. If a failed rule change left the store holding something else, the API
  records what it holds, and the next plan shows the difference.
- The provider preserves your `lifecycle_rules` JSON formatting in state as long as it
  is semantically equal to what the API stores (key order and whitespace do not cause
  diffs).
