---
page_title: "cloudops_os_image Resource - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  Manages an OS image catalog entry.
---

# cloudops_os_image (Resource)

Manages an OS image catalog entry. Entries are referenced when creating
virtual machines (e.g. as the VM's `os_image`).

~> **This is pure catalog metadata.** The platform stores no image bytes for
these entries — there is no upload, URL, checksum, or size field. Registering
an entry only makes it selectable; the actual image must exist wherever the
hypervisor expects it.

## Example Usage

```terraform
resource "cloudops_os_image" "ubuntu_2404" {
  name         = "ubuntu-24.04-minimal"
  display_name = "Ubuntu 24.04 Minimal"
  os_variant   = "ubuntu"
  version      = "24.04"
  format       = "qcow2"
  min_disk_gb  = 10
  min_ram_mb   = 1024
}
```

## Argument Reference

- `name` (String, Required) — Machine name of the image (e.g.
  `ubuntu-24.04-minimal`). **Not unique server-side** — two entries may share
  a name.
- `display_name` (String, Required) — Human-readable name shown in the
  console.
- `os_type` (String, Optional) — OS type, free-form. Defaults to `linux`.
- `os_variant` (String, Optional) — OS variant/distribution, free-form.
  Defaults to `ubuntu`.
- `version` (String, Optional) — Version string. Defaults to `""`.
- `format` (String, Optional) — Image format, free-form (e.g. `qcow2`, `raw`,
  `iso`). Defaults to `qcow2`.
- `min_disk_gb` (Number, Optional) — Minimum disk size in GB.
- `min_ram_mb` (Number, Optional) — Minimum RAM in MB.

All arguments are updatable in place; nothing forces replacement.

## Attribute Reference

- `id` (String) — Image identifier (UUID).
- `created_at` (String) — Creation timestamp (ISO 8601). The API exposes no
  `updated_at` for this resource.

## Import

Because `name` is not unique, import must use the UUID:

```shell
terraform import cloudops_os_image.ubuntu_2404 9be1f8a0-1234-4cde-8f00-aa55bb66cc77
```

## Caveats

- Deleting an entry is a plain hard delete with no dependency guard — the API
  does not check whether VMs still reference the image.
- `min_disk_gb`/`min_ram_mb` are cleared by removing them from configuration
  (the provider sends an explicit `null`, which the API writes through).
