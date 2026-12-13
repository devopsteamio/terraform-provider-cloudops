---
page_title: "cloudops_db_instances Data Source - terraform-provider-cloudops"
subcategory: "Databases"
description: |-
  Lists the tenant's managed database instances (beta).
---

# cloudops_db_instances (Data Source)

> **Beta.** Part of the managed-databases family — see the `cloudops_db_instance` resource for the full caveat list.

Lists all managed database instances in the tenant, optionally filtered by engine category. The API is unpaginated; the full set is returned.

## Example Usage

```hcl
data "cloudops_db_instances" "all" {}

data "cloudops_db_instances" "relational" {
  category = "relational"
}

output "db_names" {
  value = [for i in data.cloudops_db_instances.all.instances : i.name]
}
```

## Argument Reference

* `category` — (Optional) Filter by engine category: `relational`, `nosql`, or `warehouse`. The API rejects unknown values with a 400. Note the `warehouse` category currently has no engines (ClickHouse is withdrawn).

## Attribute Reference

* `instances` — List of instances. Each element exports:
  * `id` — Instance UUID.
  * `name` — Instance name (unique per tenant).
  * `engine` — `postgresql`, `mysql`, `mariadb`, or `redis` (runs Valkey).
  * `engine_version` — Engine version.
  * `category` — `relational`, `nosql`, or `warehouse`.
  * `status` — `creating`, `available`, `failed`, `stopping`, `stopped`, `starting`, `rebooting`, or `error` (a stop/start/reboot that failed; `status_message` says why).
  * `status_message` — Status detail message.
  * `instance_class` — Named size (`db.small` ... `db.xlarge`).
  * `vcpus`, `ram_mb` — Derived from the class.
  * `allocated_storage_gb`, `storage_type` — Storage scalars (the full nested storage spec is only exposed on the resource).
  * `host_server_id`, `host_server_name` — Placement.
  * `standby_host_server_id`, `standby_host_server_name` — HA standby placement (multi-AZ only).
  * `endpoint_host` — Endpoint host (null while creating; not routable DNS yet).
  * `port` — Engine port.
  * `publicly_accessible` — Public bind flag.
  * `network_id` — Network pointer (decorative today).
  * `security_group_ids` — Attached security groups (not yet enforced).
  * `multi_az` — HA standby flag.
  * `replica_count` — Replica count.
  * `source_instance_id` — Read-replica pointer (reserved).
  * `master_username` — Master user name (the password is never returned).
  * `backup_retention_days`, `preferred_backup_window`, `preferred_maintenance_window`, `auto_minor_version_upgrade`, `parameter_group` — Operational settings.
  * `databases_count` — Number of logical databases.
  * `created_at`, `updated_at` — Timestamps.
