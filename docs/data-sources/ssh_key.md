---
page_title: "cloudops_ssh_key Data Source - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  Look up an existing SSH key by `id` or `key_name`.
---

# cloudops_ssh_key (Data Source)

Look up an existing SSH key by `id` or `key_name`.

## Example Usage

```hcl
data "cloudops_ssh_key" "deploy" {
  key_name = "terraform-deploy"
}
```

## Argument Reference

Exactly one of:

- `id` (String, Optional) Key UUID.
- `key_name` (String, Optional) Key name (first match wins; names are not
  guaranteed unique — prefer `id` when ambiguous).

## Attribute Reference

- `public_key` (String) OpenSSH public key line.
- `fingerprint` (String) SHA256 fingerprint.
