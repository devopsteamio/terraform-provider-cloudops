---
page_title: "cloudops_active_alerts Data Source - terraform-provider-cloudops"
subcategory: "Monitoring"
description: |-
  Currently firing (unsilenced, uninhibited) alerts, proxied from the tenant's Alertmanager.
---

# cloudops_active_alerts (Data Source)

Currently firing (unsilenced, uninhibited) alerts, proxied from the tenant's
Alertmanager. Useful for gating risky applies or feeding dashboards.

When Alertmanager is not configured for the tenant the API degrades gracefully:
`available` is `false` and `alerts` is empty — reading this data source never fails
for that reason.

## Example Usage

```hcl
data "cloudops_active_alerts" "mine" {
  tenant_only = true
}

output "firing" {
  value = [
    for a in data.cloudops_active_alerts.mine.alerts :
    "${a.labels["alertname"]} on ${lookup(a.labels, "instance", "n/a")} (${a.state})"
  ]
}
```

## Argument Reference

- `tenant_only` (Bool, Optional) When `true`, keep only alerts raised by Cloud-Ops
  alert rules — those carrying a `rule_id` label or a `cloudops_`-prefixed alert
  name (metric rules always carry `rule_id`; only app-evaluated alerts use the
  `cloudops_` prefix). Defaults to `false`, which returns the raw Alertmanager feed
  **including** Alertmanager's own `Watchdog` heartbeat and other non-tenant/infra
  alerts.

## Attribute Reference

- `available` (Bool) `false` when Alertmanager is not configured for this tenant
  (then `alerts` is always empty).
- `alerts` (List of Objects) Firing alerts, in Alertmanager order:
  - `fingerprint` (String) Alertmanager fingerprint (stable identity of the label set).
  - `labels` (Map of String) Alert labels. All Cloud-Ops rule alerts carry `rule_id`.
    The `alertname` differs by rule kind: app-evaluated rules use
    `cloudops_<alert_type>` (plus `alert_type` and `source` labels), while
    Prometheus-evaluated metric rules (cpu/memory/disk/load) use
    `Custom_<sanitized rule name>` and have **no** `source` label — filter on
    `rule_id`, not on the `alertname` prefix.
  - `annotations` (Map of String) Alert annotations (`summary`, `server_id`,
    `value`, ...).
  - `state` (String) Alertmanager status state (`active`, `suppressed`,
    `unprocessed`).
  - `starts_at` (String) When the alert started firing (RFC 3339).
  - `ends_at` (String) Scheduled end time (RFC 3339).

## Caveats

- This is a live snapshot: every plan/refresh re-reads it, and the alert list will
  differ between runs as alerts fire and resolve. Avoid wiring it into resource
  arguments — the churn shows up as perpetual diffs.
