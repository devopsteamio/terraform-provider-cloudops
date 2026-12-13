---
page_title: "cloudops_kubernetes_observe_cluster Resource - terraform-provider-cloudops"
subcategory: "Kubernetes"
description: |-
  An existing Kubernetes cluster registered **read-only** ("observe" mode) from a ServiceAccount-token kubeconfig.
---

# cloudops_kubernetes_observe_cluster (Resource)

An existing Kubernetes cluster registered **read-only** ("observe" mode) from a
ServiceAccount-token kubeconfig. The platform only reads from the cluster (nodes, namespaces,
workloads, events) through an allow-listed GET-only proxy — it never mutates it, and lifecycle
operations (deploy/scale/upgrade/reconfigure) are rejected for observe clusters.

Registration is synchronous and validates the credential live:

- the kubeconfig must parse and authenticate,
- the API server must be reachable from the platform,
- the credential must **not** be write-capable (apply the RBAC manifest from
  `data.cloudops_kubernetes_rbac_manifest` on the target cluster and use the resulting token).

Any validation failure returns a 400 with a specific message.

~> Registering stores a credential, so the API token must belong to an org **admin**.

## Example Usage

```hcl
# 1. Render the RBAC manifest and apply it on the target cluster (out of band):
data "cloudops_kubernetes_rbac_manifest" "observer" {}

# 2. Register the cluster with the resulting read-only kubeconfig:
resource "cloudops_kubernetes_observe_cluster" "customer" {
  name        = "customer-prod"
  description = "Customer-managed cluster, observe only"
  kubeconfig  = file("${path.module}/customer-observer.kubeconfig")
}
```

## Argument Reference

- `name` (Required, String) — Display name (1-255 chars). Changeable in place.
- `kubeconfig` (Required, String, Sensitive, Forces replacement) — Read-only
  ServiceAccount-token kubeconfig. Stored sealed server-side and **never returned by the API**.
  There is no rotation endpoint, so changing it forces replacement (deregister + re-register —
  the target cluster itself is never touched).
- `description` (Optional, String) — Free-form description. Changeable in place.

## Attribute Reference

- `id` (String) — Cluster UUID.
- `api_server_url` (String) — API server URL extracted from the kubeconfig.
- `kubernetes_version` (String) — Version read from the live cluster at registration
  (not refreshed afterwards except through live reads).
- `status` (String) — `running` after successful registration.
- `last_sync_at` (String) — Timestamp of the last successful live read (RFC 3339).

## Import

```shell
terraform import cloudops_kubernetes_observe_cluster.customer 6f2f9c1e-6a7d-4a5f-9c1e-1b2d3f4a5b6c
```

The sealed kubeconfig can never be read back, so after import the `kubeconfig` attribute is
empty and the next plan proposes a **replacement** once you set it in configuration. This is
expected for an unreadable credential: either accept the one-time re-registration (harmless —
the target cluster is never touched) or keep the resource unimported.

## Caveats

- Deleting the resource only removes the platform record and its sealed credential
  (deregistration); the customer cluster is never modified.
- `kubernetes_version`/`status` are snapshots from registration and live reads — do not treat
  them as continuously reconciled facts.
- The cluster-admin kubeconfig data source (`cloudops_kubernetes_kubeconfig`) does **not** work
  for observe clusters — their credential is never returned.
