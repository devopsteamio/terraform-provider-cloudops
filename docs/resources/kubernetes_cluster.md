---
page_title: "cloudops_kubernetes_cluster Resource - terraform-provider-cloudops"
subcategory: "Kubernetes"
description: |-
  A Kubernetes cluster deployed with kubespray on tenant servers.
---

# cloudops_kubernetes_cluster (Resource)

A Kubernetes cluster deployed with kubespray on tenant servers.

Creating this resource is a two-step orchestration handled by the provider:

1. `POST /api/kubernetes/` creates the cluster record (status `pending` — no infrastructure touched).
2. `POST /api/kubernetes/{id}/deploy` starts the asynchronous kubespray deploy; the provider then
   polls the cluster until it reaches `running` (or fails). Kubespray deploys can take **tens of
   minutes** — tune `deploy_timeout_minutes` accordingly.

Destroying the resource runs the real kubespray teardown (`reset.yml`) and waits for the cluster
record to disappear, then removes any leftover record.

~> All node servers must be at management level `managed` (infra-import trust ladder), otherwise
the API rejects the create with 403. At least one `control_plane` and one `worker` node are
required.

## Example Usage

```hcl
resource "cloudops_kubernetes_cluster" "prod" {
  name        = "prod-cluster"
  description = "Primary production cluster"

  kubernetes_version = "v1.34.3"
  cni_plugin         = "calico"
  kube_proxy_mode    = "ipvs"

  nodes = [
    { server_id = cloudops_server.cp1.id, role = "control_plane" },
    { server_id = cloudops_server.wk1.id, role = "worker" },
    { server_id = cloudops_server.wk2.id, role = "worker" },
  ]

  addons = {
    metallb_enabled  = true
    metallb_ip_range = "10.10.9.100-10.10.9.120"
    dashboard        = true
  }

  enable_monitoring      = true
  deploy_timeout_minutes = 90
}

# Wire the resulting kubeconfig into other providers:
data "cloudops_kubernetes_kubeconfig" "prod" {
  cluster_id = cloudops_kubernetes_cluster.prod.id
}
```

## Argument Reference

- `name` (Required, String) — Cluster name. Changeable in place.
- `nodes` (Required, Set of Object) — Node assignments; each object has:
  - `server_id` (Required, String) — Server UUID.
  - `role` (Required, String) — `control_plane` or `worker`.

  At least one node of each role is required. **Changing the node set forces replacement** — the
  backend's worker-scaling API (`POST /scale`) is not yet mapped by the provider.
- `description` (Optional, String) — Free-form description.
- `kubernetes_version` (Optional, String) — Kubernetes version (server default `v1.34.3`).
  The leading `v` is required (`v<major>.<minor>.<patch>`, validated at plan time) — the
  backend stores the `v`-prefixed form, so an unprefixed value would diff forever.
  Version bumps are applied as rolling kubespray upgrades: **at most one minor version per
  apply**, only while the cluster is `running`, and downgrades are rejected by the API.
- `cni_plugin` (Optional, String, Forces replacement) — `calico` (default), `flannel`, or `cilium`.
- `container_runtime` (Optional, String, Forces replacement) — Default `containerd`.
- `kube_proxy_mode` (Optional, String) — `iptables` or `ipvs` (default). Changing triggers an
  async `cluster.yml` re-run; the provider waits for it to finish.
- `pod_cidr` (Optional, String, Forces replacement) — Default `10.233.64.0/18`.
- `service_cidr` (Optional, String, Forces replacement) — Default `10.233.0.0/18`.
- `dns_domain` (Optional, String, Forces replacement) — Default `cluster.local`.
- `addons` (Optional, Object) — Cluster addons; changes trigger an async `cluster.yml` re-run.
  Omit the block to accept server defaults. Attributes (all optional):
  - `dashboard` (Bool, default `false`)
  - `helm_enabled` (Bool, default `true`)
  - `ingress_nginx_enabled` (Bool, default `true`)
  - `metallb_enabled` (Bool, default `false`)
  - `metallb_ip_range` (String, default `""`) — required when `metallb_enabled` is `true`.
  - `metrics_server_enabled` (Bool, default `true`)
- `auto_renew_certificates` (Optional, Bool) — Automatic control-plane certificate renewal
  (server default `true`). The create API does not accept this flag, so when configured the
  provider applies it via a reconfigure **after** the deploy finishes (this queues an extra
  `cluster.yml` re-run if it differs from the server default).
- `enable_monitoring` (Optional, Bool) — Enroll node-exporter monitoring on all nodes after
  deploy. **Write-only**: the API never returns it, so the value is kept from configuration, is
  empty after `terraform import`, and changing it forces replacement.
- `force_deploy` (Optional, Bool) — Deploy despite preflight *warnings* (`?force=true`).
  Preflight *errors* always abort. Provider-side flag, never stored by the API.
- `deploy_timeout_minutes` (Optional, Number) — Wait budget for the deploy to reach `running`.
  Default `60`.
- `update_timeout_minutes` (Optional, Number) — Wait budget for async reconfigure/upgrade runs.
  Default `60`.
- `destroy_timeout_minutes` (Optional, Number) — Wait budget for the kubespray teardown.
  Default `45`.

## Attribute Reference

- `id` (String) — Cluster UUID.
- `tenant_id` (String) — Owning tenant.
- `status` (String) — `pending`, `provisioning`, `running`, `failed`, `reconfiguring`,
  `upgrading`, `scaling`, `destroying`, or `destroyed`.
- `status_message` (String) — Human-readable detail for the current status.
- `is_imported` (Bool) — Whether the cluster was imported rather than deployed by the platform.
- `deploy_started_at` / `deploy_finished_at` (String) — Deploy window timestamps (RFC 3339).
- `created_at` / `updated_at` (String) — Record timestamps (RFC 3339).

## Import

```shell
terraform import cloudops_kubernetes_cluster.prod 6f2f9c1e-6a7d-4a5f-9c1e-1b2d3f4a5b6c
```

After import, `enable_monitoring`, `force_deploy`, and the `*_timeout_minutes` attributes are
unset (the API does not store them); set them in configuration if needed. Note that setting
`enable_monitoring` on an imported cluster plans a **replacement** (it is write-only and
immutable) — omit it for imported clusters.

## Caveats

- Deploys are asynchronous and slow (kubespray); the provider polls until `running`. On timeout
  or deploy failure the record stays in state so you can retry (`terraform apply` re-runs deploy
  from `failed`) or destroy it.
- Worker scaling via `POST /api/kubernetes/{id}/scale` is not yet supported — any node-set change
  forces cluster replacement.
- The API token must belong to an org **member** (or higher) for all lifecycle operations.
- Most lifecycle routes return 503 until the tenant's automation backend (the `runner` module)
  is ready.
