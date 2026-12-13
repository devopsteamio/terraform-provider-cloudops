---
page_title: "cloudops_kubernetes_rbac_manifest Data Source - terraform-provider-cloudops"
subcategory: "Kubernetes"
description: |-
  The read-only observer RBAC manifest to apply on a cluster **before** registering it with `cloudops_kubernetes_observe_cluster`.
---

# cloudops_kubernetes_rbac_manifest (Data Source)

The read-only observer RBAC manifest to apply on a cluster **before** registering it with
`cloudops_kubernetes_observe_cluster`. A pure render of its inputs — nothing is stored
server-side, and the platform never applies the manifest itself.

Workflow:

1. Render the manifest with this data source.
2. `kubectl apply -f` it on the **target** cluster (out of band — the cluster isn't registered yet).
3. Build a kubeconfig from the resulting ServiceAccount token (see `instructions`).
4. Pass that kubeconfig to `cloudops_kubernetes_observe_cluster`.

## Example Usage

```hcl
data "cloudops_kubernetes_rbac_manifest" "observer" {}

# Custom ServiceAccount name/namespace:
data "cloudops_kubernetes_rbac_manifest" "custom" {
  sa_name   = "acme-observer"
  namespace = "monitoring"
}

resource "local_file" "observer_rbac" {
  filename = "${path.module}/observer-rbac.yaml"
  content  = data.cloudops_kubernetes_rbac_manifest.observer.manifest
}
```

## Argument Reference

- `sa_name` (Optional, String) — ServiceAccount name. Defaults to `cloudops-observer`.
- `namespace` (Optional, String) — Namespace for the ServiceAccount. Defaults to `kube-system`.

## Attribute Reference

- `manifest` (String) — YAML manifest to `kubectl apply` on the target cluster (ServiceAccount +
  read-only ClusterRole/ClusterRoleBinding).
- `instructions` (String) — Step-by-step instructions for producing the read-only kubeconfig
  from the applied ServiceAccount.
