---
page_title: "cloudops_db_instance Resource - terraform-provider-cloudops"
subcategory: "Databases"
description: |-
  A managed database instance (beta).
---

# cloudops_db_instance (Resource)

> **Beta.** The managed-databases backend is live but young: some settings are metadata-only (see caveats below), and details may change before GA.

A managed database instance (RDS-style) provisioned onto one of your tenant's servers. Supported engines: `postgresql`, `mysql`, `mariadb`, and `redis` (the `redis` engine actually runs **Valkey**, a license-safe drop-in replacement).

Creation is **asynchronous**: the API returns immediately with `status = "creating"` and the provider polls until the instance reaches `available` (or errors on `failed`, surfacing the provisioning error). The backend caps its own provisioning run at roughly 30 minutes.

## Example Usage

```hcl
resource "cloudops_db_instance" "app" {
  name           = "app-db"
  engine         = "postgresql"
  engine_version = "16"
  instance_class = "db.small"

  storage = {
    size_gb = 50
  }

  master_username  = "app_admin"
  master_password  = var.db_master_password # sensitive; create-only
  initial_database = "app"
}

output "app_db_endpoint" {
  value = "${cloudops_db_instance.app.endpoint_host}:${cloudops_db_instance.app.port}"
}
```

With explicit placement, backups, and an HA standby (PostgreSQL only):

```hcl
resource "cloudops_db_instance" "ha" {
  name           = "orders-db"
  engine         = "postgresql"
  instance_class = "db.medium"

  host_server_id         = cloudops_server.db1.id
  standby_host_server_id = cloudops_server.db2.id
  multi_az               = true

  storage = {
    preset  = "reliable"
    backend = "zfs"
    pool_id = "tank"
    size_gb = 200
  }

  backup_target = {
    kind           = "s3"
    object_store_id = cloudops_object_store.backups.id
    retention_days = 30
  }

  master_username = "orders_admin"
  master_password = var.orders_db_password

  create_timeout_minutes = 60
}
```

## Argument Reference

* `name` — (Required, **forces replacement**) Instance name. 1-63 chars, `^[a-zA-Z][a-zA-Z0-9_-]*$`, unique per tenant. There is no rename path.
* `engine` — (Required, **forces replacement**) `postgresql`, `mysql`, `mariadb`, or `redis` (runs Valkey).
* `engine_version` — (Optional, **forces replacement**) Defaults to the newest supported version. Supported: postgresql `16`/`15`/`14`/`13`, mysql `8.0`/`5.7`, mariadb `11.4`/`11.2`/`10.11`, redis `7.2`/`7.0`.
* `instance_class` — (Required) `db.small` (2 vCPU/4 GB), `db.medium` (4/8), `db.large` (8/16), `db.xlarge` (16/32). Updatable in place, **metadata-only** — no live engine/VM resize happens yet.
* `storage` — (Required) Data volume block:
  * `size_gb` — (Required) 1-65536. **Grow-only**; shrinking is rejected by the API. Growing updates in place (metadata-only, no live volume resize yet).
  * `preset` — (Optional, forces replacement) `standard` (default), `reliable`, `portable`, `advanced`.
  * `backend` — (Optional, forces replacement) `local` (default), `zfs`, `iscsi`. `zfs`/`iscsi` require `pool_id` (unless `preset = "advanced"`); `iscsi` also requires `storage_host_id`.
  * `storage_type` — (Optional, forces replacement) `ssd` (default), `nvme`, `hdd`.
  * `pool_id`, `storage_host_id` — (Optional, force replacement) Backend-specific targets.
  * `data_dir` — (Optional, forces replacement) Engine data directory. Server default `/var/lib/cloudops/db/{name}` is applied at provision time and not reflected back here. Only honoured by PostgreSQL and Valkey (MySQL/MariaDB use the package default).
* `backup_target` — (Optional) Where backups go; defaults to `{ kind = "none" }` (no backups). Backups are engine dumps (`pg_dumpall`, `mysqldump`/`mariadb-dump --single-transaction`, Valkey RDB), zstd-compressed, written from the database server straight into **your** storage — CloudOps never holds a copy. A backup is recorded `available` only once the job has proved the artifact (location, size, sha256). **Every field updates in place**: existing backups stay where they were written; only new backups go to the new destination.
  * `kind` — (Optional) `none` (default), `local` (a folder on the database server), `s3` (one of your CloudOps object stores).
  * `object_store_id` — (Optional) For `kind = "s3"`: the object store. CloudOps creates a bucket for the database (`cloudops-db-<name>-<id8>`, unless `bucket` names one) and a key that can reach only that bucket.
  * `bucket` — (Optional) For `kind = "s3"`: use this bucket instead of the default one.
  * `local_path` — (Optional) For `kind = "local"`: the folder (default `/var/backups/cloudops-db`); each database gets its own subfolder. System folders, `/tmp` and the database's data directory are refused. A folder on the server protects against mistakes, not against losing the server.
  * `endpoint_url` — (Optional) Your own S3 bucket outside CloudOps (AWS S3 or any S3-compatible store), for `kind = "s3"` without `object_store_id`: `https://host`, port 443 only (e.g. `https://s3.eu-west-1.amazonaws.com`). With `bucket`, and the key in `backup_access_key_id_wo` / `backup_secret_access_key_wo`. CloudOps checks the key before saving it — it writes, reads and deletes one test object under `<bucket>/<name>/` — and the apply fails with the reason if any step is refused. The key needs `s3:PutObject`, `s3:GetObject`, `s3:DeleteObject` and `s3:AbortMultipartUpload` on `<bucket>/<name>/*`; it does not need to list the bucket. Endpoints on a private network or another port are refused (not supported yet).
  * `region` — (Optional) The outside bucket's region. Default: taken from AWS, Wasabi and Backblaze endpoint names, otherwise `us-east-1`.
  * `path_style` — (Optional) Path-style addressing (`endpoint/bucket/key`) for the outside bucket; MinIO, Ceph and most self-hosted stores need it. Default `false`.
  * `retention_days` — (Optional) 0-3650, default `7`. Automated backups older than this are deleted (artifact first, then the record); `0` turns automated backups off. The newest good backup, and every manual or final backup, is never deleted automatically.
* `host_server_id` — (Optional, forces replacement when changed) Placement server (bare metal or VM). Omit for auto-placement; the chosen server id is then persisted back into this attribute. Must be a fully `managed` server — imported servers are refused.
* `standby_host_server_id` — (Optional, forces replacement) HA standby placement. Requires `multi_az = true` (enforced by the provider — the API would silently drop it otherwise) and must differ from `host_server_id`.
* `network_id` — (Optional, forces replacement) Network pointer. Currently decorative server-side (not validated or enforced).
* `security_group_ids` — (Optional, forces replacement) Security group UUIDs. Validated to exist, but **not yet enforced** on the placement host's firewall.
* `publicly_accessible` — (Optional, forces replacement) Default `false`. Binds the engine to `0.0.0.0` instead of localhost at provision time.
* `multi_az` — (Optional, forces replacement) Default `false`. Provisions a real streaming hot standby (async replica, **no auto-failover**). PostgreSQL only. Requires `standby_host_server_id` (enforced by the provider at plan time — the API never picks a standby automatically, so `multi_az` alone would silently provision a single-node instance).
* `master_username` — (Required, **forces replacement**) 1-63 chars, `^[a-zA-Z_][a-zA-Z0-9_]*$`.
* `master_password` — (Required, **Sensitive**, **forces replacement**) 8-256 chars. Quotes, backticks, backslashes, and control characters are rejected. **Create-only**: the API has no password rotation endpoint, so any change replaces the instance. Never returned by the API.
* `initial_database` — (Optional, forces replacement) Logical database created at provision time. SQL engines only (silently skipped for `redis`). Not returned by the API.
* `preferred_maintenance_window` — (Optional) Free text, default `sun:05:00-sun:06:00`. Updatable in place; not acted on by anything server-side yet.
* `backup_access_key_id_wo`, `backup_secret_access_key_wo`, `backup_session_token_wo` — (Optional, **write-only**, sensitive; Terraform 1.11+) The key to the outside S3 bucket in `backup_target`. Never stored in the plan or the state, and never returned by the API (it is sealed server-side). Sent on create, when the bucket or endpoint changes, and when `backup_credentials_wo_version` changes. A session token is for temporary credentials only — backups fail once it expires.
* `backup_credentials_wo_version` — (Optional) Change it (e.g. increment) to send the write-only key again, to rotate it; Terraform cannot see a write-only value change by itself. Rotating the key for the same bucket also applies to the backups already in it.
* `preferred_backup_window` — (Optional) `HH:MM-HH:MM` in UTC, server default `03:00-04:00`; one automated backup is taken per window when `backup_target` has a destination and `retention_days > 0`. A window that cannot start (host offline, destination not ready) is recorded as a failed automated backup with the reason. The API only accepts this on modify, so a custom value at create is applied by a follow-up request after provisioning completes.
* `auto_minor_version_upgrade` — (Optional) Default `true`. Updatable in place; not acted on yet.
* `parameter_group` — (Optional) Free-text label; server-set to `default.{engine}{version}` on create. No parameter-group entity exists yet. A custom value at create is applied by a follow-up request after provisioning.
* `create_timeout_minutes` — (Optional) How long to wait for `available` after create. Default `45`.

## Attribute Reference

* `id` — Instance UUID.
* `tenant_id` — Owning tenant.
* `category` — `relational`, `nosql`, or `warehouse` (derived from `engine`).
* `status` — `creating`, `available`, `failed`, `stopping`, `stopped`, `starting`, `rebooting`, or `error` (a stop/start/reboot that failed; `status_message` says why).
* `status_message` — Status detail (carries the provisioning error on `failed`).
* `vcpus`, `ram_mb` — Derived from `instance_class`.
* `allocated_storage_gb` — Mirrors `storage.size_gb`.
* `storage_type` — Mirrors `storage.storage_type`.
* `host_server_name`, `standby_host_server_name` — Names of the placement servers.
* `endpoint_host` — Endpoint host once provisioned (null while creating). **Not a routable DNS name yet.**
* `port` — Engine port (postgresql 5432, mysql/mariadb 3306, redis 6379). Not user-settable.
* `replica_count` — 1 once the PostgreSQL HA standby is up, else 0.
* `source_instance_id` — Read-replica pointer (reserved; never set today).
* `backup_retention_days` — Mirrors `backup_target.retention_days`.
* `backup_credentials_set` — Whether the API holds a key for the outside S3 bucket; backups to it are refused until it does.
* `databases_count` — Number of logical databases on the instance.
* `created_at`, `updated_at` — Timestamps.

## Import

```shell
terraform import cloudops_db_instance.app <instance-uuid>
```

`master_password` and `initial_database` are write-only and cannot be imported. After importing, the first plan will propose **replacing** the instance because the configured `master_password` differs from the (empty) imported one — add:

```hcl
lifecycle {
  ignore_changes = [master_password, initial_database]
}
```

if you want to keep the imported instance as-is.

## Caveats (beta)

* **Updates are metadata-only.** `instance_class`, storage growth, windows, and `parameter_group` changes update the record but do **not** reconfigure the live engine or host yet.
* **`terraform destroy` deletes without a final backup.** The API can take one first (`DELETE /api/databases/{id}?final_snapshot=true` — the instance is deleted only once that backup is stored, and nothing is deleted if it fails), but the provider does not expose it yet; take a backup in the console or API before destroying. Backups outlive their database and stay listed under `GET /api/databases/backups`. Engine teardown on the host continues asynchronously after the resource is gone.
* **stop/start/reboot are not modeled** as attributes. They run the real engine action on the host through the API (`POST /api/databases/{id}/stop|start|reboot`) and the console.
* `security_group_ids` are validated but not applied to the host firewall yet.
* Engine maturity: PostgreSQL (single-node), MariaDB, and Valkey are live-validated; MySQL and PostgreSQL-HA are implemented but less battle-tested; ClickHouse (warehouse) is currently withdrawn.
* Timeouts: this resource uses `create_timeout_minutes` instead of a `timeouts` block.
