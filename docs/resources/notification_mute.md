---
page_title: "cloudops_notification_mute Resource - terraform-provider-cloudops"
subcategory: "Monitoring"
description: |-
  Mutes in-app notifications for one alert type, tenant-wide.
---

# cloudops_notification_mute (Resource)

Mutes in-app notifications for one alert type, tenant-wide. Muting only suppresses
the creation of in-app notifications during alert evaluation — alerts still fire and
are still pushed to Alertmanager (and any rule-level webhook/email targets).

The mute has no server-side identifier: the alert type string itself is the natural
key, and the API exposes only a list of muted types (no read-one endpoint). The
provider reads the resource by checking membership in that list. Create and delete
are idempotent server-side.

## Example Usage

```hcl
# Stop the in-app noise for security update notifications
resource "cloudops_notification_mute" "security_updates" {
  alert_type = "security_updates"
}
```

## Argument Reference

- `alert_type` (String, Required, **Forces replacement**) Alert type to mute, e.g.
  `server_down`, `cpu_usage`, `config_drift`. Changing it replaces the mute
  (unmute the old type, mute the new one).

## Attribute Reference

- `id` (String) Same as `alert_type` (the natural key).

## Caveats

- **No server-side validation.** The API accepts *any* string as an alert type — a
  typo creates a mute that silently matches nothing. Use the same values as
  `cloudops_alert_rule.alert_type`.
- **Any authenticated user can mute/unmute.** Unlike alert rules, the notifications
  API has no member-role write gate, so out-of-band changes by viewers are possible;
  Terraform will re-create a drifted-away mute on the next apply.

## Import

The import ID is the alert type itself:

```sh
terraform import cloudops_notification_mute.security_updates security_updates
```
