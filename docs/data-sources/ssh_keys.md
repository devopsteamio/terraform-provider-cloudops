---
page_title: "cloudops_ssh_keys Data Source - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  Lists every SSH key registered in the tenant, most recently created first.
---

# cloudops_ssh_keys (Data Source)

Lists every SSH key registered in the tenant, most recently created first.

The API offers no server-side filtering (no `?name=` or `?fingerprint=`), so
narrow the result with Terraform expressions, or use the singular
`cloudops_ssh_key` data source for a by-id/by-name lookup with full detail.

## Example Usage

```terraform
data "cloudops_ssh_keys" "all" {}

# Keys that have a stored private half (usable by platform playbooks):
locals {
  deployable_keys = [
    for k in data.cloudops_ssh_keys.all.keys : k if k.has_private_key
  ]
}

output "fingerprints" {
  value = data.cloudops_ssh_keys.all.keys[*].fingerprint
}
```

## Argument Reference

This data source has no arguments.

## Attribute Reference

- `keys` (List of Object) — All SSH keys in the tenant. Each object has:
  - `id` (String) — Key identifier (UUID).
  - `key_name` (String) — Human-readable key name.
  - `public_key` (String) — OpenSSH public key line.
  - `fingerprint` (String) — SHA256 fingerprint computed by the platform.
  - `has_private_key` (Boolean) — Whether the platform holds the private half
    (server-generated keys, or imported/completed keys with private material).

## Notes

- This is the brief list representation — it omits the vestigial `awx_credential_id`
  (a leftover of the decommissioned AWX controller, always null),
  `tenant_id`, and timestamps. For those, look the key up by id with the
  singular `cloudops_ssh_key` data source.
- Listing requires any authenticated org role (viewer or higher).
