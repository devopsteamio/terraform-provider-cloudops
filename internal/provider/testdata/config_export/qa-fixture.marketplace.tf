# ── Marketplace provider SSH keys (the private halves stay on the platform) ──

import {
  to = cloudops_marketplace_ssh_key.qa_m7_provider_key
  id = "qafixturekey0000000000001"
}

resource "cloudops_marketplace_ssh_key" "qa_m7_provider_key" {
  name = "qa-m7 provider key"
}

import {
  to = cloudops_marketplace_ssh_key.qa_m7_provider_key_2
  id = "qafixturekey0000000000002"
}

resource "cloudops_marketplace_ssh_key" "qa_m7_provider_key_2" {
  name = "qa-m7-provider-key"
}

# ── Marketplace listings ──

# Status: active.
# No ssh_key_id: the platform does not record which key a listing was made with.
# Set one only to create this listing again (import does not need it).
import {
  to = cloudops_marketplace_listing.qa_m7_gpu_box
  id = "qafixturelisting000000001"
}

resource "cloudops_marketplace_listing" "qa_m7_gpu_box" {
  title                  = "qa-m7 gpu box"
  description            = "Two NVMe disks, a $${template} and %%{directive} that must stay literal"
  location_country       = "DE"
  location_city          = "Frankfurt"
  price_per_day_cents    = 4500
  currency               = "EUR"
  bandwidth_cap_gb_month = 20000
  crypto_mining_allowed  = true
  allow_reimage          = true
  allow_disk_wipe        = true
  host_kind              = "bare_metal"
  one_time_only          = false
  max_term_days          = 90
  delist_after_rental    = false
  spot                   = true
  uplink_mbps            = 1000
  downlink_mbps          = 10000
  ssh_host               = "qa-m7-gpu.example.test"
  ssh_port               = 2222
  ssh_user               = "provider"
  published              = true
}

# Status: draft.
# No ssh_key_id: the platform does not record which key a listing was made with.
# Set one only to create this listing again (import does not need it).
import {
  to = cloudops_marketplace_listing.qa_m7_draft
  id = "qafixturelisting000000002"
}

resource "cloudops_marketplace_listing" "qa_m7_draft" {
  title                 = "qa-m7 draft"
  location_country      = "RO"
  price_per_day_cents   = 100
  currency              = "USD"
  crypto_mining_allowed = false
  allow_reimage         = false
  allow_disk_wipe       = false
  host_kind             = "virtual"
  one_time_only         = true
  delist_after_rental   = true
  spot                  = false
  ssh_host              = "203.0.113.21"
  ssh_port              = 22
  ssh_user              = "root"
  published             = false
}

# Status: paused (manual).
# No ssh_key_id: the platform does not record which key a listing was made with.
# Set one only to create this listing again (import does not need it).
import {
  to = cloudops_marketplace_listing.qa_m7_paused_by_hand
  id = "qafixturelisting000000003"
}

resource "cloudops_marketplace_listing" "qa_m7_paused_by_hand" {
  title                 = "qa-m7 paused \"by hand\""
  description           = ""
  location_country      = "SE"
  location_city         = "Stockholm"
  price_per_day_cents   = 1500
  currency              = "SEK"
  crypto_mining_allowed = false
  allow_reimage         = false
  allow_disk_wipe       = false
  host_kind             = "bare_metal"
  one_time_only         = false
  delist_after_rental   = false
  spot                  = false
  ssh_host              = "203.0.113.22"
  ssh_port              = 22
  ssh_user              = "root"
  published             = false
}

# Status: paused (unreachable).
# No ssh_key_id: the platform does not record which key a listing was made with.
# Set one only to create this listing again (import does not need it).
import {
  to = cloudops_marketplace_listing.qa_m7_platform_paused
  id = "qafixturelisting000000004"
}

resource "cloudops_marketplace_listing" "qa_m7_platform_paused" {
  title                 = "qa-m7 platform-paused"
  location_country      = "NL"
  location_city         = "Amsterdam"
  price_per_day_cents   = 900
  currency              = "USD"
  crypto_mining_allowed = false
  allow_reimage         = false
  allow_disk_wipe       = false
  host_kind             = "bare_metal"
  one_time_only         = false
  delist_after_rental   = false
  spot                  = false
  ssh_host              = "203.0.113.23"
  ssh_port              = 22
  ssh_user              = "root"
  published             = true
}

# Status: rented.
# No ssh_key_id: the platform does not record which key a listing was made with.
# Set one only to create this listing again (import does not need it).
import {
  to = cloudops_marketplace_listing.qa_m7_rented
  id = "qafixturelisting000000005"
}

resource "cloudops_marketplace_listing" "qa_m7_rented" {
  title                 = "qa-m7 rented"
  location_country      = "US"
  location_city         = "Ashburn"
  price_per_day_cents   = 2500
  currency              = "USD"
  crypto_mining_allowed = false
  allow_reimage         = false
  allow_disk_wipe       = false
  host_kind             = "bare_metal"
  one_time_only         = false
  max_term_days         = 30
  delist_after_rental   = false
  spot                  = false
  ssh_host              = "203.0.113.24"
  ssh_port              = 22
  ssh_user              = "root"
  published             = true
}
