---
page_title: "cloudops_os_images Data Source - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  Lists all OS image catalog entries in the tenant, ordered by display name.
---

# cloudops_os_images (Data Source)

Lists all OS image catalog entries in the tenant, ordered by display name.

The API offers no server-side filtering, so narrow the result with Terraform
expressions. Image `name` is not unique server-side — a name-based lookup can
match more than one entry.

## Example Usage

```terraform
data "cloudops_os_images" "all" {}

# Pick the Ubuntu 24.04 entry (fails at plan time if not exactly one match):
locals {
  ubuntu_2404 = one([
    for img in data.cloudops_os_images.all.images :
    img if img.os_variant == "ubuntu" && img.version == "24.04"
  ])
}

resource "cloudops_virtual_machine" "web" {
  # ...
  os_image = local.ubuntu_2404.name
}
```

## Argument Reference

This data source has no arguments.

## Attribute Reference

- `images` (List of Object) — All OS images in the tenant catalog. Each
  object has:
  - `id` (String) — Image identifier (UUID).
  - `name` (String) — Machine name of the image.
  - `display_name` (String) — Human-readable name.
  - `os_type` (String) — OS type (e.g. `linux`).
  - `os_variant` (String) — OS variant/distribution (e.g. `ubuntu`).
  - `version` (String) — Version string (may be empty).
  - `format` (String) — Image format (e.g. `qcow2`).
  - `min_disk_gb` (Number) — Minimum disk size in GB, if declared.
  - `min_ram_mb` (Number) — Minimum RAM in MB, if declared.
  - `created_at` (String) — Creation timestamp (ISO 8601).

## Notes

- These are pure catalog metadata entries — the platform stores no image
  bytes (no URL/checksum/size attributes exist).
- Listing requires any authenticated org role (viewer or higher).
