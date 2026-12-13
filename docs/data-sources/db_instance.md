---
page_title: "cloudops_db_instance Data Source - terraform-provider-cloudops"
subcategory: "Databases"
description: |-
  Look up a managed database instance by `id` or `name` (beta).
---

# cloudops_db_instance (Data Source)

> **Beta.** Part of the managed-databases family — see the `cloudops_db_instance` resource for the full caveat list.

Looks up a single managed database instance by `id` or by `name`. The name lookup lists all instances and filters client-side (the API has no name filter); instance names are unique per tenant, so the match is unambiguous.

## Example Usage

```hcl
data "cloudops_db_instance" "app" {
  name = "app-db"
}

output "app_db_endpoint" {
  value = "${data.cloudops_db_instance.app.endpoint_host}:${data.cloudops_db_instance.app.port}"
}
```

## Argument Reference

Exactly one of:

* `id` — (Optional) Instance UUID.
* `name` — (Optional) Instance name.

## Attribute Reference

Same per-instance attributes as `cloudops_db_instances` (see that data source): `engine`, `engine_version`, `category`, `status`, `status_message`, `instance_class`, `vcpus`, `ram_mb`, `allocated_storage_gb`, `storage_type`, `host_server_id`, `host_server_name`, `standby_host_server_id`, `standby_host_server_name`, `endpoint_host`, `port`, `publicly_accessible`, `network_id`, `security_group_ids`, `multi_az`, `replica_count`, `source_instance_id`, `master_username`, `backup_retention_days`, `preferred_backup_window`, `preferred_maintenance_window`, `auto_minor_version_upgrade`, `parameter_group`, `databases_count`, `created_at`, `updated_at`.

The master password is write-only and never exposed. The nested `storage`/`backup_target` specs are only exposed on the resource; their scalar mirrors (`allocated_storage_gb`, `storage_type`, `backup_retention_days`) are available here.
