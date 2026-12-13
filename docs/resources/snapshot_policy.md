---
page_title: "cloudops_snapshot_policy Resource - terraform-provider-cloudops"
subcategory: "Block Storage"
description: |-
  A scheduled snapshot (and optional offsite backup) policy for block volumes.
---

# cloudops_snapshot_policy (Resource)

A scheduled snapshot (and optional offsite backup) policy for block volumes. Policies
are ticked by a server-side loop (~1 minute); a newly created enabled policy is due
immediately. Deleting a policy leaves the snapshots it already created in place.

Offsite copies are shipped to a `cloudops_object_store`; set `retention_remote > 0` to
enable them.

## Example Usage

```hcl
# Nightly local snapshots, keep a week
resource "cloudops_snapshot_policy" "nightly" {
  name            = "nightly-volumes"
  schedule        = "daily"
  retention_local = 7

  volume_ids = [
    cloudops_block_volume.db_data.id,
    cloudops_block_volume.app_data.id,
  ]
}

# Weekly snapshots with offsite copies in an object store
resource "cloudops_snapshot_policy" "weekly_offsite" {
  name        = "weekly-offsite"
  description = "DR copies to the backups store"
  schedule    = "weekly"

  retention_local        = 4
  retention_remote       = 8
  remote_object_store_id = cloudops_object_store.backups.id

  volume_ids = [cloudops_block_volume.db_data.id]
}
```

## Argument Reference

- `name` (String, Required) Policy name (1-255 chars, unique per tenant).
- `description` (String, Optional) Free-form description.
- `schedule` (String, Optional) `hourly`, `daily`, or `weekly`. Defaults to `daily`.
- `retention_local` (Number, Optional) How many local snapshots to keep per volume
  (1-365); older non-image snapshots are pruned. Defaults to `7`.
- `retention_remote` (Number, Optional) How many offsite copies to keep (0-365); `0`
  disables offsite backup. Defaults to `0`.
- `remote_object_store_id` (String, Optional) Object store for offsite backups. When
  unset, the first active store is picked at run time. **Cannot be unset**: the API
  treats null as "leave unchanged", so removing it from configuration after it was set
  is rejected by the provider — point it at another store instead, or recreate the
  policy.
- `enabled` (Bool, Optional) Whether scheduled runs fire. Defaults to `true`.
- `volume_ids` (Set of String, Optional) Volumes the policy applies to (all must exist
  in the tenant). Updates replace the full set.

## Attribute Reference

- `id` (String) Policy UUID.
- `tenant_id` (String) Owning tenant.
- `last_run_at` (String) When the policy last ran.
- `last_run_status` (String) Result of the last run: `ok`, `partial`, or `failed`.
- `last_run_message` (String) Detail for the last run.
- `created_at`, `updated_at` (String) Timestamps.

## Import

```sh
terraform import cloudops_snapshot_policy.nightly <policy-uuid>
```

## Caveats

- **A new enabled policy runs almost immediately.** The server-side loop ticks about
  once a minute and treats a freshly created enabled policy as due, so expect the
  first snapshots within roughly a minute of `terraform apply`. Create with
  `enabled = false` if you want to stage the policy first.
- **Deleting the policy does not delete its snapshots.** Snapshots already taken stay
  behind and must be cleaned up separately.
- **`remote_object_store_id` can never be cleared back to null** once set; the
  provider rejects the attempt. To stop offsite copies, set `retention_remote = 0`
  instead.
- **Unset `remote_object_store_id` means runtime selection.** With
  `retention_remote > 0` and no store pinned, each run uses the *first active* object
  store at that moment — pin a store explicitly if that matters.
- `volume_ids` updates are a full-set replace; omitting the attribute and an empty set
  are treated as equivalent, so removing the attribute after volumes were attached
  clears the set.
