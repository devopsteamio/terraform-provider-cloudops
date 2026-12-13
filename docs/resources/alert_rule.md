---
page_title: "cloudops_alert_rule Resource - terraform-provider-cloudops"
subcategory: "Monitoring"
description: |-
  A monitoring alert rule.
---

# cloudops_alert_rule (Resource)

A monitoring alert rule. Metric rules (`cpu_usage`, `memory_usage`, `disk_usage`,
`load_average`) are evaluated by the tenant's Prometheus stack; all other types are
evaluated by a backend loop. Triggered alerts surface as in-app notifications, are
pushed to Alertmanager, and are delivered to the rule's `webhook_url` and `email` when
set: once when a condition starts firing and once when it resolves, not on every
evaluation. Conditions that are already firing when a rule gets a target (or a changed
one, or is re-enabled) are recorded silently and never sent, nor is their end: applying
a rule never sends a burst. Use the console's "Send test" to check a new target.

## Example Usage

```hcl
# Tenant-wide CPU alert with the default threshold (90%)
resource "cloudops_alert_rule" "cpu" {
  name       = "cpu-high"
  alert_type = "cpu_usage"
}

# Disk alert scoped to one server, initially disabled
resource "cloudops_alert_rule" "disk_db1" {
  name        = "db1-disk"
  alert_type  = "disk_usage"
  threshold   = 80
  server_id   = cloudops_server.db1.id
  enabled     = false
  description = "Page storage on-call before the DB volume fills"
  webhook_url = var.slack_webhook # sensitive
  email       = "storage-oncall@example.com" # must be a member of the organization
}

# Hand the signing key to whatever receives the webhook
output "disk_db1_webhook_secret" {
  value     = cloudops_alert_rule.disk_db1.webhook_secret
  sensitive = true
}
```

## Argument Reference

- `name` (String, Required) Human-readable rule name (max 255 characters).
- `alert_type` (String, Required, **Forces replacement**) One of `server_down`,
  `disk_usage`, `cpu_usage`, `memory_usage`, `load_average`, `validation_failed`,
  `config_drift`, `hardware_change`, `service_stopped`, `security_updates`,
  `firewall_unmanaged`. Changing it replaces the rule: switching between
  Prometheus-evaluated and app-evaluated types in place would leave stale
  Alertmanager state behind.
- `threshold` (Number, Optional) Trigger threshold. Percent for
  `cpu_usage`/`memory_usage`/`disk_usage`, absolute value for `load_average`,
  pending-update count for `security_updates`; ignored by the other types.
  Defaults to `90`. Fractional values are allowed (e.g. a `load_average` of `0.5`).
- `webhook_url` (String, Optional, Sensitive) HTTPS URL that receives a signed JSON
  `POST` when the alert fires and when it resolves. The host must resolve to a public
  address: loopback, private (RFC 1918), link-local (including `169.254.169.254`),
  CGNAT, multicast, IPv6 unique-local/link-local and IPv4-mapped addresses are
  refused with a 422, at create/update and again at every delivery. Redirects are not
  followed; the receiver has 5 seconds. The body carries a top-level `text` line, so
  Slack, Mattermost and Teams incoming webhooks work as they are. Marked sensitive
  because such URLs often embed tokens. See the clearing caveat below.
- `email` (String, Optional) Address that receives an email when the alert fires and
  when it resolves. It must belong to a **member of the tenant's organization**; the
  platform refuses any other address when sending (the console shows the refusal on
  the rule, and its "Send test" shows it at once). Recipients can unsubscribe from
  alert emails. See the clearing caveat below.
- `description` (String, Optional) Free-form description. See the clearing caveat
  below.
- `server_id` (String, Optional) Scope the rule to a single server (UUID). Unset
  means the rule applies to all servers. See the clearing caveat below.
- `enabled` (Bool, Optional) Whether the rule is evaluated. Defaults to `true`.

## Attribute Reference

- `id` (String) Alert rule UUID.
- `server_name` (String) Name of the scoped server, resolved by the API. Null for
  tenant-wide rules.
- `webhook_secret` (String, Sensitive) Key for verifying webhook deliveries. Null when
  the rule has no `webhook_url`. Reading it needs the `member` role; with a
  lower-privileged token it is left unset with a warning.
- `created_at` (String) Creation timestamp (RFC 3339).
- `updated_at` (String) Last update timestamp (RFC 3339).

## Caveats

- **Clearing optional fields replaces the rule.** The update API applies only
  non-null fields, so `webhook_url`, `email`, `description`, and `server_id` can
  never be cleared back to null in place. Removing any of them from configuration
  after they were set plans a replacement (delete + recreate). Changing them to a
  different *value* is an in-place update.
- **Never set `webhook_url`, `email`, or `description` to `""`.** The create API
  coerces empty strings to null, so the provider reads back null where the
  configuration says `""` and every apply fails with *"Provider produced
  inconsistent result after apply"*. Omit the attribute (or use `null`) instead of
  an empty string.
- **`enabled = false` is a two-step create.** The create API has no enabled flag
  (rules always start enabled), so the provider creates the rule and immediately
  disables it with a follow-up update. There is a brief window where the rule is
  live. If the follow-up fails, the rule is kept in state (still enabled) and the
  apply errors, so the next apply converges.
- **Server-scoped rules are cascade-deleted with their server.** If the referenced
  server is deleted, the platform deletes the rule too; the provider detects this on
  refresh (404) and plans a re-create.
- **Prometheus sync is best-effort.** For metric alert types the backend syncs the
  Prometheus rules ConfigMap inline on create/update/delete; failures are logged
  server-side but never surfaced, so the materialized Prometheus rule is eventually
  consistent with the API object.

## Verifying a webhook delivery

Each delivery carries `X-CloudOps-Event` (`alert.firing`, `alert.resolved` or
`alert.test`), `X-CloudOps-Delivery` (a UUID, also in the body), `X-CloudOps-Timestamp`
(Unix seconds) and `X-CloudOps-Signature`:

```
X-CloudOps-Signature: sha256=<hex HMAC-SHA256(webhook_secret, "<timestamp>.<raw body>")>
```

Compute the HMAC over the raw request body exactly as received, compare in constant
time, and reject a timestamp more than five minutes old. Rotating the secret (console,
or `POST /api/alerts/rules/{id}/webhook-secret/rotate`) is picked up by the next
refresh.

## Import

```sh
terraform import cloudops_alert_rule.cpu <rule-uuid>
```
