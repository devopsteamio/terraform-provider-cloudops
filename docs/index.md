---
page_title: "Provider: CloudOps"
description: |-
  The CloudOps provider manages CloudOps tenant infrastructure: servers, virtual machines, networks, firewalls, load balancers, block and object storage, managed databases, Kubernetes clusters, IAM, monitoring, TLS certificates and custom domains.
---

# CloudOps Provider

Manage Cloud-Ops tenant infrastructure — servers, virtual machines, security groups,
firewalls, networks, load balancers, block and object storage, managed databases,
Kubernetes clusters, IAM, monitoring, TLS certificates, and custom domains — with
Terraform.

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

Prefer the `CLOUDOPS_API_TOKEN` environment variable over writing the token into
configuration. Terraform state may contain other sensitive values the provider manages —
use an encrypted/access-controlled state backend.

## Schema

### Optional

- `endpoint` (String) Tenant API base URL, e.g. `https://acme.cloud-ops.io`.
  Falls back to the `CLOUDOPS_ENDPOINT` environment variable.
- `token` (String, Sensitive) API token (`cop_…`). Falls back to `CLOUDOPS_API_TOKEN`.
- `request_timeout_seconds` (Number) Per-request timeout. Default `60`.
- `retry_max` (Number) Max retries for idempotent requests on 429/5xx. Default `4`.
