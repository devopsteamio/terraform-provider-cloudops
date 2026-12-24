---
page_title: "cloudops_marketplace_ssh_key Resource - terraform-provider-cloudops"
subcategory: "Marketplace"
description: |-
  A provider SSH key: the key the platform logs in to your marketplace servers with.
---

# cloudops_marketplace_ssh_key (Resource)

A provider SSH key on the control plane: the key the platform logs in to your
marketplace servers with. Listings reference it by id
([`cloudops_marketplace_listing`](marketplace_listing.md)`.ssh_key_id`). Authenticates
with the org API token (`control_plane_token`); creating or deleting a key needs a
token with **Change listings** ticked.

By default the server **generates** the key pair and keeps the private half: it is
never answered to an API token, so it never reaches Terraform state. Install the
returned `public_key` in the server's `~/.ssh/authorized_keys`.

To use a key you already have, pass it through the write-only `private_key_wo`
argument (Terraform 1.11 or later): it is sent once when the key is created and is
never stored in the plan or the state.

Keys cannot be changed in place; changing any argument replaces the key. Listings
created from a key keep their own encrypted copy, so replacing or deleting the key
does not break them.

## Example Usage

```terraform
# Server-generated (recommended)
resource "cloudops_marketplace_ssh_key" "listing" {
  name = "marketplace-login"
}

output "authorized_key" {
  value = cloudops_marketplace_ssh_key.listing.public_key
}

# Import an existing private key without storing it in state
variable "listing_private_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "cloudops_marketplace_ssh_key" "existing" {
  name                   = "existing-login"
  private_key_wo         = var.listing_private_key
  private_key_wo_version = 1
}
```

## Argument Reference

- `name` (String, Required) Key name.
- `private_key_wo` (String, Optional, Sensitive, Write-only) Private key to import instead of
  letting the server generate one.
- `private_key_wo_version` (Number, Optional) Change it to import a new `private_key_wo`
  (replaces the key).

## Attribute Reference

- `id` (String) Key identifier.
- `public_key` (String) OpenSSH public key line.
- `fingerprint` (String) SHA256 fingerprint.
- `created_at` (String) Creation time (RFC 3339).

## Import

```sh
terraform import cloudops_marketplace_ssh_key.listing <key-id>
```
