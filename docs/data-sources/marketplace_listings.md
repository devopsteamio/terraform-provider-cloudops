---
page_title: "cloudops_marketplace_listings Data Source - terraform-provider-cloudops"
subcategory: "Marketplace"
description: |-
  Lists your organization's marketplace listings.
---

# cloudops_marketplace_listings (Data Source)

Lists your organization's marketplace listings: drafts, published, paused and rented
ones (deleted listings are left out). Authenticates with the org API token
(`control_plane_token`); a read-only token is enough.

## Example Usage

```terraform
data "cloudops_marketplace_listings" "live" {
  status = "active"
}

output "live_prices" {
  value = {
    for l in data.cloudops_marketplace_listings.live.listings : l.title => l.price_per_day_cents
  }
}
```

## Argument Reference

- `status` (String, Optional) Only listings with this status: `draft`, `active`, `paused`
  or `rented`.

## Attribute Reference

- `listings` (List of Object) The listings, newest first. Each has `id`, `status`,
  `pause_reason`, `title`, `location_country`, `location_city`, `price_per_day_cents`,
  `currency`, `cpu_model`, `cpu_cores`, `ram_gb`, `uplink_mbps`, `published_at`,
  `last_verified_at` and `created_at`. A field the API leaves out of its list answer is
  null; use the `cloudops_marketplace_listing` resource (or import) for a listing's full
  detail.
