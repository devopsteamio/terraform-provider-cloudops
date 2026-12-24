terraform {
  required_version = ">= 1.11" # write-only arguments
  required_providers {
    cloudops = {
      source  = "cloud-ops.io/cloud-ops/cloudops"
      version = ">= 0.1.0"
    }
  }
}

# Listings live on the control plane: only an org API token is needed, no tenant.
#   CLOUDOPS_CP_TOKEN = cpt_...   (Developers -> Control-plane API tokens,
#                                  "Change listings" ticked)
provider "cloudops" {}

variable "server_address" {
  description = "Public address of the server's SSH."
  type        = string
}

variable "publish" {
  description = "Put the listing on the marketplace (needs Stripe payouts set up in the console)."
  type        = bool
  default     = false
}

# The platform generates the key pair and keeps the private half; it never
# reaches this state. Put the public half in the server's authorized_keys.
resource "cloudops_marketplace_ssh_key" "login" {
  name = "marketplace-login"
}

resource "cloudops_marketplace_listing" "server" {
  title               = "Ryzen 9 7950X, 128 GB, 2x NVMe"
  location_country    = "DE"
  location_city       = "Frankfurt"
  price_per_day_cents = 1800
  currency            = "EUR"

  ssh_host   = var.server_address
  ssh_user   = "root"
  ssh_key_id = cloudops_marketplace_ssh_key.login.id

  max_term_days       = 30
  delist_after_rental = false
  published           = var.publish
}

output "authorized_key" {
  description = "Add this line to ~/.ssh/authorized_keys on the server before publishing."
  value       = cloudops_marketplace_ssh_key.login.public_key
}

output "listing_status" {
  value = cloudops_marketplace_listing.server.status
}
