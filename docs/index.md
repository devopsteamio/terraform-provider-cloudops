---
page_title: "Provider: CloudOps"
description: |-
  The CloudOps provider manages CloudOps tenant infrastructure: servers, virtual machines, networks, firewalls, load balancers, block and object storage, managed databases, Kubernetes clusters, IAM, monitoring, TLS certificates and custom domains, and your organization's marketplace listings.
---

# CloudOps Provider

Manage Cloud-Ops tenant infrastructure — servers, virtual machines, security groups,
firewalls, networks, load balancers, block and object storage, managed databases,
Kubernetes clusters, IAM, monitoring, TLS certificates, and custom domains — and the
servers your organization lists on the CloudOps marketplace, with Terraform.

## Installation

The provider is private, so it is installed into Terraform's filesystem mirror rather than
pulled from a public registry. Run once per machine:

```sh
export CLOUDOPS_TF_TOKEN=<gitlab pat with read_api>
terraform-provider/scripts/install.sh          # or scripts/install.ps1 on Windows
```

The script verifies the release checksum before installing. After that `terraform init`
resolves `cloudops` by version like any other provider — no `dev_overrides` required. Details
and caveats: [DISTRIBUTION.md](../../docs/features/terraform-provider/DISTRIBUTION.md).

## Example Usage

```hcl
terraform {
  required_providers {
    cloudops = {
      source  = "cloud-ops.io/cloud-ops/cloudops"
      version = "~> 0.1"
    }
  }
}

provider "cloudops" {
  endpoint = "https://acme.cloud-ops.io"
  token    = var.cloudops_token
}

resource "cloudops_ssh_key" "deploy" {
  key_name   = "terraform-deploy"
  public_key = file("~/.ssh/id_ed25519.pub")
}
```

## Authentication

The provider authenticates with a tenant **API token** (`cop_…`). Create one in the
tenant console under **IAM → API tokens** (member role or higher). Tokens:

- are shown once at creation and stored hashed server-side;
- carry an org role no higher than yours at creation time, and are further capped by
  your **current** role on every request;
- can expire (default 90 days) and can be revoked at any time;
- cannot create or revoke other tokens.

### Marketplace listings: org API token

The `cloudops_marketplace_*` resources and data sources manage your organization's
marketplace listings on the **control plane** (`https://cloud-ops.io`), not in a tenant.
They authenticate with an **org API token** (`cpt_…`), set as `control_plane_token` or
`CLOUDOPS_CP_TOKEN`. An owner or admin creates one in the console under
**Developers → Control-plane API tokens**; tick **Change listings** for a token that must
create or change listings (without it the token is read-only). Org API tokens last at
most 90 days, work only for organizations on a paid plan, never book or spend money, and
act as the member who created them.

A configuration that only manages listings needs **no** tenant `endpoint` or `token`:

```hcl
provider "cloudops" {
  # CLOUDOPS_CP_TOKEN = cpt_...
}
```

The tenant settings are then only checked when a tenant resource or data source is
used, which fails with a message naming what is missing. Likewise a marketplace resource
fails clearly when `control_plane_token` is not set.

Prefer the `CLOUDOPS_API_TOKEN` and `CLOUDOPS_CP_TOKEN` environment variables over writing
tokens into configuration. Terraform state may contain other sensitive values the provider manages —
use an encrypted/access-controlled state backend.

## Upgrading to 0.3.0

`cloudops_iam_role`, `cloudops_iam_group`, `cloudops_iam_group_membership` and
`cloudops_iam_user_role_assignment` are removed. They could never be applied, because the IAM
API refuses changes made with an API token. Delete their blocks from your configuration, and
if you imported one, run `terraform state rm <address>` before upgrading; nothing changes in
the tenant. Manage roles and groups in the tenant console. The IAM data sources stay.

## Schema

### Optional

- `endpoint` (String) Tenant API base URL, e.g. `https://acme.cloud-ops.io`.
  Falls back to the `CLOUDOPS_ENDPOINT` environment variable. Needed by tenant resources
  and data sources only.
- `token` (String, Sensitive) API token (`cop_…`). Falls back to `CLOUDOPS_API_TOKEN`.
  Needed by tenant resources and data sources only.
- `control_plane_endpoint` (String) Control-plane base URL for the `cloudops_marketplace_*`
  resources. Default `https://cloud-ops.io`. Falls back to `CLOUDOPS_CP_ENDPOINT`.
- `control_plane_token` (String, Sensitive) Org API token (`cpt_…`) for the
  `cloudops_marketplace_*` resources. Falls back to `CLOUDOPS_CP_TOKEN`.
- `request_timeout_seconds` (Number) Per-request timeout. Default `60`.
- `retry_max` (Number) Max retries for idempotent requests on 429/5xx. Default `4`.
