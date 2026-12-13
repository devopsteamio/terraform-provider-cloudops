---
page_title: "cloudops_bucket_replication Resource - terraform-provider-cloudops"
subcategory: "Object Storage"
description: |-
  A scheduled offsite replication target for a `cloudops_object_bucket` — mirrors the bucket to any S3-compatible endpoint.
---

# cloudops_bucket_replication (Resource)

A scheduled offsite replication target for a `cloudops_object_bucket` — mirrors the
bucket to any S3-compatible endpoint. The first run fires on the next server-side
reconcile tick after creation (when enabled).

~> `remote_secret_key` is **write-only**: it is sealed at rest and never returned by
the API. Terraform keeps the configured value in state (sensitive) and can rotate it
in place. `remote_access_key`, by contrast, is echoed back in plaintext by the API.

## Example Usage

```hcl
resource "cloudops_bucket_replication" "offsite" {
  bucket_id = cloudops_object_bucket.assets.id
  name      = "b2-mirror"

  remote_endpoint   = "https://s3.us-west-004.backblazeb2.com"
  remote_bucket     = "acme-assets-mirror"
  remote_region     = "us-west-004"
  remote_access_key = var.b2_key_id
  remote_secret_key = var.b2_application_key # sensitive, write-only

  schedule = "daily"
  enabled  = true
}
```

## Argument Reference

- `bucket_id` (String, Required, **Forces replacement**) Source bucket UUID.
- `name` (String, Required, **Forces replacement**) Target name (unique per bucket).
- `remote_endpoint` (String, Required, **Forces replacement**) Remote S3 endpoint URL.
- `remote_bucket` (String, Required, **Forces replacement**) Remote bucket name.
- `remote_region` (String, Optional, **Forces replacement**) Remote S3 signing region.
  Defaults to `us-east-1`.
- `remote_access_key` (String, Required, **Forces replacement**) Remote S3 access key
  id (echoed back by the API in plaintext).
- `remote_secret_key` (String, Required, **Sensitive**) Remote S3 secret key.
  Write-only — never returned by the API. The only credential field that updates in
  place: changing it rotates the sealed secret.
- `schedule` (String, Optional) `hourly`, `daily`, or `weekly`. Defaults to `daily`.
  Updatable in place.
- `enabled` (Bool, Optional) Whether scheduled runs fire. Defaults to `true`.
  Updatable in place.

## Attribute Reference

- `id` (String) Replication target UUID.
- `tenant_id` (String) Owning tenant.
- `last_run_at` (String) When the last replication job launched.
- `last_run_status` (String) Status of the last launch (`ok` = launched, **not**
  completed).
- `last_run_message` (String) Detail for the last launch.
- `created_at`, `updated_at` (String) Timestamps.

## Import

Replication targets use a composite import id: `<bucket_id>:<target_id>`.

```sh
terraform import cloudops_bucket_replication.offsite <bucket-uuid>:<target-uuid>
```

Because `remote_secret_key` cannot be read back, the first apply after an import
re-sends the configured secret via an in-place update (this shows as a change on
`remote_secret_key`).

## Caveats

- **`last_run_status = "ok"` means the last job *launched*, not that it completed.**
  Check the platform's job/console views for actual transfer results.
- **Runs are tick-driven.** Replication fires on the server-side reconcile schedule
  (`hourly`/`daily`/`weekly`); a newly created enabled target replicates for the first
  time on the next tick, not synchronously with `terraform apply`.
- **Only `schedule`, `enabled`, and `remote_secret_key` update in place.** Every other
  attribute (endpoint, bucket, region, access key, name) forces replacement of the
  target.
- The remote secret lives in Terraform state (sensitive) since the API never echoes
  it — protect your state accordingly.
