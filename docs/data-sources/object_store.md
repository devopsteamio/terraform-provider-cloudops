---
page_title: "cloudops_object_store Data Source - terraform-provider-cloudops"
subcategory: "Object Storage"
description: |-
  Look up an existing object store by `id` or `name`.
---

# cloudops_object_store (Data Source)

Look up an existing object store by `id` or `name`. The name lookup lists all stores
and filters client-side (the API has no name filter); store names are unique per
tenant, so the match is unambiguous.

Admin credentials are never exposed here — they are only returned once at create time
(see the `cloudops_object_store` resource).

## Example Usage

```hcl
data "cloudops_object_store" "artifacts" {
  name = "artifacts"
}

resource "cloudops_object_bucket" "logs" {
  object_store_id = data.cloudops_object_store.artifacts.id
  name            = "logs"
}

output "s3_endpoint" {
  value = data.cloudops_object_store.artifacts.endpoint_url
}
```

## Argument Reference

Exactly one of:

- `id` (String, Optional) Store UUID.
- `name` (String, Optional) Store name (unique per tenant).

## Attribute Reference

- `description` (String) Free-form description.
- `tier` (String) Size tier (`S`, `S_PLUS`, `M`, `L`).
- `region` (String) S3 signing region label.
- `status` (String) Lifecycle status (`provisioning`, `active`, `failed`).
- `endpoint_url` (String) S3 endpoint URL.
- `replication` (String) SeaweedFS replication policy.
- `filer_backend` (String) Filer metadata backend.
- `total_capacity_bytes` (Number) Raw cluster capacity.
- `used_bytes` (Number) Bytes currently used.
- `quota_bytes` (Number) Storage quota in bytes (null = unlimited).
- `capacity_alert_pct` (Number) Capacity alert threshold percent.
- `bucket_count` (Number) Number of buckets.
- `object_count` (Number) Number of objects.
- `created_at`, `updated_at` (String) Timestamps.
