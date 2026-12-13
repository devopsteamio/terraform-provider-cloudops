---
page_title: "cloudops_volume_attachment Resource - terraform-provider-cloudops"
subcategory: "Block Storage"
description: |-
  Attaches a `cloudops_block_volume` to a VM or bare-metal server.
---

# cloudops_volume_attachment (Resource)

Attaches a `cloudops_block_volume` to a VM or bare-metal server.

There is **no server-side attachment object** — attachment state lives on the
volume row and is driven by the volume's attach/detach action endpoints. The
resource id is therefore the synthetic composite `<volume_id>:<server_id>`.
Transport is auto-selected: `local` when the volume and server share a host,
`iscsi` cross-host. Every configurable attribute forces replacement (a change is
a detach + attach).

## Example Usage

```hcl
resource "cloudops_block_volume" "data" {
  name    = "app-data"
  pool_id = cloudops_storage_pool.tank.id
  size_gb = 100
}

resource "cloudops_volume_attachment" "data" {
  volume_id = cloudops_block_volume.data.id
  server_id = cloudops_virtual_machine.app1.id
}

output "data_device" {
  # Guest device the volume shows up as, e.g. "vdb"
  value = cloudops_volume_attachment.data.attachment_device
}
```

## Argument Reference

- `volume_id` (String, Required, **forces replacement**) UUID of the volume to
  attach. It must be `available` and not already attached.
- `server_id` (String, Required, **forces replacement**) UUID of the target VM or
  bare-metal server (the API calls this `target_vm_id`, but bare metal is
  accepted). The server must be online/running and its host managed.

## Attribute Reference

- `id` (String) Synthetic id `<volume_id>:<server_id>`.
- `attachment_device` (String) Guest device auto-assigned on attach (next free
  `vdb`..`vdz`).
- `transport` (String) `local` (volume and server share a host) or `iscsi`
  (cross-host).
- `export_iqn` (String) iSCSI target IQN (null for `local` transport).
- `export_portal` (String) iSCSI portal `<pool_host_ip>:3260` (null for `local`
  transport).

## Import

The import id is composite — volume UUID and server UUID joined by a colon:

```shell
terraform import cloudops_volume_attachment.data <volume-uuid>:<server-uuid>
```

## Caveats

- **Attach is sync-optimistic.** The API flips the volume to `attached` as soon as
  the host job(s) launch — it does not wait for the guest to actually see the
  disk. If you provision on the device immediately after apply, be prepared to
  retry until it appears.
- **iSCSI CHAP credentials are never exposed.** For `iscsi` transport the
  per-attach CHAP credentials are generated server-side, used by the host jobs,
  and **never returned by the API** — they are ephemeral and deliberately not part
  of Terraform state.
- **Detach is also sync-optimistic** — the disconnect/unexport host jobs are
  launched best-effort while the API call returns immediately.
- **Out-of-band detaches are handled gracefully.** If the volume was detached (or
  re-attached to a different server) outside Terraform, refresh removes the
  resource from state and the next plan re-creates it. Destroy checks the current
  attachment first, so destroying an already-detached (or deleted) volume's
  attachment succeeds cleanly instead of tripping the API's
  400-unless-attached guard.
- **One attachment per volume.** A volume can be attached to at most one server;
  attaching an already-attached volume is refused by the API.
