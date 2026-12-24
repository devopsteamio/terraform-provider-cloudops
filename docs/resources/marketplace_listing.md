---
page_title: "cloudops_marketplace_listing Resource - terraform-provider-cloudops"
subcategory: "Marketplace"
description: |-
  A server your organization lists on the CloudOps marketplace, managed with an org API token.
---

# cloudops_marketplace_listing (Resource)

A server your organization lists on the CloudOps marketplace. Listings live on the
control plane, not in a tenant: the resource authenticates with an **org API token**
(`control_plane_token`, `cpt_…`) and needs no tenant `endpoint` or `token`. Creating,
changing, publishing or pausing a listing needs a token with **Change listings**
ticked; a read-only token can only read.

The platform logs in to the server with a provider SSH key
([`cloudops_marketplace_ssh_key`](marketplace_ssh_key.md)) referenced by `ssh_key_id`.
The resource never takes a private key, so none ends up in Terraform state. The SSH
user needs passwordless root (sudo): the platform checks access when the listing is
created and runs a hardware check before the first publish.

~> **Changes are visible to your organization.** Repricing, pausing and publishing
from Terraform are recorded in the organization's audit log, and a price change notifies
its owners and admins, exactly like the same change made in the console. Every API call
made with the token is logged.

## Example Usage

```terraform
provider "cloudops" {
  # Only the control plane is needed for listings:
  #   CLOUDOPS_CP_TOKEN = cpt_...   (Developers -> Control-plane API tokens)
}

resource "cloudops_marketplace_ssh_key" "listing" {
  name = "marketplace-login"
}

# Install cloudops_marketplace_ssh_key.listing.public_key in the server's
# ~/.ssh/authorized_keys before publishing.

resource "cloudops_marketplace_listing" "gpu_box" {
  title               = "2x RTX 4090, 128 GB, Frankfurt"
  description         = "Two NVMe disks, 10 Gbit uplink."
  location_country    = "DE"
  location_city       = "Frankfurt"
  price_per_day_cents = 4500
  currency            = "EUR"

  ssh_host   = "203.0.113.10"
  ssh_user   = "root"
  ssh_key_id = cloudops_marketplace_ssh_key.listing.id

  max_term_days = 90
  published     = true
}
```

## Publishing and status

`published` is the state you want; `status` is what the platform reports.

| `status` | Meaning | `published` reads as |
|---|---|---|
| `draft` | Never published | `false` |
| `active` | On the marketplace | `true` |
| `paused`, `pause_reason = "manual"` | Paused by you (or by Terraform) | `false` |
| `paused`, any other `pause_reason` | Paused by the platform (e.g. `unreachable`, `turnover`) | unchanged |
| `rented` | A renter is using the server | unchanged |

- `published = true` on a draft re-runs the SSH access check if it is not `ok`, runs
  the hardware check if the listing never had one, then publishes. Publishing needs
  Stripe Connect payouts set up for the organization, which only a person can do in
  the console. If publishing fails on create, the draft is kept in state as
  *tainted*, so the next apply replaces it rather than leaving it behind.
- `published = false` pauses an active listing (`pause_reason = "manual"`).
- **Platform pauses are not fought.** When the platform pauses a listing (the host
  stopped answering, or the turnover check after a rental found something),
  `published` keeps the value Terraform last recorded, so plans stay empty and
  Terraform does not try to publish it again on every apply. The platform relists it
  by itself when the cause clears. Turning `published` from `false` to `true` in the
  configuration is an explicit request and does call publish.
- **Rented listings.** While a listing is `rented`, renters keep the terms they booked
  under: only `delist_after_rental` can change. Setting `published = false` while
  rented is recorded with a warning and nothing is called; once the rental ends and
  the listing is back on the marketplace, the next apply pauses it.

## Protection of rented listings

Terraform refuses, **at plan time**, anything that would touch a rented listing:

- `terraform destroy`, or removing the resource from the configuration, fails with
  *Refusing to delete a rented listing*. Set `delist_after_rental = true` to take the
  listing off the marketplace when the rental ends, then destroy it. Use
  `terraform state rm` to stop managing it without changing it.
- A change to an argument that replaces the listing (below) fails with *Refusing to
  replace a rented listing*.
- Changing any other argument except `delist_after_rental` and `published` fails
  with *Listing is rented*.

The server enforces the same rules on its own (`400 INVALID_STATE`).

## Deleting

Deleting a listing that never had a rental erases it. A listing with rental history
is **delisted** instead: it leaves the marketplace and your listings, and the record
is kept for that history (the apply shows a warning saying so).

## Argument Reference

- `title` (String, Required) Title shown on the marketplace.
- `location_country` (String, Required) ISO 3166-1 alpha-2 country code, upper case (`DE`).
- `price_per_day_cents` (Number, Required) Price per day in cents, at least `100`.
  Repricing applies to rentals booked afterwards.
- `ssh_host` (String, Required) Address of the server's SSH. Replaces the listing when changed.
- `ssh_user` (String, Required) SSH user with passwordless root. Replaces the listing when changed.
- `ssh_key_id` (String, Optional; needed to create) Id of a `cloudops_marketplace_ssh_key`.
  The listing keeps its own encrypted copy of the key, so deleting the key later does not
  break it. Creating a listing needs it, and so does any change that replaces one (the plan
  is refused without it). The API does not return it: an imported listing may leave it out
  and plans no change; setting it later records it without replacing the listing, and
  removing it only forgets it. Changing it from one key to another replaces the listing.
- `description` (String, Optional) Listing description.
- `location_city` (String, Optional) City or region label.
- `currency` (String, Optional) ISO 4217 code. The server default is `USD`.
- `bandwidth_cap_gb_month` (Number, Optional) Monthly traffic cap in GB; unset is uncapped.
- `crypto_mining_allowed` (Boolean, Optional) Default `false`.
- `allow_reimage` (Boolean, Optional) Renters may reinstall the OS. Default `false`.
  Replaces the listing when changed.
- `allow_disk_wipe` (Boolean, Optional) Renters may wipe the disks. Default `false`.
  Replaces the listing when changed.
- `host_kind` (String, Optional) `bare_metal` (default) or `virtual`. When hardware
  discovery detects a hypervisor the listing cannot be relabelled `bare_metal`.
- `one_time_only` (Boolean, Optional) Rent the server once only. Default `false`.
- `max_term_days` (Number, Optional) Longest rental, `1`–`3650` days; unset is no limit.
- `delist_after_rental` (Boolean, Optional) Take the listing off the marketplace when the
  current rental ends. Default `false`. The one argument that can change while rented.
- `spot` (Boolean, Optional) Rentals can be reclaimed at short notice. Default `false`.
- `uplink_mbps`, `downlink_mbps` (Number, Optional) Declared bandwidth. Replace the listing when changed.
- `ssh_port` (Number, Optional) Default `22`. Replaces the listing when changed.
- `published` (Boolean, Optional) Desired marketplace presence, default `false`. See above.

Replacing a listing deletes it and creates a new draft, which goes through the SSH and
hardware checks again before it is published; reviews stay with the old listing. Two
listings cannot share an SSH address and port, so `create_before_destroy` fails with
`DUPLICATE_HOST` for a replacement that keeps them.

## Attribute Reference

- `id` (String) Listing identifier.
- `status` (String) `draft`, `active`, `paused` or `rented`.
- `pause_reason` (String) `manual`, or the platform's reason.
- `ssh_validation_state` (String) `pending`, `ok` or `failed`.
- `ssh_validation_error` (String) What the last failed SSH check found.
- `published_at`, `last_verified_at`, `created_at`, `updated_at` (String) RFC 3339 times.
- `cpu_model`, `cpu_cores`, `cpu_ghz`, `ram_gb`, `ram_type`, `virtualization_platform`,
  `nested_virtualization`, `storage` (`type`, `size_gb`, `model`), `gpu` (`model`,
  `vram_gb`): the hardware as the platform's discovery found it. These are read-only:
  advertised specs come from the hardware check, not from configuration.

The resource never exposes the stored SSH credential, the owning organization, turnover
findings, stability internals, disk scans, link probes or job logs.

## Import

```sh
terraform import cloudops_marketplace_listing.gpu_box <listing-id>
```

`ssh_key_id` is not returned by the API. An imported listing needs none: leave it out and
the plan is empty (this is what the console's configuration export writes, since the
platform does not record which key a listing was made with). Add it when you know it; the
next apply records it without replacing the listing. It is required again only for a plan
that would create the listing anew.
