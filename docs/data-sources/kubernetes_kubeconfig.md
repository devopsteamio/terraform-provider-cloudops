---
page_title: "cloudops_kubernetes_kubeconfig Data Source - terraform-provider-cloudops"
subcategory: "Kubernetes"
description: |-
  The cluster-admin kubeconfig captured after a successful deploy of a `cloudops_kubernetes_cluster`.
---

# cloudops_kubernetes_kubeconfig (Data Source)

The cluster-admin kubeconfig captured after a successful deploy of a
`cloudops_kubernetes_cluster`.

~> **404 until deployed.** The API returns 404 both when the cluster does not exist *and* when
the kubeconfig has not been captured yet (the deploy hasn't finished). The data source surfaces
this as a clear error. Reference the cluster resource (`cloudops_kubernetes_cluster.<name>.id`)
so Terraform orders the read after the deploy completes. Observe-registered clusters
(`cloudops_kubernetes_observe_cluster`) never expose their kubeconfig.

~> **Admin only.** This endpoint returns a cluster-admin credential and requires an API token
with the org **admin** role (member/viewer/billing get 403).

~> **State caution.** The kubeconfig is stored in the Terraform state. The attribute is marked
sensitive (hidden from CLI output), but anyone with state access can read it — protect your
state backend.

## Example Usage

```hcl
resource "cloudops_kubernetes_cluster" "prod" {
  # ...
}

data "cloudops_kubernetes_kubeconfig" "prod" {
  cluster_id = cloudops_kubernetes_cluster.prod.id
}

# e.g. hand off to the kubernetes/helm providers:
provider "kubernetes" {
  config_path = null
  # parse data.cloudops_kubernetes_kubeconfig.prod.kubeconfig as needed
}

output "kubeconfig" {
  value     = data.cloudops_kubernetes_kubeconfig.prod.kubeconfig
  sensitive = true
}
```

## Argument Reference

- `cluster_id` (Required, String) — Cluster UUID.

## Attribute Reference

- `cluster_name` (String) — Cluster name.
- `kubeconfig` (String, Sensitive) — Cluster-admin kubeconfig YAML.
