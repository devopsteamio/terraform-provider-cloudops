---
page_title: "cloudops_ssh_key Resource - terraform-provider-cloudops"
subcategory: "Compute"
description: |-
  An SSH public key registered with the tenant, usable for server provisioning and VM access.
---

# cloudops_ssh_key (Resource)

An SSH public key registered with the tenant, usable for server provisioning and VM
access. Only the public half is imported — the private key never leaves your machine.

Server-side key *generation* (which returns a private key once) is intentionally not
supported by Terraform: the private key would be persisted in state. Generate keys
locally (or in the console) and import the public key.

## Example Usage

```hcl
resource "cloudops_ssh_key" "deploy" {
  key_name   = "terraform-deploy"
  public_key = file("~/.ssh/id_ed25519.pub")
}
```

## Argument Reference

- `key_name` (String, Required) Human-readable key name.
- `public_key` (String, Required) OpenSSH public key line
  (`ssh-ed25519 AAAA... comment`). RSA, Ed25519, and ECDSA keys are accepted.

## Attribute Reference

- `id` (String) Key UUID.
- `fingerprint` (String) SHA256 fingerprint computed by the platform.
- `tenant_id` (String) Owning tenant.

## Import

```sh
terraform import cloudops_ssh_key.deploy <key-uuid>
```
